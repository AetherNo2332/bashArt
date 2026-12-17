/**
 * Thin SQL adapters for the two supported Agent databases.
 *
 * - SQLite: Node's built-in `node:sqlite` (`DatabaseSync`). One connection per
 *   store; every statement and transaction is serialised through a promise
 *   mutex, and transactions use `BEGIN IMMEDIATE` so two processes sharing the
 *   Agent file cannot both enter a write transaction.
 * - PostgreSQL: `pg` Pool. Transactions pin one client; row locks use
 *   `SELECT ... FOR UPDATE` in the operation modules. Every pooled connection
 *   gets `search_path = <agent schema>` only, so runtime SQL cannot reach
 *   platform tables by accident.
 *
 * Both adapters accept `?` placeholders in store SQL; the PG adapter rebinds
 * them to `$1..$n`. Parameters are always bound, never interpolated.
 */
import { mkdirSync } from 'node:fs';
import { dirname } from 'node:path';
import { DatabaseSync } from 'node:sqlite';
import { Pool, type PoolClient } from 'pg';
import type { Dialect } from './types.js';
import { AgentStoreError, databaseError, isUniqueViolation } from './errors.js';

export type SqlParam = string | number | boolean | null | undefined;
export type SqlValue = string | number | null;

export interface SqlRunResult {
  changes: number;
}

export interface SqlTx {
  query<T = Record<string, unknown>>(sql: string, params?: readonly SqlParam[]): Promise<T[]>;
  run(sql: string, params?: readonly SqlParam[]): Promise<SqlRunResult>;
}

export interface SqlDb extends SqlTx {
  readonly dialect: Dialect;
  /** PostgreSQL schema used by this connection; null for SQLite. */
  readonly schema: string | null;
  transaction<T>(fn: (tx: SqlTx) => Promise<T>): Promise<T>;
  close(): Promise<void>;
}

/** Convert `?` placeholders to `$1..$n` for PostgreSQL, ignoring quoted text. */
export function rebind(sql: string, dialect: Dialect): string {
  if (dialect === 'sqlite') return sql;
  let out = '';
  let index = 0;
  let inSingle = false;
  let inDouble = false;
  for (let i = 0; i < sql.length; i += 1) {
    const ch = sql[i]!;
    if (ch === "'" && !inDouble) {
      out += ch;
      if (inSingle && sql[i + 1] === "'") {
        out += "'";
        i += 1;
      } else {
        inSingle = !inSingle;
      }
      continue;
    }
    if (ch === '"' && !inSingle) {
      out += ch;
      if (inDouble && sql[i + 1] === '"') {
        out += '"';
        i += 1;
      } else {
        inDouble = !inDouble;
      }
      continue;
    }
    if (ch === '?' && !inSingle && !inDouble) {
      index += 1;
      out += `$${index}`;
      continue;
    }
    out += ch;
  }
  return out;
}

export function normalizeParams(params?: readonly SqlParam[]): SqlValue[] {
  if (!params) return [];
  return params.map((value) => {
    if (value === undefined || value === null) return null;
    if (typeof value === 'boolean') return value ? 1 : 0;
    return value;
  });
}

// ---------------------------------------------------------------------------
// Row value coercion (SQLite returns numbers; PG returns BIGINT as strings)
// ---------------------------------------------------------------------------

export function toInt(value: unknown): number {
  if (typeof value === 'number') return Number.isFinite(value) ? value : 0;
  if (typeof value === 'bigint') return Number(value);
  if (typeof value === 'string' && value.trim() !== '') {
    const parsed = Number(value);
    return Number.isFinite(parsed) ? parsed : 0;
  }
  return 0;
}

export function toText(value: unknown): string {
  return value === null || value === undefined ? '' : String(value);
}

export function toNullableText(value: unknown): string | null {
  if (value === null || value === undefined || value === '') return null;
  return String(value);
}

export function toBool(value: unknown): boolean {
  return toInt(value) !== 0;
}

// ---------------------------------------------------------------------------
// SQLite adapter
// ---------------------------------------------------------------------------

export interface SqliteOptions {
  /** Agent-dedicated SQLite file, or `:memory:` for unit tests. */
  path: string;
  busyTimeoutMs?: number;
}

class SqliteDb implements SqlDb {
  readonly dialect = 'sqlite' as const;
  readonly schema = null;
  private readonly db: DatabaseSync;
  private lock: Promise<void> = Promise.resolve();
  private closed = false;

