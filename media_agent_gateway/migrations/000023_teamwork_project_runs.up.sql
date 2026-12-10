CREATE TABLE media_agent_gateway.teamwork_project_admissions (
 project_id text PRIMARY KEY,organization_id text NOT NULL,coordinator_workspace_id text NOT NULL,
 version bigint NOT NULL CHECK(version>0),state text NOT NULL CHECK(state IN('active','deleting','deleted')),updated_at timestamptz NOT NULL
);
CREATE TABLE media_agent_gateway.teamwork_project_inbox (
 event_id text PRIMARY KEY,project_id text NOT NULL,organization_id text NOT NULL,coordinator_workspace_id text NOT NULL,
 project_version bigint NOT NULL,state text NOT NULL,processed_at timestamptz NOT NULL
);
CREATE TABLE media_agent_gateway.teamwork_project_runs (
 id text PRIMARY KEY,project_id text NOT NULL,owner_user_id text NOT NULL,organization_id text NOT NULL,
 coordinator_workspace_id text NOT NULL,coordinator_session_id uuid NOT NULL UNIQUE REFERENCES media_agent_gateway.agent_sessions(id) ON DELETE RESTRICT,
 request_key text NOT NULL,request_hash text NOT NULL,roster_version bigint NOT NULL CHECK(roster_version>0),
 state text NOT NULL CHECK(state IN('active','closed')),version bigint NOT NULL CHECK(version>0),
 created_at timestamptz NOT NULL,updated_at timestamptz NOT NULL,UNIQUE(owner_user_id,request_key)
);
CREATE INDEX teamwork_runs_project_owner ON media_agent_gateway.teamwork_project_runs(project_id,owner_user_id,id);
CREATE TABLE media_agent_gateway.teamwork_project_session_links (
 run_id text NOT NULL REFERENCES media_agent_gateway.teamwork_project_runs(id) ON DELETE RESTRICT,
 member_id text NOT NULL,workspace_id text NOT NULL,
 session_id uuid PRIMARY KEY REFERENCES media_agent_gateway.agent_sessions(id) ON DELETE RESTRICT,
 role text NOT NULL CHECK(role IN('coordinator','member')),call_id text NOT NULL DEFAULT '',parent_session_id text NOT NULL DEFAULT '',
 created_at timestamptz NOT NULL,
 CHECK((role='coordinator' AND call_id='' AND parent_session_id='') OR(role='member' AND call_id<>'' AND parent_session_id<>''))
);
CREATE INDEX teamwork_links_run ON media_agent_gateway.teamwork_project_session_links(run_id,created_at,session_id);
CREATE UNIQUE INDEX teamwork_links_call ON media_agent_gateway.teamwork_project_session_links(call_id) WHERE call_id<>'';
CREATE TABLE media_agent_gateway.teamwork_project_inputs (
 run_id text NOT NULL REFERENCES media_agent_gateway.teamwork_project_runs(id) ON DELETE RESTRICT,
 request_key text NOT NULL,input_hash text NOT NULL,roster_version bigint NOT NULL CHECK(roster_version>0),
 task_id uuid NOT NULL UNIQUE REFERENCES media_agent_gateway.agent_tasks(id) ON DELETE RESTRICT,
 created_at timestamptz NOT NULL,PRIMARY KEY(run_id,request_key)
);
