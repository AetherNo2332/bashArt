import test from 'node:test';
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import {
  AGENT_DATA_TABLES,
  AgentStoreError,
  applyMigrations,
  assertDedicatedAgentDatabase,
  assertSchemaCurrent,
  createAgentStore,
  createAgentStoreFromEnv,
  createSqliteDb,
  exportAgentData,
  importAgentData,
  schemaStatus,
  verifyAgentData,
  type AgentDataDump,
} from '../src/store/index.js';
import { LATEST_SCHEMA_VERSION, MIGRATIONS } from '../migrations/index.js';
import { expectCode, unique } from './store-helpers.js';

function tempDir(): string {
  return mkdtempSync(join(tmpdir(), 'bashart-agent-migrate-'));
}

test('migrations: 12 tables + Node tables, ledger, idempotent repeat, status and schema guard', async () => {
  const dir = tempDir();
  const path = join(dir, 'agent.sqlite');
  try {
    const db = createSqliteDb(path);
    try {
      const before = await schemaStatus(db);
      assert.equal(before.currentVersion, null);
      assert.deepEqual(before.pending, ['0001', '0002', '0003', '0004']);
      await expectCode(assertSchemaCurrent(db), 'invalid');
      await expectCode(createAgentStore({ db, ownerGate: () => true, runOccupancy: () => false }), 'invalid');

      const first = await applyMigrations(db);
      assert.deepEqual(first.applied, ['0001', '0002', '0003', '0004']);
      assert.deepEqual(first.skipped, []);
      assert.equal(first.currentVersion, '0004');
      const tables = await db.query<{ name: string }>(`SELECT name FROM sqlite_master WHERE type='table' ORDER BY name`);
      const names = tables.map((row) => row.name);
      for (const table of [
        'agent_sessions', 'agent_session_queues', 'agent_messages', 'agent_send_requests',
        'agent_runs', 'agent_run_snapshots', 'agent_run_events', 'agent_run_checkpoints',
        'agent_approvals', 'agent_approval_decisions', 'agent_receipts', 'agent_memories',
        'agent_schema_migrations', 'agent_meta', 'agent_session_delegations',
      ]) {
        assert.equal(names.includes(table), true, `missing table ${table}`);
      }
      const runColumns = (await db.query<{ name: string }>(`PRAGMA table_info(agent_runs)`)).map((r) => r.name);
      for (const column of [
        'control_task_id', 'control_lease_id', 'control_worker_id', 'control_fence', 'control_epoch',
        'control_lease_expires_at', 'write_expires_at', 'control_state', 'control_sealed_at',
        'control_release_state', 'control_release_attempt', 'control_release_error', 'control_release_status',
        'control_release_reason', 'control_release_next_attempt_at', 'cancel_requested',
      ]) {
        assert.equal(runColumns.includes(column), true, `missing agent_runs.${column}`);
      }
      const approvalColumns = (await db.query<{ name: string }>(`PRAGMA table_info(agent_approvals)`)).map((r) => r.name);
      for (const column of ['credential', 'credential_expires_at', 'credential_updated_at', 'consumed_at']) {
        assert.equal(approvalColumns.includes(column), true, `missing agent_approvals.${column}`);
      }
      const eventColumns = (await db.query<{ name: string }>(`PRAGMA table_info(agent_run_events)`)).map((r) => r.name);
      assert.equal(eventColumns.includes('event_id'), true);

      const second = await applyMigrations(db);
      assert.deepEqual(second.applied, []);
      assert.deepEqual(second.skipped, ['0001', '0002', '0003', '0004']);
      assert.equal(second.currentVersion, '0004');

      const status = await schemaStatus(db);
      assert.equal(status.currentVersion, '0004');
      assert.equal(status.latestVersion, '0004');
      assert.deepEqual(status.pending, []);
      assert.deepEqual(status.checksumMismatches, []);
      assert.equal(status.applied.length, 4);
      assert.equal(status.applied[0]!.source, 'node');
      assert.equal(await assertSchemaCurrent(db).then((s) => s.currentVersion), '0004');
      const meta = await db.query<{ key: string; value: string }>(`SELECT key, value FROM agent_meta ORDER BY key`);
      assert.equal(meta.find((m) => m.key === 'schema_version')?.value, '0004');
      assert.equal(meta.find((m) => m.key === 'schema_source')?.value, 'node');
    } finally {
      await db.close();
    }
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test('import/export/verify: round trip, tamper detection, non-empty refusal and upsert', async () => {
  const dir = tempDir();
  const sourceDir = tempDir();
  try {
    const sourcePath = join(sourceDir, 'source.sqlite');
    const db = createSqliteDb(sourcePath);
    // Build source data through the real store against this file.
    await applyMigrations(db);
    const store = await createAgentStore({ db, ownerGate: () => true, runOccupancy: () => false });
    const send = await store.sessions.sendFirst({
      ownerUserId: 'alice',
      idempotencyKey: 'k-export',
      fingerprint: 'fp-export',
      text: 'export me',
      scopeType: 'asset',
      scopeId: 'a1',
      definitionId: 'def-1',
      definitionVersion: 1,
    });
    await store.sessions.claimQueuedMessage('alice', send.sessionId, send.messageId, send.revision);
    const runId = unique('run');
    await store.runs.startRunForMessage({
      ownerUserId: 'alice',
      sessionId: send.sessionId,
      messageId: send.messageId,
      runId,
      snapshotJson: JSON.stringify({ run_id: runId, session_id: send.sessionId, messages: [] }),
    });
    const reg = await store.leases.registerControlClaim({
      ownerUserId: 'alice',
      runId,
      taskId: 'task-export',
      leaseId: 'lease-export',
      fence: 2,
      workerId: 'worker-export',
      expiresAt: new Date(Date.now() + 120_000),
    });
    const guard = { workerId: 'worker-export', fence: 2, epoch: reg.epoch };
    await store.runs.markRunRunning(guard, 'alice', runId);
    await store.runs.appendWorkerEvents(guard, 'alice', runId, [
      { eventId: 'e1', kind: 'text_delta', text: 'hello' },
      { eventId: 'e2', kind: 'status', status: 'working' },
    ]);
    await store.runs.saveRunCheckpoint(guard, 'alice', runId, {
      compactionId: 'comp-export',
      summary: 'summary',
      replacesThroughIndex: 1,
      tokensBefore: 5,
      tokensAfter: 2,
    });
    await store.approvals.createApproval(guard, {
      id: 'appr-export',
      ownerUserId: 'alice',
      runId,
      operationId: 'op-export',
      targetKind: 'asset',
      targetId: 'a1',
      definitionId: 'def-1',
      definitionVersion: 1,
      toolName: 'critique.review.cancel',
      toolVersion: 1,
      callDigest: 'digest',
      bindingDigest: 'binding',
      expiresAt: new Date(Date.now() + 60_000),
    });
    await store.receipts.beginReceipt(guard, {
      operationKey: 'op-export',
      ownerUserId: 'alice',
      runId,
      callId: 'call-export',
      toolName: 'critique.review.cancel',
      toolVersion: 1,
      requestDigest: 'digest',
    });
    await store.memories.putMemory({
      ownerUserId: 'alice',
      scopeType: 'asset',
      scopeId: 'a1',
      key: 'pref',
      content: 'dark',
    });
    const dump = await exportAgentData(db, { source: 'source-node' });
    assert.equal(Object.keys(dump.tables).length, 12);
    for (const table of AGENT_DATA_TABLES) assert.ok(Array.isArray(dump.tables[table]));

    // Round trip into a fresh migrated database.
    const targetPath = join(dir, 'target.sqlite');
    const targetDb = createSqliteDb(targetPath);
    try {
      await applyMigrations(targetDb);
      const imported = await importAgentData(targetDb, dump, { mode: 'empty', verify: true });
      assert.equal(imported.imported.agent_runs, 1);
      assert.equal(imported.imported.agent_run_events, 3);
      assert.equal(imported.imported.agent_memories, 1);
      assert.equal(imported.verified?.ok, true, JSON.stringify(imported.verified?.mismatches));
      assert.deepEqual(imported.verified?.maxSeq, { [runId]: { expected: 3, actual: 3 } });

      // Non-empty target refuses empty-mode import.
      await expectCode(importAgentData(targetDb, dump, { mode: 'empty' }), 'conflict');

      // Upsert is idempotent and can apply an incremental change.
      const changed: AgentDataDump = JSON.parse(JSON.stringify(dump)) as AgentDataDump;
      changed.tables.agent_memories![0]!['content'] = 'light';
      const upserted = await importAgentData(targetDb, changed, { mode: 'upsert', verify: true });
      assert.equal(upserted.imported.agent_memories, 1);
      assert.equal(upserted.verified?.ok, true, JSON.stringify(upserted.verified?.mismatches));
      const mem = await targetDb.query<{ content: string; version: number }>(
        `SELECT content, version FROM agent_memories WHERE key='pref'`,
      );
      assert.equal(mem[0]!.content, 'light');

      // Verification catches a tampered dump row, a missing row and a changed count.
      const tampered: AgentDataDump = JSON.parse(JSON.stringify(dump)) as AgentDataDump;
      tampered.tables.agent_messages![0]!['text'] = 'tampered';
      const bad = await verifyAgentData(targetDb, tampered);
      assert.equal(bad.ok, false);
      assert.ok(bad.mismatches.some((m) => m.includes('agent_messages')));
      const missing: AgentDataDump = JSON.parse(JSON.stringify(dump)) as AgentDataDump;
      missing.tables.agent_memories = [];
      const badCount = await verifyAgentData(targetDb, missing);
      assert.equal(badCount.ok, false);
      assert.ok(badCount.mismatches.some((m) => m.includes('agent_memories')));
    } finally {
      await targetDb.close();
    }
    await store.close();
  } finally {
    rmSync(dir, { recursive: true, force: true });
    rmSync(sourceDir, { recursive: true, force: true });
  }
});

test('dedicated database guard and runtime env construction', async () => {
  const dir = tempDir();
  try {
    // A SQLite file with a non-agent table is refused at runtime.
    const foreignPath = join(dir, 'foreign.sqlite');
    const foreignDb = createSqliteDb(foreignPath);
    await applyMigrations(foreignDb);
    await foreignDb.run(`CREATE TABLE users (id TEXT PRIMARY KEY)`);
    await expectCode(assertDedicatedAgentDatabase(foreignDb), 'invalid');
    await expectCode(createAgentStore({ db: foreignDb, ownerGate: () => true, runOccupancy: () => false }), 'invalid');
    await foreignDb.close();

    // Runtime env: SQLite path works after migration.
    const runtimePath = join(dir, 'runtime.sqlite');
    const migrationDb = createSqliteDb(runtimePath);
    await applyMigrations(migrationDb);
    await migrationDb.close();
    const store = await createAgentStoreFromEnv(
      { BASHART_AGENT_SQLITE_PATH: runtimePath, BASHART_AGENT_CLOCK_SKEW_MS: '4000' },
      { ownerGate: async () => true, runOccupancy: async () => false },
    );
    try {
      const send = await store.sessions.sendFirst({
        ownerUserId: 'alice',
        idempotencyKey: 'env-key',
        fingerprint: 'env-fp',
        text: 'via env',
        scopeType: 'asset',
        scopeId: 'a1',
        definitionId: 'def-1',
        definitionVersion: 1,
      });
      assert.equal(send.replayed, false);
      assert.equal(store.ctx.leaseSkewMs, 4000);
    } finally {
      await store.close();
    }

    // The shared strict CLOCK_SKEW parser keeps explicit 0 and the unset default,
    // and rejects every value the old Number/Math.trunc path would have truncated.
    const zeroStore = await createAgentStoreFromEnv(
      { BASHART_AGENT_SQLITE_PATH: runtimePath, BASHART_AGENT_CLOCK_SKEW_MS: '0' },
      { ownerGate: async () => true, runOccupancy: async () => false },
    );
    try {
      assert.equal(zeroStore.ctx.leaseSkewMs, 0);
    } finally {
      await zeroStore.close();
    }
    const defaultStore = await createAgentStoreFromEnv(
      { BASHART_AGENT_SQLITE_PATH: runtimePath },
      { ownerGate: async () => true, runOccupancy: async () => false },
    );
    try {
      assert.equal(defaultStore.ctx.leaseSkewMs, 5000);
    } finally {
      await defaultStore.close();
    }
    for (const bad of ['-1', '+1', '5.5', '1e3', '0x10', 'abc', '12abc', '9007199254740992']) {
      await expectCode(
        createAgentStoreFromEnv(
          { BASHART_AGENT_SQLITE_PATH: runtimePath, BASHART_AGENT_CLOCK_SKEW_MS: bad },
          { ownerGate: async () => true, runOccupancy: async () => false },
        ),
        'invalid',
      );
    }

    // Migration-only env is never used at runtime; ambiguous env is refused.
    await expectCode(
      createAgentStoreFromEnv(
        { BASHART_AGENT_MIGRATION_DB_URL: 'postgres://migration-only.example/agent' },
        { ownerGate: async () => true, runOccupancy: async () => false },
      ),
      'invalid',
    );
    await expectCode(
      createAgentStoreFromEnv(
        {
          BASHART_AGENT_DB_URL: 'postgres://runtime.example/agent',
          BASHART_AGENT_SQLITE_PATH: runtimePath,
        },
        { ownerGate: async () => true, runOccupancy: async () => false },
      ),
      'invalid',
    );
    await expectCode(
      createAgentStoreFromEnv(
        {},
        { ownerGate: async () => true, runOccupancy: async () => false },
      ),
      'invalid',
    );
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test('migration CLI: up twice, status, export/import and runtime-credential refusal', async () => {
  const dir = tempDir();
  const cli = fileURLToPath(new URL('../src/store/cli.js', import.meta.url));
  const path = join(dir, 'cli.sqlite');
  const targetPath = join(dir, 'cli-target.sqlite');
  const dumpPath = join(dir, 'dump.json');
  const envBase = { ...process.env } as Record<string, string | undefined>;
  delete envBase.BASHART_AGENT_DB_URL;
  delete envBase.BASHART_AGENT_MIGRATION_DB_URL;
  delete envBase.BASHART_AGENT_SQLITE_PATH;
  delete envBase.BASHART_AGENT_MIGRATION_SQLITE_PATH;
  const runCli = (args: string[], env: Record<string, string | undefined>) =>
    spawnSync(process.execPath, [cli, ...args], { env: env as NodeJS.ProcessEnv, encoding: 'utf8' });
  try {
    let result = runCli(['up'], { ...envBase, BASHART_AGENT_MIGRATION_SQLITE_PATH: path });
    assert.equal(result.status, 0, result.stderr);
    const first = JSON.parse(result.stdout.trim()) as { applied: string[]; currentVersion: string };
    assert.deepEqual(first.applied, ['0001', '0002', '0003', '0004']);
    assert.equal(first.currentVersion, '0004');
    result = runCli(['up'], { ...envBase, BASHART_AGENT_MIGRATION_SQLITE_PATH: path });
    assert.equal(result.status, 0, result.stderr);
    assert.deepEqual((JSON.parse(result.stdout.trim()) as { applied: string[] }).applied, []);
    result = runCli(['status'], { ...envBase, BASHART_AGENT_MIGRATION_SQLITE_PATH: path });
    assert.equal(result.status, 0, result.stderr);
    const status = JSON.parse(result.stdout.trim()) as { currentVersion: string; pending: string[] };
    assert.equal(status.currentVersion, '0004');
    assert.deepEqual(status.pending, []);

    // Seed a session through the library, then export via the CLI.
    const db = createSqliteDb(path);
    const store = await createAgentStore({ db, ownerGate: () => true, runOccupancy: () => false });
    await store.sessions.sendFirst({
      ownerUserId: 'alice',
      idempotencyKey: 'cli-key',
      fingerprint: 'cli-fp',
      text: 'cli export',
      scopeType: 'asset',
      scopeId: 'a1',
      definitionId: 'def-1',
      definitionVersion: 1,
    });
    await store.close();

    result = runCli(['export', '--out', dumpPath], { ...envBase, BASHART_AGENT_MIGRATION_SQLITE_PATH: path });
    assert.equal(result.status, 0, result.stderr);
    const exported = JSON.parse(result.stdout.trim()) as { counts: Record<string, number> };
    assert.equal(exported.counts.agent_sessions, 1);

    // Import into a fresh DB via --sqlite flag (migration of target first).
    result = runCli(['up', '--sqlite', targetPath], envBase);
    assert.equal(result.status, 0, result.stderr);
    result = runCli(['import', '--in', dumpPath, '--sqlite', targetPath], envBase);
    assert.equal(result.status, 0, result.stderr);
    const imported = JSON.parse(result.stdout.trim()) as { verified: { ok: boolean }; imported: Record<string, number> };
    assert.equal(imported.verified.ok, true);
    assert.equal(imported.imported.agent_sessions, 1);

    // Importing again in empty mode refuses (non-empty target).
    result = runCli(['import', '--in', dumpPath, '--sqlite', targetPath], envBase);
    assert.notEqual(result.status, 0);
    assert.match(result.stderr, /conflict/);

    // Runtime-only PostgreSQL credentials are never used by the migration CLI.
    result = runCli(['up'], { ...envBase, BASHART_AGENT_DB_URL: 'postgres://runtime.example/agent' });
    assert.notEqual(result.status, 0);
    assert.match(result.stderr, /migration DB is not configured/);
    assert.doesNotMatch(result.stderr, /postgres:\/\//);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test('AgentStoreError codes map to the frozen platform error vocabulary', async () => {
  const { toPlatformErrorCode, isAgentStoreError } = await import('../src/store/index.js');
  assert.equal(toPlatformErrorCode('approval_pending'), 'approval_required');
  assert.equal(toPlatformErrorCode('approval_expired'), 'approval_expired');
  assert.equal(toPlatformErrorCode('approval_denied'), 'approval_invalid');
  assert.equal(toPlatformErrorCode('lease_lost'), 'lease_lost');
  assert.equal(toPlatformErrorCode('owner_inactive'), 'owner_inactive');
  assert.equal(toPlatformErrorCode('queue_paused'), 'conflict');
  assert.equal(toPlatformErrorCode('idempotency_conflict'), 'idempotency_conflict');
  const error = new AgentStoreError('lease_lost', 'x');
  assert.equal(isAgentStoreError(error), true);
  assert.equal(error.retryable, false);
  assert.equal(JSON.stringify(error).includes('x'), false); // message is not enumerable JSON
});

test('skill_versions_json migration: upgrades a 0003 database in place, defaults old rows and is idempotent across reopen', async () => {
  const dir = tempDir();
  const path = join(dir, 'upgrade.sqlite');
  try {
    // Build the previous (0003) schema and seed an old message/run row.
    const oldDb = createSqliteDb(path);
    try {
      await applyMigrations(oldDb, { migrations: MIGRATIONS.filter((m) => m.version !== '0004') });
      const oldStatus = await schemaStatus(oldDb);
      assert.equal(oldStatus.currentVersion, '0003');
      assert.deepEqual(oldStatus.pending, ['0004']);
      const stamp = '2026-12-26T00:00:00.000000000Z';
      await oldDb.run(
        `INSERT INTO agent_sessions (id, user_id, scope_type, scope_id, definition_id, definition_version, created_at, updated_at)
         VALUES (?,?,?,?,?,?,?,?)`,
        ['sess-old', 'alice', 'drama', 'work_1', 'platform.agent', 1, stamp, stamp],
      );
      await oldDb.run(
        `INSERT INTO agent_messages (id, session_id, user_id, text, created_at, updated_at) VALUES (?,?,?,?,?,?)`,
        ['msg-old', 'sess-old', 'alice', 'old message', stamp, stamp],
      );
      await oldDb.run(
        `INSERT INTO agent_runs (id, session_id, user_id, scope_type, scope_id, message_id, created_at, updated_at)
         VALUES (?,?,?,?,?,?,?,?)`,
        ['run-old', 'sess-old', 'alice', 'drama', 'work_1', 'msg-old', stamp, stamp],
      );
      const upgrade = await applyMigrations(oldDb);
      assert.deepEqual(upgrade.applied, ['0004']);
      assert.deepEqual(upgrade.skipped, ['0001', '0002', '0003']);
      assert.equal(upgrade.currentVersion, LATEST_SCHEMA_VERSION);

      for (const table of ['agent_messages', 'agent_runs']) {
        const columns = (await oldDb.query<{ name: string }>(`PRAGMA table_info(${table})`)).map((row) => row.name);
        assert.equal(columns.includes('skill_versions_json'), true, `missing ${table}.skill_versions_json`);
      }
      const oldMessage = await oldDb.query<{ text: string; skill_versions_json: string; skill_ids_json: string }>(
        `SELECT text, skill_versions_json, skill_ids_json FROM agent_messages WHERE id='msg-old'`,
      );
      assert.equal(oldMessage[0]!.text, 'old message');
      assert.equal(oldMessage[0]!.skill_versions_json, '{}');
      assert.equal(oldMessage[0]!.skill_ids_json, '[]');
      const oldRun = await oldDb.query<{ skill_versions_json: string }>(
        `SELECT skill_versions_json FROM agent_runs WHERE id='run-old'`,
      );
      assert.equal(oldRun[0]!.skill_versions_json, '{}');

      const again = await applyMigrations(oldDb);
      assert.deepEqual(again.applied, []);
      assert.deepEqual(again.skipped, ['0001', '0002', '0003', '0004']);
    } finally {
      await oldDb.close();
    }

    // Reopen: the schema stays current and applying again is a no-op.
    const reopened = createSqliteDb(path);
    try {
      const status = await assertSchemaCurrent(reopened);
      assert.equal(status.currentVersion, LATEST_SCHEMA_VERSION);
      const replay = await applyMigrations(reopened);
      assert.deepEqual(replay.applied, []);
      assert.equal(replay.skipped.length, 4);
    } finally {
      await reopened.close();
    }
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test('frozen skill_versions_json persists through message/run creation, send replay and a store restart', async () => {
  const dir = tempDir();
  const path = join(dir, 'frozen.sqlite');
  let db: ReturnType<typeof createSqliteDb> | null = null;
  let store: Awaited<ReturnType<typeof createAgentStore>> | null = null;
  try {
    db = createSqliteDb(path);
    await applyMigrations(db);
    store = await createAgentStore({ db, ownerGate: () => true, runOccupancy: () => false });
    const versionsJson = '{"skill-a":"ver-a-1","skill-b":"ver-b-2"}';
    const sendInput = {
      ownerUserId: 'alice',
      idempotencyKey: 'freeze-key',
      fingerprint: 'freeze-fp',
      text: 'pinned message',
      scopeType: 'drama',
      scopeId: 'work_1',
      definitionId: 'platform.agent',
      definitionVersion: 1,
      skillIdsJson: JSON.stringify(['skill-a', 'skill-b']),
      skillVersionsJson: versionsJson,
    } as const;
    const send = await store.sessions.sendFirst(sendInput);
    const message = await store.sessions.getMessage('alice', send.messageId);
    assert.equal(message.skillIdsJson, '["skill-a","skill-b"]');
    assert.equal(message.skillVersionsJson, versionsJson);

    await store.sessions.claimQueuedMessage('alice', send.sessionId, send.messageId, send.revision);
    const runId = unique('run-frozen');
    const run = await store.runs.startRunForMessage({
      runId,
      ownerUserId: 'alice',
      sessionId: send.sessionId,
      messageId: send.messageId,
    });
    assert.equal(run.skillVersionsJson, versionsJson, 'run copies the message pins atomically');
    await store.close();
    store = null;
    db = null;

    // Restart: reopen the same file, re-apply migrations (no-op), replay the send
    // and read the run back; the frozen pins are unchanged.
    db = createSqliteDb(path);
    store = await createAgentStore({ db, ownerGate: () => true, runOccupancy: () => false });
    const applied = await applyMigrations(db);
    assert.deepEqual(applied.applied, []);
    const replay = await store.sessions.sendFirst(sendInput);
    assert.equal(replay.replayed, true);
    assert.equal(replay.messageId, send.messageId);
    const messageAfter = await store.sessions.getMessage('alice', send.messageId);
    assert.equal(messageAfter.skillVersionsJson, versionsJson);
    const runAfter = await store.runs.getRun('alice', runId);
    assert.equal(runAfter.skillVersionsJson, versionsJson);
    assert.ok(runAfter.skillIdsJson.includes('skill-a'));
    await store.close();
    store = null;
    db = null;
  } finally {
    await store?.close().catch(() => undefined);
    await db?.close().catch(() => undefined);
    rmSync(dir, { recursive: true, force: true });
  }
});