  constructor(options: SqliteOptions) {
    const path = options.path;
    if (!path) throw new AgentStoreError('invalid', 'SQLite path is required');
    if (path !== ':memory:') {
      mkdirSync(dirname(path), { recursive: true });
    }
    this.db = new DatabaseSync(path);
    this.db.exec(`PRAGMA busy_timeout = ${Math.max(1, Math.trunc(options.busyTimeoutMs ?? 5000))}`);
    if (path !== ':memory:') {
      // WAL lets a reader and a writer coexist; BEGIN IMMEDIATE still serialises writers.
      try {
        this.db.exec('PRAGMA journal_mode = WAL');
      } catch {
        // A read-only or unusual filesystem may refuse WAL; the busy timeout still applies.
      }
      this.db.exec('PRAGMA synchronous = NORMAL');
    }
    this.db.exec('PRAGMA foreign_keys = ON');
  }

  private async withLock<T>(fn: () => Promise<T> | T): Promise<T> {
    const previous = this.lock;
    let release!: () => void;
    this.lock = new Promise<void>((resolve) => {
      release = resolve;
    });
    await previous;
    try {
      return await fn();
    } finally {
      release();
    }
  }

  async query<T = Record<string, unknown>>(sql: string, params?: readonly SqlParam[]): Promise<T[]> {
    return this.withLock(() => {
      try {
        const statement = this.db.prepare(sql);
        return statement.all(...normalizeParams(params)) as T[];
      } catch (error) {
        throw databaseError(error);
      }
    });
  }

  async run(sql: string, params?: readonly SqlParam[]): Promise<SqlRunResult> {
    return this.withLock(() => {
      try {
        const statement = this.db.prepare(sql);
        const result = statement.run(...normalizeParams(params));
        return { changes: Number(result.changes) };
      } catch (error) {
        throw databaseError(error);
      }
    });
  }

  async transaction<T>(fn: (tx: SqlTx) => Promise<T>): Promise<T> {
    return this.withLock(async () => {
      try {
        this.db.exec('BEGIN IMMEDIATE');
        const tx: SqlTx = {
          query: async <R = Record<string, unknown>>(sql: string, params?: readonly SqlParam[]): Promise<R[]> => {
            try {
              return this.db.prepare(sql).all(...normalizeParams(params)) as R[];
            } catch (error) {
              throw databaseError(error);
            }
          },
          run: async (sql: string, params?: readonly SqlParam[]): Promise<SqlRunResult> => {
            try {
              const result = this.db.prepare(sql).run(...normalizeParams(params));
              return { changes: Number(result.changes) };
            } catch (error) {
              throw databaseError(error);
            }
          },
        };
        let result: T;
        try {
          result = await fn(tx);
        } catch (error) {
          try {
            this.db.exec('ROLLBACK');
          } catch {
            // The original failure is the one worth reporting.
          }
          throw error;
        }
        this.db.exec('COMMIT');
        return result;
      } catch (error) {
        if (error instanceof AgentStoreError) throw error;
        throw databaseError(error);
      }
    });
  }

  async close(): Promise<void> {
    if (this.closed) return;
    this.closed = true;
    await this.withLock(() => {
      this.db.close();
    });
  }
}

export function createSqliteDb(options: string | SqliteOptions): SqlDb {
  return new SqliteDb(typeof options === 'string' ? { path: options } : options);
}

// ---------------------------------------------------------------------------
// PostgreSQL adapter
// ---------------------------------------------------------------------------

const SCHEMA_PATTERN = /^[a-z_][a-z0-9_]*$/;

export function validateSchemaName(schema: string): string {
  if (!SCHEMA_PATTERN.test(schema)) {
    throw new AgentStoreError('invalid', 'PostgreSQL schema name must match ^[a-z_][a-z0-9_]*$');
  }
  return schema;
}

export interface PgOptions {
  /** Runtime role DSN (`BASHART_AGENT_DB_URL`) or migration role DSN for the CLI. */
  connectionString: string;
  /** Dedicated Agent schema; default `agent`. */
  schema?: string;
  max?: number;
  connectionTimeoutMillis?: number;
}

class PgDb implements SqlDb {
  readonly dialect = 'postgres' as const;
  readonly schema: string;
  private readonly pool: Pool;
  private closed = false;

  constructor(options: PgOptions) {
    if (!options.connectionString || options.connectionString.trim() === '') {
      throw new AgentStoreError('invalid', 'PostgreSQL connection string is required');
    }
    this.schema = validateSchemaName(options.schema ?? 'agent');
    this.pool = new Pool({
      connectionString: options.connectionString,
      max: options.max ?? 10,
      connectionTimeoutMillis: options.connectionTimeoutMillis ?? 10_000,
      // Only the Agent schema is on the search path; platform tables in public
      // (or any other schema) are not addressable by unqualified SQL.
      options: `-c search_path=${this.schema}`,
      application_name: 'bashart-agent-store',
    });
    // An idle client error must not crash the process. Details are intentionally
    // not logged here (they can contain connection metadata).
    this.pool.on('error', () => undefined);
  }

