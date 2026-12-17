-- Capability: agent. Runs, the frozen run snapshot, the authoritative event
-- sequence and compaction checkpoints. Cross-domain ids are values only.

CREATE TABLE IF NOT EXISTS agent_runs (
  id                 TEXT PRIMARY KEY,
  session_id         TEXT NOT NULL,
  user_id            TEXT NOT NULL,
  scope_type         TEXT NOT NULL,
  scope_id           TEXT NOT NULL,
  message_id         TEXT NOT NULL DEFAULT '',
  status             TEXT NOT NULL DEFAULT 'queued',
  model              TEXT NOT NULL DEFAULT '',
  skill_ids_json     TEXT NOT NULL DEFAULT '[]',
  budget_microcredits BIGINT NOT NULL DEFAULT 0,
  definition_id      TEXT NOT NULL DEFAULT '',
  definition_version BIGINT NOT NULL DEFAULT 0,
  latest_seq         BIGINT NOT NULL DEFAULT 0,
  event_count        BIGINT NOT NULL DEFAULT 0,
  confirmed_seq      BIGINT NOT NULL DEFAULT 0,
  cleanup_pending    INTEGER NOT NULL DEFAULT 0,
  error_code         TEXT NOT NULL DEFAULT '',
  error_message      TEXT NOT NULL DEFAULT '',
  error_retryable    INTEGER NOT NULL DEFAULT 0,
  created_at         TEXT NOT NULL,
  updated_at         TEXT NOT NULL,
  started_at         TEXT,
  completed_at       TEXT
);

CREATE INDEX IF NOT EXISTS idx_agent_runs_session_created
  ON agent_runs (session_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_agent_runs_owner_status
  ON agent_runs (user_id, status);
CREATE INDEX IF NOT EXISTS idx_agent_runs_session_status
  ON agent_runs (session_id, status);

CREATE TABLE IF NOT EXISTS agent_run_snapshots (
  run_id        TEXT PRIMARY KEY,
  snapshot_json TEXT NOT NULL,
  updated_at    TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS agent_run_events (
  run_id       TEXT NOT NULL,
  seq          BIGINT NOT NULL,
  kind         TEXT NOT NULL,
  payload_json TEXT NOT NULL DEFAULT '{}',
  created_at   TEXT NOT NULL,
  PRIMARY KEY (run_id, seq)
);

CREATE TABLE IF NOT EXISTS agent_run_checkpoints (
  run_id             TEXT PRIMARY KEY,
  checkpoint_id      TEXT NOT NULL,
  summary            TEXT NOT NULL DEFAULT '',
  through_entry_id   TEXT NOT NULL DEFAULT '',
  confirmed_seq      BIGINT NOT NULL DEFAULT 0,
  created_at         TEXT NOT NULL,
  updated_at         TEXT NOT NULL
);
