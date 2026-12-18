#!/usr/bin/env node
/**
 * Node-owned Agent database migration / data-movement CLI.
 *
 *   node dist/src/store/cli.js up
 *   node dist/src/store/cli.js status
 *   node dist/src/store/cli.js export --out <dump.json>
 *   node dist/src/store/cli.js import --in <dump.json> [--upsert] [--no-verify]
 *
 * Target selection (never prints or logs credentials):
 *   PostgreSQL: BASHART_AGENT_MIGRATION_DB_URL (migration role; the runtime
 *               BASHART_AGENT_DB_URL is deliberately NOT used by this CLI)
 *               + BASHART_AGENT_MIGRATION_SCHEMA or BASHART_AGENT_DB_SCHEMA (default agent)
 *   SQLite:     BASHART_AGENT_MIGRATION_SQLITE_PATH or BASHART_AGENT_SQLITE_PATH,
 *               or --sqlite <path> (must be the dedicated Agent file)
 *
 * The runtime process never imports this CLI; migration credentials are only
 * read here.
 */
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import { AgentStoreError } from './errors.js';
import { applyMigrations, schemaStatus } from './migrate.js';
import { createPgDb, createSqliteDb, validateSchemaName, type SqlDb } from './sql.js';
import { exportAgentData, importAgentData } from './import.js';

interface CliArgs {
  command: string;
  flags: Set<string>;
  values: Map<string, string>;
}

function parseArgs(argv: string[]): CliArgs {
  const command = argv[0] ?? '';
  const flags = new Set<string>();
  const values = new Map<string, string>();
  for (let i = 1; i < argv.length; i += 1) {
    const arg = argv[i]!;
    if (arg.startsWith('--')) {
      const eq = arg.indexOf('=');
      if (eq > 0) {
        values.set(arg.slice(2, eq), arg.slice(eq + 1));
      } else if (arg === '--upsert' || arg === '--no-verify' || arg === '--help' || arg === '-h') {
        flags.add(arg);
      } else {
        const next = argv[i + 1];
        if (next === undefined || next.startsWith('--')) {
          throw new AgentStoreError('invalid', `missing value for ${arg}`);
        }
        values.set(arg.slice(2), next);
        i += 1;
      }
    } else {
      throw new AgentStoreError('invalid', `unexpected argument: ${arg}`);
    }
  }
  return { command, flags, values };
}

function openTarget(args: CliArgs): SqlDb {
  const env = process.env;
  const sqliteFlag = args.values.get('sqlite');
  const sqlitePath =
    sqliteFlag ??
    ((env.BASHART_AGENT_MIGRATION_SQLITE_PATH ?? '').trim() || (env.BASHART_AGENT_SQLITE_PATH ?? '').trim());
  const pgUrl = (env.BASHART_AGENT_MIGRATION_DB_URL ?? '').trim();
  if (sqliteFlag !== undefined && pgUrl !== '') {
    throw new AgentStoreError('invalid', 'use either --sqlite or BASHART_AGENT_MIGRATION_DB_URL, not both');
  }
  if (pgUrl !== '') {
    if ((env.BASHART_AGENT_MIGRATION_DB_URL ?? '').trim() === (env.BASHART_AGENT_DB_URL ?? '').trim() &&
        (env.BASHART_AGENT_DB_URL ?? '').trim() !== '') {
      throw new AgentStoreError(
        'invalid',
        'migration and runtime PostgreSQL URLs are identical; configure a separate migration role',
      );
    }
    const schema = validateSchemaName(
      (env.BASHART_AGENT_MIGRATION_SCHEMA ?? env.BASHART_AGENT_DB_SCHEMA ?? 'agent').trim() || 'agent',
    );
    return createPgDb({ connectionString: pgUrl, schema });
  }
  if (sqlitePath !== '') {
    return createSqliteDb(sqlitePath);
  }
  const runtimeOnly = (env.BASHART_AGENT_DB_URL ?? '').trim() !== '';
  throw new AgentStoreError(
    'invalid',
    runtimeOnly
      ? 'migration DB is not configured: set BASHART_AGENT_MIGRATION_DB_URL (migration role); runtime credentials are never used by the migration CLI'
      : 'no target database: set BASHART_AGENT_MIGRATION_DB_URL or BASHART_AGENT_MIGRATION_SQLITE_PATH/BASHART_AGENT_SQLITE_PATH (or --sqlite)',
  );
}

