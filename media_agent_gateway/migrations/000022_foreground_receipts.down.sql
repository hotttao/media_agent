-- Refuse rollback while new policy/status rows exist; never discard a receipt.
ALTER TABLE media_agent_gateway.agent_calls DROP CONSTRAINT agent_calls_delivery_policy_check;
ALTER TABLE media_agent_gateway.agent_calls ADD CONSTRAINT agent_calls_delivery_policy_check CHECK (delivery_policy IN ('automatic','poll'));
ALTER TABLE media_agent_gateway.agent_call_deliveries DROP CONSTRAINT agent_call_deliveries_status_check;
ALTER TABLE media_agent_gateway.agent_call_deliveries ADD CONSTRAINT agent_call_deliveries_status_check CHECK (status IN ('pending','submitted','delivered','dropped'));
DROP TABLE media_agent_gateway.agent_call_foreground_claims;
