import { Composer, Transcript } from "@media/platform-ui-sdk";
import {
  Bot,
  ChevronDown,
  MessageSquare,
  Plus,
  Search,
  Settings,
  Sparkles,
  Users,
} from "lucide-react";
import { createContext, useContext, useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { useTranslation } from "react-i18next";
import {
  Link,
  useNavigate,
  useParams,
  useSearchParams,
} from "react-router-dom";
import { Button } from "@/components/ui/button";
import { AgentRequestCard } from "@/domains/chat/components/agent-request-card";
import { useSessionRuntime } from "@/domains/chat/hooks/use-session-runtime";
import { isSessionCompatible } from "@/domains/chat/lib/session-compatibility";
import type {
  AgentRequest,
  ChatMessage,
  ChatSession,
} from "@/domains/chat/types";
import { WorkspaceFormDialog } from "@/domains/workspace/components/workspace-form-dialog";
import { listWorkspaces } from "@/domains/workspace/lib/workspace-client";
import { agentTypeLabel, type Workspace } from "@/domains/workspace/types";
import { useAppHeaderSlot } from "@/foundation/components/app-window";
import { SegmentedDock } from "@/foundation/components/segmented-dock";
import { SignOutButton } from "@/foundation/components/sign-out-button";
import { WorkspaceLayout } from "@/foundation/components/workspace-layout";
import { useAuth } from "@/foundation/providers/auth-provider";
import { SlotProvider, useSlots } from "@/foundation/providers/slot-provider";
import { createAppRegistry } from "@/foundation/slots/app-registry";
import type { SlotConfig } from "@/foundation/slots/types";
import {
  SettingsPanel,
  type SettingsSection,
  settingsSection,
} from "./settings-panel";

interface WorkspaceRuntime {
  workspace: Workspace;
  sessions: ChatSession[];
  sessionId: string;
  messages: ChatMessage[];
  loading: boolean;
  creatingSession: boolean;
  streaming: boolean;
  interrupting: boolean;
  resuming: boolean;
  resume(): Promise<void>;
  error: string;
  setError(value: string): void;
  selectSession(id: string): Promise<void>;
  addSession(): Promise<void>;
  send(text: string): Promise<boolean>;
  draft: string;
  setDraft(value: string): void;
  interrupt(): Promise<void>;
  requests: AgentRequest[];
  resolveRequest(
    request: AgentRequest,
    response: Record<string, unknown>,
  ): Promise<void>;
  openSettings(): void;
  refreshWorkspace(): Promise<void>;
  settingsSection: SettingsSection;
  selectSettings(value: SettingsSection): void;
}

const RuntimeContext = createContext<WorkspaceRuntime | null>(null);
const SLOT_CONFIGS: SlotConfig[] = [
  { id: "slot-a", defaultOpened: ["sessions"] },
  { id: "slot-b", defaultOpened: ["workspace-settings"] },
  { id: "slot-c", defaultOpened: ["chat"] },
];
function useRuntime() {
  const value = useContext(RuntimeContext);
  if (!value) throw new Error("Workspace app requires runtime context");
  return value;
}

function HeaderPortal({ children }: { children: React.ReactNode }) {
  const target = useAppHeaderSlot();
  return target ? createPortal(children, target) : null;
}

function SessionsApp() {
  const { sessions, sessionId, selectSession, addSession, creatingSession } =
    useRuntime();
  const { t } = useTranslation();
  const { ensureInstance } = useSlots();
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <HeaderPortal>
        <MessageSquare size={15} className="text-slate-500" />
        <span className="text-sm font-semibold">Sessions</span>
        <button
          type="button"
          aria-label="Create session"
          disabled={creatingSession}
          onClick={addSession}
          className="ml-auto rounded-lg p-1.5 text-slate-500 hover:bg-white"
        >
          <Plus size={15} />
        </button>
      </HeaderPortal>
      <div className="space-y-1 overflow-y-auto p-2" data-testid="session-list">
        {creatingSession && (
          <p role="status" className="px-3 py-2 text-xs text-stone-500">
            {t("configuration.startingAgent")}
          </p>
        )}
        {sessions.map((session) => (
          <button
            key={session.id}
            type="button"
            onClick={async () => {
              await selectSession(session.id);
              ensureInstance("chat", "slot-c");
            }}
            className={`flex w-full items-center gap-2 rounded-xl px-3 py-2.5 text-left text-sm ${sessionId === session.id ? "bg-blue-50 text-blue-800" : "hover:bg-slate-100"}`}
          >
            <MessageSquare size={14} />
            <span className="min-w-0 flex-1 truncate">
              {session.title || "New session"}
            </span>
            <span className="shrink-0 text-[10px] text-slate-400">
              {agentTypeLabel(session.agent_type as Workspace["agent_type"])}
            </span>
          </button>
        ))}
        {sessions.length === 0 && (
          <p className="px-3 py-10 text-center text-xs leading-5 text-slate-500">
            No sessions yet.
            <br />
            Create one to begin.
          </p>
        )}
      </div>
    </div>
  );
}

