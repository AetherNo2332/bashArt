/**
 * Migration data import / export / verification helpers for S0-S4 (B11).
 *
 * The dump contains exactly the 12 Agent-exclusive tables (plus their Node
 * columns when exported from a migrated database). `importAgentData` validates
 * column names against the target schema, inserts inside ONE transaction in
 * dependency order, derives legacy control fields from imported events when
 * needed, and verifies counts / PK sets / owner sets / per-run max seq / row
 * content against the dump. `mode: 'upsert'` supports incremental re-sync;
 * `mode: 'empty'` refuses a non-empty target.
 */
import { AGENT_TABLES, type AgentTable } from '../../migrations/index.js';
import { AgentStoreError } from './errors.js';
import { backfillLegacyControlState } from './backfill.js';
import { getAgentMeta, setAgentMeta } from './migrate.js';
import {
  listSchemaTables,
  tableColumns,
  toInt,
  toText,
  type SqlDb,
  type SqlParam,
} from './sql.js';
import { stamp } from './time.js';

export const AGENT_DATA_TABLES: readonly AgentTable[] = AGENT_TABLES;

export const TABLE_PRIMARY_KEYS: Record<AgentTable, readonly string[]> = {
  agent_sessions: ['id'],
  agent_session_queues: ['session_id'],
  agent_messages: ['id'],
  agent_send_requests: ['user_id', 'idempotency_key'],
  agent_runs: ['id'],
  agent_run_snapshots: ['run_id'],
  agent_run_events: ['run_id', 'seq'],
  agent_run_checkpoints: ['run_id'],
  agent_approvals: ['id'],
  agent_approval_decisions: ['approval_id'],
  agent_receipts: ['operation_key'],
  agent_memories: ['owner_user_id', 'scope_type', 'scope_id', 'namespace', 'key'],
};

const NUMERIC_COLUMNS: Partial<Record<AgentTable, readonly string[]>> = {
  agent_sessions: ['definition_version'],
  agent_session_queues: ['paused', 'revision'],
  agent_messages: ['budget_microcredits', 'revision', 'promoted'],
  agent_send_requests: ['revision'],
  agent_runs: [
    'budget_microcredits',
    'definition_version',
    'latest_seq',
    'event_count',
    'confirmed_seq',
    'cleanup_pending',
    'error_retryable',
    'control_fence',
    'control_epoch',
    'control_release_attempt',
    'cancel_requested',
  ],
  agent_run_events: ['seq'],
  agent_run_checkpoints: ['confirmed_seq'],
  agent_approvals: ['definition_version', 'tool_version'],
  agent_receipts: ['tool_version'],
  agent_memories: ['version'],
};

const OWNER_COLUMN: Partial<Record<AgentTable, string>> = {
  agent_sessions: 'user_id',
  agent_session_queues: 'user_id',
  agent_messages: 'user_id',
  agent_send_requests: 'user_id',
  agent_runs: 'user_id',
  agent_approvals: 'owner_user_id',
  agent_approval_decisions: 'owner_user_id',
  agent_receipts: 'owner_user_id',
  agent_memories: 'owner_user_id',
};

export type DumpRow = Record<string, unknown>;

export interface AgentDataDump {
  format: 'bashart-agent-data';
  version: 1;
  exportedAt: string;
  source: string;
  tables: Partial<Record<AgentTable, DumpRow[]>>;
}

export interface TableVerification {
  expectedCount: number;
  actualCount: number;
  pkMatch: boolean;
  contentMatch: boolean;
  ownerMatch: boolean;
  mismatchedRows: number;
}

export interface AgentDataVerification {
  ok: boolean;
  tables: Record<string, TableVerification>;
  maxSeq: Record<string, { expected: number; actual: number | null }>;
  mismatches: string[];
}

export interface ImportAgentDataOptions {
  /** `empty` (default) refuses a non-empty target; `upsert` merges by primary key. */
  mode?: 'empty' | 'upsert';
  /** Verify the imported data against the dump after commit. Default true. */
  verify?: boolean;
  /** Derive legacy control fields from imported events. Default true. */
  backfillLegacy?: boolean;
  now?: () => Date;
  source?: string;
}

export interface ImportAgentDataResult {
  imported: Record<string, number>;
  verified?: AgentDataVerification;
}

