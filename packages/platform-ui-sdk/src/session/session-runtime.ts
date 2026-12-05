import type {
  AgentRequest,
  ChatMessage,
  ChatSession,
  UniversalEvent,
} from "../types";
import {
  createClientId,
  mergeHistory,
  projectEvent,
} from "./session-projection";

export interface SessionAPI {
  listSessions(signal: AbortSignal): Promise<ChatSession[]>;
  createSession(title: string, signal: AbortSignal): Promise<ChatSession>;
  listMessages(id: string, signal: AbortSignal): Promise<ChatMessage[]>;
  listRequests(id: string, signal: AbortSignal): Promise<AgentRequest[]>;
  runTurn(
    id: string,
    text: string,
    key: string,
    signal: AbortSignal,
  ): Promise<unknown>;
  interrupt(id: string, signal: AbortSignal): Promise<unknown>;
  resume?(
    id: string,
    epoch: number,
    operation: string,
    signal: AbortSignal,
  ): Promise<unknown>;
  resolveRequest(
    id: string,
    turn: string,
    request: string,
    response: Record<string, unknown>,
    signal: AbortSignal,
  ): Promise<AgentRequest>;
  subscribe(
    id: string,
    cursor: number,
    signal: AbortSignal,
    onEvent: (event: UniversalEvent, sequence: number) => void,
  ): Promise<number>;
}
export interface SessionState {
  sessions: ChatSession[];
  sessionId: string;
  messages: ChatMessage[];
  requests: AgentRequest[];
  loading: boolean;
  creatingSession: boolean;
  streaming: boolean;
  interrupting: boolean;
  resuming: boolean;
  error: string;
  errorClass: string;
  connection:
    | "stopped"
    | "connecting"
    | "connected"
    | "reconnecting"
    | "denied";
}
export interface DraftAdapter {
  get(sessionID: string): string | undefined;
  set(sessionID: string, value: string): void;
}
export interface SessionDependencies {
  drafts?: DraftAdapter;
  api: SessionAPI;
  effects?: {
    onSessionSelected?(id: string): void;
    onSessionCreated?(id: string): void;
    onTurnComplete?(): void;
  };
}
const empty = (): SessionState => ({
  sessions: [],
  sessionId: "",
  messages: [],
  requests: [],
  loading: false,
  creatingSession: false,
  streaming: false,
  interrupting: false,
  resuming: false,
  error: "",
  errorClass: "",
  connection: "stopped",
});
const statusOf = (e: unknown) =>
  e && typeof e === "object" && "status" in e ? Number(e.status) : 0;
const messageOf = (e: unknown) =>
  e instanceof Error ? e.message : "Session operation failed";