function ChatApp() {
  const { t } = useTranslation();
  const {
    workspace,
    sessions,
    sessionId,
    messages,
    loading,
    streaming,
    interrupting,
    resuming,
    resume,
    error,
    setError,
    selectSession,
    addSession,
    creatingSession,
    send,
    interrupt,
    requests,
    resolveRequest,
    draft: input,
    setDraft: setInput,
  } = useRuntime();
  const activeSession = sessions.find((session) => session.id === sessionId);
  const compatible = isSessionCompatible(activeSession, workspace);
  const activeAgentType = activeSession?.agent_type ?? workspace.agent_type;
  const bottom = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (messages.length) bottom.current?.scrollIntoView({ behavior: "smooth" });
  }, [messages.length]);
  return (
    <div className="flex min-h-0 flex-1 flex-col px-4 pb-4">
      <HeaderPortal>
        <Sparkles size={15} className="text-slate-500" />
        <select
          aria-label="Active session"
          value={sessionId}
          onChange={(event) => selectSession(event.target.value)}
          className="min-w-0 max-w-48 bg-transparent text-sm font-semibold outline-none"
        >
          {sessions.length === 0 && <option value="">No session</option>}
          {sessions.map((session) => (
            <option key={session.id} value={session.id}>
              {session.title || "New session"} ·{" "}
              {agentTypeLabel(session.agent_type as Workspace["agent_type"])}
            </option>
          ))}
        </select>
        <button
          type="button"
          aria-label="New session"
          disabled={creatingSession}
          onClick={addSession}
          className="rounded-lg p-1.5 text-slate-500 hover:bg-white"
        >
          <Plus size={15} />
        </button>
      </HeaderPortal>
      <section
        data-testid="chat-messages"
        className="min-h-0 flex-1 space-y-4 overflow-y-auto py-5"
      >
        {loading && (
          <p className="text-center text-sm text-slate-500">
            Loading conversation…
          </p>
        )}
        {!loading && messages.length === 0 && (
          <div className="mx-auto mt-12 max-w-md text-center">
            <h2 className="text-2xl font-semibold tracking-tight">
              What shall we build?
            </h2>
            <p className="mt-3 text-sm leading-6 text-slate-500">
              {sessionId
                ? `Chat with ${agentTypeLabel(activeAgentType as Workspace["agent_type"])}.`
                : "Create or select a session to begin."}
            </p>
          </div>
        )}
        <Transcript
          messages={messages}
          statusLabels={{
            in_progress: t("chatSession.running"),
            completed: t("chatSession.completed"),
            failed: t("chatSession.failed"),
          }}
          labels={{
            user: t("chatSession.user"),
            assistant: t("chatSession.assistant"),
            tool: t("chatSession.tool"),
            toolCall: t("chatSession.toolCall"),
            toolResult: t("chatSession.toolResult"),
          }}
        />
        <div ref={bottom} />
      </section>
      {compatible &&
        activeSession &&
        activeSession.context_version > 0 &&
        activeSession.context_version < workspace.configuration_version && (
          <div
            role="status"
            data-testid="session-configuration-notice"
            className="mb-3 flex flex-col gap-3 rounded-xl border border-slate-200 bg-white p-3 text-sm text-slate-700 sm:flex-row sm:items-center sm:justify-between"
          >
            <p>
              {t("chatRecovery.pinnedConfiguration", {
                sessionVersion: activeSession.context_version,
                workspaceVersion: workspace.configuration_version,
              })}
            </p>
            <Button
              type="button"
              variant="outline"
              disabled={creatingSession || streaming}
              onClick={() => void addSession()}
            >
              {t("chatRecovery.useCurrentConfiguration")}
            </Button>
          </div>
        )}
      {error && (
        <div className="mb-3 flex justify-between rounded-lg bg-red-50 px-3 py-2 text-sm text-red-700">
          <span>{error}</span>
          <button
            type="button"
            onClick={() => setError("")}
            aria-label="Dismiss error"
          >
            ×
          </button>
        </div>
      )}
      {requests
        .filter((request) => request.status === "pending")
        .map((request) => (
          <div key={request.request_id} className="mb-3">
            <AgentRequestCard
              request={request}
              onResolve={(response) => resolveRequest(request, response)}
            />
          </div>
        ))}
      {!streaming && sessionId && !compatible ? (
        <div
          role="status"
          className="flex flex-col gap-3 rounded-2xl border border-amber-200 bg-amber-50 p-4 text-sm text-amber-950 shadow-lg shadow-slate-200/40 sm:flex-row sm:items-center sm:justify-between"
        >
          <span>
            This session uses an older Agent configuration. Its history remains
            available, but new messages require a new session.
          </span>
          <Button type="button" onClick={() => void addSession()}>
            Start new session
          </Button>
        </div>
      ) : activeSession?.runtime_status === "paused" ? (
        <div
          role="status"
          className="rounded-2xl border border-amber-200 bg-amber-50 p-4 text-sm text-amber-950"
        >
          <p>{t("chatRecovery.paused")}</p>
          <Button
            className="mt-3"
            type="button"
            disabled={resuming || !activeSession.execution_epoch}
            onClick={() => void resume()}
          >
            {resuming ? t("chatRecovery.resuming") : t("chatRecovery.resume")}
          </Button>
        </div>
      ) : (
        <Composer
          value={input}
          onChange={setInput}
          onSubmit={send}
          onInterrupt={interrupt}
          disabled={!sessionId || loading}
          running={streaming}
          interrupting={interrupting}
          labels={{
            input: `Message ${agentTypeLabel(activeAgentType as Workspace["agent_type"])}`,
            placeholder: t("chatSession.placeholder"),
            send: t("chatSession.send"),
            stop: t("chatSession.stop"),
            stopping: t("chatSession.stopping"),
          }}
        />
      )}
    </div>
  );
}

