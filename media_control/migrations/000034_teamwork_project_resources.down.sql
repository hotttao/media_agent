-- The old state CHECK refuses rollback while resource cleanup is incomplete.
ALTER TABLE teamwork_projects DROP CONSTRAINT teamwork_projects_state_check;
ALTER TABLE teamwork_projects ADD CONSTRAINT teamwork_projects_state_check CHECK(state IN('active','deleted'));
ALTER TABLE teamwork_project_outbox DROP CONSTRAINT teamwork_project_outbox_state_check;
ALTER TABLE teamwork_project_outbox ADD CONSTRAINT teamwork_project_outbox_state_check CHECK(state IN('active','deleted'));
DROP INDEX afs_project_directory;
ALTER TABLE afs_shared_directories DROP COLUMN managed_project_id;
ALTER TABLE teamwork_project_roster DROP COLUMN mount_consent,DROP COLUMN mount_id;
ALTER TABLE teamwork_projects DROP COLUMN shared_enabled,DROP COLUMN shared_binding_id,DROP COLUMN resource_state,DROP COLUMN resource_version,DROP COLUMN resource_error_code;
