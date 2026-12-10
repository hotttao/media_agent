import { createClientId } from "@media/platform-ui-sdk";
import {
  type ReactNode,
  useCallback,
  useEffect,
  useRef,
  useState,
} from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import * as api from "../lib/client";
import type { Candidate, Project, Run, WorkspaceOption } from "../types";

const field = "w-full rounded-lg border bg-white px-3 py-2 text-sm";
export function ProjectManager({
  principal,
  workspaces,
  projectID,
  runID,
  selectProject,
  selectRun,
  renderRun,
}: {
  principal: string;
  workspaces: WorkspaceOption[];
  projectID: string;
  runID: string;
  selectProject(id: string): void;
  selectRun(id: string): void;
  renderRun(run: Run, p: Project, names: Record<string, string>): ReactNode;
}) {
  const { t } = useTranslation();
  const [projects, setProjects] = useState<Project[]>([]),
    [project, setProject] = useState<Project | null>(null),
    [runs, setRuns] = useState<Run[]>([]),
    [options, setOptions] = useState<Candidate[]>([]);
  const [filter, setFilter] = useState(""),
    [nextCandidates, setNextCandidates] = useState(""),
    [nextRuns, setNextRuns] = useState("");
  const [error, setError] = useState(""),
    [loading, setLoading] = useState(false),
    [busy, setBusy] = useState(false),
    [creating, setCreating] = useState(false),
    [deleteConfirm, setDeleteConfirm] = useState(false);
  const [name, setName] = useState(""),
    [description, setDescription] = useState(""),
    [coordinator, setCoordinator] = useState(""),
    [shared, setShared] = useState(true),
    [target, setTarget] = useState("");
  const key = useRef({ payload: "", key: "" });
  const runKey = useRef({ project: "", key: "" });
  const candidatePages = useRef(1);
  const runPages = useRef(1);
  const generation = useRef(0);
  const operation = useRef(false);
  // biome-ignore lint/correctness/useExhaustiveDependencies: A new principal or project invalidates pending responses and editor state.
  useEffect(() => {
    generation.current++;
    candidatePages.current = 1;
    runPages.current = 1;
    setProject(null);
    setRuns([]);
    setOptions([]);
    setError("");
    setDeleteConfirm(false);
  }, [projectID, principal]);
  const explain = useCallback(
    (e: unknown) => {
      const status =
        e && typeof e === "object" && "status" in e ? Number(e.status) : 0;
      return t(
        status === 409
          ? "teamwork.conflict"
          : status === 403 || status === 404
            ? "teamwork.denied"
            : "teamwork.failure",
      );
    },
    [t],
  );
  const refresh = useCallback(
    async (signal?: AbortSignal) => {
      const version = generation.current;
      const rows = await api.listProjects(filter, signal);
      if (signal?.aborted || version !== generation.current) return;
      setProjects(rows);
      if (projectID) {
        const p = await api.getProject(projectID, signal);
        if (signal?.aborted || version !== generation.current) return;
        setProject(p);
        if (p.owner_user_id === principal) {
          let after = "";
          const loadedRuns: Run[] = [];
          for (let i = 0; i < runPages.current; i++) {
            const r = await api.listRuns(p.id, after, signal);
            loadedRuns.push(...r.items);
            after = r.next;
            if (!after) break;
          }
          if (runID && !loadedRuns.some((r) => r.id === runID)) {
            const detail = await api.getRun(runID, signal);
            if (detail.run.project_id !== p.id)
              throw Object.assign(new Error("Run mismatch"), { status: 403 });
            loadedRuns.push(detail.run);
          }
          if (signal?.aborted || version !== generation.current) return;
          setRuns(loadedRuns);
          setNextRuns(after);
          after = "";
          const loadedCandidates: Candidate[] = [];
          if (p.state === "active") {
            for (let i = 0; i < candidatePages.current; i++) {
              const c = await api.candidates(p.id, after, signal);
              loadedCandidates.push(...c.items);
              after = c.next;
              if (!after) break;
            }
          }
          if (signal?.aborted || version !== generation.current) return;
          setOptions(loadedCandidates);
          setNextCandidates(after);
        }
      }
    },
    [filter, projectID, principal, runID],
  );
  useEffect(() => {
    const controller = new AbortController();
    let running = false;
    async function load() {
      if (running || operation.current) return;
      running = true;
      try {
        await refresh(controller.signal);
      } catch (e) {
        if (!controller.signal.aborted) setError(explain(e));
      } finally {
        running = false;
        if (!controller.signal.aborted) setLoading(false);
      }
    }
    setLoading(true);
    void load();
    const timer = setInterval(() => void load(), 5000);
    return () => {
      controller.abort();
      clearInterval(timer);
    };
  }, [refresh, explain]);
  async function mutate(action: (current: () => boolean) => Promise<void>) {
    if (operation.current) return;
    operation.current = true;
    setBusy(true);
    setError("");
    const version = generation.current;
    try {
      await action(() => version === generation.current);
      if (version === generation.current) await refresh();
    } catch (e) {
      if (version === generation.current) {
        setError(explain(e));
        await refresh().catch(() => {});
      }
    } finally {
      operation.current = false;
      setBusy(false);
    }
  }
  const manager = project?.owner_user_id === principal;
  const ready =
    project?.state === "active" &&
    (!project.shared_enabled || project.resource_state === "ready");
  const selectedRun = runs.find((r) => r.id === runID);
  return (
    <div
      className="grid min-h-0 gap-5 p-4 lg:grid-cols-[16rem_minmax(0,1fr)]"
      data-testid="teamwork-manager"
    >
      <aside className="space-y-3">
        <Button onClick={() => setCreating((v) => !v)}>
          {t("teamwork.newProject")}
        </Button>
        <label className="block text-sm">
          {t("teamwork.participation")}
          <select
            className={field}
            value={filter}
            onChange={(e) => {
              setFilter(e.target.value);
              selectProject("");
            }}
          >
            <option value="">{t("teamwork.managed")}</option>
            {workspaces.map((w) => (
              <option key={w.id} value={w.id}>
                {w.name}
              </option>
            ))}
          </select>
        </label>
        {loading && <p role="status">{t("teamwork.loading")}</p>}
        {!loading && !projects.length && (
          <p className="text-sm text-slate-500">{t("teamwork.empty")}</p>
        )}
        <nav
          aria-label={t("teamwork.projects")}
          className="flex gap-2 overflow-auto lg:flex-col"
        >
          {projects.map((p) => (
            <button
              type="button"
              key={p.id}
              className={`shrink-0 rounded-lg border p-3 text-left text-sm ${p.id === projectID ? "border-slate-700 bg-white" : "bg-white/50"}`}
              aria-current={p.id === projectID ? "page" : undefined}
              onClick={() => selectProject(p.id)}
            >
              {p.name}
              <span className="ml-2 text-xs text-slate-500">
                {t(`teamwork.state.${p.state}`)}
              </span>
            </button>
          ))}
        </nav>
      </aside>
      <div className="min-w-0 space-y-5">
        {error && (
          <div
            role="alert"
            className="rounded-lg bg-red-50 p-3 text-sm text-red-700"
          >
            {error}
            <Button variant="ghost" onClick={() => void mutate(async () => {})}>
              {t("teamwork.refresh")}
            </Button>
          </div>
        )}
        {creating && (
          <form
            className="space-y-3 rounded-xl border bg-white p-4"
            onSubmit={(e) => {
              e.preventDefault();
              void mutate(async (current) => {
                const payload = JSON.stringify([
                  coordinator,
                  name,
                  description,
                  shared,
                ]);
                if (key.current.payload !== payload)
                  key.current = { payload, key: createClientId() };
                const p = await api.createProject({
                  coordinator_workspace_id: coordinator,
                  name,
                  description,
                  shared_directory: shared,
                  request_key: key.current.key,
                });
                key.current = { payload: "", key: "" };
                if (current()) {
                  setCreating(false);
                  selectProject(p.id);
                }
              });
            }}
          >
            <h2 className="font-semibold">{t("teamwork.newProject")}</h2>
            <label className="block text-sm">
              {t("teamwork.coordinator")}
              <select
                required
                className={field}
                value={coordinator}
                onChange={(e) => setCoordinator(e.target.value)}
              >
                <option value="">{t("teamwork.selectWorkspace")}</option>
                {workspaces.map((w) => (
                  <option key={w.id} value={w.id}>
                    {w.name}
                  </option>
                ))}
              </select>
            </label>
            <label className="block text-sm">
              {t("teamwork.name")}
              <input
                required
                maxLength={200}
                className={field}
                value={name}
                onChange={(e) => setName(e.target.value)}
              />
            </label>
            <label className="block text-sm">
              {t("teamwork.brief")}
              <textarea
                className={field}
                value={description}
                onChange={(e) => setDescription(e.target.value)}
              />
            </label>
            <label className="flex items-center gap-2 text-sm">
              <input
                type="checkbox"
                checked={shared}
                onChange={(e) => setShared(e.target.checked)}
              />
              {t("teamwork.sharedDirectory")}
            </label>
            <Button disabled={busy} type="submit">
              {t("teamwork.create")}
            </Button>
          </form>
        )}
        {project && (
          <>
            <section className="space-y-3 rounded-xl border bg-white p-4">
              <div className="flex flex-wrap items-start justify-between gap-3">
                <div>
                  <h1 className="text-xl font-semibold">{project.name}</h1>
                  <p className="whitespace-pre-wrap break-words text-sm text-slate-600">
                    {project.description}
                  </p>
                </div>
                <span className="rounded-full bg-slate-100 px-3 py-1 text-xs">
                  {t(`teamwork.state.${project.state}`)}
                </span>
              </div>
              <p role="status" className="text-sm">
                {t("teamwork.resources")}:{" "}
                {t(`teamwork.resource.${project.resource_state || "none"}`)}
                {project.resource_error_code && (
                  <span className="ml-2 font-mono text-xs">
                    {project.resource_error_code}
                  </span>
                )}
              </p>
              {project.shared_binding_id && (
                <p className="break-all text-xs text-slate-500">
                  {t("teamwork.binding")}: {project.shared_binding_id}
                </p>
              )}
              {manager && project.state === "active" && (
                <ProjectEditor
                  key={project.id}
                  project={project}
                  busy={busy}
                  save={async (input) => {
                    await mutate(async () => {
                      await api.updateProject(project, input);
                    });
                  }}
                />
              )}
              {manager &&
                project.state === "active" &&
                (deleteConfirm ? (
                  <div className="space-y-2 rounded-lg bg-red-50 p-3">
                    <p className="text-sm">{t("teamwork.deleteWarning")}</p>
                    <Button
                      variant="destructive"
                      disabled={busy}
                      onClick={() =>
                        void mutate(async () => {
                          await api.deleteProject(project);
                          setDeleteConfirm(false);
                        })
                      }
                    >
                      {t("teamwork.confirmDelete")}
                    </Button>
                    <Button
                      variant="ghost"
                      onClick={() => setDeleteConfirm(false)}
                    >
                      {t("teamwork.cancel")}
                    </Button>
                  </div>
                ) : (
                  <Button
                    variant="outline"
                    onClick={() => setDeleteConfirm(true)}
                  >
                    {t("teamwork.delete")}
                  </Button>
                ))}
            </section>
            <section className="space-y-3 rounded-xl border bg-white p-4">
              <h2 className="font-semibold">{t("teamwork.roster")}</h2>
              <p className="text-sm text-slate-500">
                {t("teamwork.consentExplanation")}
              </p>
              {(project.members ?? []).map((m) => (
                <div
                  key={m.id}
                  className="flex flex-wrap items-center justify-between gap-2 border-t py-3 text-sm"
                >
                  <div className="min-w-0">
                    <p className="break-all font-medium">
                      {options.find((c) => c.workspace_id === m.workspace_id)
                        ?.name ??
                        workspaces.find((w) => w.id === m.workspace_id)?.name ??
                        m.workspace_id}
                    </p>
                    <p className="text-xs text-slate-500">
                      {t(`teamwork.member.${m.state}`)} ·{" "}
                      {t(
                        m.mount_consent
                          ? "teamwork.mountAllowed"
                          : "teamwork.mountNotAllowed",
                      )}
                    </p>
                  </div>
                  {project.state === "active" &&
                    m.workspace_id !== project.coordinator_workspace_id && (
                      <div className="flex flex-wrap gap-1">
                        {m.state === "pending_consent" && (
                          <Button
                            variant="outline"
                            disabled={busy}
                            onClick={() =>
                              void mutate(async () => {
                                await api.putMember(project, {
                                  workspace_id: m.workspace_id,
                                  confirm: true,
                                });
                              })
                            }
                          >
                            {t("teamwork.confirmMembership")}
                          </Button>
                        )}
                        {m.state === "active" && project.shared_enabled && (
                          <Button
                            variant="outline"
                            disabled={busy}
                            onClick={() =>
                              void mutate(async () => {
                                await api.putMember(project, {
                                  workspace_id: m.workspace_id,
                                  mount_consent: m.mount_consent
                                    ? "revoke"
                                    : "allow",
                                });
                              })
                            }
                          >
                            {t(
                              m.mount_consent
                                ? "teamwork.revokeMount"
                                : "teamwork.allowMount",
                            )}
                          </Button>
                        )}
                        {m.state !== "removed" && (
                          <Button
                            variant="ghost"
                            disabled={busy}
                            onClick={() =>
                              void mutate(async () => {
                                await api.putMember(project, {
                                  workspace_id: m.workspace_id,
                                  remove: true,
                                });
                              })
                            }
                          >
                            {t("teamwork.removeMember")}
                          </Button>
                        )}
                      </div>
                    )}
                </div>
              ))}
              {manager && project.state === "active" && (
                <form
                  className="flex flex-wrap gap-2"
                  onSubmit={(e) => {
                    e.preventDefault();
                    void mutate(async () => {
                      await api.putMember(project, { workspace_id: target });
                      setTarget("");
                    });
                  }}
                >
                  <select
                    aria-label={t("teamwork.candidates")}
                    required
                    className={`${field} min-w-0 flex-1`}
                    value={target}
                    onChange={(e) => setTarget(e.target.value)}
                  >
                    <option value="">{t("teamwork.selectWorkspace")}</option>
                    {options
                      .filter(
                        (c) =>
                          !project.members?.some(
                            (m) =>
                              m.workspace_id === c.workspace_id &&
                              m.state !== "removed",
                          ) && c.can_invoke,
                      )
                      .map((c) => (
                        <option key={c.workspace_id} value={c.workspace_id}>
                          {c.name}
                        </option>
                      ))}
                  </select>
                  <Button type="submit" disabled={busy || !target}>
                    {t("teamwork.addMember")}
                  </Button>
                  {nextCandidates && (
                    <Button
                      type="button"
                      variant="ghost"
                      disabled={busy}
                      onClick={() =>
                        void mutate(async () => {
                          candidatePages.current++;
                        })
                      }
                    >
                      {t("teamwork.more")}
                    </Button>
                  )}
                </form>
              )}
            </section>
            {manager && (
              <section className="space-y-3 rounded-xl border bg-white p-4">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <h2 className="font-semibold">{t("teamwork.runs")}</h2>
                  <Button
                    disabled={busy || !ready}
                    onClick={() =>
                      void mutate(async (current) => {
                        if (runKey.current.project !== project.id)
                          runKey.current = {
                            project: project.id,
                            key: createClientId(),
                          };
                        const r = await api.createRun(
                          project.id,
                          runKey.current.key,
                        );
                        runKey.current = { project: "", key: "" };
                        if (current()) {
                          setRuns((old) => [...old, r]);
                          selectRun(r.id);
                        }
                      })
                    }
                  >
                    {t("teamwork.newRun")}
                  </Button>
                </div>
                {!ready && (
                  <p className="text-sm text-slate-500">
                    {t("teamwork.notReady")}
                  </p>
                )}
                <div className="flex flex-wrap gap-2">
                  {runs.map((r) => (
                    <Button
                      key={r.id}
                      variant={runID === r.id ? "default" : "outline"}
                      onClick={() => selectRun(r.id)}
                    >
                      {new Date(r.created_at).toLocaleString()} ·{" "}
                      {t(`teamwork.run.${r.state}`)}
                    </Button>
                  ))}
                  {nextRuns && (
                    <Button
                      variant="ghost"
                      disabled={busy}
                      onClick={() =>
                        void mutate(async () => {
                          runPages.current++;
                        })
                      }
                    >
                      {t("teamwork.more")}
                    </Button>
                  )}
                </div>
                {selectedRun && (
                  <>
                    <div className="flex flex-wrap gap-2">
                      {selectedRun.state === "active" && (
                        <Button
                          variant="ghost"
                          disabled={busy}
                          onClick={() =>
                            void mutate(async () => {
                              await api.closeRun(selectedRun);
                            })
                          }
                        >
                          {t("teamwork.closeRun")}
                        </Button>
                      )}
                    </div>
                    {renderRun(
                      selectedRun,
                      project,
                      Object.fromEntries([
                        ...workspaces.map((w) => [w.id, w.name]),
                        ...options.map((c) => [c.workspace_id, c.name]),
                      ]),
                    )}
                  </>
                )}
              </section>
            )}
          </>
        )}
      </div>
    </div>
  );
}
function ProjectEditor({
  project,
  busy,
  save,
}: {
  project: Project;
  busy: boolean;
  save(input: {
    name: string;
    description: string;
    expected_version: number;
  }): Promise<void>;
}) {
  const { t } = useTranslation();
  const [draft, setDraft] = useState({
    name: project.name,
    description: project.description,
    expected_version: project.version,
  });
  return (
    <form
      className="space-y-2 border-t pt-3"
      onSubmit={(e) => {
        e.preventDefault();
        void save(draft);
      }}
    >
      <label className="block text-sm">
        {t("teamwork.name")}
        <input
          className={field}
          required
          value={draft.name}
          onChange={(e) => setDraft((v) => ({ ...v, name: e.target.value }))}
        />
      </label>
      <label className="block text-sm">
        {t("teamwork.brief")}
        <textarea
          className={field}
          value={draft.description}
          onChange={(e) =>
            setDraft((v) => ({ ...v, description: e.target.value }))
          }
        />
      </label>
      <Button
        disabled={busy || draft.expected_version !== project.version}
        type="submit"
      >
        {t("teamwork.save")}
      </Button>
      {draft.expected_version !== project.version && (
        <Button
          type="button"
          variant="outline"
          onClick={() =>
            setDraft({
              name: project.name,
              description: project.description,
              expected_version: project.version,
            })
          }
        >
          {t("teamwork.reloadEditor")}
        </Button>
      )}
    </form>
  );
}
