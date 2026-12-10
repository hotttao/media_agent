DROP INDEX media_agent_gateway.agent_calls_project_run;
ALTER TABLE media_agent_gateway.agent_calls DROP CONSTRAINT agent_calls_project_scope,
 DROP COLUMN project_run_id,DROP COLUMN project_member_id,DROP COLUMN project_roster_version;
