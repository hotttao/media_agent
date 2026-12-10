ALTER TABLE media_agent_gateway.agent_calls DROP CONSTRAINT agent_calls_delivery_policy_check;
ALTER TABLE media_agent_gateway.agent_calls ADD CONSTRAINT agent_calls_delivery_policy_check
 CHECK (delivery_policy IN ('automatic','poll','foreground_with_receipt'));
ALTER TABLE media_agent_gateway.agent_call_deliveries DROP CONSTRAINT agent_call_deliveries_status_check;
ALTER TABLE media_agent_gateway.agent_call_deliveries ADD CONSTRAINT agent_call_deliveries_status_check
 CHECK (status IN ('pending','submitted','delivered','dropped','consumed'));
CREATE TABLE media_agent_gateway.agent_call_foreground_claims (
 call_id text PRIMARY KEY REFERENCES media_agent_gateway.agent_calls(id),
 parent_turn_id text NOT NULL CHECK (parent_turn_id <> ''), receipt_id text NOT NULL UNIQUE,
 state text NOT NULL CHECK (state IN ('waiting','offered','closed')),
 result_revision bigint NOT NULL DEFAULT 0 CHECK (result_revision >= 0),
 version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
 CHECK (state <> 'offered' OR result_revision > 0)
);
