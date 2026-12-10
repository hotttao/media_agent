ALTER TABLE teamwork_projects ADD request_key text NOT NULL DEFAULT '', ADD request_hash text NOT NULL DEFAULT '';
CREATE UNIQUE INDEX teamwork_project_create_key ON teamwork_projects(owner_user_id,request_key) WHERE request_key<>'';
CREATE TABLE teamwork_project_outbox (
 id text PRIMARY KEY,project_id text NOT NULL REFERENCES teamwork_projects(id) ON DELETE RESTRICT,
 organization_id text NOT NULL,coordinator_workspace_id text NOT NULL,project_version bigint NOT NULL CHECK(project_version>0),
 state text NOT NULL CHECK(state IN('active','deleted')),attempts integer NOT NULL DEFAULT 0,
 available_at timestamptz NOT NULL,created_at timestamptz NOT NULL,delivered_at timestamptz,last_error text NOT NULL DEFAULT '',
 UNIQUE(project_id,project_version)
);
CREATE INDEX teamwork_project_outbox_pending ON teamwork_project_outbox(available_at,id) WHERE delivered_at IS NULL;
CREATE INDEX workspaces_organization_cursor ON workspaces(organization_id,id);
