CREATE TABLE media_agent_gateway.agent_calls (
 id text PRIMARY KEY,
 owner_user_id text NOT NULL, organization_id text NOT NULL,
 caller_workspace_id text NOT NULL, parent_session_id text NOT NULL,
 parent_call_id text NOT NULL DEFAULT '', target_workspace_id text NOT NULL,
 child_session_id text NOT NULL, initial_task_id text NOT NULL UNIQUE,
 request_key text NOT NULL, request_hash text NOT NULL,
 delivery_policy text NOT NULL CHECK (delivery_policy IN ('automatic','poll')),
 phase text NOT NULL CHECK (phase IN ('reserved','running','waiting_input','waiting_descendants','settling','completed','failed','cancelled')),
 result_revision bigint NOT NULL DEFAULT 0, version bigint NOT NULL DEFAULT 1,
 result_json jsonb NOT NULL DEFAULT '{}', error_code text NOT NULL DEFAULT '',
 created_at timestamptz NOT NULL, updated_at timestamptz NOT NULL,
 UNIQUE(parent_session_id, request_key)
);
CREATE UNIQUE INDEX agent_calls_active_child ON media_agent_gateway.agent_calls(child_session_id)
 WHERE phase NOT IN ('completed','failed','cancelled');
CREATE INDEX agent_calls_pending ON media_agent_gateway.agent_calls(updated_at,id)
 WHERE phase NOT IN ('completed','failed','cancelled');
CREATE INDEX agent_calls_parent ON media_agent_gateway.agent_calls(parent_call_id);
CREATE INDEX agent_calls_child ON media_agent_gateway.agent_calls(child_session_id,created_at);
CREATE TABLE media_agent_gateway.agent_call_executions (
 call_id text NOT NULL REFERENCES media_agent_gateway.agent_calls(id),
 sequence bigint NOT NULL, task_id text NOT NULL UNIQUE,
 role text NOT NULL CHECK (role IN ('initial','descendant_continuation','user_reply')),
 cause_key text NOT NULL, turn_id text NOT NULL DEFAULT '', created_at timestamptz NOT NULL,
 PRIMARY KEY(call_id,sequence), UNIQUE(call_id,role,cause_key)
);
CREATE TABLE media_agent_gateway.agent_call_results (
 call_id text NOT NULL REFERENCES media_agent_gateway.agent_calls(id),
 revision bigint NOT NULL, kind text NOT NULL CHECK (kind IN ('needs_input','final')),
 turn_id text NOT NULL DEFAULT '', request_id text NOT NULL DEFAULT '',
 content_json jsonb NOT NULL, created_at timestamptz NOT NULL,
 PRIMARY KEY(call_id,revision), UNIQUE(call_id,kind,request_id)
);
CREATE TABLE media_agent_gateway.agent_call_deliveries (
 id text PRIMARY KEY, call_id text NOT NULL REFERENCES media_agent_gateway.agent_calls(id),
 parent_session_id text NOT NULL, parent_task_id text NOT NULL UNIQUE,
 kind text NOT NULL CHECK (kind IN ('needs_input','final')), result_revision bigint NOT NULL,
 status text NOT NULL CHECK (status IN ('pending','submitted','delivered','dropped')),
 receipt_json jsonb NOT NULL DEFAULT '{}', error_code text NOT NULL DEFAULT '',
 version bigint NOT NULL DEFAULT 1,
 created_at timestamptz NOT NULL, updated_at timestamptz NOT NULL,
 UNIQUE(call_id,result_revision,kind),
 FOREIGN KEY(call_id,result_revision) REFERENCES media_agent_gateway.agent_call_results(call_id,revision)
);
CREATE INDEX agent_call_deliveries_pending ON media_agent_gateway.agent_call_deliveries(updated_at,id)
 WHERE status IN ('pending','submitted');
