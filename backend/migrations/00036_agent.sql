-- Capability: agent. Approval ledger: one binding row per operation and at most
-- one decision per approval, with owner-scoped idempotency keys.

CREATE TABLE IF NOT EXISTS agent_approvals (
  id                 TEXT PRIMARY KEY,
  owner_user_id      TEXT NOT NULL,
  run_id             TEXT NOT NULL,
  operation_id       TEXT NOT NULL,
  target_kind        TEXT NOT NULL,
  target_id          TEXT NOT NULL,
  definition_id      TEXT NOT NULL,
  definition_version BIGINT NOT NULL,
  tool_name          TEXT NOT NULL,
  tool_version       BIGINT NOT NULL,
  call_digest        TEXT NOT NULL,
  binding_digest     TEXT NOT NULL,
  summary            TEXT NOT NULL DEFAULT '',
  status             TEXT NOT NULL DEFAULT 'pending',
  requested_at       TEXT NOT NULL,
  expires_at         TEXT NOT NULL,
  decided_at         TEXT,
  decided_by         TEXT NOT NULL DEFAULT '',
  updated_at         TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_agent_approvals_run_operation
  ON agent_approvals (run_id, operation_id);
CREATE INDEX IF NOT EXISTS idx_agent_approvals_owner_status
  ON agent_approvals (owner_user_id, status);
CREATE INDEX IF NOT EXISTS idx_agent_approvals_run_status
  ON agent_approvals (run_id, status);

CREATE TABLE IF NOT EXISTS agent_approval_decisions (
  approval_id     TEXT PRIMARY KEY,
  owner_user_id   TEXT NOT NULL,
  decision        TEXT NOT NULL,
  idempotency_key TEXT NOT NULL,
  decided_at      TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_agent_approval_decisions_owner_idem
  ON agent_approval_decisions (owner_user_id, idempotency_key);
