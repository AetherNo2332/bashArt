-- Domain: drama. Owns the production work items (dependency, priority, pinned
-- asset versions, stable idempotency key), the cost-item ledger and the
-- per-input reconciliation receipts. Task leases and billing amounts stay in
-- their owning capabilities; no money is computed or stored from Drama rules.

CREATE TABLE IF NOT EXISTS drama_jobs (
  id                 TEXT PRIMARY KEY,
  work_id            TEXT NOT NULL,
  episode_id         TEXT NOT NULL DEFAULT '',
  shot_id            TEXT NOT NULL DEFAULT '',
  kind               TEXT NOT NULL,
  priority           INTEGER NOT NULL DEFAULT 0,
  state              TEXT NOT NULL DEFAULT 'queued',
  depends_on_json    TEXT NOT NULL DEFAULT '[]',
  pinned_refs_json   TEXT NOT NULL DEFAULT '[]',
  task_id            TEXT NOT NULL DEFAULT '',
  idempotency_key    TEXT NOT NULL DEFAULT '',
  input_hash         TEXT NOT NULL DEFAULT '',
  input_json         TEXT NOT NULL DEFAULT '',
  attempt            INTEGER NOT NULL DEFAULT 1,
  condense_attempts  INTEGER NOT NULL DEFAULT 0,
  fail_reason        TEXT NOT NULL DEFAULT '',
  created_at         TEXT NOT NULL,
  updated_at         TEXT NOT NULL,
  dispatched_at      TEXT NOT NULL DEFAULT '',
  finished_at        TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_drama_jobs_work_state ON drama_jobs (work_id, state);
CREATE INDEX IF NOT EXISTS idx_drama_jobs_episode_state ON drama_jobs (episode_id, state);
CREATE INDEX IF NOT EXISTS idx_drama_jobs_shot ON drama_jobs (shot_id);
CREATE UNIQUE INDEX IF NOT EXISTS ux_drama_jobs_idempotency_key
  ON drama_jobs (idempotency_key) WHERE idempotency_key <> '';

CREATE TABLE IF NOT EXISTS drama_billing_items (
  id                   TEXT PRIMARY KEY,
  work_id              TEXT NOT NULL,
  episode_id           TEXT NOT NULL DEFAULT '',
  shot_id              TEXT NOT NULL DEFAULT '',
  job_id               TEXT NOT NULL,
  kind                 TEXT NOT NULL,
  task_id              TEXT NOT NULL DEFAULT '',
  order_id             TEXT NOT NULL DEFAULT '',
  state                TEXT NOT NULL DEFAULT 'pending',
  amount_microcredits  BIGINT NOT NULL DEFAULT 0,
  input_hash           TEXT NOT NULL DEFAULT '',
  attempt              INTEGER NOT NULL DEFAULT 1,
  created_at           TEXT NOT NULL,
  updated_at           TEXT NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_drama_billing_items_job ON drama_billing_items (job_id);
CREATE INDEX IF NOT EXISTS idx_drama_billing_items_work ON drama_billing_items (work_id, state);

CREATE TABLE IF NOT EXISTS drama_cost_receipts (
  id                   TEXT PRIMARY KEY,
  work_id              TEXT NOT NULL,
  job_id               TEXT NOT NULL,
  billing_item_id      TEXT NOT NULL DEFAULT '',
  order_id             TEXT NOT NULL DEFAULT '',
  input_hash           TEXT NOT NULL DEFAULT '',
  observed_status      TEXT NOT NULL DEFAULT '',
  amount_microcredits  BIGINT NOT NULL DEFAULT 0,
  applied              INTEGER NOT NULL DEFAULT 0,
  created_at           TEXT NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_drama_cost_receipts_input
  ON drama_cost_receipts (job_id, input_hash, order_id);
CREATE INDEX IF NOT EXISTS idx_drama_cost_receipts_job ON drama_cost_receipts (job_id);
