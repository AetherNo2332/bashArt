-- Capability: agentgateway. Durable Go platform operation journal for the
-- Node Agent worker tools/invoke path.
--
-- One row per (owner_user_id, idem_key). A row is written as `intent` before a
-- business tool provider is called, then completed as `succeeded` or `failed`
-- with the real business result. Replays of the same key return the stored
-- row; a different request under the same key is rejected by the journal.
-- The table carries no approval credential, token, channel secret or raw
-- provider payload beyond the business tool result.
CREATE TABLE IF NOT EXISTS agent_platform_operations (
  owner_user_id  TEXT NOT NULL,
  idem_key       TEXT NOT NULL,
  run_id         TEXT NOT NULL,
  operation_id   TEXT NOT NULL,
  tool_name      TEXT NOT NULL,
  tool_version   INTEGER NOT NULL,
  request_digest TEXT NOT NULL,
  scope_json     TEXT NOT NULL,
  status         TEXT NOT NULL,
  result_json    TEXT NOT NULL DEFAULT '',
  error_json     TEXT NOT NULL DEFAULT '',
  created_at     TEXT NOT NULL,
  updated_at     TEXT NOT NULL,
  PRIMARY KEY (owner_user_id, idem_key)
);

CREATE INDEX IF NOT EXISTS idx_agent_platform_operations_run
  ON agent_platform_operations (owner_user_id, run_id);