function numericSet(table: AgentTable): Set<string> {
  return new Set(NUMERIC_COLUMNS[table] ?? []);
}

function normalizeCell(table: AgentTable, column: string, value: unknown): unknown {
  if (value === null || value === undefined) return null;
  if (numericSet(table).has(column)) return toInt(value);
  return String(value);
}

function rowKey(table: AgentTable, row: DumpRow): string {
  const pk = TABLE_PRIMARY_KEYS[table];
  return JSON.stringify(pk.map((column) => normalizeCell(table, column, row[column])));
}

function projectRow(table: AgentTable, row: DumpRow, columns: readonly string[]): string {
  const projected: Record<string, unknown> = {};
  for (const column of [...columns].sort()) {
    projected[column] = normalizeCell(table, column, row[column]);
  }
  return JSON.stringify(projected);
}

function importScalar(value: unknown, table: string, column: string): SqlParam {
  if (value === null || value === undefined) return null;
  if (typeof value === 'boolean') return value ? 1 : 0;
  if (typeof value === 'number') {
    if (!Number.isFinite(value)) throw new AgentStoreError('invalid', `non-finite number in ${table}.${column}`);
    return value;
  }
  if (typeof value === 'string') return value;
  if (typeof value === 'bigint') return Number(value);
  throw new AgentStoreError('invalid', `unsupported value type in ${table}.${column}`);
}

function validateDump(dump: unknown): AgentDataDump {
  if (dump === null || typeof dump !== 'object' || Array.isArray(dump)) {
    throw new AgentStoreError('invalid', 'agent data dump must be an object');
  }
  const candidate = dump as Partial<AgentDataDump>;
  if (candidate.format !== 'bashart-agent-data' || candidate.version !== 1) {
    throw new AgentStoreError('invalid', 'unsupported agent data dump format/version');
  }
  if (candidate.tables === null || typeof candidate.tables !== 'object' || Array.isArray(candidate.tables)) {
    throw new AgentStoreError('invalid', 'agent data dump tables are missing');
  }
  const tables: Partial<Record<AgentTable, DumpRow[]>> = {};
  for (const table of AGENT_DATA_TABLES) {
    const rows = candidate.tables[table];
    if (rows === undefined) {
      tables[table] = [];
      continue;
    }
    if (!Array.isArray(rows)) throw new AgentStoreError('invalid', `dump table ${table} must be an array`);
    for (const row of rows) {
      if (row === null || typeof row !== 'object' || Array.isArray(row)) {
        throw new AgentStoreError('invalid', `dump row in ${table} must be an object`);
      }
    }
    tables[table] = rows as DumpRow[];
  }
  return {
    format: 'bashart-agent-data',
    version: 1,
    exportedAt: typeof candidate.exportedAt === 'string' ? candidate.exportedAt : '',
    source: typeof candidate.source === 'string' ? candidate.source : 'unknown',
    tables,
  };
}

/** Export all 12 Agent tables ordered by their primary keys. */
export async function exportAgentData(
  db: SqlDb,
  options: { now?: () => Date; source?: string } = {},
): Promise<AgentDataDump> {
  const tables: Partial<Record<AgentTable, DumpRow[]>> = {};
  for (const table of AGENT_DATA_TABLES) {
    const order = TABLE_PRIMARY_KEYS[table].map((column) => `${column} ASC`).join(', ');
    const rows = await db.query<Record<string, unknown>>(`SELECT * FROM ${table} ORDER BY ${order}`);
    tables[table] = rows.map((row) => ({ ...row }));
  }
  return {
    format: 'bashart-agent-data',
    version: 1,
    exportedAt: stamp((options.now ?? (() => new Date()))()),
    source: options.source ?? 'node',
    tables,
  };
}

function collectColumns(rows: readonly DumpRow[]): string[] {
  const columns = new Set<string>();
  for (const row of rows) {
    for (const key of Object.keys(row)) columns.add(key);
  }
  return [...columns].sort();
}

/**
 * Compare target database contents with a dump: row counts, primary-key sets,
 * owner sets, per-run max event seq and row content for the dump's columns.
 */
