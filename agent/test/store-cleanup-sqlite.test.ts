import test from 'node:test';
import assert from 'node:assert/strict';
import { createTestEnv, seedRunningRun, unique } from './store-helpers.js';
import type { SeedRun, TestEnv } from './store-helpers.js';

async function finishAndRelease(env: TestEnv, seeded: SeedRun, status: 'succeeded' | 'failed' | 'canceled' = 'succeeded'): Promise<void> {
  await env.store.runs.finishRunTerminal(seeded.guard, seeded.ownerUserId, seeded.runId, { status });
  await env.store.leases.recordReleaseAttempt({
    ownerUserId: seeded.ownerUserId,
    runId: seeded.runId,
    taskId: seeded.taskId,
    leaseId: seeded.leaseId,
    workerId: seeded.guard.workerId,
    fence: seeded.guard.fence,
    status,
    reason: status,
    converged: true,
  });
}

async function countRows(env: TestEnv, table: string, where = '1=1', params: (string | number)[] = []): Promise<number> {
  const rows = await env.db.query<{ n: number }>(`SELECT COUNT(*) AS n FROM ${table} WHERE ${where}`, params);
  return Number(rows[0]!.n);
}

test('cleanup E1-E3: retains live run, pending release and occupancy; purges only when fully resolved', async () => {
  const env = await createTestEnv();
  try {
    const store = env.store;
    const seeded = await seedRunningRun(env);
    await store.delegations.saveSessionDelegation({
      sessionId: seeded.sessionId,
      ownerUserId: seeded.ownerUserId,
      delegation: 'opaque-token',
      expiresAt: new Date(env.clock.value.getTime() + 60_000),
    });
    await store.sessions.softDeleteSession(seeded.ownerUserId, seeded.sessionId);
    let run = await store.runs.getRun(seeded.ownerUserId, seeded.runId);
    assert.equal(run.cleanupPending, true);
    assert.equal((await store.sessions.getSession(seeded.ownerUserId, seeded.sessionId)).deletedAt !== null, true);

    // Live run blocks cleanup.
    let report = await store.cleanup.cleanupDeletedSessions(10);
    assert.equal(report.cleaned, 0);
    assert.deepEqual(report.errors, []);
    assert.equal(await store.cleanup.cleanupSession(seeded.ownerUserId, seeded.sessionId), false);

    // Terminal run with a pending control-Task release blocks cleanup.
    await store.runs.finishRunTerminal(seeded.guard, seeded.ownerUserId, seeded.runId, { status: 'succeeded' });
    report = await store.cleanup.cleanupDeletedSessions(10);
    assert.equal(report.cleaned, 0);
    assert.equal(await store.cleanup.cleanupSession(seeded.ownerUserId, seeded.sessionId), false);

    // Release converged; Task occupancy busy keeps the evidence.
    await store.leases.recordReleaseAttempt({
      ownerUserId: seeded.ownerUserId,
      runId: seeded.runId,
      taskId: seeded.taskId,
      leaseId: seeded.leaseId,
      workerId: seeded.guard.workerId,
      fence: seeded.guard.fence,
      status: 'succeeded',
      reason: 'succeeded',
      converged: true,
    });
    env.occupancy.busy = true;
    report = await store.cleanup.cleanupDeletedSessions(10);
    assert.equal(report.cleaned, 0);
    assert.deepEqual(report.errors, []);
    assert.equal(await store.cleanup.cleanupSession(seeded.ownerUserId, seeded.sessionId), false);

    // Unknown occupancy (gate throws) retains the evidence and is reported.
    env.occupancy.busy = false;
    env.occupancy.fail = new Error('task store unavailable');
    report = await store.cleanup.cleanupDeletedSessions(10);
    assert.equal(report.cleaned, 0);
    assert.equal(report.errors.length, 1);
    assert.match(report.errors[0]!, /unavailable/);
    env.occupancy.fail = null;

    // Occupancy clear: the deleted session and every dependent row are purged.
    report = await store.cleanup.cleanupDeletedSessions(10);
    assert.deepEqual(report, { cleaned: 1, errors: [] });
    assert.equal(await countRows(env, 'agent_sessions', 'id=?', [seeded.sessionId]), 0);
    assert.equal(await countRows(env, 'agent_messages', 'session_id=?', [seeded.sessionId]), 0);
    assert.equal(await countRows(env, 'agent_session_queues', 'session_id=?', [seeded.sessionId]), 0);
    assert.equal(await countRows(env, 'agent_send_requests', 'session_id=?', [seeded.sessionId]), 0);
    assert.equal(await countRows(env, 'agent_session_delegations', 'session_id=?', [seeded.sessionId]), 0);
    assert.equal(await countRows(env, 'agent_runs', 'id=?', [seeded.runId]), 0);
    assert.equal(await countRows(env, 'agent_run_events', 'run_id=?', [seeded.runId]), 0);
    assert.equal(await countRows(env, 'agent_run_snapshots', 'run_id=?', [seeded.runId]), 0);
    assert.equal(await countRows(env, 'agent_run_checkpoints', 'run_id=?', [seeded.runId]), 0);
    assert.equal(await store.cleanup.cleanupSession(seeded.ownerUserId, seeded.sessionId), true);
    assert.equal((await store.cleanup.cleanupDeletedSessions(10)).cleaned, 0);

    // Cleanup deliberately ignores the owner gate: a suspended account's deleted
    // conversation is still cleaned once its evidence is resolved.
    env.ownerActive.value = false;
    const suspended = await (async () => {
      env.ownerActive.value = true;
      const s = await seedRunningRun(env);
      await finishAndRelease(env, s);
      await store.sessions.softDeleteSession(s.ownerUserId, s.sessionId);
      env.ownerActive.value = false;
      return s;
    })();
    report = await store.cleanup.cleanupDeletedSessions(10);
    assert.equal(report.cleaned, 1);
    assert.equal(await countRows(env, 'agent_sessions', 'id=?', [suspended.sessionId]), 0);
  } finally {
    await env.close();
  }
});

