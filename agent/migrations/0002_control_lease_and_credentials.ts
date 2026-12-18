// Node-owned scheduling / lease / credential / delegation migration.
//
// Adds the cross-replica write-generation fields on agent_runs, the opaque
// approval credential columns, worker-event idempotency keys, per-session
// delegation storage and migration metadata. Every added column has a default,
// so old rows are preserved. `data` backfills the control fields from the
// legacy event log (`control_task` / `control_lease_release` events) so a
// migrated database does not lose pending release evidence.
import type { Migration, MigrationColumn } from './index.js';
import { backfillLegacyControlState } from '../src/store/backfill.js';

const RUN_COLUMNS: MigrationColumn[] = [
  {
    table: 'agent_runs',
    column: 'control_task_id',
    sqlite: "control_task_id TEXT NOT NULL DEFAULT ''",
    postgres: "control_task_id TEXT NOT NULL DEFAULT ''",
  },
  {
    table: 'agent_runs',
    column: 'control_lease_id',
    sqlite: "control_lease_id TEXT NOT NULL DEFAULT ''",
    postgres: "control_lease_id TEXT NOT NULL DEFAULT ''",
  },
  {
    table: 'agent_runs',
    column: 'control_worker_id',
    sqlite: "control_worker_id TEXT NOT NULL DEFAULT ''",
    postgres: "control_worker_id TEXT NOT NULL DEFAULT ''",
  },
  {
    table: 'agent_runs',
    column: 'control_fence',
    sqlite: 'control_fence BIGINT NOT NULL DEFAULT 0',
    postgres: 'control_fence BIGINT NOT NULL DEFAULT 0',
  },
  {
    table: 'agent_runs',
    column: 'control_epoch',
    sqlite: 'control_epoch BIGINT NOT NULL DEFAULT 0',
    postgres: 'control_epoch BIGINT NOT NULL DEFAULT 0',
  },
  {
    table: 'agent_runs',
    column: 'control_lease_expires_at',
    sqlite: 'control_lease_expires_at TEXT',
    postgres: 'control_lease_expires_at TEXT',
  },
  {
    table: 'agent_runs',
    column: 'write_expires_at',
    sqlite: 'write_expires_at TEXT',
    postgres: 'write_expires_at TEXT',
  },
  {
    table: 'agent_runs',
    column: 'control_state',
    sqlite: "control_state TEXT NOT NULL DEFAULT 'none'",
    postgres: "control_state TEXT NOT NULL DEFAULT 'none'",
  },
  {
    table: 'agent_runs',
    column: 'control_sealed_at',
    sqlite: 'control_sealed_at TEXT',
    postgres: 'control_sealed_at TEXT',
  },
  {
    table: 'agent_runs',
    column: 'control_renewed_at',
    sqlite: 'control_renewed_at TEXT',
    postgres: 'control_renewed_at TEXT',
  },
  {
    table: 'agent_runs',
    column: 'control_release_state',
    sqlite: "control_release_state TEXT NOT NULL DEFAULT ''",
    postgres: "control_release_state TEXT NOT NULL DEFAULT ''",
  },
  {
    table: 'agent_runs',
    column: 'control_release_attempt',
    sqlite: 'control_release_attempt INTEGER NOT NULL DEFAULT 0',
    postgres: 'control_release_attempt INTEGER NOT NULL DEFAULT 0',
  },
  {
    table: 'agent_runs',
    column: 'control_release_error',
    sqlite: "control_release_error TEXT NOT NULL DEFAULT ''",
    postgres: "control_release_error TEXT NOT NULL DEFAULT ''",
  },
  {
    table: 'agent_runs',
    column: 'control_release_status',
    sqlite: "control_release_status TEXT NOT NULL DEFAULT ''",
    postgres: "control_release_status TEXT NOT NULL DEFAULT ''",
  },
  {
    table: 'agent_runs',
    column: 'control_release_reason',
    sqlite: "control_release_reason TEXT NOT NULL DEFAULT ''",
    postgres: "control_release_reason TEXT NOT NULL DEFAULT ''",
  },
  {
    table: 'agent_runs',
    column: 'control_release_last_attempt_at',
    sqlite: 'control_release_last_attempt_at TEXT',
    postgres: 'control_release_last_attempt_at TEXT',
  },
  {
    table: 'agent_runs',
    column: 'control_release_next_attempt_at',
    sqlite: 'control_release_next_attempt_at TEXT',
    postgres: 'control_release_next_attempt_at TEXT',
  },
  {
    table: 'agent_runs',
    column: 'control_release_at',
    sqlite: 'control_release_at TEXT',
    postgres: 'control_release_at TEXT',
  },
  {
    table: 'agent_runs',
    column: 'cancel_requested',
    sqlite: 'cancel_requested INTEGER NOT NULL DEFAULT 0',
    postgres: 'cancel_requested INTEGER NOT NULL DEFAULT 0',
  },
  {
    table: 'agent_runs',
    column: 'cancel_reason',
    sqlite: "cancel_reason TEXT NOT NULL DEFAULT ''",
    postgres: "cancel_reason TEXT NOT NULL DEFAULT ''",
  },
  {
    table: 'agent_runs',
    column: 'cancel_requested_at',
    sqlite: 'cancel_requested_at TEXT',
    postgres: 'cancel_requested_at TEXT',
  },
];

