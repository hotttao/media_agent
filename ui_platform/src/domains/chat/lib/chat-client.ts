import { createClientId, readSessionEvents } from "@media/platform-ui-sdk";
import type {
  AgentRequest,
  ChatMessage,
  ChatSession,
  UniversalEvent,
} from "@/domains/chat/types";
import { appPath } from "@/foundation/lib/app-path";

async function checked(response: Response): Promise<Response> {
  if (response.status === 401) {
    window.location.href = appPath("/login");
    throw Object.assign(new Error("Session expired"), { status: 401 });
  }
  if (!response.ok) {
    const body = await response
      .json()
      .catch(() => ({ error: "Request failed" }));
    throw Object.assign(
      new Error(typeof body.error === "string" ? body.error : "Request failed"),
      { status: response.status },
    );
  }
  return response;
}

export async function getDefaultSession(): Promise<ChatSession> {
  const response = await checked(
    await fetch("/api/chat/session", { credentials: "include" }),
  );
  return response.json();
}

export async function listSessions(
  workspaceId: string,
  signal?: AbortSignal,
): Promise<ChatSession[]> {
  const response = await checked(
    await fetch(
      `/api/chat/sessions?workspace_id=${encodeURIComponent(workspaceId)}`,
      { credentials: "include", signal },
    ),
  );
  const body = (await response.json()) as { sessions?: ChatSession[] };
  return body.sessions ?? [];
}

export async function createSession(
  workspaceId: string,
  title: string,
  signal?: AbortSignal,
): Promise<ChatSession> {
  const response = await checked(
    await fetch("/api/chat/sessions", {
      method: "POST",
      credentials: "include",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ workspace_id: workspaceId, title }),
      signal,
    }),
  );
  return response.json();
}

export async function listMessages(
  sessionId: string,
  signal?: AbortSignal,
): Promise<ChatMessage[]> {
  const response = await checked(
    await fetch(
      `/api/chat/sessions/${encodeURIComponent(sessionId)}/messages`,
      {
        credentials: "include",
        signal,
      },
    ),
  );
  const body = (await response.json()) as { messages?: ChatMessage[] };
  return body.messages ?? [];
}

interface AgentRequestDTO {
  request_id: string;
  turn_id: string;
  request_type: string;
  payload_json: string;
  status: string;
  response_json?: string;
  created_at: number;
  resolved_at?: number;
}
function decodeRequest(
  value: AgentRequestDTO,
  sessionId: string,
): AgentRequest {
  function objectJSON(raw: string): Record<string, unknown> {
    const result: unknown = JSON.parse(raw);
    if (!result || typeof result !== "object" || Array.isArray(result))
      throw new Error("Invalid Agent Request payload");
    return result as Record<string, unknown>;
  }
  return {
    request_id: value.request_id,
    session_id: sessionId,
    turn_id: value.turn_id,
    request_type: value.request_type,
    payload: objectJSON(value.payload_json),
    status: value.status,
    response:
      value.response_json && value.response_json !== "null"
        ? objectJSON(value.response_json)
        : null,
    created_at: String(value.created_at),
    resolved_at: value.resolved_at ? String(value.resolved_at) : null,
  };
}

export async function listAgentRequests(
  sessionId: string,
  turnId?: string,
  signal?: AbortSignal,
): Promise<AgentRequest[]> {
  const query = turnId ? `?turn_id=${encodeURIComponent(turnId)}` : "";
  const response = await checked(
    await fetch(
      `/api/chat/sessions/${encodeURIComponent(sessionId)}/requests${query}`,
      {
        credentials: "include",
        signal,
      },
    ),
  );
  const body = (await response.json()) as { requests?: AgentRequestDTO[] };
  return (body.requests ?? []).map((value) => decodeRequest(value, sessionId));
}

export async function resolveAgentRequest(
  sessionId: string,
  turnId: string,
  requestId: string,
  response: Record<string, unknown>,
  signal?: AbortSignal,
): Promise<AgentRequest> {
  return checked(
    await fetch(
      `/api/chat/sessions/${encodeURIComponent(sessionId)}/turns/${encodeURIComponent(turnId)}/requests/${encodeURIComponent(requestId)}/resolve`,
      {
        method: "POST",
        credentials: "include",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ response_json: JSON.stringify(response) }),
        signal,
      },
    ),
  ).then(async (value) => decodeRequest(await value.json(), sessionId));
}

export async function runTurn(
  sessionId: string,
  message: string,
  key: string = createClientId(),
  signal?: AbortSignal,
): Promise<{ turn_id: string; status: string }> {
  return checked(
    await fetch(`/api/chat/sessions/${sessionId}/turns`, {
      method: "POST",
      credentials: "include",
      headers: {
        "Content-Type": "application/json",
      },
      body: JSON.stringify({ message, idempotency_key: key }),
      signal,
    }),
  ).then((response) => response.json());
}

export async function resumeSession(
  sessionId: string,
  epoch: number,
  operationId: string,
  signal?: AbortSignal,
): Promise<void> {
  await checked(
    await fetch(`/api/v1/sessions/${encodeURIComponent(sessionId)}/resume`, {
      method: "POST",
      credentials: "include",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        expected_epoch: epoch,
        operation_id: operationId,
      }),
      signal,
    }),
  );
}

export async function interruptTurn(
  sessionId: string,
  signal?: AbortSignal,
): Promise<{ turn_id: string; status: string }> {
  return checked(
    await fetch(`/api/chat/sessions/${sessionId}/interrupt`, {
      method: "POST",
      credentials: "include",
      headers: { "Content-Type": "application/json" },
      body: "{}",
      signal,
    }),
  ).then((response) => response.json());
}

export async function subscribeSessionEvents(
  sessionId: string,
  afterSequence: number,
  signal: AbortSignal,
  onEvent: (event: UniversalEvent, sequence: number) => void,
): Promise<number> {
  const response = await checked(
    await fetch(
      `/api/chat/sessions/${sessionId}/events?after_sequence=${afterSequence}`,
      {
        credentials: "include",
        headers: { Accept: "text/event-stream" },
        signal,
      },
    ),
  );
  return readSessionEvents(response, afterSequence, signal, onEvent);
}

export function itemText(item: UniversalEvent["item"]): string {
  return (item?.content ?? [])
    .map((part) => part.text ?? part.output ?? "")
    .join("");
}

export function storedContentText(contentJson: string): string {
  try {
    const parsed = JSON.parse(contentJson);
    const content = Array.isArray(parsed) ? parsed : parsed.content;
    return Array.isArray(content)
      ? content.map((part) => part.text ?? part.output ?? "").join("")
      : contentJson;
  } catch {
    return contentJson;
  }
}