test('cleanup evidence: unresolved receipt intent blocks; failed and succeeded receipts resolve', async () => {
  const env = await createTestEnv();
  try {
    const store = env.store;

    // intent receipt blocks cleanup
    const intentRun = await seedRunningRun(env);
    await store.receipts.beginReceipt(intentRun.guard, {
      operationKey: unique('op'),
      ownerUserId: intentRun.ownerUserId,
      runId: intentRun.runId,
      callId: 'call-intent',
      toolName: 'critique.review.cancel',
      toolVersion: 1,
      requestDigest: 'digest-intent',
    });
    await finishAndRelease(env, intentRun);
    await store.sessions.softDeleteSession(intentRun.ownerUserId, intentRun.sessionId);
    let report = await store.cleanup.cleanupDeletedSessions(10);
    assert.equal(report.cleaned, 0);
    assert.equal(await countRows(env, 'agent_receipts', 'run_id=?', [intentRun.runId]), 1);

    // failed receipt is terminal evidence -> resolved (the owner domain keeps its own evidence)
    const failedRun = await seedRunningRun(env);
    const failedKey = unique('op');
    await store.receipts.beginReceipt(failedRun.guard, {
      operationKey: failedKey,
      ownerUserId: failedRun.ownerUserId,
      runId: failedRun.runId,
      callId: 'call-failed',
      toolName: 'critique.review.cancel',
      toolVersion: 1,
      requestDigest: 'digest-failed',
    });
    await store.receipts.failReceipt(failedRun.guard, failedRun.ownerUserId, failedKey, JSON.stringify({ status: 'error' }));
    await finishAndRelease(env, failedRun);
    await store.sessions.softDeleteSession(failedRun.ownerUserId, failedRun.sessionId);
    report = await store.cleanup.cleanupDeletedSessions(10);
    assert.equal(report.cleaned, 1);
    assert.equal(await countRows(env, 'agent_receipts', 'run_id=?', [failedRun.runId]), 0);

    // succeeded receipt is terminal evidence -> resolved
    const okRun = await seedRunningRun(env);
    const okKey = unique('op');
    await store.receipts.beginReceipt(okRun.guard, {
      operationKey: okKey,
      ownerUserId: okRun.ownerUserId,
      runId: okRun.runId,
      callId: 'call-ok',
      toolName: 'critique.review.cancel',
      toolVersion: 1,
      requestDigest: 'digest-ok',
    });
    await store.receipts.completeReceipt(okRun.guard, okRun.ownerUserId, okKey, JSON.stringify({ status: 'ok' }));
    await finishAndRelease(env, okRun);
    await store.sessions.softDeleteSession(okRun.ownerUserId, okRun.sessionId);
    report = await store.cleanup.cleanupDeletedSessions(10);
    assert.equal(report.cleaned, 1);
    assert.equal(await countRows(env, 'agent_receipts', 'run_id=?', [okRun.runId]), 0);
  } finally {
    await env.close();
  }
});