function SettingsApp() {
  const {
    workspace,
    openSettings,
    refreshWorkspace,
    settingsSection: section,
    selectSettings,
  } = useRuntime();
  const { t } = useTranslation();
  return (
    <>
      <HeaderPortal>
        <Settings size={15} className="text-stone-500" />
        <span className="text-sm font-semibold">
          {t("configuration.workspaceSettings")}
        </span>
      </HeaderPortal>
      <SettingsPanel
        workspace={workspace}
        section={section}
        onSection={selectSettings}
        refresh={refreshWorkspace}
        editWorkspace={openSettings}
      />
    </>
  );
}

const WORKSPACE_APPS = createAppRegistry([
  { id: "sessions", label: "Sessions", Component: SessionsApp },
  { id: "workspace-settings", label: "Settings", Component: SettingsApp },
  { id: "chat", label: "Chat", Component: ChatApp },
]);

function WorkspaceAppNavigation({
  workspaceId,
  intent,
}: {
  workspaceId: string;
  intent: { workspaceId: string; nonce: number } | null;
}) {
  const { ensureInstance } = useSlots();
  const consumed = useRef("");
  useEffect(() => {
    if (
      !intent ||
      intent.workspaceId !== workspaceId ||
      consumed.current === `${intent.workspaceId}:${intent.nonce}`
    )
      return;
    consumed.current = `${intent.workspaceId}:${intent.nonce}`;
    ensureInstance("workspace-settings", "slot-b");
  }, [workspaceId, intent, ensureInstance]);
  return null;
}

