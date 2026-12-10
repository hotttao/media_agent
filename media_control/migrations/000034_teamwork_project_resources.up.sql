ALTER TABLE teamwork_projects
 ADD shared_enabled boolean NOT NULL DEFAULT false,
 ADD shared_binding_id text NOT NULL DEFAULT '',
 ADD resource_state text NOT NULL DEFAULT 'none' CHECK(resource_state IN('none','pending','needs_consent','ready','degraded','unknown','releasing','released')),
 ADD resource_version bigint NOT NULL DEFAULT 1 CHECK(resource_version>0),
 ADD resource_error_code text NOT NULL DEFAULT '';
ALTER TABLE teamwork_projects DROP CONSTRAINT teamwork_projects_state_check;
ALTER TABLE teamwork_projects ADD CONSTRAINT teamwork_projects_state_check CHECK(state IN('active','deleting','deleted'));
ALTER TABLE teamwork_project_outbox DROP CONSTRAINT teamwork_project_outbox_state_check;
ALTER TABLE teamwork_project_outbox ADD CONSTRAINT teamwork_project_outbox_state_check CHECK(state IN('active','deleting','deleted'));
ALTER TABLE teamwork_project_roster ADD mount_consent boolean NOT NULL DEFAULT false,ADD mount_id text NOT NULL DEFAULT '';
ALTER TABLE afs_shared_directories ADD managed_project_id text NOT NULL DEFAULT '';
CREATE UNIQUE INDEX afs_project_directory ON afs_shared_directories(managed_project_id) WHERE managed_project_id<>'';