test('cleanup evidence: pending approval blocks until expired; approved/denied approvals resolve', async () => {
  const env = await createTestEnv();
  try {
    const store = env.store;
    const approvalBase = (seeded: SeedRun) => ({
      ownerUserId: seeded.ownerUserId,
      runId: seeded.runId,
      targetKind: 'asset',
      targetId: 'asset-1',
      definitionId: 'def-1',
      definitionVersion: 1,
      toolName: 'critique.review.cancel',
      toolVersion: 1,
      callDigest: 'digest',
      bindingDigest: 'binding',
    });

    // Pending approval blocks until the maintenance expiry sweep resolves it.
    const pendingRun = await seedRunningRun(env);
    await store.approvals.createApproval(pendingRun.guard, {
      id: 'appr-clean-pending',
      ...approvalBase(pendingRun),
      operationId: 'op-clean-pending',
      expiresAt: new Date(env.clock.value.getTime() + 1000),
    });
    await finishAndRelease(env, pendingRun);
    await store.sessions.softDeleteSession(pendingRun.ownerUserId, pendingRun.sessionId);
    let report = await store.cleanup.cleanupDeletedSessions(10);
    assert.equal(report.cleaned, 0);
    env.clock.advance(2000);
    assert.equal(await store.approvals.expirePendingApprovals(10), 1);
    report = await store.cleanup.cleanupDeletedSessions(10);
    assert.equal(report.cleaned, 1);
    assert.equal(await countRows(env, 'agent_approvals', 'run_id=?', [pendingRun.runId]), 0);

    // Approved approval (with credential) does not block cleanup.
    const approvedRun = await seedRunningRun(env);
    await store.approvals.createApproval(approvedRun.guard, {
      id: 'appr-clean-approved',
      ...approvalBase(approvedRun),
      operationId: 'op-clean-approved',
      expiresAt: new Date(env.clock.value.getTime() + 60_000),
    });
    await store.approvals.decideApproval({
      ownerUserId: approvedRun.ownerUserId,
      approvalId: 'appr-clean-approved',
      decision: 'approve',
      idempotencyKey: 'dec-clean-approved',
      credential: 'opaque',
      guard: approvedRun.guard,
    });
    await finishAndRelease(env, approvedRun);
    await store.sessions.softDeleteSession(approvedRun.ownerUserId, approvedRun.sessionId);
    report = await store.cleanup.cleanupDeletedSessions(10);
    assert.equal(report.cleaned, 1);
    assert.equal(await countRows(env, 'agent_approvals', 'run_id=?', [approvedRun.runId]), 0);
    assert.equal(await countRows(env, 'agent_approval_decisions', 'owner_user_id=?', [approvedRun.ownerUserId]), 0);

    // Denied approval does not block cleanup.
    const deniedRun = await seedRunningRun(env);
    await store.approvals.createApproval(deniedRun.guard, {
      id: 'appr-clean-denied',
      ...approvalBase(deniedRun),
      operationId: 'op-clean-denied',
      expiresAt: new Date(env.clock.value.getTime() + 60_000),
    });
    await store.approvals.decideApproval({
      ownerUserId: deniedRun.ownerUserId,
      approvalId: 'appr-clean-denied',
      decision: 'deny',
      idempotencyKey: 'dec-clean-denied',
      guard: deniedRun.guard,
    });
    await finishAndRelease(env, deniedRun);
    await store.sessions.softDeleteSession(deniedRun.ownerUserId, deniedRun.sessionId);
    report = await store.cleanup.cleanupDeletedSessions(10);
    assert.equal(report.cleaned, 1);
  } finally {
    await env.close();
  }
});

