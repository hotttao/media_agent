ALTER TABLE workspaces ADD COLUMN lifecycle_error text NOT NULL DEFAULT '';
CREATE TABLE workspace_invocation_grants (
 id text PRIMARY KEY, workspace_id text NOT NULL REFERENCES workspaces(id) ON DELETE RESTRICT,
 subject_type text NOT NULL CHECK(subject_type IN ('user','workspace','organization')),
 subject_id text NOT NULL, state text NOT NULL CHECK(state IN ('active','revoked')),
 revision bigint NOT NULL CHECK(revision>0), created_at timestamptz NOT NULL, updated_at timestamptz NOT NULL,
 UNIQUE(workspace_id,subject_type,subject_id)
);
