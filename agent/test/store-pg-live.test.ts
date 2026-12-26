/**
 * PostgreSQL live tests (VM3). They are skipped unless BASHART_TEST_PG_DSN is
 * set; SQLite-only runs never connect. The test creates and drops its own
 * uniquely named Agent schema so it never touches platform tables.
 *
 * Run (on VM3, after `npm run build`):
 *   BASHART_TEST_PG_DSN='postgres://<role>:<password>@<host>:<port>/<db>' npm run test:store:pg
 */
import test from 'node:test';
import assert from 'node:assert/strict';
import {
  applyMigrations,
  createAgentStore,
  createPgDb,
  exportAgentData,
  importAgentData,
  quoteIdent,
  schemaStatus,
  verifyAgentData,
  type AgentStore,
  type LeaseGuard,
  type LeaseRegistration,
  type SqlDb,
} from '../src/store/index.js';

const DSN = (process.env.BASHART_TEST_PG_DSN ?? '').trim();
const SKIP = DSN === '' ? 'BASHART_TEST_PG_DSN is not set (PG live tests run only on VM3)' : false;

function unique(prefix: string): string {
  return `${prefix}-${process.pid}-${Math.random().toString(36).slice(2, 10)}`;
}

interface PgEnv {
  schema: string;
  db: SqlDb;
  store: AgentStore;
}

async function openPgEnv(schema: string, clock: { value: Date }): Promise<PgEnv> {
  const db = createPgDb({ connectionString: DSN, schema });
  const store = await createAgentStore({
    db,
    ownerGate: async () => true,
    runOccupancy: async () => false,
    now: () => clock.value,
    leaseSkewMs: 5000,
  });
  return { schema, db, store };
}

async function seedRunningRun(
  env: PgEnv,
  clock: { value: Date },
  owner = 'alice',
): Promise<{ sessionId: string; messageId: string; runId: string; taskId: string; leaseId: string; guard: LeaseGuard; reg: LeaseRegistration }> {
  const store = env.store;
  const send = await store.sessions.sendFirst({
    ownerUserId: owner,
    idempotencyKey: unique('pg-send-key'),
    fingerprint: unique('pg-fp'),
    text: 'pg hello',
    scopeType: 'asset',
    scopeId: 'asset-1',
    definitionId: 'definition-1',
    definitionVersion: 1,
  });
  await store.sessions.claimQueuedMessage(owner, send.sessionId, send.messageId, send.revision);
  const runId = unique('pg-run');
  await store.runs.startRunForMessage({
    ownerUserId: owner,
    sessionId: send.sessionId,
    messageId: send.messageId,
    runId,
    snapshotJson: JSON.stringify({ run_id: runId, session_id: send.sessionId, messages: [] }),
  });
  const taskId = unique('pg-task');
  const leaseId = unique('pg-lease');
  const reg = await store.leases.registerControlClaim({
    ownerUserId: owner,
    runId,
    taskId,
    leaseId,
    fence: 7,
    workerId: 'worker-1',
    expiresAt: new Date(clock.value.getTime() + 120_000),
  });
  const guard: LeaseGuard = { workerId: 'worker-1', fence: 7, epoch: reg.epoch, taskId, leaseId };
  await store.runs.markRunRunning(guard, owner, runId);
  return { sessionId: send.sessionId, messageId: send.messageId, runId, taskId, leaseId, guard, reg };
}

