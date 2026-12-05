import { useEffect, useMemo } from "react";
import {
  Composer,
  createRelaySessionAPI,
  createSessionRuntime,
  Transcript,
  useSessionLifecycle,
  useSessionState,
} from "../src/index";

// Mount with a key derived from the authenticated application identity and Workspace key.
// The Go Relay authenticates the application cookie and maps the key to a trusted Workspace.
export function ApplicationChat({
  workspaceKey,
  basePath,
}: {
  workspaceKey: string;
  basePath: string;
}) {
  const runtime = useMemo(
    () =>
      createSessionRuntime({
        api: createRelaySessionAPI({ basePath, workspaceKey }),
      }),
    [basePath, workspaceKey],
  );
  useSessionLifecycle(runtime);
  const state = useSessionState(runtime);
  useEffect(() => {
    void runtime.load();
  }, [runtime]);
  return (
    <section>
      <select
        aria-label="Conversation"
        value={state.sessionId}
        onChange={(e) => void runtime.selectSession(e.target.value)}
      >
        {state.sessions.map((s) => (
          <option key={s.id} value={s.id}>
            {s.title ?? s.id}
          </option>
        ))}
      </select>
      <button type="button" onClick={() => void runtime.addSession()}>
        New conversation
      </button>
      <Transcript
        messages={state.messages}
        labels={{
          user: "You",
          assistant: "Assistant",
          tool: "Tool",
          toolCall: "Tool call",
          toolResult: "Tool result",
        }}
      />
      {state.error && <p role="alert">{state.error}</p>}
      <Composer
        value={runtime.getDraft()}
        onChange={runtime.setDraft}
        onSubmit={async (text) => {
          const id = state.sessionId;
          const accepted = await runtime.send(text);
          if (accepted && runtime.getDraft(id) === text)
            runtime.setDraft("", id);
          return accepted;
        }}
        onInterrupt={runtime.interrupt}
        running={state.streaming}
        interrupting={state.interrupting}
        disabled={
          !state.sessionId ||
          state.loading ||
          state.sessions.find((s) => s.id === state.sessionId)
            ?.runtime_status === "paused"
        }
        labels={{
          input: "Message",
          placeholder: "Write a message",
          send: "Send message",
          stop: "Stop agent",
          stopping: "Stopping agent",
        }}
      />
    </section>
  );
}
