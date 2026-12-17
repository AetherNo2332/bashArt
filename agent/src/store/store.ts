/**
 * AgentStore: the public composition of the Node-owned Agent storage layer.
 * It is self-contained (no imports from management/HTTP/worker modules) and is
 * intended to be shared by B07 (management facades/SSE), B08 (scheduler,
 * takeover, leases, maintenance) and B09 (memory).
 */
import { AgentStoreError } from './errors.js';
import { parseClockSkewMsEnv } from '../auth/tokens.js';
import { createContext, type StoreContext, type StoreDeps } from './core.js';
import { ApprovalsStore } from './approvals.js';
import { CleanupStore } from './cleanup.js';
import { DelegationsStore } from './delegations.js';
import { LeasesStore } from './leases.js';
import { MaintenanceStore } from './maintenance.js';
import { MemoriesStore } from './memories.js';
import { ReceiptsStore } from './receipts.js';
import { RunsStore } from './runs.js';
import { SessionsStore } from './sessions.js';
import { assertSchemaCurrent, schemaStatus } from './migrate.js';
import {
  createPgDb,
  createSqliteDb,
  listSchemaTables,
  validateSchemaName,
  type SqlDb,
} from './sql.js';
import type { OwnerGate, RunOccupancy } from './types.js';

export interface CreateAgentStoreOptions {
  /** Fail if the schema ledger is missing/outdated/checksum-drifted. Default true. */
  checkSchema?: boolean;
  /** Fail if the database/schema contains tables outside the `agent_*` namespace. Default true. */
  checkDedicated?: boolean;
}

/**
 * Reject a database that is not exclusively ours: an Agent SQLite file or
 * PostgreSQL schema must contain only `agent_*` tables (SQLite's `sqlite_*`
 * internals are ignored). This prevents pointing the runtime at the platform
 * database by mistake.
 */
export async function assertDedicatedAgentDatabase(db: SqlDb): Promise<void> {
  const tables = await listSchemaTables(db);
  const foreign = tables.filter((table) => !table.startsWith('agent_'));
  if (foreign.length > 0) {
    throw new AgentStoreError(
      'invalid',
      `Agent database contains non-agent tables (${foreign.slice(0, 3).join(', ')}${foreign.length > 3 ? ', ...' : ''}); use a dedicated Agent schema/file`,
    );
  }
  if (!tables.includes('agent_schema_migrations')) {
    throw new AgentStoreError('invalid', 'agent schema is not migrated; run the migration CLI first');
  }
}

export class AgentStore {
  readonly db: SqlDb;
  readonly ctx: StoreContext;
  readonly sessions: SessionsStore;
  readonly runs: RunsStore;
  readonly leases: LeasesStore;
  readonly approvals: ApprovalsStore;
  readonly receipts: ReceiptsStore;
  readonly memories: MemoriesStore;
  readonly delegations: DelegationsStore;
  readonly cleanup: CleanupStore;
  readonly maintenance: MaintenanceStore;

  constructor(deps: StoreDeps) {
    this.ctx = createContext(deps);
    this.db = deps.db;
    this.sessions = new SessionsStore(this.ctx);
    this.runs = new RunsStore(this.ctx);
    this.leases = new LeasesStore(this.ctx);
    this.approvals = new ApprovalsStore(this.ctx);
    this.receipts = new ReceiptsStore(this.ctx);
    this.memories = new MemoriesStore(this.ctx);
    this.delegations = new DelegationsStore(this.ctx);
    this.cleanup = new CleanupStore(this.ctx);
    this.maintenance = new MaintenanceStore(this.ctx);
  }

  async schemaStatus() {
    return schemaStatus(this.db);
  }

  async close(): Promise<void> {
    await this.db.close();
  }
}

/**
 * Construct the store and (by default) verify that the target is a migrated,
 * dedicated Agent database. `ownerGate` and `runOccupancy` are required
 * dependencies; there is no implicit "active owner" default.
 */
