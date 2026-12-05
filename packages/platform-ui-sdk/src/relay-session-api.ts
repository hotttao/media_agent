import { readSessionEvents } from "./session/session-events";
import type { SessionAPI } from "./session/session-runtime";
import type { AgentRequest, ChatMessage, ChatSession } from "./types";

export class SessionHTTPError extends Error {
  readonly status: number;
  constructor(status: number) {
    super(`Session request failed (${status})`);
    this.status = status;
  }
}
export interface RelaySessionOptions {
  basePath: string;
  workspaceKey: string;
  fetch?: typeof fetch;
}
function segment(value: string): string {
  if (
    !value ||
    value === "." ||
    value === ".." ||
    Array.from(value).some(
      (char) =>
        char.charCodeAt(0) < 32 ||
        "/%?#".includes(char) ||
        char.charCodeAt(0) === 92,
    )
  )
    throw new Error("Invalid session identifier");
  return encodeURIComponent(value);
}
interface RequestDTO {
  request_id: string;
  turn_id: string;
  request_type: string;
  payload_json: string;
  status: string;
  response_json?: string;
  created_at: number;
  resolved_at?: number;
}
function objectJSON(raw: string): Record<string, unknown> {
  const body: unknown = JSON.parse(raw);
  if (!body || typeof body !== "object" || Array.isArray(body))
    throw new Error("Invalid Agent Request payload");
  return body as Record<string, unknown>;
}
function requestFromWire(dto: RequestDTO, id: string): AgentRequest {
  return {
    request_id: dto.request_id,
    session_id: id,
    turn_id: dto.turn_id,
    request_type: dto.request_type,
    payload: objectJSON(dto.payload_json),
    status: dto.status,
    response:
      dto.response_json && dto.response_json !== "null"
        ? objectJSON(dto.response_json)
        : null,
    created_at: String(dto.created_at),
    resolved_at: dto.resolved_at ? String(dto.resolved_at) : null,
  };
}
// Only the application session cookie crosses this boundary. Platform credentials stay in Go.
export function createRelaySessionAPI(
  options: RelaySessionOptions,
): SessionAPI {
  if (
    !options.basePath.startsWith("/") ||
    options.basePath.startsWith("//") ||
    Array.from(options.basePath).some(
      (char) =>
        char.charCodeAt(0) <= 32 ||
        "%?#".includes(char) ||
        char.charCodeAt(0) === 92,
    ) ||
    options.basePath.split("/").some((p) => p === "." || p === "..")
  )
    throw new Error("Invalid relay path");
  const root =
    options.basePath.replace(/\/$/, "") +
    "/workspaces/" +
    segment(options.workspaceKey) +
    "/sessions";
  const request = options.fetch ?? globalThis.fetch.bind(globalThis);
  async function call(
    path: string,
    signal: AbortSignal,
    body?: unknown,
  ): Promise<Response> {
    const response = await request(root + path, {
      method: body === undefined ? "GET" : "POST",
      credentials: "same-origin",
      redirect: "error",
      signal,
      headers:
        body === undefined
          ? { Accept: "application/json, text/event-stream" }
          : { "Content-Type": "application/json" },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
    if (!response.ok) {
      await response.body?.cancel();
      throw new SessionHTTPError(response.status);
    }
    return response;
  }
  async function json<T>(
    path: string,
    signal: AbortSignal,
    body?: unknown,
  ): Promise<T> {
    return (await call(path, signal, body)).json();
  }
  const path = (id: string) => "/" + segment(id);
  return {
    listSessions: async (signal) =>
      (await json<{ sessions?: ChatSession[] | null }>("", signal)).sessions ??
      [],
    createSession: (title, signal) => json<ChatSession>("", signal, { title }),
    listMessages: async (id, signal) =>
      (
        await json<{ messages?: ChatMessage[] | null }>(
          path(id) + "/messages",
          signal,
        )
      ).messages ?? [],
    listRequests: async (id, signal) =>
      (
        (
          await json<{ requests?: RequestDTO[] | null }>(
            path(id) + "/requests",
            signal,
          )
        ).requests ?? []
      ).map((dto) => requestFromWire(dto, id)),
    runTurn: (id, message, key, signal) =>
      json(path(id) + "/turns", signal, { message, idempotency_key: key }),
    interrupt: (id, signal) => json(path(id) + "/interrupt", signal, {}),
    resolveRequest: async (id, turn, request, response, signal) =>
      requestFromWire(
        await json<RequestDTO>(
          path(id) +
            "/turns/" +
            segment(turn) +
            "/requests/" +
            segment(request) +
            "/resolve",
          signal,
          { response_json: JSON.stringify(response) },
        ),
        id,
      ),
    subscribe: async (id, after, signal, onEvent) => {
      if (!Number.isSafeInteger(after) || after < 0)
        throw new Error("Invalid event cursor");
      return readSessionEvents(
        await call(path(id) + "/events?after_sequence=" + after, signal),
        after,
        signal,
        onEvent,
      );
    },
  };
}
