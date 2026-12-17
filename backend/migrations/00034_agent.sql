-- Capability: agent. Sessions, queue control, messages and first-send
-- idempotency. Owner is always part of every lookup key; no cross-domain FK.

CREATE TABLE IF NOT EXISTS agent_sessions (
  id                 TEXT PRIMARY KEY,
  user_id            TEXT NOT NULL,
  scope_type         TEXT NOT NULL,
  scope_id           TEXT NOT NULL,
  definition_id      TEXT NOT NULL,
  definition_version BIGINT NOT NULL,
  title              TEXT NOT NULL DEFAULT '',
  status             TEXT NOT NULL DEFAULT 'active',
  created_at         TEXT NOT NULL,
  updated_at         TEXT NOT NULL,
  archived_at        TEXT,
  deleted_at         TEXT
);

CREATE INDEX IF NOT EXISTS idx_agent_sessions_owner_scope
  ON agent_sessions (user_id, scope_type, scope_id, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_agent_sessions_owner_updated
  ON agent_sessions (user_id, updated_at DESC);

CREATE TABLE IF NOT EXISTS agent_session_queues (
  session_id    TEXT PRIMARY KEY,
  user_id       TEXT NOT NULL,
  paused        INTEGER NOT NULL DEFAULT 0,
  revision      BIGINT NOT NULL DEFAULT 0,
  active_run_id TEXT NOT NULL DEFAULT '',
  updated_at    TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS agent_messages (
  id                TEXT PRIMARY KEY,
  session_id        TEXT NOT NULL,
  user_id           TEXT NOT NULL,
  text              TEXT NOT NULL,
  selections_json   TEXT NOT NULL DEFAULT '[]',
  model_id          TEXT NOT NULL DEFAULT '',
  skill_ids_json    TEXT NOT NULL DEFAULT '[]',
  budget_microcredits BIGINT NOT NULL DEFAULT 0,
  status            TEXT NOT NULL DEFAULT 'queued',
  mode              TEXT NOT NULL DEFAULT '',
  revision          BIGINT NOT NULL DEFAULT 0,
  promoted          INTEGER NOT NULL DEFAULT 0,
  created_at        TEXT NOT NULL,
  updated_at        TEXT NOT NULL,
  claimed_at        TEXT,
  completed_at      TEXT,
  withdrawn_at      TEXT
);

CREATE INDEX IF NOT EXISTS idx_agent_messages_session_created
  ON agent_messages (session_id, created_at, id);
CREATE INDEX IF NOT EXISTS idx_agent_messages_session_status
  ON agent_messages (session_id, status);
CREATE INDEX IF NOT EXISTS idx_agent_messages_owner_status
  ON agent_messages (user_id, status);

CREATE TABLE IF NOT EXISTS agent_send_requests (
  user_id         TEXT NOT NULL,
  idempotency_key TEXT NOT NULL,
  fingerprint     TEXT NOT NULL,
  session_id      TEXT NOT NULL,
  message_id      TEXT NOT NULL,
  run_id          TEXT NOT NULL DEFAULT '',
  revision        BIGINT NOT NULL DEFAULT 0,
  created_at      TEXT NOT NULL,
  PRIMARY KEY (user_id, idempotency_key)
);
