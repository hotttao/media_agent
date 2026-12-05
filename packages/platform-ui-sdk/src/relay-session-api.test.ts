import { describe, expect, it, vi } from "vitest";
import { createRelaySessionAPI, SessionHTTPError } from "./relay-session-api";

const signal = new AbortController().signal;
describe("application relay adapter", () => {
  it("uses same-origin application cookie requests and the existing three-step protocol", async () => {
    const request = vi
      .fn()
      .mockResolvedValueOnce(Response.json({ sessions: [] }))
      .mockResolvedValueOnce(Response.json({ turn_id: "t" }));
    const api = createRelaySessionAPI({
      basePath: "/api/session",
      workspaceKey: "me",
      fetch: request,
    });
    await api.listSessions(signal);
    await api.runTurn("session", "hello", "stable-key", signal);
    expect(request.mock.calls[0][0]).toBe(
      "/api/session/workspaces/me/sessions",
    );
    expect(request.mock.calls[1][0]).toBe(
      "/api/session/workspaces/me/sessions/session/turns",
    );
    expect(request.mock.calls[1][1]).toMatchObject({
      credentials: "same-origin",
      redirect: "error",
      method: "POST",
      body: JSON.stringify({ message: "hello", idempotency_key: "stable-key" }),
    });
    expect(api.resume).toBeUndefined();
    expect(request.mock.calls[1][1].headers.Authorization).toBeUndefined();
  });
  it("rejects cross-origin configuration and unsafe identifiers without sending credentials", async () => {
    for (const basePath of [
      "https://evil.test/relay",
      "//evil.test/relay",
      "/a/../relay",
      "/a%2frelay",
    ])
      expect(() =>
        createRelaySessionAPI({ basePath, workspaceKey: "me" }),
      ).toThrow();
    const request = vi.fn();
    const api = createRelaySessionAPI({
      basePath: "/relay",
      workspaceKey: "me",
      fetch: request,
    });
    await expect(api.listMessages("../other", signal)).rejects.toThrow();
    expect(request).not.toHaveBeenCalled();
  });
  it("does not expose upstream response text and does not retry failed commands", async () => {
    const request = vi
      .fn()
      .mockResolvedValue(
        new Response("private upstream text", { status: 403 }),
      );
    const api = createRelaySessionAPI({
      basePath: "/relay",
      workspaceKey: "me",
      fetch: request,
    });
    await expect(api.interrupt("session", signal)).rejects.toMatchObject({
      status: 403,
    });
    expect(request).toHaveBeenCalledTimes(1);
    expect(new SessionHTTPError(403).message).not.toContain("private");
  });
});

it("restores a legitimate empty Go JSON projection without inventing an error", async () => {
  const request = vi
    .fn()
    .mockResolvedValueOnce(Response.json({ sessions: null }))
    .mockResolvedValueOnce(Response.json({ messages: null }))
    .mockResolvedValueOnce(Response.json({ requests: null }));
  const api = createRelaySessionAPI({
    basePath: "/api/session/",
    workspaceKey: "me",
    fetch: request,
  });
  expect(await api.listSessions(signal)).toEqual([]);
  expect(await api.listMessages("session", signal)).toEqual([]);
  expect(await api.listRequests("session", signal)).toEqual([]);
  expect(request.mock.calls[0][0]).toBe("/api/session/workspaces/me/sessions");
});
