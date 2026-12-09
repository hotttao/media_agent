ALTER TABLE media_agent_gateway.agent_tasks ADD COLUMN submission_started boolean NOT NULL DEFAULT false;
-- Older attempts did not distinguish claiming work from crossing SubmitTurn.
UPDATE media_agent_gateway.agent_tasks SET submission_started=true WHERE attempt>0 OR turn_id IS NOT NULL;