  async query<T = Record<string, unknown>>(sql: string, params?: readonly SqlParam[]): Promise<T[]> {
    try {
      const result = await this.pool.query(rebind(sql, 'postgres'), normalizeParams(params));
      return result.rows as T[];
    } catch (error) {
      if (error instanceof AgentStoreError) throw error;
      throw databaseError(error);
    }
  }

  async run(sql: string, params?: readonly SqlParam[]): Promise<SqlRunResult> {
    try {
      const result = await this.pool.query(rebind(sql, 'postgres'), normalizeParams(params));
      return { changes: result.rowCount ?? 0 };
    } catch (error) {
      if (error instanceof AgentStoreError) throw error;
      throw databaseError(error);
    }
  }

  async transaction<T>(fn: (tx: SqlTx) => Promise<T>): Promise<T> {
    let client: PoolClient;
    try {
      client = await this.pool.connect();
    } catch (error) {
      throw databaseError(error);
    }
    const tx: SqlTx = {
      query: async <R = Record<string, unknown>>(sql: string, params?: readonly SqlParam[]): Promise<R[]> => {
        try {
          const result = await client.query(rebind(sql, 'postgres'), normalizeParams(params));
          return result.rows as R[];
        } catch (error) {
          throw databaseError(error);
        }
      },
      run: async (sql: string, params?: readonly SqlParam[]): Promise<SqlRunResult> => {
        try {
          const result = await client.query(rebind(sql, 'postgres'), normalizeParams(params));
          return { changes: result.rowCount ?? 0 };
        } catch (error) {
          throw databaseError(error);
        }
      },
    };
    try {
      await client.query('BEGIN');
      let result: T;
      try {
        result = await fn(tx);
      } catch (error) {
        try {
          await client.query('ROLLBACK');
        } catch {
          // Keep the original failure.
        }
        throw error;
      }
      await client.query('COMMIT');
      return result;
    } catch (error) {
      if (error instanceof AgentStoreError) throw error;
      throw databaseError(error);
    } finally {
      client.release();
    }
  }

  async close(): Promise<void> {
    if (this.closed) return;
    this.closed = true;
    await this.pool.end();
  }
}

export function createPgDb(options: PgOptions): SqlDb {
  return new PgDb(options);
}

// ---------------------------------------------------------------------------
// Schema introspection (migrations, dedicated-database guard, import)
// ---------------------------------------------------------------------------

/** Quote a PostgreSQL identifier. Only used with names validated by our code. */
export function quoteIdent(name: string): string {
  if (!/^[A-Za-z_][A-Za-z0-9_]*$/.test(name)) {
    throw new AgentStoreError('invalid', 'invalid SQL identifier');
  }
  return `"${name}"`;
}

export async function listSchemaTables(db: SqlDb): Promise<string[]> {
  if (db.dialect === 'sqlite') {
    const rows = await db.query<{ name: string }>(
      `SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name`,
    );
    return rows.map((row) => toText(row.name));
  }
  const rows = await db.query<{ table_name: string }>(
    `SELECT table_name FROM information_schema.tables
     WHERE table_schema = current_schema() AND table_type = 'BASE TABLE' ORDER BY table_name`,
  );
  return rows.map((row) => toText(row.table_name));
}

export async function tableColumns(db: SqlDb | SqlTx, dialect: Dialect, table: string): Promise<string[]> {
  if (!/^[a-z_][a-z0-9_]*$/.test(table)) {
    throw new AgentStoreError('invalid', 'invalid table name');
  }
  if (dialect === 'sqlite') {
    const rows = await db.query<{ name: string }>(`PRAGMA table_info(${table})`);
    return rows.map((row) => toText(row.name));
  }
  const rows = await db.query<{ column_name: string }>(
    `SELECT column_name FROM information_schema.columns
     WHERE table_schema = current_schema() AND table_name = ?`,
    [table],
  );
  return rows.map((row) => toText(row.column_name));
}

export async function columnExists(
  db: SqlDb | SqlTx,
  dialect: Dialect,
  table: string,
  column: string,
): Promise<boolean> {
  return (await tableColumns(db, dialect, table)).includes(column);
}

export async function currentSchemaName(db: SqlDb): Promise<string> {
  if (db.dialect === 'sqlite') return 'main';
  const rows = await db.query<{ schema: string | null }>(`SELECT current_schema() AS schema`);
  return toText(rows[0]?.schema);
}

/** Tables allowed in an Agent-dedicated SQLite file or PostgreSQL schema. */
export function isAgentOwnedTable(name: string): boolean {
  return name.startsWith('agent_') || name.startsWith('sqlite_');
}

export { isUniqueViolation as isUniqueConstraintError };
