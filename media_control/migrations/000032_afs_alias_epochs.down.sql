-- Rollback refuses conflicting reused names rather than discarding audit data.
DROP INDEX afs_directory_active_name;
ALTER TABLE afs_shared_directories ADD UNIQUE(owner_workspace_id,name);
DROP TABLE afs_alias_slots;
DROP INDEX afs_mount_alias;
CREATE UNIQUE INDEX afs_mount_alias ON afs_workspace_mounts(workspace_id,name);
ALTER TABLE afs_workspace_mounts DROP CONSTRAINT afs_workspace_mounts_state_check;
ALTER TABLE afs_workspace_mounts ADD CONSTRAINT afs_workspace_mounts_state_check CHECK(state IN('active','revoked'));
ALTER TABLE afs_mount_observations DROP COLUMN alias_epoch;
ALTER TABLE afs_workspace_mounts DROP COLUMN alias_epoch;
