/**
 * Node-owned Agent schema migration runner and version ledger.
 *
 * - `applyMigrations` creates the ledger table, applies pending migrations in
 *   version order inside one transaction each, and is idempotent on repeat.
 * - `schemaStatus` reports applied/pending versions and checksum drift.
 * - `assertSchemaCurrent` is the runtime fail-fast check.
 *
 * PostgreSQL schema creation is attempted only when the migration role lacks
 * the schema already; the runtime role never runs migrations.
 */
import { createHash } from 'node:crypto';
import { LATEST_SCHEMA_VERSION, MIGRATIONS, type Migration } from '../../migrations/index.js';
import { AgentStoreError } from './errors.js';
import {
  columnExists,
  listSchemaTables,
  quoteIdent,
  toText,
  type SqlDb,
  type SqlTx,
} from './sql.js';
import { stamp } from './time.js';

export const MIGRATION_LEDGER_TABLE = 'agent_schema_migrations';
export const AGENT_META_TABLE = 'agent_meta';

const LEDGER_DDL = `CREATE TABLE IF NOT EXISTS agent_schema_migrations (
  version    TEXT PRIMARY KEY,
  name       TEXT NOT NULL,
  checksum   TEXT NOT NULL,
  applied_at TEXT NOT NULL,
  source     TEXT NOT NULL DEFAULT 'node'
)`;

export interface MigrationRow {
  version: string;
  name: string;
  checksum: string;
  appliedAt: string;
  source: string;
}

export interface ApplyMigrationsOptions {
  migrations?: readonly Migration[];
  now?: () => Date;
  source?: string;
  /** PostgreSQL: create the Agent schema when the migration role is allowed to. Default true. */
  ensureSchema?: boolean;
}

export interface ApplyMigrationsResult {
  applied: string[];
  skipped: string[];
  currentVersion: string | null;
}

export interface SchemaStatus {
  currentVersion: string | null;
  latestVersion: string;
  applied: MigrationRow[];
  pending: string[];
  checksumMismatches: string[];
}

export function migrationChecksum(migration: Migration): string {
  const canonical = JSON.stringify({
    version: migration.version,
    name: migration.name,
    addColumns: migration.addColumns ?? null,
    statements: migration.statements,
  });
  return createHash('sha256').update(canonical).digest('hex');
}

async function ensureLedger(db: SqlDb, ensureSchema: boolean): Promise<void> {
  if (db.dialect === 'postgres' && ensureSchema) {
    const schema = db.schema ?? 'agent';
    const rows = await db.query<{ present: number }>(
      `SELECT 1 AS present FROM information_schema.schemata WHERE schema_name = ?`,
      [schema],
    );
    if (rows.length === 0) {
      await db.run(`CREATE SCHEMA ${quoteIdent(schema)}`);
    }
  }
  await db.run(LEDGER_DDL);
}

async function readLedger(db: SqlDb | SqlTx): Promise<MigrationRow[]> {
  const rows = await db.query<Record<string, unknown>>(
    `SELECT version, name, checksum, applied_at, source FROM agent_schema_migrations ORDER BY version ASC`,
  );
  return rows.map((row) => ({
    version: toText(row['version']),
    name: toText(row['name']),
    checksum: toText(row['checksum']),
    appliedAt: toText(row['applied_at']),
    source: toText(row['source']),
  }));
}

export async function setAgentMeta(db: SqlDb | SqlTx, key: string, value: string, now: Date): Promise<void> {
  await db.run(
    `INSERT INTO agent_meta (key, value, updated_at) VALUES (?,?,?)
     ON CONFLICT (key) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`,
    [key, value, stamp(now)],
  );
}

export async function getAgentMeta(db: SqlDb | SqlTx, key: string): Promise<string | null> {
  const rows = await db.query<{ value: string }>(`SELECT value FROM agent_meta WHERE key=?`, [key]);
  return rows.length === 0 ? null : toText(rows[0]!.value);
}

/**
 * Apply pending migrations. Repeating `up` is a no-op once the ledger records
 * the version. A ledger row whose checksum no longer matches the code fails
 * closed (never silently re-run or ignore drift).
 */
