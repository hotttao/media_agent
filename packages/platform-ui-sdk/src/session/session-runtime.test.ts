import {
  createSessionRuntime,
  type SessionAPI,
  type SessionRuntime,
} from "@media/platform-ui-sdk";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { ChatMessage, ChatSession, UniversalEvent } from "../types";

const session = (
  id: string,
  patch: Partial<ChatSession> = {},
): ChatSession => ({
  id,
  workspace_id: "workspace",
  agent_id: "codex",
  agent_type: "codex",
  title: id,
  status: "active",
  chat_status: "human",
  created_at: 1,
  updated_at: 1,
  context_version: 1,
  ...patch,
});
const message = (id: string): ChatMessage => ({
  id,
  turn_id: "turn",
  role: "assistant",
  content_json: "[]",
  sequence: 1,
  created_at: 1,
});
function deferred<T>() {
  let resolve!: (v: T) => void;
  const promise = new Promise<T>((r) => {
    resolve = r;
  });
  return { promise, resolve };
}
const runtimes: SessionRuntime[] = [];
const flush = async () => {
  for (let i = 0; i < 12; i++) await Promise.resolve();
};
afterEach(() => {
  for (const runtime of runtimes) runtime.destroy();
  runtimes.length = 0;
  vi.useRealTimers();
});
function setup(overrides: Partial<SessionAPI> = {}) {
  const events: Array<{
    id: string;
    cursor: number;
    signal: AbortSignal;
    emit: (event: UniversalEvent, sequence: number) => void;
  }> = [];
  const api: SessionAPI = {
    listSessions: vi.fn(async () => [session("a"), session("b")]),
    createSession: vi.fn(async () => session("new")),
    listMessages: vi.fn(async (id) => [message(id)]),
    listRequests: vi.fn(async () => []),
    runTurn: vi.fn(async () => ({})),
    interrupt: vi.fn(async () => ({})),
    resume: vi.fn(async () => ({})),
    resolveRequest: vi.fn(),
    subscribe: vi.fn((id, cursor, signal, emit) => {
      events.push({ id, cursor, signal, emit });
      return new Promise<number>((resolve) =>
        signal.addEventListener("abort", () => resolve(cursor), { once: true }),
      );
    }),
    ...overrides,
  };
  const runtime = createSessionRuntime({ api });
  runtimes.push(runtime);
  return { api, runtime, events };
}
describe("shared session runtime", () => {
  it("restores latest server state and never interrupts when switching display", async () => {
    const { runtime, api, events } = setup({
      listSessions: vi.fn(async () => [
        session("a", { chat_status: "agent" }),
        session("b"),
      ]),
    });
    await runtime.load("a");
    expect(runtime.getState().streaming).toBe(true);
    expect(runtime.getState().messages[0].id).toBe("a");
    await runtime.selectSession("b");
    expect(events[0].signal.aborted).toBe(true);
    expect(api.interrupt).not.toHaveBeenCalled();
    expect(runtime.getState().streaming).toBe(false);
  });
  it("ignores obsolete A→B→A results, including old mutation responses", async () => {
    const slow = deferred<ChatMessage[]>();
    let calls = 0;
    const { runtime } = setup({
      listMessages: vi.fn(async (id) => {
        if (id === "a" && ++calls === 1) return slow.promise;
        return [message(id + "-new")];
      }),
    });
    const initial = runtime.selectSession("a");
    await runtime.selectSession("b");
    await runtime.selectSession("a");
    slow.resolve([message("obsolete")]);
    await initial;
    expect(runtime.getState().messages[0].id).toBe("a-new");
  });
  it("keeps a failed draft and idempotency key until an explicit successful retry", async () => {
    const run = vi
      .fn()
      .mockRejectedValueOnce(new Error("offline"))
      .mockResolvedValue({});
    const { runtime } = setup({ runTurn: run });
    await runtime.load("a");
    runtime.setDraft("hello");
    expect(await runtime.send("hello")).toBe(false);
    expect(runtime.getDraft()).toBe("hello");
    expect(
      runtime.getState().messages.some((m) => m.turn_id === "pending"),
    ).toBe(false);
    expect(await runtime.send("hello")).toBe(true);
    expect(run.mock.calls[0][2]).toBe(run.mock.calls[1][2]);
  });
  it("finds backend turns through the persistent subscription and refreshes authoritative completion", async () => {
    let running = false;
    const { runtime, events } = setup({
      listSessions: vi.fn(async () => [
        session("a", { chat_status: running ? "agent" : "human" }),
      ]),
    });
    await runtime.load("a");
    running = true;
    events[0].emit({ type: "turn.started" }, 1);
    await flush();
    expect(runtime.getState().streaming).toBe(true);
    running = false;
    events[0].emit({ type: "turn.completed" }, 2);
    await flush();
    expect(runtime.getState().streaming).toBe(false);
  });
  it("recovers from durable cursor and stops retrying forbidden subscriptions", async () => {
    vi.useFakeTimers();
    let calls = 0;
    const seen: number[] = [];
    const { runtime } = setup({
      subscribe: vi.fn(async (_id, cursor, _signal, emit) => {
        seen.push(cursor);
        if (++calls === 1) {
          emit(
            {
              type: "item.completed",
              item: { item_id: "i", content: [{ text: "ok" }] },
            },
            7,
          );
          throw new Error("offline");
        }
        throw Object.assign(new Error("forbidden"), { status: 403 });
      }),
    });
    await runtime.load("a");
    await flush();
    await vi.advanceTimersByTimeAsync(250);
    expect(seen).toEqual([0, 7]);
    expect(runtime.getState().connection).toBe("denied");
    await vi.advanceTimersByTimeAsync(30000);
    expect(seen).toHaveLength(2);
  });
  it("preserves the resume operation id and epoch across retries without replaying input", async () => {
    const resume = vi
      .fn()
      .mockRejectedValueOnce(new Error("offline"))
      .mockResolvedValue({});
    const { runtime, api } = setup({
      listSessions: vi.fn(async () => [
        session("a", { runtime_status: "paused", execution_epoch: 3 }),
      ]),
      resume,
    });
    await runtime.load("a");
    expect(await runtime.send("blocked")).toBe(false);
    await runtime.resume();
    await runtime.resume();
    expect(resume.mock.calls[0].slice(0, 3)).toEqual(
      resume.mock.calls[1].slice(0, 3),
    );
    expect(resume.mock.calls[0][1]).toBe(3);
    expect(api.runTurn).not.toHaveBeenCalled();
  });
  it("isolates drafts and destroys outstanding reads, subscriptions, and state", async () => {
    const { runtime, events } = setup();
    await runtime.load("a");
    runtime.setDraft("A draft");
    await runtime.selectSession("b");
    expect(runtime.getDraft()).toBe("");
    runtime.setDraft("B draft");
    await runtime.selectSession("a");
    expect(runtime.getDraft()).toBe("A draft");
    runtime.destroy();
    expect(events.every((e) => e.signal.aborted)).toBe(true);
    expect(runtime.getState().messages).toEqual([]);
    expect(runtime.getDraft("a")).toBe("");
  });
  it("retains pending requests when resolve fails", async () => {
    const pending = {
      request_id: "r",
      session_id: "a",
      turn_id: "turn",
      request_type: "input",
      payload: {},
      status: "pending",
      response: null,
      created_at: "1",
      resolved_at: null,
    };
    const { runtime } = setup({
      listRequests: vi.fn(async () => [pending]),
      resolveRequest: vi.fn().mockRejectedValue(new Error("denied")),
    });
    await runtime.load("a");
    await expect(
      runtime.resolveRequest(pending, { value: "answer" }),
    ).rejects.toThrow("denied");
    expect(runtime.getState().requests).toEqual([pending]);
  });
});
it("ignores a late send acknowledgement after switching and keeps the new session draft intact", async () => {
  const pending = deferred<unknown>();
  const { runtime } = setup({ runTurn: vi.fn(() => pending.promise) });
  await runtime.load("a");
  runtime.setDraft("old draft");
  const sent = runtime.send("old draft");
  await runtime.selectSession("b");
  runtime.setDraft("new draft");
  pending.resolve({});
  expect(await sent).toBe(true);
  expect(runtime.getState().sessionId).toBe("b");
  expect(runtime.getState().streaming).toBe(false);
  expect(runtime.getDraft()).toBe("new draft");
});

it("keeps failed-send keys scoped to each session across switches", async () => {
  const run = vi.fn().mockRejectedValue(new Error("offline"));
  const { runtime } = setup({ runTurn: run });
  await runtime.load("a");
  await runtime.send("A");
  await runtime.selectSession("b");
  await runtime.send("B");
  await runtime.selectSession("a");
  await runtime.send("A");
  expect(run.mock.calls[0][2]).toBe(run.mock.calls[2][2]);
  expect(run.mock.calls[0][2]).not.toBe(run.mock.calls[1][2]);
});
