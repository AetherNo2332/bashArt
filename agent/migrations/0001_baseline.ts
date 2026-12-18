// Baseline: the 12 Agent-exclusive tables copied from the historical Go
// migrations 00034_agent.sql .. 00038_agent.sql. The DDL is intentionally
// portable between SQLite and PostgreSQL; both dialects receive the exact same
// table and index shapes. No foreign keys cross a domain boundary.
import type { Migration } from './index.js';

const STATEMENTS: string[] = [
  // --- 00034_agent.sql: sessions, queue control, messages, first-send idempotency
  `CREATE TABLE IF NOT EXISTS agent_sessions (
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
)`,
  `CREATE INDEX IF NOT EXISTS idx_agent_sessions_owner_scope
  ON agent_sessions (user_id, scope_type, scope_id, updated_at DESC)`,
  `CREATE INDEX IF NOT EXISTS idx_agent_sessions_owner_updated
  ON agent_sessions (user_id, updated_at DESC)`,

  `CREATE TABLE IF NOT EXISTS agent_session_queues (
  session_id    TEXT PRIMARY KEY,
  user_id       TEXT NOT NULL,
  paused        INTEGER NOT NULL DEFAULT 0,
  revision      BIGINT NOT NULL DEFAULT 0,
  active_run_id TEXT NOT NULL DEFAULT '',
  updated_at    TEXT NOT NULL
)`,

  `CREATE TABLE IF NOT EXISTS agent_messages (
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
)`,
  `CREATE INDEX IF NOT EXISTS idx_agent_messages_session_created
  ON agent_messages (session_id, created_at, id)`,
  `CREATE INDEX IF NOT EXISTS idx_agent_messages_session_status
  ON agent_messages (session_id, status)`,
  `CREATE INDEX IF NOT EXISTS idx_agent_messages_owner_status
  ON agent_messages (user_id, status)`,

  `CREATE TABLE IF NOT EXISTS agent_send_requests (
  user_id         TEXT NOT NULL,
  idempotency_key TEXT NOT NULL,
  fingerprint     TEXT NOT NULL,
  session_id      TEXT NOT NULL,
  message_id      TEXT NOT NULL,
  run_id          TEXT NOT NULL DEFAULT '',
  revision        BIGINT NOT NULL DEFAULT 0,
  created_at      TEXT NOT NULL,
  PRIMARY KEY (user_id, idempotency_key)
)`,

  // --- 00035_agent.sql: runs, frozen snapshots, authoritative events, checkpoints
  `CREATE TABLE IF NOT EXISTS agent_runs (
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
)`,
  `CREATE INDEX IF NOT EXISTS idx_agent_runs_session_created
  ON agent_runs (session_id, created_at DESC)`,
  `CREATE INDEX IF NOT EXISTS idx_agent_runs_owner_status
  ON agent_runs (user_id, status)`,
  `CREATE INDEX IF NOT EXISTS idx_agent_runs_session_status
  ON agent_runs (session_id, status)`,

  `CREATE TABLE IF NOT EXISTS agent_run_snapshots (
  run_id        TEXT PRIMARY KEY,
  snapshot_json TEXT NOT NULL,
  updated_at    TEXT NOT NULL
)`,

  `CREATE TABLE IF NOT EXISTS agent_run_events (
  run_id       TEXT NOT NULL,
  seq          BIGINT NOT NULL,
  kind         TEXT NOT NULL,
  payload_json TEXT NOT NULL DEFAULT '{}',
  created_at   TEXT NOT NULL,
  PRIMARY KEY (run_id, seq)
)`,

  `CREATE TABLE IF NOT EXISTS agent_run_checkpoints (
  run_id             TEXT PRIMARY KEY,
  checkpoint_id      TEXT NOT NULL,
  summary            TEXT NOT NULL DEFAULT '',
  through_entry_id   TEXT NOT NULL DEFAULT '',
  confirmed_seq      BIGINT NOT NULL DEFAULT 0,
  created_at         TEXT NOT NULL,
  updated_at         TEXT NOT NULL
)`,

  // --- 00036_agent.sql: approvals and decisions
  `CREATE TABLE IF NOT EXISTS agent_approvals (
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
)`,
  `CREATE UNIQUE INDEX IF NOT EXISTS idx_agent_approvals_run_operation
  ON agent_approvals (run_id, operation_id)`,
  `CREATE INDEX IF NOT EXISTS idx_agent_approvals_owner_status
  ON agent_approvals (owner_user_id, status)`,
  `CREATE INDEX IF NOT EXISTS idx_agent_approvals_run_status
  ON agent_approvals (run_id, status)`,

  `CREATE TABLE IF NOT EXISTS agent_approval_decisions (
  approval_id     TEXT PRIMARY KEY,
  owner_user_id   TEXT NOT NULL,
  decision        TEXT NOT NULL,
  idempotency_key TEXT NOT NULL,
  decided_at      TEXT NOT NULL
)`,
  `CREATE UNIQUE INDEX IF NOT EXISTS idx_agent_approval_decisions_owner_idem
  ON agent_approval_decisions (owner_user_id, idempotency_key)`,

  // --- 00037_agent.sql: receipt journal
  `CREATE TABLE IF NOT EXISTS agent_receipts (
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
)`,
  `CREATE UNIQUE INDEX IF NOT EXISTS idx_agent_receipts_run_call
  ON agent_receipts (run_id, call_id)`,
  `CREATE INDEX IF NOT EXISTS idx_agent_receipts_owner_status
  ON agent_receipts (owner_user_id, status)`,
  `CREATE INDEX IF NOT EXISTS idx_agent_receipts_run_status
  ON agent_receipts (run_id, status)`,

  // --- 00038_agent.sql: long-term memory
  `CREATE TABLE IF NOT EXISTS agent_memories (
  owner_user_id TEXT NOT NULL,
  scope_type    TEXT NOT NULL,
  scope_id      TEXT NOT NULL,
  namespace     TEXT NOT NULL DEFAULT 'default',
  key           TEXT NOT NULL,
  content       TEXT NOT NULL,
  version       BIGINT NOT NULL DEFAULT 1,
  expires_at    TEXT,
  created_at    TEXT NOT NULL,
  updated_at    TEXT NOT NULL,
  PRIMARY KEY (owner_user_id, scope_type, scope_id, namespace, key)
)`,
  `CREATE INDEX IF NOT EXISTS idx_agent_memories_expires
  ON agent_memories (expires_at)`,
];

export const baselineMigration: Migration = {
  version: '0001',
  name: 'baseline_agent_12_tables',
  statements: { sqlite: STATEMENTS, postgres: STATEMENTS },
};
