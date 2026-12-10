export interface ProjectMember {
  id: string;
  workspace_id: string;
  state: string;
  mount_consent: boolean;
  mount_id: string;
}
export interface Project {
  id: string;
  organization_id: string;
  owner_user_id: string;
  coordinator_workspace_id: string;
  name: string;
  description: string;
  state: string;
  version: number;
  members: ProjectMember[];
  shared_enabled: boolean;
  shared_binding_id: string;
  resource_state: string;
  resource_version: number;
  resource_error_code: string;
}
export interface Candidate {
  workspace_id: string;
  name: string;
  owner_user_id: string;
  state: string;
  own: boolean;
  can_invoke: boolean;
}
export interface Run {
  id: string;
  project_id: string;
  coordinator_workspace_id: string;
  coordinator_session_id: string;
  roster_version: number;
  state: string;
  version: number;
  created_at: string;
}
export interface SessionLink {
  run_id: string;
  member_id: string;
  workspace_id: string;
  session_id: string;
  role: string;
  call_id: string;
  parent_session_id: string;
  created_at: string;
}
export interface TimelineCall {
  call_id: string;
  member_id: string;
  workspace_id: string;
  session_id: string;
  status: string;
  result_revision: number;
  result_json: string;
  error_code: string;
  created_at: string;
  updated_at: string;
}
export interface ProjectTask {
  id?: string;
  task_id?: string;
  session_id: string;
  turn_id: string;
  status: string;
  error_code?: string;
}
export interface WorkspaceOption {
  id: string;
  name: string;
}
