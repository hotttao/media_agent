ALTER TABLE afs_workspace_mounts ADD COLUMN alias_epoch bigint NOT NULL DEFAULT 1 CHECK(alias_epoch>0);
ALTER TABLE afs_mount_observations ADD COLUMN alias_epoch bigint NOT NULL DEFAULT 1 CHECK(alias_epoch>0);
ALTER TABLE afs_workspace_mounts DROP CONSTRAINT afs_workspace_mounts_state_check;
ALTER TABLE afs_workspace_mounts ADD CONSTRAINT afs_workspace_mounts_state_check CHECK(state IN('active','revoked','released'));
DROP INDEX afs_mount_alias;
CREATE UNIQUE INDEX afs_mount_alias ON afs_workspace_mounts(workspace_id,name) WHERE state<>'released';
CREATE TABLE afs_alias_slots (
 workspace_id text NOT NULL REFERENCES workspaces(id) ON DELETE RESTRICT,
 name text NOT NULL,epoch bigint NOT NULL CHECK(epoch>0),mount_id text NOT NULL DEFAULT '',
 PRIMARY KEY(workspace_id,name)
);
INSERT INTO afs_alias_slots(workspace_id,name,epoch,mount_id) SELECT workspace_id,name,alias_epoch,id FROM afs_workspace_mounts;
ALTER TABLE afs_shared_directories DROP CONSTRAINT afs_shared_directories_owner_workspace_id_name_key;
CREATE UNIQUE INDEX afs_directory_active_name ON afs_shared_directories(owner_workspace_id,name) WHERE state<>'revoked';
