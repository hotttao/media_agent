import {
  Composer,
  createSessionRuntime,
  Transcript,
  useSessionLifecycle,
  useSessionState,
} from "@media/platform-ui-sdk";
import { useCallback, useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link, useSearchParams } from "react-router-dom";
import { Button } from "@/components/ui/button";
import { AgentRequestCard } from "@/domains/chat/components/agent-request-card";
import { createPlatformSessionAPI } from "@/domains/chat/lib/platform-session-api";
import { ProjectManager } from "@/domains/teamwork/components/project-manager";
import { timeline } from "@/domains/teamwork/lib/client";
import { projectCallResultText } from "@/domains/teamwork/lib/result-text";
import { projectSessionAPI } from "@/domains/teamwork/lib/session-api";
import type { Project, Run, TimelineCall } from "@/domains/teamwork/types";
import { listWorkspaces } from "@/domains/workspace/lib/workspace-client";
import type { Workspace } from "@/domains/workspace/types";
import { useAuth } from "@/foundation/providers/auth-provider";

export function TeamworkPage() {
  const { user } = useAuth();
  const { t } = useTranslation();
  const [query, setQuery] = useSearchParams();
  const [workspaces, setWorkspaces] = useState<Workspace[]>([]);
  const [error, setError] = useState(false);
  useEffect(() => {
    let alive = true;
    void listWorkspaces()
      .then((v) => {
        if (alive) setWorkspaces(v);
      })
      .catch(() => {
        if (alive) setError(true);
      });
    return () => {
      alive = false;
    };
  }, []);
  if (!user) return null;
  return (
    <main
      className="min-h-screen bg-[#f5f4f0] text-slate-950"
      data-testid="teamwork-page"
    >
      <header className="flex items-center gap-4 border-b bg-white/70 px-5 py-3">
        <Link to="/" className="text-sm underline">
          {t("teamwork.back")}
        </Link>
        <strong>{t("teamwork.title")}</strong>
        <span className="ml-auto text-sm">{user.username}</span>
      </header>
      {error && (
        <p role="alert" className="p-4 text-red-700">
          {t("teamwork.failure")}
        </p>
      )}
      <ProjectManager
        key={user.id}
        principal={user.id}
        workspaces={workspaces}
        projectID={query.get("project") ?? ""}
        runID={query.get("run") ?? ""}
        selectProject={(id) => setQuery(id ? { project: id } : {})}
        selectRun={(id) =>
          setQuery({ project: query.get("project") ?? "", run: id })
        }
        renderRun={(run, p, names) => (
          <RunView
            key={`${user.id}:${run.id}`}
            run={run}
            project={p}
            names={names}
          />
        )}
      />
    </main>
  );
}
function RunView({
  run,
  project,
  names,
}: {
  run: Run;
  project: Project;
  names: Record<string, string>;
}) {
  const { t } = useTranslation();
  const [calls, setCalls] = useState<TimelineCall[]>([]);
  const [error, setError] = useState(false);
  const [next, setNext] = useState("");
  const [loading, setLoading] = useState(false);
  const pages = useMemo(() => ({ count: 1 }), []);
  const load = useCallback(
    async (signal?: AbortSignal) => {
      let after = "";
      const rows: TimelineCall[] = [];
      for (let i = 0; i < pages.count; i++) {
        const result = await timeline(run.id, after, signal);
        rows.push(...result.items);
        after = result.next;
        if (!after) break;
      }
      if (!signal?.aborted) {
        setCalls(rows);
        setNext(after);
        setError(false);
      }
    },
    [run.id, pages],
  );
  useEffect(() => {
    const controller = new AbortController();
    let running = false;
    const refresh = async () => {
      if (running) return;
      running = true;
      try {
        await load(controller.signal);
      } catch {
        if (!controller.signal.aborted) setError(true);
      } finally {
        running = false;
      }
    };
    void refresh();
    const timer = setInterval(() => void refresh(), 3000);
    return () => {
      controller.abort();
      clearInterval(timer);
    };
  }, [load]);
  return (
    <div className="grid min-w-0 gap-4 xl:grid-cols-[minmax(0,2fr)_minmax(15rem,1fr)]">
      <CoordinatorChat run={run} project={project} />
      <aside className="min-w-0 space-y-3 border-t pt-4 xl:border-l xl:border-t-0 xl:pl-4 xl:pt-0">
        <h3 className="font-semibold">{t("teamwork.timeline")}</h3>
        {error && <p role="alert">{t("teamwork.failure")}</p>}
        {calls.length === 0 && (
          <p className="text-sm text-slate-500">{t("teamwork.noCalls")}</p>
        )}
        {calls.map((c) => {
          const result = projectCallResultText(c.result_json);
          return (
            <article
              key={c.call_id}
              className="min-w-0 space-y-2 rounded-lg border p-3 text-sm"
            >
              <p className="break-words font-medium">
                {names[c.workspace_id] ?? c.workspace_id}
              </p>
              <p>
                {t(`teamwork.call.${c.status}`)} ·{" "}
                {t("teamwork.resultRevision", { version: c.result_revision })}
              </p>
              {c.result_json && c.result_json !== "{}" && (
                <pre className="whitespace-pre-wrap break-words text-xs [overflow-wrap:anywhere]">
                  {result.text || t("teamwork.noTextResult")}
                </pre>
              )}
              {result.truncated && <p>{t("teamwork.resultTruncated")}</p>}
              {c.error_code && (
                <p className="break-all text-red-700">{c.error_code}</p>
              )}
            </article>
          );
        })}
        {next && (
          <Button
            variant="outline"
            disabled={loading}
            onClick={() => {
              pages.count++;
              setLoading(true);
              void load()
                .catch(() => setError(true))
                .finally(() => setLoading(false));
            }}
          >
            {t("teamwork.more")}
          </Button>
        )}
      </aside>
    </div>
  );
}
function CoordinatorChat({ run, project }: { run: Run; project: Project }) {
  const { t } = useTranslation();
  const { user } = useAuth();
  // The key on RunView isolates principal/Run; API instances retain no global state.
  const { id, coordinator_workspace_id, coordinator_session_id } = run;
  const runtime = useMemo(
    () =>
      createSessionRuntime({
        api: projectSessionAPI(
          createPlatformSessionAPI(coordinator_workspace_id),
          { id, coordinator_session_id },
        ),
      }),
    [id, coordinator_workspace_id, coordinator_session_id],
  );
  useSessionLifecycle(runtime);
  const state = useSessionState(runtime);
  const [draft, setDraft] = useState("");
  useEffect(() => {
    void runtime.load(run.coordinator_session_id);
  }, [runtime, run.coordinator_session_id]);
  const ready =
    run.state === "active" &&
    project.state === "active" &&
    (!project.shared_enabled || project.resource_state === "ready");
  return (
    <section
      className="flex min-w-0 flex-col gap-3"
      data-testid="teamwork-chat"
    >
      <h3 className="font-semibold">{t("teamwork.coordinatorChat")}</h3>
      {state.loading && <p role="status">{t("teamwork.loading")}</p>}
      <div className="max-h-[36rem] min-h-52 space-y-3 overflow-y-auto">
        <Transcript
          messages={state.messages}
          labels={{
            user: t("chatSession.user"),
            assistant: t("chatSession.assistant"),
            tool: t("chatSession.tool"),
            toolCall: t("chatSession.toolCall"),
            toolResult: t("chatSession.toolResult"),
          }}
        />
        {!state.loading && !state.messages.length && (
          <p className="text-sm text-slate-500">{t("teamwork.chatEmpty")}</p>
        )}
      </div>
      {state.error && (
        <div role="alert" className="text-sm text-red-700">
          <p>{t("teamwork.chatFailure")}</p>
          <Button
            variant="ghost"
            onClick={() => {
              runtime.setError("");
              void runtime.syncRemoteTurn();
            }}
          >
            {t("teamwork.refresh")}
          </Button>
        </div>
      )}
      {state.requests
        .filter((r) => r.status === "pending")
        .map((r) => (
          <AgentRequestCard
            key={r.request_id}
            request={r}
            onResolve={(answer) => runtime.resolveRequest(r, answer)}
          />
        ))}
      <Composer
        value={draft}
        onChange={setDraft}
        onSubmit={async (text) => {
          const sent = await runtime.send(text);
          if (sent) setDraft("");
          return sent;
        }}
        onInterrupt={() => runtime.interrupt()}
        disabled={
          !user ||
          (!ready && !state.streaming) ||
          state.loading ||
          !state.sessionId
        }
        running={state.streaming}
        interrupting={state.interrupting}
        labels={{
          input: t("teamwork.message"),
          placeholder: t("teamwork.messagePlaceholder"),
          send: t("chatSession.send"),
          stop: t("chatSession.stop"),
          stopping: t("chatSession.stopping"),
        }}
      />
    </section>
  );
}
