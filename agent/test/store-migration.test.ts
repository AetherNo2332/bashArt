import test from 'node:test';
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { mkdtempSync, readFileSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { DatabaseSync } from 'node:sqlite';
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
import { expectCode, unique } from './store-helpers.js';

const LEGACY_MIGRATIONS = [
  '../../../backend/migrations/00034_agent.sql',
  '../../../backend/migrations/00035_agent.sql',
  '../../../backend/migrations/00036_agent.sql',
  '../../../backend/migrations/00037_agent.sql',
  '../../../backend/migrations/00038_agent.sql',
];

function tempDir(): string {
  return mkdtempSync(join(tmpdir(), 'bashart-agent-migrate-'));
}

function execLegacyMigrations(path: string): void {
  const db = new DatabaseSync(path);
  try {
    for (const relative of LEGACY_MIGRATIONS) {
      const sql = readFileSync(fileURLToPath(new URL(relative, import.meta.url)), 'utf8');
      db.exec(sql);
    }
  } finally {
    db.close();
  }
}

const T = '2026-12-16T10:00:00.000000000Z';

function seedLegacyRows(path: string): void {
  const db = new DatabaseSync(path);
  const insert = (sql: string, params: (string | number | null)[]) => db.prepare(sql).run(...params);
  try {
    insert(
      `INSERT INTO agent_sessions (id, user_id, scope_type, scope_id, definition_id, definition_version, title, status, created_at, updated_at)
       VALUES (?,?,?,?,?,?,?,?,?,?)`,
      ['sess-legacy', 'alice', 'asset', 'a1', 'def-1', 1, 'legacy session', 'active', T, T],
    );
    insert(
      `INSERT INTO agent_session_queues (session_id, user_id, paused, revision, active_run_id, updated_at) VALUES (?,?,?,?,?,?)`,
      ['sess-legacy', 'alice', 0, 1, '', T],
    );
    insert(
      `INSERT INTO agent_messages (id, session_id, user_id, text, selections_json, model_id, skill_ids_json, budget_microcredits, status, mode, revision, promoted, created_at, updated_at, completed_at)
       VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
      ['msg-legacy', 'sess-legacy', 'alice', 'legacy message', '[]', '', '[]', 0, 'completed', '', 1, 0, T, T, T],
    );
    insert(
      `INSERT INTO agent_send_requests (user_id, idempotency_key, fingerprint, session_id, message_id, run_id, revision, created_at) VALUES (?,?,?,?,?,?,?,?)`,
      ['alice', 'legacy-key', 'legacy-fp', 'sess-legacy', 'msg-legacy', '', 1, T],
    );

    const runSql = `INSERT INTO agent_runs
      (id, session_id, user_id, scope_type, scope_id, message_id, status, model, skill_ids_json, budget_microcredits,
       definition_id, definition_version, latest_seq, event_count, confirmed_seq, cleanup_pending,
       error_code, error_message, error_retryable, created_at, updated_at, started_at, completed_at)
      VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`;
    insert(runSql, ['run-pending', 'sess-legacy', 'alice', 'asset', 'a1', '', 'succeeded', '', '[]', 0, 'def-1', 1, 3, 3, 1, 1, '', '', 0, T, T, T, T]);
    insert(runSql, ['run-notrace', 'sess-legacy', 'alice', 'asset', 'a1', '', 'failed', '', '[]', 0, 'def-1', 1, 2, 2, 1, 1, 'boom', 'boom', 0, T, T, T, T]);
    insert(runSql, ['run-released', 'sess-legacy', 'alice', 'asset', 'a1', '', 'succeeded', '', '[]', 0, 'def-1', 1, 3, 3, 0, 1, '', '', 0, T, T, T, T]);
    insert(runSql, ['run-live', 'sess-legacy', 'alice', 'asset', 'a1', '', 'running', '', '[]', 0, 'def-1', 1, 1, 1, 0, 0, '', '', 0, T, T, T, null]);

    const eventSql = `INSERT INTO agent_run_events (run_id, seq, kind, payload_json, created_at) VALUES (?,?,?,?,?)`;
    insert(eventSql, ['run-pending', 1, 'text_delta', JSON.stringify({ event_id: 'legacy-ev-1', kind: 'text_delta', text: 'hi' }), T]);
    insert(eventSql, ['run-pending', 2, 'control_task', JSON.stringify({ task_id: 'legacy-task-1' }), T]);
    insert(eventSql, ['run-pending', 3, 'control_lease_release', JSON.stringify({
      task_id: 'legacy-task-1', worker_id: 'worker-old', fence: 4, status: 'succeeded', reason: 'done',
      state: 'pending', last_code: 'finish_failed', attempt: 2,
    }), '2026-12-16T10:00:03.000000000Z']);
    insert(eventSql, ['run-notrace', 1, 'text_delta', JSON.stringify({ event_id: 'legacy-ev-2', kind: 'text_delta', text: 'x' }), T]);
    insert(eventSql, ['run-notrace', 2, 'control_task', JSON.stringify({ task_id: 'legacy-task-2' }), T]);
    insert(eventSql, ['run-released', 1, 'control_task', JSON.stringify({ task_id: 'legacy-task-3' }), T]);
    insert(eventSql, ['run-released', 2, 'control_lease_release', JSON.stringify({
      task_id: 'legacy-task-3', worker_id: 'worker-3', fence: 5, status: 'succeeded', reason: 'done', state: 'released', attempt: 1,
    }), '2026-12-16T10:00:02.000000000Z']);
    insert(eventSql, ['run-released', 3, 'terminal', JSON.stringify({ status: 'succeeded' }), '2026-12-16T10:00:02.000000000Z']);
    insert(eventSql, ['run-live', 1, 'control_task', JSON.stringify({ task_id: 'legacy-task-4' }), T]);

    for (const runId of ['run-pending', 'run-notrace', 'run-released', 'run-live']) {
      insert(`INSERT INTO agent_run_snapshots (run_id, snapshot_json, updated_at) VALUES (?,?,?)`, [
        runId,
        JSON.stringify({ run_id: runId, session_id: 'sess-legacy', messages: [] }),
        T,
      ]);
    }
    insert(
      `INSERT INTO agent_run_checkpoints (run_id, checkpoint_id, summary, through_entry_id, confirmed_seq, created_at, updated_at)
       VALUES (?,?,?,?,?,?,?)`,
      ['run-pending', 'comp-legacy', 'legacy checkpoint', 'index:1', 1, T, T],
    );
    insert(
      `INSERT INTO agent_approvals (id, owner_user_id, run_id, operation_id, target_kind, target_id, definition_id,
        definition_version, tool_name, tool_version, call_digest, binding_digest, summary, status, requested_at,
        expires_at, decided_at, decided_by, updated_at)
       VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
      ['appr-legacy', 'alice', 'run-pending', 'op-legacy', 'asset', 'a1', 'def-1', 1, 'critique.review.cancel', 1, 'digest', 'binding', 'legacy approval', 'pending', T, '2026-12-16T11:00:00.000000000Z', null, '', T],
    );
    insert(
      `INSERT INTO agent_receipts (operation_key, owner_user_id, run_id, call_id, tool_name, tool_version, request_digest,
        status, intent_json, result_json, created_at, updated_at)
       VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
      ['op-legacy', 'alice', 'run-pending', 'call-legacy', 'critique.review.cancel', 1, 'digest', 'intent', '{"args":{}}', '', T, T],
    );
    insert(
      `INSERT INTO agent_memories (owner_user_id, scope_type, scope_id, namespace, key, content, version, expires_at, created_at, updated_at)
       VALUES (?,?,?,?,?,?,?,?,?,?)`,
      ['alice', 'asset', 'a1', 'default', 'legacy-key', 'legacy memory', 1, null, T, T],
    );
  } finally {
    db.close();
  }
}

test('migrations: 12 tables + Node tables, ledger, idempotent repeat, status and schema guard', async () => {
  const dir = tempDir();
  const path = join(dir, 'agent.sqlite');
  try {
    const db = createSqliteDb(path);
    try {
      const before = await schemaStatus(db);
      assert.equal(before.currentVersion, null);
      assert.deepEqual(before.pending, ['0001', '0002']);
      await expectCode(assertSchemaCurrent(db), 'invalid');
      await expectCode(createAgentStore({ db, ownerGate: () => true, runOccupancy: () => false }), 'invalid');

      const first = await applyMigrations(db);
      assert.deepEqual(first.applied, ['0001', '0002']);
      assert.deepEqual(first.skipped, []);
      assert.equal(first.currentVersion, '0002');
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
      assert.deepEqual(second.skipped, ['0001', '0002']);
      assert.equal(second.currentVersion, '0002');

      const status = await schemaStatus(db);
      assert.equal(status.currentVersion, '0002');
      assert.equal(status.latestVersion, '0002');
      assert.deepEqual(status.pending, []);
      assert.deepEqual(status.checksumMismatches, []);
      assert.equal(status.applied.length, 2);
      assert.equal(status.applied[0]!.source, 'node');
      assert.equal(await assertSchemaCurrent(db).then((s) => s.currentVersion), '0002');
      const meta = await db.query<{ key: string; value: string }>(`SELECT key, value FROM agent_meta ORDER BY key`);
      assert.equal(meta.find((m) => m.key === 'schema_version')?.value, '0002');
      assert.equal(meta.find((m) => m.key === 'schema_source')?.value, 'node');
    } finally {
      await db.close();
    }
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test('legacy Go schema upgrade: rows preserved, control fields and event ids backfilled', async () => {
  const dir = tempDir();
  const path = join(dir, 'legacy.sqlite');
  try {
    execLegacyMigrations(path);
    seedLegacyRows(path);
    const db = createSqliteDb(path);
    try {
      // Export the legacy 12-table data before the Node migration (S2 copy source).
      const legacyDump = await exportAgentData(db, { source: 'legacy-go' });
      assert.equal(legacyDump.format, 'bashart-agent-data');
      assert.equal(Object.keys(legacyDump.tables).length, 12);
      assert.equal(legacyDump.tables.agent_runs?.length, 4);

      const result = await applyMigrations(db);
      assert.deepEqual(result.applied, ['0001', '0002']);
      const counts = await db.query<{ n: number }>(`SELECT COUNT(*) AS n FROM agent_runs`);
      assert.equal(Number(counts[0]!.n), 4);
      assert.equal(Number((await db.query<{ n: number }>(`SELECT COUNT(*) AS n FROM agent_run_events`))[0]!.n), 9);
      assert.equal(Number((await db.query<{ n: number }>(`SELECT COUNT(*) AS n FROM agent_memories`))[0]!.n), 1);

      const store = await createAgentStore({
        db,
        ownerGate: async () => true,
        runOccupancy: async () => false,
      });
      try {
        const pendingRun = await store.runs.getRun('alice', 'run-pending');
        assert.equal(pendingRun.control.taskId, 'legacy-task-1');
        assert.equal(pendingRun.control.workerId, 'worker-old');
        assert.equal(pendingRun.control.fence, 4);
        assert.equal(pendingRun.control.state, 'active');
        assert.equal(pendingRun.control.releaseState, 'pending');
        assert.equal(pendingRun.control.releaseAttempt, 2);
        assert.equal(pendingRun.control.releaseError, 'finish_failed');
        assert.equal(pendingRun.control.releaseStatus, 'succeeded');
        assert.equal(pendingRun.control.releaseReason, 'done');
        assert.notEqual(pendingRun.control.releaseNextAttemptAt, null);

        const noTrace = await store.runs.getRun('alice', 'run-notrace');
        assert.equal(noTrace.control.taskId, 'legacy-task-2');
        assert.equal(noTrace.control.releaseState, 'pending');
        assert.equal(noTrace.control.releaseAttempt, 0);
        assert.notEqual(noTrace.control.releaseNextAttemptAt, null);

        const released = await store.runs.getRun('alice', 'run-released');
        assert.equal(released.control.taskId, 'legacy-task-3');
        assert.equal(released.control.fence, 5);
        assert.equal(released.control.state, 'released');
        assert.equal(released.control.releaseState, 'released');
        assert.equal(released.control.releaseAt, '2026-12-16T10:00:02.000000000Z');

        const live = await store.runs.getRun('alice', 'run-live');
        assert.equal(live.control.taskId, 'legacy-task-4');
        assert.equal(live.control.releaseState, '');
        assert.equal(live.control.state, 'none');

        // event_id column was backfilled from the legacy JSON payload.
        const events = await store.runs.listRunEventsAfter('alice', 'run-pending', 0);
        assert.equal(events[0]!.eventId, 'legacy-ev-1');
        assert.equal(events[1]!.eventId, null);
        // Appending the same event id is now idempotent even for the legacy row.
        const newReg = await store.leases.registerControlClaim({
          ownerUserId: 'alice',
          runId: 'run-live',
          taskId: 'legacy-task-4',
          leaseId: 'legacy-task-4',
          fence: 9,
          workerId: 'worker-new',
          expiresAt: new Date(Date.now() + 120_000),
        });
        assert.equal(newReg.epoch, 1);
        const legacyGuard = { workerId: 'worker-new', fence: 9, epoch: 1 };
        // A new event with a fresh id is accepted; the legacy event id on run-pending is not touched.
        const appended = await store.runs.appendWorkerEvents(legacyGuard, 'alice', 'run-live', [
          { eventId: 'new-ev', kind: 'text_delta', text: 'ok' },
        ]);
        assert.equal(appended.accepted, 1);

        // Pending legacy releases are due immediately for maintenance and block cleanup.
        const pending = await store.leases.listPendingControlReleases({ limit: 10 });
        assert.equal(pending.length, 2);
        assert.deepEqual(
          pending.map((p) => p.runId).sort(),
          ['run-notrace', 'run-pending'],
        );
        const legacyPending = pending.find((p) => p.runId === 'run-pending')!;
        assert.equal(legacyPending.leaseId, 'legacy-task-1'); // task_id == lease_id fallback
        assert.equal(legacyPending.attempt, 2);
        // A legacy pending row may have no recorded Task fence; bounded retries
        // still record (and eventually abandon for manual review) instead of failing.
        const legacyAttempt = await store.leases.recordReleaseAttempt({
          ownerUserId: 'alice',
          runId: 'run-notrace',
          taskId: 'legacy-task-2',
          workerId: 'worker-new',
          fence: 0,
          status: 'failed',
          reason: 'failed',
          converged: false,
          errorCode: 'unavailable',
        });
        assert.equal(legacyAttempt.state, 'pending');
        assert.equal(legacyAttempt.attempt, 1);

        await store.sessions.softDeleteSession('alice', 'sess-legacy');
        const report = await store.cleanup.cleanupDeletedSessions(10);
        assert.equal(report.cleaned, 0); // pending releases + live run block cleanup
        assert.equal((await store.approvals.getApprovalWithCredential('alice', 'appr-legacy')).credential, '');
      } finally {
        await store.close();
      }

      // Re-open and import the legacy dump into a fresh migrated database (S2 copy).
      const targetDir = tempDir();
      const targetPath = join(targetDir, 'target.sqlite');
      try {
        const targetDb = createSqliteDb(targetPath);
        try {
          await applyMigrations(targetDb);
          const imported = await importAgentData(targetDb, legacyDump, { mode: 'empty', verify: true });
          assert.equal(imported.imported.agent_runs, 4);
          assert.equal(imported.imported.agent_run_events, 9);
          assert.equal(imported.verified?.ok, true, JSON.stringify(imported.verified?.mismatches));
          const targetRuns = await targetDb.query<Record<string, unknown>>(
            `SELECT id, control_task_id, control_release_state, control_release_attempt FROM agent_runs ORDER BY id`,
          );
          const byId = new Map(targetRuns.map((r) => [String(r['id']), r]));
          assert.equal(byId.get('run-pending')?.control_task_id, 'legacy-task-1');
          assert.equal(byId.get('run-pending')?.control_release_state, 'pending');
          assert.equal(Number(byId.get('run-pending')?.control_release_attempt), 2);
          assert.equal(byId.get('run-released')?.control_release_state, 'released');
          const targetEvent = await targetDb.query<{ event_id: string | null }>(
            `SELECT event_id FROM agent_run_events WHERE run_id='run-pending' AND seq=1`,
          );
          assert.equal(targetEvent[0]!.event_id, 'legacy-ev-1');
          const targetApproval = await targetDb.query<{ credential: string }>(
            `SELECT credential FROM agent_approvals WHERE id='appr-legacy'`,
          );
          assert.equal(targetApproval[0]!.credential, '');
          const meta = await targetDb.query<{ key: string; value: string }>(`SELECT key, value FROM agent_meta ORDER BY key`);
          assert.equal(meta.find((m) => m.key === 'imported_from')?.value, 'legacy-go');
          assert.equal(meta.find((m) => m.key === 'schema_version')?.value, '0002');
        } finally {
          await targetDb.close();
        }
      } finally {
        rmSync(targetDir, { recursive: true, force: true });
      }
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
    assert.deepEqual(first.applied, ['0001', '0002']);
    assert.equal(first.currentVersion, '0002');
    result = runCli(['up'], { ...envBase, BASHART_AGENT_MIGRATION_SQLITE_PATH: path });
    assert.equal(result.status, 0, result.stderr);
    assert.deepEqual((JSON.parse(result.stdout.trim()) as { applied: string[] }).applied, []);
    result = runCli(['status'], { ...envBase, BASHART_AGENT_MIGRATION_SQLITE_PATH: path });
    assert.equal(result.status, 0, result.stderr);
    const status = JSON.parse(result.stdout.trim()) as { currentVersion: string; pending: string[] };
    assert.equal(status.currentVersion, '0002');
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