const APPROVAL_COLUMNS: MigrationColumn[] = [
  {
    table: 'agent_approvals',
    column: 'credential',
    sqlite: "credential TEXT NOT NULL DEFAULT ''",
    postgres: "credential TEXT NOT NULL DEFAULT ''",
  },
  {
    table: 'agent_approvals',
    column: 'credential_expires_at',
    sqlite: 'credential_expires_at TEXT',
    postgres: 'credential_expires_at TEXT',
  },
  {
    table: 'agent_approvals',
    column: 'credential_updated_at',
    sqlite: 'credential_updated_at TEXT',
    postgres: 'credential_updated_at TEXT',
  },
  {
    table: 'agent_approvals',
    column: 'consumed_at',
    sqlite: 'consumed_at TEXT',
    postgres: 'consumed_at TEXT',
  },
];

const EVENT_COLUMNS: MigrationColumn[] = [
  {
    table: 'agent_run_events',
    column: 'event_id',
    sqlite: 'event_id TEXT',
    postgres: 'event_id TEXT',
  },
];

const STATEMENTS: string[] = [
  // Per-session latest restricted user delegation (opaque; never a public API
  // field and never logged). Keyed by Agent session so a restarted worker can
  // resume a session without the client re-sending the token.
  `CREATE TABLE IF NOT EXISTS agent_session_delegations (
  session_id  TEXT PRIMARY KEY,
  user_id     TEXT NOT NULL,
  delegation  TEXT NOT NULL,
  issued_at   TEXT NOT NULL,
  expires_at  TEXT NOT NULL,
  updated_at  TEXT NOT NULL
)`,
  `CREATE INDEX IF NOT EXISTS idx_agent_session_delegations_user
  ON agent_session_delegations (user_id, updated_at DESC)`,

  // Node migration / source metadata (schema_version, source, imported_at ...).
  `CREATE TABLE IF NOT EXISTS agent_meta (
  key        TEXT PRIMARY KEY,
  value      TEXT NOT NULL,
  updated_at TEXT NOT NULL
)`,

  // Worker event idempotency key: multiple NULLs are allowed in both dialects,
  // so only events that carry an event_id take part in the unique constraint.
  `CREATE UNIQUE INDEX IF NOT EXISTS idx_agent_run_events_run_event_id
  ON agent_run_events (run_id, event_id)`,

  `CREATE INDEX IF NOT EXISTS idx_agent_run_events_run_kind_seq
  ON agent_run_events (run_id, kind, seq)`,

  // Takeover / maintenance scans.
  `CREATE INDEX IF NOT EXISTS idx_agent_runs_control_state
  ON agent_runs (control_state, write_expires_at)`,
  `CREATE INDEX IF NOT EXISTS idx_agent_runs_control_release
  ON agent_runs (control_release_state, control_release_next_attempt_at)`,
  `CREATE INDEX IF NOT EXISTS idx_agent_runs_control_task
  ON agent_runs (control_task_id)`,
  `CREATE INDEX IF NOT EXISTS idx_agent_runs_cleanup
  ON agent_runs (user_id, cleanup_pending)`,

  // Cleanup keyset scan over soft-deleted sessions.
  `CREATE INDEX IF NOT EXISTS idx_agent_sessions_deleted
  ON agent_sessions (deleted_at, updated_at, id)`,

  // Approval binding / receipt lookups by owner and run.
  `CREATE INDEX IF NOT EXISTS idx_agent_approvals_owner_run
  ON agent_approvals (owner_user_id, run_id, requested_at)`,
  `CREATE INDEX IF NOT EXISTS idx_agent_receipts_owner_run
  ON agent_receipts (owner_user_id, run_id, created_at)`,
];

export const controlLeaseMigration: Migration = {
  version: '0002',
  name: 'control_lease_credentials_delegation',
  addColumns: {
    sqlite: [...RUN_COLUMNS, ...APPROVAL_COLUMNS, ...EVENT_COLUMNS],
    postgres: [...RUN_COLUMNS, ...APPROVAL_COLUMNS, ...EVENT_COLUMNS],
  },
  statements: { sqlite: STATEMENTS, postgres: STATEMENTS },
  data: async ({ tx, now }) => {
    await backfillLegacyControlState(tx, now);
  },
};