export function createSessionRuntime({
  api,
  effects = {},
  drafts: externalDrafts,
}: SessionDependencies) {
  let state = empty();
  let generation = 0;
  let destroyed = false;
  let controller = new AbortController();
  let stream: AbortController | undefined;
  let refreshing = false;
  let refreshAgain = false;
  let sending = false;
  let creating = false;
  let creationToken = 0;
  let selecting = false;
  const retrySends = new Map<string, { text: string; key: string }>();
  let resumeOperation:
    | { session: string; epoch: number; key: string }
    | undefined;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let wake: (() => void) | undefined;
  const listeners = new Set<() => void>();
  const cursors = new Map<string, number>();
  const drafts = new Map<string, string>();
  function publish(patch: Partial<SessionState>) {
    if (destroyed) return;
    state = { ...state, ...patch };
    for (const listener of listeners) listener();
  }
  function effect(fn: (() => void) | undefined) {
    try {
      void Promise.resolve(fn?.()).catch(() => {});
    } catch {
      /* Host refresh callbacks do not alter execution facts. */
    }
  }
  function current(version: number) {
    return !destroyed && generation === version;
  }
  function stopStream() {
    stream?.abort();
    stream = undefined;
    if (timer) clearTimeout(timer);
    timer = undefined;
    wake?.();
    wake = undefined;
  }
  function reset() {
    generation++;
    stopStream();
    controller.abort();
    controller = new AbortController();
    refreshing = false;
    refreshAgain = false;
    sending = false;
    selecting = false;
    creating = false;
    creationToken++;
  }
  function failure(error: unknown, version: number) {
    if (current(version) && !controller.signal.aborted)
      publish({ error: messageOf(error) });
  }
  function getSession() {
    return state.sessions.find((s) => s.id === state.sessionId);
  }
  async function syncRemoteTurn() {
    if (destroyed || !state.sessionId || state.loading) return;
    if (refreshing) {
      refreshAgain = true;
      return;
    }
    const version = generation;
    const id = state.sessionId;
    refreshing = true;
    try {
      do {
        refreshAgain = false;
        const [sessions, messages, requests] = await Promise.all([
          api.listSessions(controller.signal),
          api.listMessages(id, controller.signal),
          api.listRequests(id, controller.signal),
        ]);
        if (!current(version)) return;
        const session = sessions.find((s) => s.id === id);
        if (!session) {
          stopStream();
          publish({
            sessions,
            messages: [],
            requests: [],
            streaming: false,
            connection: "denied",
            error: "Session is unavailable",
          });
          return;
        }
        publish({
          sessions,
          messages: mergeHistory(messages, state.messages),
          requests,
          streaming: session.chat_status === "agent",
          interrupting: session.chat_status === "agent" && state.interrupting,
        });
      } while (refreshAgain && current(version));
    } catch (error) {
      if (current(version)) {
        if ([401, 403].includes(statusOf(error))) {
          stopStream();
          publish({ connection: "denied" });
        }
        failure(error, version);
      }
    } finally {
      if (current(version)) refreshing = false;
    }
  }
  async function subscribe(version: number, id: string) {
    let delay = 250;
    while (current(version) && !stream?.signal.aborted) {
      const source = stream;
      if (!source) return;
      publish({ connection: delay === 250 ? "connecting" : "reconnecting" });
      try {
        const end = await api.subscribe(
          id,
          cursors.get(id) ?? 0,
          source.signal,
          (event, sequence) => {
            if (!current(version) || source.signal.aborted) return;
            const before = cursors.get(id) ?? 0;
            if (sequence < before) return;
            cursors.set(id, sequence);
            publish({ connection: "connected" });
            delay = 250;
            publish({ messages: projectEvent(state.messages, event) });
            if (
              event.type === "session.started" ||
              event.type === "turn.started"
            ) {
              publish({ streaming: true, errorClass: "" });
              void syncRemoteTurn();
            }
            if (
              event.type === "agent.requested" ||
              event.type === "agent.request.resolved"
            )
              void syncRemoteTurn();
            if (
              [
                "session.ended",
                "turn.completed",
                "turn.failed",
                "turn.interrupted",
              ].includes(event.type)
            ) {
              // Replay never declares an old failure authoritative over newer server state.
              if (event.type === "turn.completed") publish({ errorClass: "" });
              if (event.type === "turn.failed")
                publish({ errorClass: event.error_class ?? "turn_failed" });
              void syncRemoteTurn();
              if (event.type === "turn.completed" && sequence > before)
                effect(effects.onTurnComplete);
            }
          },
        );
        if (!current(version) || source.signal.aborted) return;
        cursors.set(id, Math.max(cursors.get(id) ?? 0, end));
      } catch (error) {
        if (!current(version) || source.signal.aborted) return;
        if ([401, 403].includes(statusOf(error))) {
          publish({ connection: "denied", error: messageOf(error) });
          return;
        }
        failure(error, version);
      }
      if (!current(version)) return;
      publish({ connection: "reconnecting" });
      await new Promise<void>((resolve) => {
        wake = resolve;
        timer = setTimeout(() => {
          timer = undefined;
          wake = undefined;
          resolve();
        }, delay);
      });
      delay = Math.min(delay * 2, 5000);
    }
  }
  async function selectSession(id: string, notify = true) {
    if (
      destroyed ||
      (state.sessionId === id &&
        !state.loading &&
        !selecting &&
        state.connection !== "stopped" &&
        state.connection !== "denied" &&
        !state.error)
    )
      return;
    reset();
    const version = generation;
    selecting = true;
    publish({
      sessionId: id,
      messages: [],
      requests: [],
      loading: !!id,
      streaming: false,
      interrupting: false,
      resuming: false,
      creatingSession: false,
      error: "",
      errorClass: "",
      connection: "stopped",
    });
    if (!id) {
      selecting = false;
      return;
    }
    try {
      const [sessions, messages, requests] = await Promise.all([
        api.listSessions(controller.signal),
        api.listMessages(id, controller.signal),
        api.listRequests(id, controller.signal),
      ]);
      if (!current(version)) return;
      const selected = sessions.find((s) => s.id === id);
      if (!selected) throw new Error("Session is unavailable");
      // A new selection loads a full history, so replay from zero and de-duplicate persistent items.
      cursors.set(id, 0);
      publish({
        sessions,
        messages,
        requests,
        loading: false,
        streaming: selected.chat_status === "agent",
      });
      if (notify) effect(() => effects.onSessionSelected?.(id));
      stream = new AbortController();
      void subscribe(version, id);
    } catch (error) {
      failure(error, version);
      if (current(version)) publish({ loading: false });
    } finally {
      if (current(version)) selecting = false;
    }
  }
  async function load(preferred?: string) {
    if (destroyed) return;
    reset();
    const version = generation;
    publish({ ...empty(), loading: true });
    try {
      const sessions = await api.listSessions(controller.signal);
      if (!current(version)) return;
      publish({ sessions, loading: false });
      const selected = sessions.find((s) => s.id === preferred) ?? sessions[0];
      if (selected) await selectSession(selected.id);
    } catch (error) {
      failure(error, version);
      if (current(version)) publish({ loading: false });
    }
  }
  async function addSession(title?: string) {
    if (destroyed || creating) return;
    creating = true;
    const token = ++creationToken;
    const version = generation;
    publish({ creatingSession: true, error: "" });
    try {
      const session = await api.createSession(
        title ?? `Session ${state.sessions.length + 1}`,
        controller.signal,
      );
      if (!current(version)) return;
      effect(() => effects.onSessionCreated?.(session.id));
      await selectSession(session.id);
      return session;
    } catch (error) {
      failure(error, version);
    } finally {
      if (token === creationToken) {
        creating = false;
        if (!destroyed) publish({ creatingSession: false });
      }
    }
  }
  async function send(text: string): Promise<boolean> {
    const session = getSession();
    if (
      destroyed ||
      sending ||
      state.loading ||
      !session ||
      state.streaming ||
      session.runtime_status === "paused" ||
      !text.trim()
    )
      return false;
    sending = true;
    const version = generation;
    const id = session.id;
    let pending = retrySends.get(id);
    if (!pending || pending.text !== text) {
      pending = { text, key: createClientId() };
      retrySends.set(id, pending);
    }
    const key = pending.key;
    publish({ streaming: true, error: "", errorClass: "" });
    try {
      await api.runTurn(id, text, key, controller.signal);
      if (retrySends.get(id)?.key === key) retrySends.delete(id);
      if (!current(version)) return true;
      await syncRemoteTurn();
      return true;
    } catch (error) {
      failure(error, version);
      if (current(version))
        publish({ streaming: getSession()?.chat_status === "agent" });
      return false;
    } finally {
      if (current(version)) sending = false;
    }
  }
  async function interrupt() {
    if (destroyed || !state.sessionId || state.interrupting || !state.streaming)
      return;
    const version = generation;
    publish({ interrupting: true, error: "" });
    try {
      await api.interrupt(state.sessionId, controller.signal);
      if (current(version)) await syncRemoteTurn();
    } catch (error) {
      failure(error, version);
      if (current(version)) publish({ interrupting: false });
    }
  }
  async function resume() {
    const session = getSession();
    if (
      destroyed ||
      !api.resume ||
      !session?.execution_epoch ||
      session.runtime_status !== "paused" ||
      state.resuming
    )
      return;
    const version = generation;
    const id = session.id;
    const epoch = session.execution_epoch;
    if (resumeOperation?.session !== id || resumeOperation.epoch !== epoch)
      resumeOperation = { session: id, epoch, key: createClientId() };
    publish({ resuming: true, error: "" });
    try {
      await api.resume(id, epoch, resumeOperation.key, controller.signal);
      if (current(version)) {
        resumeOperation = undefined;
        await syncRemoteTurn();
      }
    } catch (error) {
      failure(error, version);
    } finally {
      if (current(version)) publish({ resuming: false });
    }
  }
  async function resolveRequest(
    request: AgentRequest,
    response: Record<string, unknown>,
  ) {
    if (destroyed || !state.sessionId) throw new Error("No session selected");
    const version = generation;
    const resolved = await api.resolveRequest(
      state.sessionId,
      request.turn_id,
      request.request_id,
      response,
      controller.signal,
    );
    if (current(version))
      publish({
        requests: state.requests.map((item) =>
          item.request_id === resolved.request_id ? resolved : item,
        ),
      });
  }
  return {
    getState: () => state,
    subscribe(listener: () => void) {
      if (destroyed) return () => {};
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
    load,
    selectSession,
    addSession,
    send,
    interrupt,
    resume,
    resolveRequest,
    syncRemoteTurn,
    canResume: !!api.resume,
    setError(error: string) {
      publish({ error });
    },
    getDraft(id = state.sessionId) {
      return destroyed ? "" : (externalDrafts?.get(id) ?? drafts.get(id) ?? "");
    },
    setDraft(value: string, id = state.sessionId) {
      if (destroyed) return;
      if (externalDrafts) externalDrafts.set(id, value);
      else drafts.set(id, value);
      publish({});
    },
    destroy() {
      if (destroyed) return;
      reset();
      destroyed = true;
      state = empty();
      cursors.clear();
      drafts.clear();
      retrySends.clear();
      resumeOperation = undefined;
      listeners.clear();
    },
  };
}
export type SessionRuntime = ReturnType<typeof createSessionRuntime>;