function Menubar({
  workspaces,
  workspace,
  onSelect,
  onCreate,
  onEdit,
  onManageUsers,
  onSettings,
}: {
  workspaces: Workspace[];
  workspace: Workspace | null;
  onSelect(id: string): void;
  onCreate(): void;
  onEdit(): void;
  onManageUsers?: () => void;
  onSettings(): void;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const root = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const close = (event: PointerEvent) => {
      if (!root.current?.contains(event.target as Node)) setOpen(false);
    };
    document.addEventListener("pointerdown", close);
    return () => document.removeEventListener("pointerdown", close);
  }, []);
  const visible = workspaces.filter((item) =>
    item.name.toLowerCase().includes(query.toLowerCase()),
  );
  return (
    <header className="relative z-40 flex h-12 shrink-0 items-center justify-between border-b border-slate-200/80 bg-white/60 px-3 backdrop-blur-xl">
      <div className="flex min-w-0 items-center gap-2">
        <Link
          to="/"
          aria-label={t("modelConnections.back")}
          className="rounded p-1 text-stone-600 hover:bg-stone-100"
        >
          <Bot size={18} />
        </Link>
        <span className="h-4 w-px bg-slate-200" />
        <div ref={root} className="relative">
          <button
            type="button"
            aria-label="Switch workspace"
            onClick={() => setOpen((value) => !value)}
            className="flex items-center gap-2 rounded-full border bg-white/70 px-3 py-1.5 text-sm font-medium hover:bg-white"
          >
            <span className="max-w-28 truncate sm:max-w-52">
              {workspace?.name ?? "All workspaces"}
            </span>
            <ChevronDown size={13} />
          </button>
          {open && (
            <div className="absolute left-0 top-full z-40 mt-2 w-80 overflow-hidden rounded-2xl border bg-white p-1 shadow-xl">
              <button
                type="button"
                onClick={() => {
                  onCreate();
                  setOpen(false);
                }}
                className="flex w-full items-center gap-2 rounded-xl px-3 py-2 text-sm hover:bg-slate-100"
              >
                <Plus size={15} />
                New workspace
              </button>
              {workspace && (
                <button
                  type="button"
                  onClick={() => {
                    onEdit();
                    setOpen(false);
                  }}
                  className="flex w-full items-center gap-2 rounded-xl px-3 py-2 text-sm hover:bg-slate-100"
                >
                  <Settings size={15} />
                  Workspace settings
                </button>
              )}
              {onManageUsers && (
                <button
                  type="button"
                  onClick={() => {
                    onManageUsers();
                    setOpen(false);
                  }}
                  className="flex w-full items-center gap-2 rounded-xl px-3 py-2 text-sm hover:bg-slate-100"
                >
                  <Users size={15} />
                  {t("users.heading")}
                </button>
              )}
              <Link
                to="/teamwork"
                onClick={() => setOpen(false)}
                className="flex w-full items-center gap-2 rounded-xl px-3 py-2 text-sm hover:bg-slate-100"
              >
                <Users size={15} />
                {t("teamwork.title")}
              </Link>
              <div className="my-1 border-t" />
              <div className="flex items-center gap-2 px-3">
                <Search size={14} className="text-slate-400" />
                <input
                  aria-label="Search workspaces"
                  value={query}
                  onChange={(event) => setQuery(event.target.value)}
                  placeholder="Search workspaces…"
                  className="h-9 min-w-0 flex-1 text-sm outline-none"
                />
              </div>
              <div className="max-h-64 overflow-y-auto">
                {visible.map((item) => (
                  <button
                    key={item.id}
                    type="button"
                    onClick={() => {
                      onSelect(item.id);
                      setOpen(false);
                    }}
                    className={`flex w-full items-center justify-between rounded-xl px-3 py-2 text-left text-sm ${item.id === workspace?.id ? "bg-slate-900 text-white" : "hover:bg-slate-100"}`}
                  >
                    <span className="truncate">{item.name}</span>
                    <span
                      className={`text-xs ${item.id === workspace?.id ? "text-slate-300" : "text-slate-400"}`}
                    >
                      {item.agent_type}
                    </span>
                  </button>
                ))}
              </div>
            </div>
          )}
        </div>
      </div>
      <div className="flex items-center gap-2">
        <Button
          variant="ghost"
          size="sm"
          onClick={onSettings}
          aria-label={t("settingsNavigation.title")}
        >
          <Settings size={15} />
          <span className="hidden sm:inline">
            {t("settingsNavigation.title")}
          </span>
        </Button>
        <SignOutButton />
      </div>
    </header>
  );
}

