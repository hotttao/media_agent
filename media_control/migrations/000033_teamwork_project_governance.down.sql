DROP INDEX workspaces_organization_cursor;
DROP TABLE teamwork_project_outbox;
DROP INDEX teamwork_project_create_key;
ALTER TABLE teamwork_projects DROP COLUMN request_key,DROP COLUMN request_hash;