test('cleanup evidence: abandoned control release blocks until manually converged', async () => {
  const env = await createTestEnv();
  try {
    const store = env.store;
    const seeded = await seedRunningRun(env);
    await store.runs.finishRunTerminal(seeded.guard, seeded.ownerUserId, seeded.runId, { status: 'failed', errorMessage: 'x' });
    await store.sessions.softDeleteSession(seeded.ownerUserId, seeded.sessionId);
    const base = {
      ownerUserId: seeded.ownerUserId,
      runId: seeded.runId,
      taskId: seeded.taskId,
      leaseId: seeded.leaseId,
      workerId: seeded.guard.workerId,
      fence: seeded.guard.fence,
      status: 'failed' as const,
      reason: 'failed',
    };
    const delays = [30_000, 60_000, 120_000, 240_000, 300_000, 300_000, 300_000];
    for (let attempt = 1; attempt <= 7; attempt += 1) {
      await store.leases.recordReleaseAttempt({ ...base, converged: false, errorCode: 'finish_failed' });
      env.clock.advance(delays[attempt - 1]!);
    }
    const abandoned = await store.leases.recordReleaseAttempt({ ...base, converged: false, errorCode: 'finish_failed' });
    assert.equal(abandoned.state, 'abandoned');
    let report = await store.cleanup.cleanupDeletedSessions(10);
    assert.equal(report.cleaned, 0);
    assert.equal(await countRows(env, 'agent_runs', 'id=?', [seeded.runId]), 1);
    assert.equal(await countRows(env, 'agent_run_events', 'run_id=?', [seeded.runId]) > 0, true);
    // No further automatic retries are due for an abandoned row.
    assert.equal((await store.leases.listPendingControlReleases({ limit: 10, dueBefore: new Date(env.clock.value.getTime() + 3_600_000) })).length, 0);

    // Manual / late convergence releases the evidence and unblocks cleanup.
    await store.leases.recordReleaseAttempt({ ...base, converged: true });
    report = await store.cleanup.cleanupDeletedSessions(10);
    assert.equal(report.cleaned, 1);
    assert.equal(await countRows(env, 'agent_runs', 'id=?', [seeded.runId]), 0);
  } finally {
    await env.close();
  }
});

test('cleanup keyset scan: retained rows do not starve later sessions; duplicate passes never double count', async () => {
  const env = await createTestEnv();
  try {
    const store = env.store;

    // A: deleted but retained (pending control release) with the earliest updated_at.
    const retained = await seedRunningRun(env);
    await store.runs.finishRunTerminal(retained.guard, retained.ownerUserId, retained.runId, { status: 'succeeded' });
    await store.sessions.softDeleteSession(retained.ownerUserId, retained.sessionId);
    env.clock.advance(1000);

    // B, C: fully resolved deleted sessions with later updated_at values.
    const resolved: SeedRun[] = [];
    for (let i = 0; i < 2; i += 1) {
      const seeded = await seedRunningRun(env);
      await finishAndRelease(env, seeded);
      await store.sessions.softDeleteSession(seeded.ownerUserId, seeded.sessionId);
      resolved.push(seeded);
      env.clock.advance(1000);
    }

    let report = await store.cleanup.cleanupDeletedSessions(10);
    assert.equal(report.cleaned, 2);
    assert.deepEqual(report.errors, []);
    // The retained earliest row is still present; the later resolved rows were cleaned.
    assert.equal(await countRows(env, 'agent_sessions', 'id=?', [retained.sessionId]), 1);
    for (const s of resolved) {
      assert.equal(await countRows(env, 'agent_sessions', 'id=?', [s.sessionId]), 0);
    }
    // Repeating the pass is idempotent: nothing to count, retained row still present.
    report = await store.cleanup.cleanupDeletedSessions(10);
    assert.equal(report.cleaned, 0);
    assert.equal(await countRows(env, 'agent_sessions', 'id=?', [retained.sessionId]), 1);

    // Resolve the retained row and purge it exactly once.
    await store.leases.recordReleaseAttempt({
      ownerUserId: retained.ownerUserId,
      runId: retained.runId,
      taskId: retained.taskId,
      leaseId: retained.leaseId,
      workerId: retained.guard.workerId,
      fence: retained.guard.fence,
      status: 'succeeded',
      reason: 'succeeded',
      converged: true,
    });
    report = await store.cleanup.cleanupDeletedSessions(10);
    assert.equal(report.cleaned, 1);
    report = await store.cleanup.cleanupDeletedSessions(10);
    assert.equal(report.cleaned, 0);
    assert.equal(await countRows(env, 'agent_sessions', 'id=?', [retained.sessionId]), 0);
  } finally {
    await env.close();
  }
});