export async function applyMigrations(
  db: SqlDb,
  options: ApplyMigrationsOptions = {},
): Promise<ApplyMigrationsResult> {
  const migrations = options.migrations ?? MIGRATIONS;
  const now = options.now ?? (() => new Date());
  const source = options.source ?? 'node';
  await ensureLedger(db, options.ensureSchema !== false);
  const ledger = await readLedger(db);
  const appliedByVersion = new Map(ledger.map((row) => [row.version, row] as const));
  const applied: string[] = [];
  const skipped: string[] = [];

  for (const migration of migrations) {
    const checksum = migrationChecksum(migration);
    const existing = appliedByVersion.get(migration.version);
    if (existing) {
      if (existing.checksum !== checksum) {
        throw new AgentStoreError(
          'invalid',
          `migration ${migration.version} checksum mismatch: applied schema differs from the migration code`,
        );
      }
      skipped.push(migration.version);
      continue;
    }
    await db.transaction(async (tx) => {
      // Add columns only when missing, so a legacy database without a ledger
      // (or a partially applied one) upgrades without losing rows.
      const columns = migration.addColumns?.[db.dialect] ?? [];
      for (const column of columns) {
        const exists = await columnExists(tx, db.dialect, column.table, column.column);
        if (exists) continue;
        const definition = db.dialect === 'sqlite' ? column.sqlite : column.postgres;
        await tx.run(`ALTER TABLE ${column.table} ADD COLUMN ${definition}`);
      }
      for (const statement of migration.statements[db.dialect]) {
        await tx.run(statement);
      }
      if (migration.data) {
        await migration.data({ tx, dialect: db.dialect, now });
      }
      await tx.run(
        `INSERT INTO agent_schema_migrations (version, name, checksum, applied_at, source)
         VALUES (?,?,?,?,?)`,
        [migration.version, migration.name, checksum, stamp(now()), source],
      );
    });
    applied.push(migration.version);
    appliedByVersion.set(migration.version, {
      version: migration.version,
      name: migration.name,
      checksum,
      appliedAt: stamp(now()),
      source,
    });
  }

  const versions = [...appliedByVersion.keys()].sort((a, b) => a.localeCompare(b));
  const currentVersion = versions.length === 0 ? null : versions[versions.length - 1]!;
  const tables = await listSchemaTables(db);
  if (tables.includes(AGENT_META_TABLE)) {
    await setAgentMeta(db, 'schema_version', currentVersion ?? '', now());
    await setAgentMeta(db, 'schema_source', source, now());
    await setAgentMeta(db, 'schema_updated_at', stamp(now()), now());
  }
  return { applied, skipped, currentVersion };
}

export async function schemaStatus(
  db: SqlDb,
  options: { migrations?: readonly Migration[] } = {},
): Promise<SchemaStatus> {
  const migrations = options.migrations ?? MIGRATIONS;
  const tables = await listSchemaTables(db);
  const ledger = tables.includes(MIGRATION_LEDGER_TABLE) ? await readLedger(db) : [];
  const appliedByVersion = new Map(ledger.map((row) => [row.version, row] as const));
  const pending: string[] = [];
  const checksumMismatches: string[] = [];
  for (const migration of migrations) {
    const existing = appliedByVersion.get(migration.version);
    if (!existing) {
      pending.push(migration.version);
      continue;
    }
    if (existing.checksum !== migrationChecksum(migration)) {
      checksumMismatches.push(migration.version);
    }
  }
  const versions = ledger.map((row) => row.version).sort((a, b) => a.localeCompare(b));
  return {
    currentVersion: versions.length === 0 ? null : versions[versions.length - 1]!,
    latestVersion: migrations.length === 0 ? '' : migrations[migrations.length - 1]!.version,
    applied: ledger,
    pending,
    checksumMismatches,
  };
}

/**
 * Runtime fail-fast check: the ledger must exist, no migration may be pending,
 * and no applied checksum may drift. Throws `invalid` otherwise.
 */
export async function assertSchemaCurrent(
  db: SqlDb,
  options: { migrations?: readonly Migration[] } = {},
): Promise<SchemaStatus> {
  const status = await schemaStatus(db, options);
  if (status.currentVersion === null) {
    throw new AgentStoreError(
      'invalid',
      'agent schema is not migrated; run the migration CLI with migration credentials first',
    );
  }
  if (status.pending.length > 0) {
    throw new AgentStoreError(
      'invalid',
      `agent schema is outdated (pending migrations: ${status.pending.join(', ')}); run the migration CLI`,
    );
  }
  if (status.checksumMismatches.length > 0) {
    throw new AgentStoreError(
      'invalid',
      `agent migration checksum drift: ${status.checksumMismatches.join(', ')}`,
    );
  }
  return status;
}

export { LATEST_SCHEMA_VERSION };