export async function verifyAgentData(db: SqlDb, rawDump: unknown): Promise<AgentDataVerification> {
  const dump = validateDump(rawDump);
  const mismatches: string[] = [];
  const tables: Record<string, TableVerification> = {};
  for (const table of AGENT_DATA_TABLES) {
    const expectedRows = dump.tables[table] ?? [];
    const actualRows = (await db.query<Record<string, unknown>>(`SELECT * FROM ${table}`)).map(
      (row) => ({ ...row }) as DumpRow,
    );
    const expectedCount = expectedRows.length;
    const actualCount = actualRows.length;
    const columns = collectColumns(expectedRows);
    const expectedByKey = new Map<string, DumpRow>();
    for (const row of expectedRows) expectedByKey.set(rowKey(table, row), row);
    const actualByKey = new Map<string, DumpRow>();
    for (const row of actualRows) actualByKey.set(rowKey(table, row), row);
    const pkMatch =
      expectedByKey.size === expectedCount &&
      actualByKey.size === actualCount &&
      expectedByKey.size === actualByKey.size &&
      [...expectedByKey.keys()].every((key) => actualByKey.has(key));
    let mismatchedRows = 0;
    for (const [key, expectedRow] of expectedByKey) {
      const actualRow = actualByKey.get(key);
      if (!actualRow || projectRow(table, expectedRow, columns) !== projectRow(table, actualRow, columns)) {
        mismatchedRows += 1;
      }
    }
    const contentMatch = mismatchedRows === 0;
    let ownerMatch = true;
    const ownerColumn = OWNER_COLUMN[table];
    if (ownerColumn) {
      const expectedOwners = new Set(expectedRows.map((row) => String(row[ownerColumn] ?? '')));
      const actualOwners = new Set(actualRows.map((row) => String(row[ownerColumn] ?? '')));
      ownerMatch =
        expectedOwners.size === actualOwners.size && [...expectedOwners].every((owner) => actualOwners.has(owner));
    }
    tables[table] = { expectedCount, actualCount, pkMatch, contentMatch, ownerMatch, mismatchedRows };
    if (expectedCount !== actualCount) mismatches.push(`${table}: expected ${expectedCount} rows, found ${actualCount}`);
    if (!pkMatch) mismatches.push(`${table}: primary-key set differs`);
    if (!contentMatch) mismatches.push(`${table}: ${mismatchedRows} row(s) differ`);
    if (!ownerMatch) mismatches.push(`${table}: owner set differs`);
  }

  const maxSeq: Record<string, { expected: number; actual: number | null }> = {};
  const expectedSeq = new Map<string, number>();
  for (const row of dump.tables['agent_run_events'] ?? []) {
    const runId = String(row['run_id'] ?? '');
    const seq = toInt(row['seq']);
    expectedSeq.set(runId, Math.max(expectedSeq.get(runId) ?? 0, seq));
  }
  const actualSeqRows = await db.query<{ run_id: string; max_seq: number | string | null }>(
    `SELECT run_id, MAX(seq) AS max_seq FROM agent_run_events GROUP BY run_id`,
  );
  const actualSeq = new Map<string, number>();
  for (const row of actualSeqRows) actualSeq.set(toText(row.run_id), toInt(row.max_seq));
  const runIds = new Set<string>([...expectedSeq.keys(), ...actualSeq.keys()]);
  for (const runId of [...runIds].sort()) {
    const expected = expectedSeq.get(runId) ?? 0;
    const actual = actualSeq.has(runId) ? (actualSeq.get(runId) ?? 0) : null;
    maxSeq[runId] = { expected, actual };
    if ((actual ?? 0) !== expected) mismatches.push(`run ${runId}: max event seq expected ${expected}, found ${actual}`);
  }

  return { ok: mismatches.length === 0, tables, maxSeq, mismatches };
}

/**
 * Import a dump into a migrated Agent database. Inserts all 12 tables in one
 * transaction (sessions -> queues -> messages -> send requests -> runs ->
 * snapshots -> events -> checkpoints -> approvals -> decisions -> receipts ->
 * memories), then optionally backfills legacy control fields and verifies.
 */
