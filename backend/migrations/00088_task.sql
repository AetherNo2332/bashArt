-- task: administrator manual recovery / rescue requests. One row per recovery
-- action; the hashed idempotency key is the unique replay boundary and the
-- fingerprint guards a key reused with a different decision, amount or reason.
-- Owned by capability/task.
CREATE TABLE IF NOT EXISTS task_recovery_requests (
  id                   TEXT PRIMARY KEY,
  idempotency_key      TEXT NOT NULL,
  key_hash             TEXT NOT NULL,
  fingerprint          TEXT NOT NULL,
  task_id              TEXT NOT NULL,
  actor                TEXT NOT NULL DEFAULT '',
  decision             TEXT NOT NULL,
  amount_microcredits  BIGINT NOT NULL DEFAULT 0,
  reason               TEXT NOT NULL DEFAULT '',
  status               TEXT NOT NULL DEFAULT 'pending',
  result_json          TEXT NOT NULL DEFAULT '',
  created_at           TEXT NOT NULL,
  updated_at           TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_task_recovery_requests_key_hash ON task_recovery_requests (key_hash);
CREATE INDEX IF NOT EXISTS idx_task_recovery_requests_task ON task_recovery_requests (task_id);
