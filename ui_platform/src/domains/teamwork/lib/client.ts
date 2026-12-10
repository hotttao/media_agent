import { appPath } from "@/foundation/lib/app-path";
import type {
  Candidate,
  Project,
  ProjectTask,
  Run,
  SessionLink,
  TimelineCall,
} from "../types";

const segment = encodeURIComponent;
async function request<T>(
  path: string,
  method = "GET",
  body?: unknown,
  signal?: AbortSignal,
): Promise<T> {
  const response = await fetch(`/api/v1/${path}`, {
    method,
    credentials: "include",
    headers: { "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
    signal,
  });
  if (!response.ok) {
    if (response.status === 401) window.location.href = appPath("/login");
    throw Object.assign(new Error("Teamwork request failed"), {
      status: response.status,
    });
  }
  return response.json();
}
export async function listProjects(workspace = "", signal?: AbortSignal) {
  const v = await request<{ projects?: Project[] }>(
    `teamwork-projects${workspace ? `?workspace_id=${segment(workspace)}` : ""}`,
    "GET",
    undefined,
    signal,
  );
  return v.projects ?? [];
}
export const getProject = (id: string, signal?: AbortSignal) =>
  request<Project>(
    `teamwork-projects/${segment(id)}`,
    "GET",
    undefined,
    signal,
  );
export const createProject = (input: {
  coordinator_workspace_id: string;
  name: string;
  description: string;
  request_key: string;
  shared_directory: boolean;
}) => request<Project>("teamwork-projects", "POST", input);
export const updateProject = (
  p: Project,
  input: { name: string; description: string; expected_version: number },
) => request<Project>(`teamwork-projects/${segment(p.id)}`, "PUT", input);
export const putMember = (
  p: Project,
  input: {
    workspace_id: string;
    confirm?: boolean;
    remove?: boolean;
    mount_consent?: "allow" | "revoke";
  },
) =>
  request<Project>(`teamwork-projects/${segment(p.id)}/members`, "POST", {
    ...input,
    expected_version: p.version,
  });
export const deleteProject = (p: Project) =>
  request<Project>(`teamwork-projects/${segment(p.id)}/delete`, "POST", {
    expected_version: p.version,
  });
export async function candidates(id: string, after = "", signal?: AbortSignal) {
  const v = await request<{ candidates?: Candidate[]; next_cursor?: string }>(
    `teamwork-projects/${segment(id)}/roster-candidates?limit=100&after=${segment(after)}`,
    "GET",
    undefined,
    signal,
  );
  return { items: v.candidates ?? [], next: v.next_cursor ?? "" };
}
export async function listRuns(id: string, after = "", signal?: AbortSignal) {
  const v = await request<{ runs?: Run[]; next_cursor?: string }>(
    `teamwork-projects/${segment(id)}/runs?limit=100&after=${segment(after)}`,
    "GET",
    undefined,
    signal,
  );
  return { items: v.runs ?? [], next: v.next_cursor ?? "" };
}
export const createRun = (id: string, key: string, session_id?: string) =>
  request<Run>(
    `teamwork-projects/${segment(id)}/${session_id ? "sessions" : "runs"}`,
    "POST",
    { request_key: key, session_id },
  );
export const getRun = (id: string, signal?: AbortSignal) =>
  request<{ run: Run; sessions?: SessionLink[] }>(
    `teamwork-runs/${segment(id)}`,
    "GET",
    undefined,
    signal,
  );
export const closeRun = (run: Run) =>
  request<Run>(`teamwork-runs/${segment(run.id)}/close`, "POST", {
    expected_version: run.version,
  });
export async function timeline(id: string, after = "", signal?: AbortSignal) {
  const v = await request<{ calls?: TimelineCall[]; next_cursor?: string }>(
    `teamwork-runs/${segment(id)}/timeline?limit=100&after=${segment(after)}`,
    "GET",
    undefined,
    signal,
  );
  return { items: v.calls ?? [], next: v.next_cursor ?? "" };
}
export const sendChat = (
  id: string,
  message: string,
  key: string,
  signal?: AbortSignal,
) =>
  request<ProjectTask>(
    `teamwork-runs/${segment(id)}/chat`,
    "POST",
    { message, request_key: key },
    signal,
  );
export const getTask = (id: string, signal?: AbortSignal) =>
  request<ProjectTask>(`agent-tasks/${segment(id)}`, "GET", undefined, signal);
export const cancelTask = (id: string, signal?: AbortSignal) =>
  request<ProjectTask>(`agent-tasks/${segment(id)}/cancel`, "POST", {}, signal);
