import { act, renderHook, waitFor } from "@testing-library/react";
import { type ReactNode, StrictMode } from "react";
import { afterEach, expect, it, vi } from "vitest";
import { useSessionRuntime } from "./use-session-runtime";

afterEach(() => vi.unstubAllGlobals());
it("survives StrictMode replay, replaces state on identity change, and disposes subscriptions", async () => {
  let aborted = 0;
  vi.stubGlobal(
    "fetch",
    vi.fn(async (path: string, init?: RequestInit) => {
      if (path.includes("/events")) {
        init?.signal?.addEventListener("abort", () => aborted++);
        return new Response(new ReadableStream({}), {
          headers: { "Content-Type": "text/event-stream" },
        });
      }
      if (path.includes("/messages"))
        return Response.json({
          messages: [
            {
              id: "private",
              turn_id: "t",
              role: "assistant",
              content_json: "[]",
              sequence: 1,
              created_at: 1,
            },
          ],
        });
      if (path.includes("/requests")) return Response.json({ requests: [] });
      return Response.json({
        sessions: [
          { id: "a", workspace_id: "workspace", chat_status: "human" },
        ],
      });
    }),
  );
  const wrapper = ({ children }: { children: ReactNode }) => (
    <StrictMode>{children}</StrictMode>
  );
  const hook = renderHook(({ user }) => useSessionRuntime("workspace", user), {
    initialProps: { user: "one" },
    wrapper,
  });
  const previous = hook.result.current.runtime;
  await act(async () => {
    await previous.load("a");
  });
  expect(hook.result.current.state.messages[0].id).toBe("private");
  hook.rerender({ user: "two" });
  await waitFor(() => expect(previous.getState().messages).toEqual([]));
  expect(hook.result.current.state.messages).toEqual([]);
  expect(hook.result.current.runtime).not.toBe(previous);
  expect(aborted).toBe(1);
  const latest = hook.result.current.runtime;
  await act(async () => {
    await latest.load("a");
  });
  hook.unmount();
  await Promise.resolve();
  expect(latest.getState().messages).toEqual([]);
  expect(aborted).toBe(2);
});
