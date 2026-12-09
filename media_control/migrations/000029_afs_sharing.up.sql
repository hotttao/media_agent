-- Native sharing is explicit; existing external bindings remain unchanged.
CREATE TABLE afs_shared_directories (
 binding_id text PRIMARY KEY REFERENCES afs_bindings(id) ON DELETE RESTRICT,
 owner_workspace_id text NOT NULL REFERENCES workspaces(id) ON DELETE RESTRICT,
 organization_id text NOT NULL, environment_id text NOT NULL, name text NOT NULL,
 provider_directory_id text NOT NULL DEFAULT '', permission text NOT NULL DEFAULT 'read_write',
 operation_id text NOT NULL UNIQUE, state text NOT NULL,
 error_code text NOT NULL DEFAULT '', key_version text NOT NULL DEFAULT '',
 credential_ciphertext bytea, version bigint NOT NULL DEFAULT 1,
 created_at timestamptz NOT NULL, updated_at timestamptz NOT NULL,
 CONSTRAINT afs_directory_name CHECK (name ~ '^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$'),
 CONSTRAINT afs_directory_permission CHECK (permission IN ('read_only','read_write')),
 CONSTRAINT afs_directory_state CHECK (state IN ('pending','creating','unknown','active','revoking','revoked','error')),
 UNIQUE(owner_workspace_id,name)
);
CREATE INDEX afs_directories_reconcile ON afs_shared_directories(updated_at,binding_id);
CREATE TABLE afs_directory_grants (
 id text PRIMARY KEY, binding_id text NOT NULL REFERENCES afs_shared_directories(binding_id) ON DELETE RESTRICT,
 subject_type text NOT NULL CHECK (subject_type IN ('user','team','workspace','project')),
 subject_id text NOT NULL, access text NOT NULL CHECK (access IN ('read_only','read_write')),
 status text NOT NULL CHECK (status IN ('active','revoked')), revision bigint NOT NULL,
 created_at timestamptz NOT NULL, updated_at timestamptz NOT NULL,
 UNIQUE(binding_id,subject_type,subject_id)
);
CREATE TABLE afs_workspace_mounts (
 id text PRIMARY KEY, binding_id text NOT NULL REFERENCES afs_shared_directories(binding_id) ON DELETE RESTRICT,
 workspace_id text NOT NULL REFERENCES workspaces(id) ON DELETE RESTRICT,
 name text NOT NULL CHECK (name ~ '^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$'),
 grant_id text NOT NULL REFERENCES afs_directory_grants(id) ON DELETE RESTRICT,
 access text NOT NULL CHECK (access IN ('read_only','read_write')),
 state text NOT NULL CHECK (state IN ('active','revoked')), revision bigint NOT NULL,
 created_at timestamptz NOT NULL, updated_at timestamptz NOT NULL
);
-- Revoked aliases remain reserved; no fenced alias-release protocol exists.
-- Reusing it blindly could let an old unmount remove a different directory.
CREATE UNIQUE INDEX afs_mount_alias ON afs_workspace_mounts(workspace_id,name);
CREATE INDEX afs_mount_binding ON afs_workspace_mounts(binding_id);
CREATE TABLE afs_mount_observations (
 mount_id text NOT NULL REFERENCES afs_workspace_mounts(id) ON DELETE RESTRICT,
 instance_id text NOT NULL, incarnation_id text NOT NULL,
 desired_revision bigint NOT NULL, sequence bigint NOT NULL,
 state text NOT NULL CHECK (state IN ('mounted','unmounted','error','unknown')),
 error_code text NOT NULL DEFAULT '', observed_at timestamptz NOT NULL,
 PRIMARY KEY(mount_id,instance_id,incarnation_id)
);
