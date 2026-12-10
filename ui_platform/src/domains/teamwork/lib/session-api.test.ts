import type { SessionAPI } from "@media/platform-ui-sdk";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { Run } from "../types";
import { projectSessionAPI } from "./session-api";

const run = { id: "run", coordinator_session_id: "coordinator" } as Run;
function base() {
  return {
    listSessions: vi
      .fn()
      .mockResolvedValue([{ id: "coordinator" }, { id: "private-member" }]),
    runTurn: vi.fn(),
    interrupt: vi.fn(),
  } as unknown as SessionAPI;
}
function json(value: unknown) {
  return new Response(JSON.stringify(value), {
    headers: { "Content-Type": "application/json" },
  });
}
afterEach(() => {
  vi.unstubAllGlobals();
  vi.useRealTimers();
});
describe("project Session adapter", () => {
  it("isolates the coordinator and writes only a Project Task with the original retry key", async () => {
    const transport = base();
    const calls: Array<{ url: string; body?: Record<string, unknown> }> = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string, init: RequestInit) => {
        calls.push({
          url,
          body: init.body ? JSON.parse(init.body as string) : undefined,
        });
        return url.endsWith("/chat")
          ? json({
              task_id: "task",
              session_id: "coordinator",
              status: "queued",
            })
          : json({
              id: "task",
              session_id: "coordinator",
              turn_id: "turn",
              status: "waiting_turn",
            });
      }),
    );
    const api = projectSessionAPI(transport, run);
    const signal = new AbortController().signal;
    expect(await api.listSessions(signal)).toEqual([{ id: "coordinator" }]);
    await api.runTurn("coordinator", "brief", "stable", signal);
    expect(calls[0]).toEqual({
      url: "/api/v1/teamwork-runs/run/chat",
      body: { message: "brief", request_key: "stable" },
    });
    expect(calls[1].url).toBe("/api/v1/agent-tasks/task");
    expect(transport.runTurn).not.toHaveBeenCalled();
    await expect(
      api.runTurn("private-member", "brief", "key", signal),
    ).rejects.toMatchObject({ status: 403 });
  });
  it("keeps pending admission cancellable and rejects a terminal Task without inventing a Turn", async () => {
    vi.useFakeTimers();
    let cancelled = false;
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string) => {
        if (url.endsWith("/chat")) return json({ task_id: "task" });
        if (url.endsWith("/cancel")) {
          cancelled = true;
          return json({
            id: "task",
            session_id: "coordinator",
            status: "cancelled",
          });
        }
        return json({
          id: "task",
          session_id: "coordinator",
          status: cancelled ? "cancelled" : "queued",
        });
      }),
    );
    const transport = base();
    const api = projectSessionAPI(transport, run);
    const signal = new AbortController().signal;
    const result = api.runTurn("coordinator", "brief", "stable", signal);
    const failed = expect(result).rejects.toMatchObject({ status: 409 });
    await vi.advanceTimersByTimeAsync(1);
    await api.interrupt("coordinator", signal);
    expect(cancelled).toBe(true);
    expect(transport.interrupt).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(500);
    await failed;
  });
  it("aborts polling on Run disposal and never crosses a Task Session boundary", async () => {
    vi.useFakeTimers();
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string) =>
        url.endsWith("/chat")
          ? json({ task_id: "task" })
          : json({ id: "task", session_id: "coordinator", status: "queued" }),
      ),
    );
    const api = projectSessionAPI(base(), run);
    const controller = new AbortController();
    const sent = api.runTurn(
      "coordinator",
      "brief",
      "stable",
      controller.signal,
    );
    const rejected = expect(sent).rejects.toBeDefined();
    await vi.advanceTimersByTimeAsync(1);
    controller.abort(new Error("disposed"));
    await rejected;
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string) =>
        url.endsWith("/chat")
          ? json({ task_id: "task" })
          : json({
              id: "task",
              session_id: "foreign",
              turn_id: "foreign-turn",
              status: "waiting_turn",
            }),
      ),
    );
    await expect(
      api.runTurn(
        "coordinator",
        "brief",
        "stable",
        new AbortController().signal,
      ),
    ).rejects.toMatchObject({ status: 403 });
  });
});