export async function createAgentStore(
  deps: StoreDeps,
  options: CreateAgentStoreOptions = {},
): Promise<AgentStore> {
  if (options.checkDedicated !== false) {
    await assertDedicatedAgentDatabase(deps.db);
  }
  if (options.checkSchema !== false) {
    await assertSchemaCurrent(deps.db);
  }
  return new AgentStore(deps);
}

export interface AgentStoreEnvOptions {
  ownerGate: OwnerGate;
  runOccupancy: RunOccupancy;
  now?: () => Date;
  newId?: () => string;
  leaseSkewMs?: number;
  checkSchema?: boolean;
  checkDedicated?: boolean;
}

/**
 * Build the runtime store from environment variables:
 *  - `BASHART_AGENT_DB_URL` (PostgreSQL runtime role) or
 *    `BASHART_AGENT_SQLITE_PATH` (Agent-dedicated SQLite file), exactly one;
 *  - `BASHART_AGENT_DB_SCHEMA` (default `agent`) for PostgreSQL;
 *  - `BASHART_AGENT_CLOCK_SKEW_MS` (default 5000) for the local write deadline.
 *
 * Migration credentials (`BASHART_AGENT_MIGRATION_DB_URL`,
 * `BASHART_AGENT_MIGRATION_SQLITE_PATH`) are NEVER read here.
 */
export async function createAgentStoreFromEnv(
  env: Record<string, string | undefined>,
  options: AgentStoreEnvOptions,
): Promise<AgentStore> {
  if (typeof options.ownerGate !== 'function' || typeof options.runOccupancy !== 'function') {
    throw new AgentStoreError('invalid', 'createAgentStoreFromEnv requires ownerGate and runOccupancy');
  }
  const pgUrl = (env.BASHART_AGENT_DB_URL ?? '').trim();
  const sqlitePath = (env.BASHART_AGENT_SQLITE_PATH ?? '').trim();
  if (pgUrl !== '' && sqlitePath !== '') {
    throw new AgentStoreError(
      'invalid',
      'set exactly one of BASHART_AGENT_DB_URL (PostgreSQL) or BASHART_AGENT_SQLITE_PATH (SQLite)',
    );
  }
  let db: SqlDb;
  if (pgUrl !== '') {
    const schema = validateSchemaName((env.BASHART_AGENT_DB_SCHEMA ?? 'agent').trim() || 'agent');
    db = createPgDb({ connectionString: pgUrl, schema });
  } else if (sqlitePath !== '') {
    db = createSqliteDb(sqlitePath);
  } else {
    const migrationOnly = (env.BASHART_AGENT_MIGRATION_DB_URL ?? '').trim() !== '' ||
      (env.BASHART_AGENT_MIGRATION_SQLITE_PATH ?? '').trim() !== '';
    throw new AgentStoreError(
      'invalid',
      migrationOnly
        ? 'runtime DB is not configured: set BASHART_AGENT_DB_URL or BASHART_AGENT_SQLITE_PATH (migration credentials are never used at runtime)'
        : 'runtime DB is not configured: set BASHART_AGENT_DB_URL or BASHART_AGENT_SQLITE_PATH',
    );
  }
  let leaseSkewMs = options.leaseSkewMs;
  if (leaseSkewMs === undefined) {
    try {
      leaseSkewMs = parseClockSkewMsEnv(env.BASHART_AGENT_CLOCK_SKEW_MS);
    } catch (error) {
      await db.close();
      const message = error instanceof Error ? error.message : 'BASHART_AGENT_CLOCK_SKEW_MS must be a non-negative integer';
      throw new AgentStoreError('invalid', message);
    }
  }
  try {
    return await createAgentStore(
      {
        db,
        ownerGate: options.ownerGate,
        runOccupancy: options.runOccupancy,
        now: options.now,
        newId: options.newId,
        leaseSkewMs,
      },
      { checkSchema: options.checkSchema, checkDedicated: options.checkDedicated },
    );
  } catch (error) {
    await db.close().catch(() => undefined);
    throw error;
  }
}

export type { SqlDb };