export async function importAgentData(
  db: SqlDb,
  rawDump: unknown,
  options: ImportAgentDataOptions = {},
): Promise<ImportAgentDataResult> {
  const dump = validateDump(rawDump);
  const mode = options.mode ?? 'empty';
  if (mode !== 'empty' && mode !== 'upsert') throw new AgentStoreError('invalid', 'unsupported import mode');
  const now = options.now ?? (() => new Date());
  const existingTables = await listSchemaTables(db);
  if (!existingTables.includes('agent_meta') || !existingTables.includes('agent_schema_migrations')) {
    throw new AgentStoreError('invalid', 'target database is not migrated; run the Node migration CLI first');
  }
  for (const table of AGENT_DATA_TABLES) {
    if (!existingTables.includes(table)) {
      throw new AgentStoreError('invalid', `target database is missing table ${table}`);
    }
  }

  // Validate columns and upsert PK completeness before writing anything.
  const targetColumns = new Map<AgentTable, Set<string>>();
  for (const table of AGENT_DATA_TABLES) {
    const columns = new Set(await tableColumns(db, db.dialect, table));
    targetColumns.set(table, columns);
    const rows = dump.tables[table] ?? [];
    for (const row of rows) {
      for (const column of Object.keys(row)) {
        if (!columns.has(column)) {
          throw new AgentStoreError('invalid', `dump column ${table}.${column} does not exist in the target schema`);
        }
      }
      if (mode === 'upsert') {
        for (const pk of TABLE_PRIMARY_KEYS[table]) {
          if (!(pk in row)) {
            throw new AgentStoreError('invalid', `upsert dump row in ${table} is missing primary key ${pk}`);
          }
        }
      }
    }
  }

  if (mode === 'empty') {
    for (const table of AGENT_DATA_TABLES) {
      const rows = await db.query<{ n: number | string }>(`SELECT COUNT(*) AS n FROM ${table}`);
      if (toInt(rows[0]?.n) > 0) {
        throw new AgentStoreError('conflict', `target table ${table} is not empty; use upsert or an empty target`);
      }
    }
  }

  const imported: Record<string, number> = {};
  await db.transaction(async (tx) => {
    for (const table of AGENT_DATA_TABLES) {
      const rows = dump.tables[table] ?? [];
      let count = 0;
      const pk = TABLE_PRIMARY_KEYS[table];
      for (const row of rows) {
        const columns = Object.keys(row).filter((column) => targetColumns.get(table)!.has(column));
        if (columns.length === 0) continue;
        const values = columns.map((column) => importScalar(row[column], table, column));
        const placeholders = columns.map(() => '?').join(', ');
        let sql = `INSERT INTO ${table} (${columns.join(', ')}) VALUES (${placeholders})`;
        if (mode === 'upsert') {
          const updates = columns.filter((column) => !pk.includes(column));
          sql +=
            updates.length > 0
              ? ` ON CONFLICT (${pk.join(', ')}) DO UPDATE SET ${updates.map((column) => `${column}=excluded.${column}`).join(', ')}`
              : ` ON CONFLICT (${pk.join(', ')}) DO NOTHING`;
        }
        await tx.run(sql, values);
        count += 1;
      }
      imported[table] = count;
    }
    if (options.backfillLegacy !== false) {
      await backfillLegacyControlState(tx, now);
    }
    const nowDate = now();
    await setAgentMeta(tx, 'imported_at', stamp(nowDate), nowDate);
    await setAgentMeta(tx, 'imported_from', dump.source, nowDate);
    await setAgentMeta(tx, 'imported_format', `${dump.format}:v${dump.version}`, nowDate);
    await setAgentMeta(tx, 'imported_by', options.source ?? 'node', nowDate);
  });

  let verified: AgentDataVerification | undefined;
  if (options.verify !== false) {
    verified = await verifyAgentData(db, dump);
  }
  return verified === undefined ? { imported } : { imported, verified };
}

/** Read back the recorded import metadata (for migration reports). */
export async function getImportMetadata(db: SqlDb): Promise<Record<string, string | null>> {
  const keys = ['imported_at', 'imported_from', 'imported_format', 'imported_by', 'schema_version', 'schema_source'];
  const out: Record<string, string | null> = {};
  for (const key of keys) {
    out[key] = await getAgentMeta(db, key);
  }
  return out;
}

/** Convenience aliases for the B11 migration tooling vocabulary. */
export const migrateImport = importAgentData;
export const migrateExport = exportAgentData;