export function ChatPage({
  settingsPage = false,
  initialSettings,
}: {
  settingsPage?: boolean;
  initialSettings?: SettingsSection;
} = {}) {
  const { t } = useTranslation();
  const { user } = useAuth();
  const params = useParams<{
    workspaceId?: string;
    section?: string;
    organizationId?: string;
  }>();
  const { section: sectionParam, organizationId } = params;
  const workspaceId = params.workspaceId ?? "";
  const navigate = useNavigate();
  const [searchParams, setSearchParams] = useSearchParams();
  const requestedSessionId = searchParams.get("session");
  const queryNavigation = useRef(setSearchParams);
  queryNavigation.current = setSearchParams;
  const [workspaces, setWorkspaces] = useState<Workspace[]>([]);
  const [workspacesLoaded, setWorkspacesLoaded] = useState(false);
  const { runtime: conversation, state: conversationState } = useSessionRuntime(
    workspaceId,
    user?.id ?? "",
  );
  const {
    sessions,
    sessionId,
    messages,
    loading,
    creatingSession,
    streaming,
    interrupting,
    resuming,
    requests,
  } = conversationState;
  const [pageError, setPageError] = useState("");
  const error =
    pageError ||
    conversationState.error ||
    (conversationState.errorClass &&
    sessions.find((s) => s.id === sessionId)?.runtime_status === "paused"
      ? t(
          conversationState.errorClass === "model_authentication_required"
            ? "chatRecovery.authentication"
            : "chatRecovery.failed",
        )
      : "");
  const setError = (value: string) => {
    setPageError(value);
    conversation.setError(value);
  };
  const [dialog, setDialog] = useState<"create" | "edit" | null>(null);
  const [settingsIntent, setSettingsIntent] = useState<{
    workspaceId: string;
    nonce: number;
  } | null>(null);
  const loadTarget = useRef<typeof conversation | null>(null);
  const workspace = workspaces.find((item) => item.id === workspaceId) ?? null;
  const workspaceExists = workspaces.some((item) => item.id === workspaceId);
  useEffect(() => {
    let active = true;
    setWorkspaces([]);
    setWorkspacesLoaded(false);
    setPageError("");
    if (!user?.id) return;
    listWorkspaces()
      .then((values) => {
        if (active) setWorkspaces(values);
      })
      .catch((cause: Error) => {
        if (active) setPageError(cause.message);
      })
      .finally(() => {
        if (active) setWorkspacesLoaded(true);
      });
    return () => {
      active = false;
    };
  }, [user?.id]);
  useEffect(() => {
    if (!workspaceId || !workspacesLoaded) return;
    if (!workspaceExists) {
      navigate("/", { replace: true });
      return;
    }
    if (loadTarget.current !== conversation) {
      loadTarget.current = conversation;
      void conversation.load(requestedSessionId ?? undefined);
    } else if (
      requestedSessionId &&
      requestedSessionId !== conversation.getState().sessionId
    ) {
      void conversation.selectSession(requestedSessionId, false);
    }
  }, [
    conversation,
    workspaceId,
    workspacesLoaded,
    workspaceExists,
    requestedSessionId,
    navigate,
  ]);
  useEffect(() => {
    if (!sessionId || loading) return;
    queryNavigation.current(
      (current) => {
        if (current.get("session") === sessionId) return current;
        const next = new URLSearchParams(current);
        next.set("session", sessionId);
        return next;
      },
      { replace: true },
    );
  }, [sessionId, loading]);
  const selectSession = async (id: string) => {
    setSearchParams(
      (current) => {
        const next = new URLSearchParams(current);
        next.set("session", id);
        return next;
      },
      { replace: true },
    );
    await conversation.selectSession(id);
  };
  const addSession = async () => {
    await conversation.addSession();
  };
  const send = async (text: string) => {
    const selected = conversation.getState().sessionId;
    const ok = await conversation.send(text);
    if (ok && conversation.getDraft(selected) === text)
      conversation.setDraft("", selected);
    return ok;
  };
  const interrupt = conversation.interrupt;
  const resume = conversation.resume;
  const resolveRequest = conversation.resolveRequest;
  async function saved(value: Workspace) {
    const previous = workspaces.find((item) => item.id === value.id);
    setWorkspaces((current) =>
      current.some((item) => item.id === value.id)
        ? current.map((item) => (item.id === value.id ? value : item))
        : [value, ...current],
    );
    if (!workspaceId) {
      navigate(`/w/${value.id}`);
      return;
    }
    if (
      previous &&
      previous.configuration_version !== value.configuration_version
    ) {
      setError("");
      const created = await conversation.addSession();
      if (!created) {
        await conversation.syncRemoteTurn();
        const compatible = conversation
          .getState()
          .sessions.find((session) => isSessionCompatible(session, value));
        if (compatible) await selectSession(compatible.id);
        else setError(t("chatSession.configurationSaved"));
      }
    }
  }
  const selectedSettings = settingsSection(
    searchParams.get("settings") ?? sectionParam ?? initialSettings,
    workspace ? "general" : "models",
  );
  function selectSettings(section: SettingsSection) {
    if (workspace)
      setSearchParams((current) => {
        const next = new URLSearchParams(current);
        next.set("settings", section);
        return next;
      });
    else navigate(`/settings/${section}`);
  }
  const runtime = workspace
    ? {
        workspace,
        sessions,
        sessionId,
        messages,
        loading,
        creatingSession,
        streaming,
        interrupting,
        resuming,
        resume,
        error,
        setError,
        selectSession,
        addSession,
        send,
        draft: conversation.getDraft(),
        setDraft: conversation.setDraft,
        interrupt,
        requests,
        resolveRequest,
        openSettings: () => setDialog("edit"),
        settingsSection: selectedSettings,
        selectSettings,
        refreshWorkspace: async () => {
          setWorkspaces(await listWorkspaces());
        },
      }
    : null;
  return (
    <main
      data-testid="chat-page"
      className="flex h-screen flex-col overflow-hidden bg-[#f5f4f0] text-slate-950"
    >
      <Menubar
        workspaces={workspaces}
        workspace={workspace}
        onSelect={(id) => navigate(`/w/${id}`)}
        onCreate={() => setDialog("create")}
        onEdit={() => {
          if (workspace)
            setSettingsIntent({ workspaceId: workspace.id, nonce: Date.now() });
        }}
        onSettings={() => {
          if (workspace) {
            setSettingsIntent({ workspaceId: workspace.id, nonce: Date.now() });
            selectSettings(selectedSettings);
          } else navigate("/settings/models");
        }}
        onManageUsers={
          user?.role === "admin" ? () => navigate("/admin/users") : undefined
        }
      />
      {workspace && runtime ? (
        <RuntimeContext.Provider value={runtime}>
          <SlotProvider
            key={workspace.id}
            workspaceId={workspace.id}
            apps={WORKSPACE_APPS}
            configs={SLOT_CONFIGS}
          >
            <WorkspaceAppNavigation
              workspaceId={workspace.id}
              intent={
                settingsIntent ??
                (searchParams.has("settings")
                  ? { workspaceId: workspace.id, nonce: 0 }
                  : null)
              }
            />
            <WorkspaceLayout />
            <SegmentedDock />
          </SlotProvider>
        </RuntimeContext.Provider>
      ) : settingsPage ? (
        <div className="flex min-h-0 flex-1 p-3">
          <div className="flex min-h-0 min-w-0 flex-1 overflow-hidden rounded-xl border bg-white">
            <SettingsPanel
              section={selectedSettings}
              onSection={selectSettings}
              organizationId={organizationId}
              refresh={async () => {}}
              editWorkspace={() => {}}
            />
          </div>
        </div>
      ) : (
        <div className="grid min-h-0 flex-1 place-items-center p-6">
          <div className="max-w-md text-center">
            <div className="mx-auto mb-4 grid h-12 w-12 place-items-center rounded-2xl bg-slate-900 text-white">
              <Bot size={22} />
            </div>
            <h1 className="text-2xl font-semibold">Choose a workspace</h1>
            <p className="mt-2 text-sm leading-6 text-slate-500">
              Select a workspace from the menu or create one to start working
              with an agent.
            </p>
            <Button className="mt-5" onClick={() => setDialog("create")}>
              <Plus size={15} />
              New workspace
            </Button>
          </div>
        </div>
      )}
      <WorkspaceFormDialog
        mode={dialog === "edit" ? "edit" : "create"}
        workspace={workspace ?? undefined}
        open={dialog !== null}
        onClose={() => setDialog(null)}
        onSaved={saved}
        modelConnectionsHref={
          workspace
            ? `/w/${workspace.id}?settings=models${sessionId ? `&session=${sessionId}` : ""}`
            : "/settings/models"
        }
      />
    </main>
  );
}