function usage(): string {
  return [
    'Usage: node dist/src/store/cli.js <command> [options]',
    '',
    'Commands:',
    '  up                          apply pending migrations (idempotent)',
    '  status                      show applied/pending versions and checksum drift',
    '  export --out <file.json>    export the 12 Agent tables',
    '  import --in <file.json> [--upsert] [--no-verify]   import a dump into a migrated DB',
    '',
    'Environment:',
    '  BASHART_AGENT_MIGRATION_DB_URL        PostgreSQL migration role DSN (CLI only)',
    '  BASHART_AGENT_MIGRATION_SCHEMA        PostgreSQL schema (default: BASHART_AGENT_DB_SCHEMA or agent)',
    '  BASHART_AGENT_MIGRATION_SQLITE_PATH   Agent-dedicated SQLite file for migrations',
    '  BASHART_AGENT_SQLITE_PATH             fallback SQLite file (same dedicated file)',
    '  --sqlite <path>                       SQLite file override',
  ].join('\n');
}

async function main(): Promise<number> {
  const args = parseArgs(process.argv.slice(2));
  if (args.command === '' || args.command === 'help' || args.flags.has('--help') || args.flags.has('-h')) {
    process.stdout.write(`${usage()}\n`);
    return 0;
  }
  const db = openTarget(args);
  try {
    switch (args.command) {
      case 'up': {
        const result = await applyMigrations(db, { source: 'node-cli' });
        process.stdout.write(
          `${JSON.stringify({ command: 'up', applied: result.applied, skipped: result.skipped, currentVersion: result.currentVersion })}\n`,
        );
        return 0;
      }
      case 'status': {
        const status = await schemaStatus(db);
        process.stdout.write(`${JSON.stringify({ command: 'status', ...status })}\n`);
        return status.checksumMismatches.length === 0 ? 0 : 1;
      }
      case 'export': {
        const out = args.values.get('out');
        if (!out) throw new AgentStoreError('invalid', 'export requires --out <file.json>');
        const dump = await exportAgentData(db, { source: 'node-cli' });
        const target = resolve(out);
        mkdirSync(dirname(target), { recursive: true });
        writeFileSync(target, `${JSON.stringify(dump)}\n`, 'utf8');
        const counts = Object.fromEntries(Object.entries(dump.tables).map(([table, rows]) => [table, rows?.length ?? 0]));
        process.stdout.write(`${JSON.stringify({ command: 'export', file: target, counts })}\n`);
        return 0;
      }
      case 'import': {
        const input = args.values.get('in');
        if (!input) throw new AgentStoreError('invalid', 'import requires --in <file.json>');
        const parsed: unknown = JSON.parse(readFileSync(resolve(input), 'utf8'));
        const result = await importAgentData(db, parsed, {
          mode: args.flags.has('--upsert') ? 'upsert' : 'empty',
          verify: !args.flags.has('--no-verify'),
        });
        process.stdout.write(
          `${JSON.stringify({
            command: 'import',
            imported: result.imported,
            verified: result.verified ? { ok: result.verified.ok, mismatches: result.verified.mismatches } : null,
          })}\n`,
        );
        return result.verified && !result.verified.ok ? 1 : 0;
      }
      default:
        process.stderr.write(`unknown command: ${args.command}\n${usage()}\n`);
        return 2;
    }
  } finally {
    await db.close().catch(() => undefined);
  }
}

main()
  .then((code) => {
    process.exitCode = code;
  })
  .catch((error: unknown) => {
    if (error instanceof AgentStoreError) {
      process.stderr.write(`migration CLI failed (${error.code}): ${error.message}\n`);
    } else {
      process.stderr.write('migration CLI failed: unexpected error\n');
    }
    process.exitCode = 1;
  });