test('PG live: migrations, concurrency, FOR UPDATE takeover fencing, events, cleanup, import', { skip: SKIP }, async () => {
  assert.ok(DSN !== '');
  const schema = `agent_b03_${process.pid}_${Date.now().toString(36)}`;
  const importSchema = `${schema}_imp`;
  const clock = { value: new Date() };
  const admin = createPgDb({ connectionString: DSN, schema: 'public' });
  let envA: PgEnv | undefined;
  let envB: PgEnv | undefined;
  try {
    await admin.run(`CREATE SCHEMA ${quoteIdent(schema)}`);

    // Migrations twice + schema status on real PostgreSQL.
    const migrationDb = createPgDb({ connectionString: DSN, schema });
    try {
      const first = await applyMigrations(migrationDb);
      assert.deepEqual(first.applied, ['0001', '0002', '0003', '0004']);
      const second = await applyMigrations(migrationDb);
      assert.deepEqual(second.applied, []);
      assert.deepEqual(second.skipped, ['0001', '0002', '0003', '0004']);
      const status = await schemaStatus(migrationDb);
      assert.equal(status.currentVersion, '0004');
      assert.deepEqual(status.pending, []);
      assert.deepEqual(status.checksumMismatches, []);
      const tables = await migrationDb.query<{ table_name: string }>(
        `SELECT table_name FROM information_schema.tables WHERE table_schema = current_schema() AND table_type='BASE TABLE' ORDER BY table_name`,
      );
      const names = tables.map((row) => row.table_name);
      for (const table of ['agent_sessions', 'agent_runs', 'agent_approvals', 'agent_receipts', 'agent_memories', 'agent_schema_migrations']) {
        assert.equal(names.includes(table), true, `missing PG table ${table}`);
      }
      const cols = await migrationDb.query<{ column_name: string }>(
        `SELECT column_name FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='agent_runs'`,
      );
      const columnNames = cols.map((c) => c.column_name);
      assert.equal(columnNames.includes('control_fence'), true);
      assert.equal(columnNames.includes('write_expires_at'), true);
      assert.equal(columnNames.includes('control_release_state'), true);
      assert.equal(columnNames.includes('skill_versions_json'), true);
    } finally {
      await migrationDb.close();
    }

    envA = await openPgEnv(schema, clock);
    envB = await openPgEnv(schema, clock);
    const storeA = envA.store;
    const storeB = envB.store;

    // --- concurrent first-send idempotency (unique index race across two pools)
    const key = unique('pg-idem-key');
    const body = {
      ownerUserId: 'alice',
      idempotencyKey: key,
      fingerprint: unique('pg-idem-fp'),
      text: 'concurrent send',
      scopeType: 'asset',
      scopeId: 'asset-1',
      definitionId: 'definition-1',
      definitionVersion: 1,
    };
    const [sendA, sendB] = await Promise.all([
      storeA.sessions.sendFirst(body),
      storeB.sessions.sendFirst(body),
    ]);
    assert.equal(sendA.sessionId, sendB.sessionId);
    assert.equal(sendA.messageId, sendB.messageId);
    assert.deepEqual([sendA.replayed, sendB.replayed].sort(), [false, true]);
    const sendRows = await envA.db.query<{ n: number | string }>(`SELECT COUNT(*) AS n FROM agent_send_requests WHERE user_id='alice' AND idempotency_key=?`, [key]);
    assert.equal(Number(sendRows[0]!.n), 1);
    const msgRows = await envA.db.query<{ n: number | string }>(`SELECT COUNT(*) AS n FROM agent_messages WHERE session_id=?`, [sendA.sessionId]);
    assert.equal(Number(msgRows[0]!.n), 1);
    await assert.rejects(
      storeA.sessions.sendFirst({ ...body, fingerprint: unique('pg-other-fp') }),
      (error: { code?: string }) => error.code === 'idempotency_conflict',
    );

    // --- concurrent control claim registration: exactly one wins via FOR UPDATE
    const queuedSend = await storeA.sessions.sendFirst({
      ownerUserId: 'alice',
      idempotencyKey: unique('pg-claim-key'),
      fingerprint: unique('pg-claim-fp'),
      text: 'claim race',
      scopeType: 'asset',
      scopeId: 'asset-1',
      definitionId: 'definition-1',
      definitionVersion: 1,
    });
    await storeA.sessions.claimQueuedMessage('alice', queuedSend.sessionId, queuedSend.messageId, queuedSend.revision);
    const raceRunId = unique('pg-race-run');
    await storeA.runs.startRunForMessage({
      ownerUserId: 'alice',
      sessionId: queuedSend.sessionId,
      messageId: queuedSend.messageId,
      runId: raceRunId,
      snapshotJson: JSON.stringify({ run_id: raceRunId, session_id: queuedSend.sessionId, messages: [] }),
    });
    const raceExpiry = new Date(clock.value.getTime() + 120_000);
    const results = await Promise.allSettled([
      storeA.leases.registerControlClaim({
        ownerUserId: 'alice', runId: raceRunId, taskId: 'race-task-a', leaseId: 'race-lease-a',
        fence: 11, workerId: 'worker-a', expiresAt: raceExpiry,
      }),
      storeB.leases.registerControlClaim({
        ownerUserId: 'alice', runId: raceRunId, taskId: 'race-task-b', leaseId: 'race-lease-b',
        fence: 12, workerId: 'worker-b', expiresAt: raceExpiry,
      }),
    ]);
    const fulfilled = results.filter((r) => r.status === 'fulfilled');
    const rejected = results.filter((r) => r.status === 'rejected') as PromiseRejectedResult[];
    assert.equal(fulfilled.length, 1);
    assert.equal(rejected.length, 1);
    assert.equal((rejected[0]!.reason as { code?: string }).code, 'lease_held');
    const winner = (fulfilled[0] as PromiseFulfilledResult<LeaseRegistration>).value;
    assert.equal(winner.epoch, 1);
    const winnerGuard: LeaseGuard = { workerId: winner.workerId, fence: winner.fence, epoch: winner.epoch, taskId: winner.taskId, leaseId: winner.leaseId };
    await storeA.runs.markRunRunning(winnerGuard, 'alice', raceRunId);
    await storeA.runs.appendRunEvent(winnerGuard, 'alice', raceRunId, 'status', JSON.stringify({ n: 1 }));

    // A superseded generation (fence/epoch mismatch) cannot write.
    const loserGuard: LeaseGuard = winner.workerId === 'worker-a'
      ? { workerId: 'worker-b', fence: 12, epoch: 1 }
      : { workerId: 'worker-a', fence: 11, epoch: 1 };
    await assert.rejects(
      storeA.runs.appendRunEvent(loserGuard, 'alice', raceRunId, 'status', '{}'),
      (error: { code?: string }) => error.code === 'lease_lost',
    );

    // Crash takeover after the write deadline; old generation writes zero rows.
    clock.value = new Date(clock.value.getTime() + 120_000);
    const takeover = await storeB.leases.registerControlClaim({
      ownerUserId: 'alice', runId: raceRunId, taskId: 'takeover-task', leaseId: 'takeover-lease',
      fence: 13, workerId: 'worker-c', expiresAt: new Date(clock.value.getTime() + 120_000),
    });
    assert.equal(takeover.epoch, 2);
    const takeoverGuard: LeaseGuard = { workerId: 'worker-c', fence: 13, epoch: 2, taskId: 'takeover-task', leaseId: 'takeover-lease' };
    await assert.rejects(
      storeA.runs.appendRunEvent(winnerGuard, 'alice', raceRunId, 'status', '{}'),
      (error: { code?: string }) => error.code === 'lease_lost',
    );
    const seq2 = await storeB.runs.appendRunEvent(takeoverGuard, 'alice', raceRunId, 'status', JSON.stringify({ n: 2 }));
    assert.equal(seq2, 2);
    const raceEvents = await storeA.runs.listRunEventsAfter('alice', raceRunId, 0);
    assert.deepEqual(raceEvents.map((e) => e.seq), [1, 2]);

    // --- concurrent terminal transitions: one terminal event, same-status replay is idempotent
    const terminalRun = await seedRunningRun(envA, clock);
    await storeA.runs.appendWorkerEvents(terminalRun.guard, 'alice', terminalRun.runId, [
      { eventId: 'pg-e1', kind: 'text_delta', text: 'a' },
      { eventId: 'pg-e2', kind: 'text_delta', text: 'b' },
    ]);
    // Replay is idempotent across pools.
    const replayEvents = await storeB.runs.appendWorkerEvents(terminalRun.guard, 'alice', terminalRun.runId, [
      { eventId: 'pg-e1', kind: 'text_delta', text: 'a' },
    ]);
    assert.deepEqual(replayEvents, { accepted: 1, latestSeq: 2 });
    const terminalResults = await Promise.all([
      storeA.runs.finishRunTerminal(terminalRun.guard, 'alice', terminalRun.runId, { status: 'succeeded', finalText: 'ok' }),
      storeB.runs.finishRunTerminal(terminalRun.guard, 'alice', terminalRun.runId, { status: 'succeeded', finalText: 'ok' }),
    ]);
    assert.deepEqual(terminalResults.map((r) => r.duplicate).sort(), [false, true]);
    const terminalEvents = (await storeA.runs.listRunEventsAfter('alice', terminalRun.runId, 0)).filter((e) => e.kind === 'terminal');
    assert.equal(terminalEvents.length, 1);
    const terminalRunRow = await storeA.runs.getRun('alice', terminalRun.runId);
    assert.equal(terminalRunRow.status, 'succeeded');
    assert.equal(terminalRunRow.control.releaseState, 'pending');
    const afterTerminal = await storeA.runs.getRun('alice', terminalRun.runId);
    assert.equal(afterTerminal.latestSeq, 3);

    // --- concurrent cancel vs finish: exactly one terminal transition, one terminal event
    const cancelRace = await seedRunningRun(envA, clock);
    await storeA.runs.appendRunEvent(cancelRace.guard, 'alice', cancelRace.runId, 'status', JSON.stringify({ n: 1 }));
    const [cancelSettled, finishSettled] = await Promise.allSettled([
      storeA.runs.cancelRun('alice', cancelRace.runId, 'race cancel'),
      storeB.runs.finishRunTerminal(cancelRace.guard, 'alice', cancelRace.runId, { status: 'succeeded' }),
    ]);
    const cancelWon = cancelSettled.status === 'fulfilled' && cancelSettled.value.duplicate === false;
    const finishWon = finishSettled.status === 'fulfilled' && finishSettled.value.duplicate === false;
    assert.equal(cancelWon !== finishWon, true);
    if (cancelWon) {
      assert.equal(finishSettled.status, 'rejected');
      assert.equal((finishSettled.reason as { code?: string }).code, 'lease_lost');
    } else {
      assert.equal(cancelSettled.status, 'fulfilled');
      assert.equal((cancelSettled as PromiseFulfilledResult<{ duplicate: boolean; status: string }>).value.duplicate, true);
      assert.equal((cancelSettled as PromiseFulfilledResult<{ status: string }>).value.status, 'succeeded');
    }
    const cancelRaceEvents = await storeA.runs.listRunEventsAfter('alice', cancelRace.runId, 0);
    assert.equal(cancelRaceEvents.filter((e) => e.kind === 'terminal').length, 1);
    const cancelRaceRun = await storeA.runs.getRun('alice', cancelRace.runId);
    assert.equal(['succeeded', 'canceled'].includes(cancelRaceRun.status), true);

    // --- release + cleanup on PostgreSQL
    const cleanupRun = await seedRunningRun(envA, clock);
    await storeA.runs.finishRunTerminal(cleanupRun.guard, 'alice', cleanupRun.runId, { status: 'succeeded' });
    await storeA.sessions.softDeleteSession('alice', cleanupRun.sessionId);
    let cleanup = await storeA.cleanup.cleanupDeletedSessions(10);
    assert.equal(cleanup.cleaned, 0); // pending release blocks
    await storeA.leases.recordReleaseAttempt({
      ownerUserId: 'alice', runId: cleanupRun.runId, taskId: cleanupRun.taskId, leaseId: cleanupRun.leaseId,
      workerId: cleanupRun.guard.workerId, fence: cleanupRun.guard.fence, status: 'succeeded', reason: 'succeeded', converged: true,
    });
    cleanup = await storeA.cleanup.cleanupDeletedSessions(10);
    assert.equal(cleanup.cleaned, 1);
    const remaining = await envA.db.query<{ n: number | string }>(`SELECT COUNT(*) AS n FROM agent_runs WHERE id=?`, [cleanupRun.runId]);
    assert.equal(Number(remaining[0]!.n), 0);

    // --- export -> import into a second PG schema -> verify
    const dump = await exportAgentData(envA.db, { source: 'pg-live' });
    await admin.run(`CREATE SCHEMA ${quoteIdent(importSchema)}`);
    const importDb = createPgDb({ connectionString: DSN, schema: importSchema });
    try {
      await applyMigrations(importDb);
      const imported = await importAgentData(importDb, dump, { mode: 'empty', verify: true });
      assert.equal(imported.verified?.ok, true, JSON.stringify(imported.verified?.mismatches));
      const verified = await verifyAgentData(importDb, dump);
      assert.equal(verified.ok, true, JSON.stringify(verified.mismatches));
      const importedRuns = await importDb.query<{ n: number | string }>(`SELECT COUNT(*) AS n FROM agent_runs`);
      assert.equal(Number(importedRuns[0]!.n), dump.tables.agent_runs!.length);
      // Upsert is idempotent on PG.
      const upserted = await importAgentData(importDb, dump, { mode: 'upsert', verify: true });
      assert.equal(upserted.verified?.ok, true, JSON.stringify(upserted.verified?.mismatches));
    } finally {
      await importDb.close();
    }
  } finally {
    if (envA) await envA.store.close().catch(() => undefined);
    if (envB) await envB.store.close().catch(() => undefined);
    try {
      await admin.run(`DROP SCHEMA IF EXISTS ${quoteIdent(schema)} CASCADE`);
      await admin.run(`DROP SCHEMA IF EXISTS ${quoteIdent(importSchema)} CASCADE`);
    } catch {
      // Best-effort cleanup; the test schema name is unique per run.
    }
    await admin.close().catch(() => undefined);
  }
});
