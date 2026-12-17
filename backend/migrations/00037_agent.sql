-- Capability: agent. Receipt journal: the intent is written before the owner
-- domain is called and the stable operation key survives recovery.

CREATE TABLE IF NOT EXISTS agent_receipts (
  operation_key   TEXT PRIMARY KEY,
  owner_user_id   TEXT NOT NULL,
  run_id          TEXT NOT NULL,
  call_id         TEXT NOT NULL,
  tool_name       TEXT NOT NULL,
  tool_version    BIGINT NOT NULL,
  request_digest  TEXT NOT NULL,
  status          TEXT NOT NULL DEFAULT 'intent',
  intent_json     TEXT NOT NULL DEFAULT '{}',
  result_json     TEXT NOT NULL DEFAULT '',
  created_at      TEXT NOT NULL,
  updated_at      TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_agent_receipts_run_call
  ON agent_receipts (run_id, call_id);
CREATE INDEX IF NOT EXISTS idx_agent_receipts_owner_status
  ON agent_receipts (owner_user_id, status);
CREATE INDEX IF NOT EXISTS idx_agent_receipts_run_status
  ON agent_receipts (run_id, status);
