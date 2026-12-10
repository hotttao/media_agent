ALTER TABLE media_agent_gateway.agent_calls
 ADD project_run_id text NOT NULL DEFAULT '',
 ADD project_member_id text NOT NULL DEFAULT '',
 ADD project_roster_version bigint NOT NULL DEFAULT 0,
 ADD CONSTRAINT agent_calls_project_scope CHECK(
  (project_run_id='' AND project_member_id='' AND project_roster_version=0) OR
  (project_run_id<>'' AND project_member_id<>'' AND project_roster_version>0));
CREATE INDEX agent_calls_project_run ON media_agent_gateway.agent_calls(project_run_id,created_at,id) WHERE project_run_id<>'';
