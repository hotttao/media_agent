CREATE TABLE teamwork_projects (
 id text PRIMARY KEY,organization_id text NOT NULL,team_id text NOT NULL,
 owner_user_id text NOT NULL,coordinator_workspace_id text NOT NULL REFERENCES workspaces(id) ON DELETE RESTRICT,
 name text NOT NULL,description text NOT NULL DEFAULT '',state text NOT NULL CHECK(state IN('active','deleted')),
 version bigint NOT NULL CHECK(version>0),created_at timestamptz NOT NULL,updated_at timestamptz NOT NULL
);
CREATE INDEX teamwork_projects_owner ON teamwork_projects(owner_user_id,id);
CREATE TABLE teamwork_project_roster (
 id text PRIMARY KEY,project_id text NOT NULL REFERENCES teamwork_projects(id) ON DELETE RESTRICT,
 workspace_id text NOT NULL REFERENCES workspaces(id) ON DELETE RESTRICT,
 state text NOT NULL CHECK(state IN('pending_consent','active','removed')),
 created_at timestamptz NOT NULL,updated_at timestamptz NOT NULL,UNIQUE(project_id,workspace_id)
);
CREATE INDEX teamwork_project_roster_workspace ON teamwork_project_roster(workspace_id,project_id);
