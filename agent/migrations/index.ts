// Node-owned Agent database migrations.
//
// The baseline copies the 12 Agent-exclusive tables that were previously
// created by backend/migrations/00034_agent.sql .. 00038_agent.sql. The old Go
// migration files are never read at runtime. Migration 0002 adds the Node
// scheduling/lease/credential/delegation columns and tables and backfills the
// new control fields from the legacy event log so old rows keep their evidence.
import type { Dialect } from '../src/store/types.js';
import type { SqlTx } from '../src/store/sql.js';
import { baselineMigration } from './0001_baseline.js';
import { controlLeaseMigration } from './0002_control_lease_and_credentials.js';
import { reasoningLevelMigration } from './0003_reasoning_level.js';
import { skillVersionsMigration } from './0004_skill_versions.js';

/** One `ALTER TABLE ... ADD COLUMN` that is applied only when the column is missing. */
export interface MigrationColumn {
  table: string;
  column: string;
  /** Full column definition, e.g. `control_task_id TEXT NOT NULL DEFAULT ''`. */
  sqlite: string;
  /** Full column definition for PostgreSQL. */
  postgres: string;
}

export interface MigrationDataContext {
  tx: SqlTx;
  dialect: Dialect;
  now: () => Date;
}

export interface Migration {
  version: string;
  name: string;
  /** Applied before `statements`; safe to re-run on a legacy database without a ledger. */
  addColumns?: { sqlite: MigrationColumn[]; postgres: MigrationColumn[] };
  statements: { sqlite: string[]; postgres: string[] };
  /** Optional data backfill run inside the same migration transaction. */
  data?: (ctx: MigrationDataContext) => Promise<void>;
}

export const MIGRATIONS: readonly Migration[] = [
  baselineMigration,
  controlLeaseMigration,
  reasoningLevelMigration,
  skillVersionsMigration,
].sort((a, b) => a.version.localeCompare(b.version));

export const LATEST_SCHEMA_VERSION: string = MIGRATIONS[MIGRATIONS.length - 1]!.version;

export const AGENT_TABLES = [
  'agent_sessions',
  'agent_session_queues',
  'agent_messages',
  'agent_send_requests',
  'agent_runs',
  'agent_run_snapshots',
  'agent_run_events',
  'agent_run_checkpoints',
  'agent_approvals',
  'agent_approval_decisions',
  'agent_receipts',
  'agent_memories',
] as const;

export type AgentTable = (typeof AGENT_TABLES)[number];

/** Tables that Node added on top of the 12 Agent-exclusive tables. */
export const AGENT_NODE_TABLES = [
  'agent_schema_migrations',
  'agent_meta',
  'agent_session_delegations',
] as const;

export const AGENT_SCHEMA_MIGRATIONS_TABLE = 'agent_schema_migrations';
