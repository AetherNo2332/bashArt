import test from 'node:test';
import assert from 'node:assert/strict';
import { createTestEnv, expectCode, seedQueuedRun, seedRunningRun, unique } from './store-helpers.js';

test('control claim registration: blocks on unexpired previous writer, idempotent replay, monotonic epoch', async () => {
  const env = await createTestEnv();
  try {
    const store = env.store;
    const queued = await seedQueuedRun(env);
    const owner = 'alice';
    const runId = queued.runId;
    const expiresAt = new Date(env.clock.value.getTime() + 120_000);
    const first = await store.leases.registerControlClaim({
      ownerUserId: owner,
      runId,
      taskId: 'task-1',
      leaseId: 'lease-1',
      fence: 7,
      workerId: 'worker-1',
      expiresAt,
    });
    assert.equal(first.epoch, 1);
    assert.equal(first.fence, 7);
    assert.equal(first.writeExpiresAt, new Date(expiresAt.getTime() - 5000).toISOString().replace('.000Z', '.000000000Z'));
    const run = await store.runs.getRun(owner, runId);
    assert.equal(run.control.state, 'active');
    assert.equal(run.control.taskId, 'task-1');
    assert.equal(run.control.leaseId, 'lease-1');
    assert.equal(run.control.workerId, 'worker-1');
    assert.equal(run.control.fence, 7);
    assert.equal(run.control.epoch, 1);
    assert.equal(run.control.leaseExpiresAt, first.leaseExpiresAt);
    assert.equal(run.control.writeExpiresAt, first.writeExpiresAt);
    assert.equal((await store.leases.currentGuard(owner, runId))?.epoch, 1);
    assert.equal((await store.runs.getRunControlTask(owner, runId)), 'task-1');

    // A different claim cannot register while the old write permission is unexpired.
    await expectCode(
      store.leases.registerControlClaim({
        ownerUserId: owner,
        runId,
        taskId: 'task-2',
        leaseId: 'lease-2',
        fence: 8,
        workerId: 'worker-2',
        expiresAt,
      }),
      'lease_held',
    );
    // Even the same worker with a new fence is blocked until expiry/seal.
    await expectCode(
      store.leases.registerControlClaim({
        ownerUserId: owner,
        runId,
        taskId: 'task-2b',
        leaseId: 'lease-2b',
        fence: 8,
        workerId: 'worker-1',
        expiresAt,
      }),
      'lease_held',
    );

    // Exact same claim retry is idempotent (same epoch) and can extend, never shorten.
    const same = await store.leases.registerControlClaim({
      ownerUserId: owner,
      runId,
      taskId: 'task-1',
      leaseId: 'lease-1',
      fence: 7,
      workerId: 'worker-1',
      expiresAt: new Date(expiresAt.getTime() + 60_000),
    });
    assert.equal(same.epoch, 1);
    assert.equal(same.writeExpiresAt, new Date(expiresAt.getTime() + 60_000 - 5000).toISOString().replace('.000Z', '.000000000Z'));
    const earlier = await store.leases.registerControlClaim({
      ownerUserId: owner,
      runId,
      taskId: 'task-1',
      leaseId: 'lease-1',
      fence: 7,
      workerId: 'worker-1',
      expiresAt,
    });
    assert.equal(earlier.epoch, 1);
    assert.equal(earlier.writeExpiresAt, same.writeExpiresAt);

    // A lease that expires within the clock-skew window cannot grant a write generation.
    await expectCode(
      store.leases.registerControlClaim({
        ownerUserId: owner,
        runId: queued.runId,
        taskId: 'task-short',
        leaseId: 'lease-short',
        fence: 9,
        workerId: 'worker-short',
        expiresAt: new Date(env.clock.value.getTime() + 4000),
      }),
      'lease_lost',
    );

    // After the (extended) write deadline passes, crash takeover registers a new monotonic epoch.
    env.clock.advance(180_000);
    assert.equal(await store.leases.currentGuard(owner, runId), null);
    // The stale generation cannot re-register itself after its deadline passed.
    await expectCode(
      store.leases.registerControlClaim({
        ownerUserId: owner,
        runId,
        taskId: 'task-1',
        leaseId: 'lease-1',
        fence: 7,
        workerId: 'worker-1',
        expiresAt: new Date(env.clock.value.getTime() + 120_000),
      }),
      'lease_lost',
    );
    const expired = await store.leases.listExpiredControlClaims({ limit: 10 });
    assert.equal(expired.length, 1);
    assert.equal(expired[0]!.id, runId);
    const second = await store.leases.registerControlClaim({
      ownerUserId: owner,
      runId,
      taskId: 'task-2',
      leaseId: 'lease-2',
      fence: 8,
      workerId: 'worker-2',
      expiresAt: new Date(env.clock.value.getTime() + 120_000),
    });
    assert.equal(second.epoch, 2);
    assert.equal(second.fence, 8);
    assert.equal((await store.runs.getRun(owner, runId)).control.epoch, 2);
    assert.equal((await store.runs.getRun(owner, runId)).control.state, 'active');
    assert.equal(await store.leases.currentGuard(owner, runId) !== null, true);

    // Terminal run registration is refused (the claim should be released instead).
    await store.runs.finishRunTerminal(
      { workerId: 'worker-2', fence: 8, epoch: 2, taskId: 'task-2', leaseId: 'lease-2' },
      owner,
      runId,
      { status: 'succeeded' },
    );
    await expectCode(
      store.leases.registerControlClaim({
        ownerUserId: owner,
        runId,
        taskId: 'task-3',
        leaseId: 'lease-3',
        fence: 9,
        workerId: 'worker-3',
        expiresAt: new Date(env.clock.value.getTime() + 120_000),
      }),
      'terminal_conflict',
    );

    // Suspended owner cannot register a claim.
    const queued2 = await seedQueuedRun(env);
    env.ownerActive.value = false;
    await expectCode(
      store.leases.registerControlClaim({
        ownerUserId: owner,
        runId: queued2.runId,
        taskId: 'task-x',
        leaseId: 'lease-x',
        fence: 1,
        workerId: 'worker-1',
        expiresAt: new Date(env.clock.value.getTime() + 120_000),
      }),
      'owner_inactive',
    );
    env.ownerActive.value = true;
  } finally {
    await env.close();
  }
});

test('renew: only before the old write deadline, never changes holder/fence/epoch', async () => {
  const env = await createTestEnv();
  try {
    const store = env.store;
    const seeded = await seedRunningRun(env, 'alice', { ttlMs: 60_000 });
    const { guard, ownerUserId: owner, runId } = seeded;
    assert.equal(guard.epoch, 1);
    const initial = await store.runs.getRun(owner, runId);
    assert.equal(initial.control.writeExpiresAt, new Date(env.clock.value.getTime() + 55_000).toISOString().replace('.000Z', '.000000000Z'));

    // Renew at +50s: still before the old deadline.
    env.clock.advance(50_000);
    const renewed = await store.leases.renewControlClaim({
      ownerUserId: owner,
      runId,
      workerId: guard.workerId,
      fence: guard.fence,
      epoch: guard.epoch,
      taskId: seeded.taskId,
      leaseId: seeded.leaseId,
      expiresAt: new Date(env.clock.value.getTime() + 120_000),
    });
    assert.equal(renewed.epoch, 1);
    assert.equal(renewed.workerId, guard.workerId);
    assert.equal(renewed.fence, guard.fence);
    assert.equal(renewed.writeExpiresAt, new Date(env.clock.value.getTime() + 115_000).toISOString().replace('.000Z', '.000000000Z'));
    const afterRenew = await store.runs.getRun(owner, runId);
    assert.equal(afterRenew.control.epoch, 1);
    assert.equal(afterRenew.control.workerId, guard.workerId);
    assert.equal(afterRenew.control.fence, guard.fence);
    assert.notEqual(afterRenew.control.renewedAt, null);

    // A stale fence/epoch or wrong worker cannot renew.
    await expectCode(
      store.leases.renewControlClaim({
        ownerUserId: owner,
        runId,
        workerId: guard.workerId,
        fence: guard.fence + 1,
        epoch: guard.epoch,
        expiresAt: new Date(env.clock.value.getTime() + 120_000),
      }),
      'lease_lost',
    );
    await expectCode(
      store.leases.renewControlClaim({
        ownerUserId: owner,
        runId,
        workerId: guard.workerId,
        fence: guard.fence,
        epoch: guard.epoch + 1,
        expiresAt: new Date(env.clock.value.getTime() + 120_000),
      }),
      'lease_lost',
    );
    await expectCode(
      store.leases.renewControlClaim({
        ownerUserId: owner,
        runId,
        workerId: 'other-worker',
        fence: guard.fence,
        epoch: guard.epoch,
        expiresAt: new Date(env.clock.value.getTime() + 120_000),
      }),
      'lease_lost',
    );

    // After the old write deadline, renew is refused (and the run's old writer cannot write).
    env.clock.advance(120_000);
    await expectCode(
      store.leases.renewControlClaim({
        ownerUserId: owner,
        runId,
        workerId: guard.workerId,
        fence: guard.fence,
        epoch: guard.epoch,
        expiresAt: new Date(env.clock.value.getTime() + 120_000),
      }),
      'lease_lost',
    );
    await expectCode(store.runs.appendRunEvent(guard, owner, runId, 'status', '{}'), 'lease_lost');

    // A suspended owner cannot renew a claim.
    env.ownerActive.value = false;
    await expectCode(
      store.leases.renewControlClaim({
        ownerUserId: owner,
        runId,
        workerId: guard.workerId,
        fence: guard.fence,
        epoch: guard.epoch,
        expiresAt: new Date(env.clock.value.getTime() + 120_000),
      }),
      'owner_inactive',
    );
    env.ownerActive.value = true;
  } finally {
    await env.close();
  }
});

test('planned handoff: seal old writer before new claim; old guard writes zero mutation', async () => {
  const env = await createTestEnv();
  try {
    const store = env.store;
    const seeded = await seedRunningRun(env);
    const { guard, ownerUserId: owner, runId } = seeded;
    await store.runs.appendRunEvent(guard, owner, runId, 'status', JSON.stringify({ status: 'a' }));
    const seqBefore = (await store.runs.getRun(owner, runId)).latestSeq;

    // Only the current holder can seal.
    await expectCode(
      store.leases.sealControlClaim({
        ownerUserId: owner,
        runId,
        workerId: 'not-holder',
        fence: guard.fence,
        epoch: guard.epoch,
      }),
      'lease_lost',
    );
    await expectCode(
      store.leases.sealControlClaim({
        ownerUserId: owner,
        runId,
        workerId: guard.workerId,
        fence: guard.fence + 1,
        epoch: guard.epoch,
      }),
      'lease_lost',
    );

    const sealed = await store.leases.sealControlClaim({
      ownerUserId: owner,
      runId,
      workerId: guard.workerId,
      fence: guard.fence,
      epoch: guard.epoch,
      taskId: seeded.taskId,
      leaseId: seeded.leaseId,
    });
    assert.equal(sealed.control.state, 'sealed');
    assert.notEqual(sealed.control.sealedAt, null);
    assert.equal(sealed.control.writeExpiresAt, sealed.control.sealedAt);
    // Sealing is idempotent for the same holder.
    assert.equal(
      (await store.leases.sealControlClaim({
        ownerUserId: owner,
        runId,
        workerId: guard.workerId,
        fence: guard.fence,
        epoch: guard.epoch,
      })).control.state,
      'sealed',
    );

    // Old writer can no longer write after the seal.
    await expectCode(store.runs.appendRunEvent(guard, owner, runId, 'status', '{}'), 'lease_lost');
    await expectCode(store.runs.finishRunTerminal(guard, owner, runId, { status: 'succeeded' }), 'lease_lost');
    assert.equal((await store.runs.getRun(owner, runId)).latestSeq, seqBefore);
    // Nor can the sealed generation resurrect itself by re-registering the same claim.
    await expectCode(
      store.leases.registerControlClaim({
        ownerUserId: owner,
        runId,
        taskId: seeded.taskId,
        leaseId: seeded.leaseId,
        fence: guard.fence,
        workerId: guard.workerId,
        expiresAt: new Date(env.clock.value.getTime() + 120_000),
      }),
      'lease_lost',
    );

    // New claim can register after the seal even though the old Task lease deadline has not passed.
    const next = await store.leases.registerControlClaim({
      ownerUserId: owner,
      runId,
      taskId: 'task-new',
      leaseId: 'lease-new',
      fence: 8,
      workerId: 'worker-2',
      expiresAt: new Date(env.clock.value.getTime() + 120_000),
    });
    assert.equal(next.epoch, 2);
    const newGuard = { workerId: 'worker-2', fence: 8, epoch: 2, taskId: 'task-new', leaseId: 'lease-new' };
    const seq = await store.runs.appendRunEvent(newGuard, owner, runId, 'status', JSON.stringify({ status: 'b' }));
    assert.equal(seq, seqBefore + 1);

    // Old guard still fails after the new holder registered.
    await expectCode(store.runs.appendRunEvent(guard, owner, runId, 'status', '{}'), 'lease_lost');
    assert.equal((await store.runs.getRun(owner, runId)).control.epoch, 2);
    assert.equal((await store.runs.getRun(owner, runId)).latestSeq, seqBefore + 1);
  } finally {
    await env.close();
  }
});

test('crash takeover: expired old writer has zero mutations; new generation writes continue seq', async () => {
  const env = await createTestEnv();
  try {
    const store = env.store;
    const seeded = await seedRunningRun(env, 'alice', { ttlMs: 30_000 });
    const { guard, ownerUserId: owner, runId } = seeded;
    await store.runs.appendRunEvent(guard, owner, runId, 'status', JSON.stringify({ n: 1 }));

    // Advance past write_expires_at = start + 25s.
    env.clock.advance(26_000);
    const snapshotBefore = await snapshotTables(env);
    // The expired generation cannot re-register its stale claim.
    await expectCode(
      store.leases.registerControlClaim({
        ownerUserId: owner,
        runId,
        taskId: seeded.taskId,
        leaseId: seeded.leaseId,
        fence: guard.fence,
        workerId: guard.workerId,
        expiresAt: new Date(env.clock.value.getTime() + 120_000),
      }),
      'lease_lost',
    );
    await expectCode(store.runs.appendRunEvent(guard, owner, runId, 'status', JSON.stringify({ n: 2 })), 'lease_lost');
    await expectCode(store.runs.appendWorkerEvents(guard, owner, runId, [{ eventId: 'late', kind: 'status', status: 'late' }]), 'lease_lost');
    await expectCode(store.runs.saveRunSnapshot(guard, owner, runId, '{"late":true}'), 'lease_lost');
    await expectCode(store.runs.confirmRunSeq(guard, owner, runId, 1), 'lease_lost');
    await expectCode(store.runs.saveRunCheckpoint(guard, owner, runId, { compactionId: 'late', summary: 'late', replacesThroughIndex: 0, tokensBefore: 0, tokensAfter: 0 }), 'lease_lost');
    await expectCode(store.runs.saveToolBatch(guard, owner, runId, 'late-batch', JSON.stringify({ batch_id: 'late-batch' })), 'lease_lost');
    await expectCode(store.runs.markRunRunning(guard, owner, runId), 'lease_lost');
    await expectCode(store.runs.finishRunTerminal(guard, owner, runId, { status: 'succeeded' }), 'lease_lost');
    assert.deepEqual(await snapshotTables(env), snapshotBefore);

    // New holder registers after expiry; old guard still cannot write.
    const next = await store.leases.registerControlClaim({
      ownerUserId: owner,
      runId,
      taskId: 'task-new',
      leaseId: 'lease-new',
      fence: 9,
      workerId: 'worker-2',
      expiresAt: new Date(env.clock.value.getTime() + 120_000),
    });
    assert.equal(next.epoch, 2);
    const newGuard = { workerId: 'worker-2', fence: 9, epoch: 2, taskId: 'task-new', leaseId: 'lease-new' };
    await expectCode(store.runs.appendRunEvent(guard, owner, runId, 'status', '{}'), 'lease_lost');
    const seq = await store.runs.appendRunEvent(newGuard, owner, runId, 'status', JSON.stringify({ n: 2 }));
    assert.equal(seq, 2);
    const events = await store.runs.listRunEventsAfter(owner, runId, 0);
    assert.deepEqual(events.map((e) => e.seq), [1, 2]);
    assert.equal(JSON.parse(events[1]!.payloadJson).n, 2);
  } finally {
    await env.close();
  }
});

test('guarded writes: expired writer is refused with zero mutation across events, receipts and approvals', async () => {
  const env = await createTestEnv();
  try {
    const store = env.store;
    const seeded = await seedRunningRun(env, 'alice', { ttlMs: 20_000 });
    const { guard, ownerUserId: owner, runId } = seeded;
    const approval = await store.approvals.createApproval(guard, {
      id: 'appr-guarded',
      ownerUserId: owner,
      runId,
      operationId: 'op-guarded',
      targetKind: 'asset',
      targetId: 'asset-1',
      definitionId: 'def-1',
      definitionVersion: 1,
      toolName: 'critique.review.cancel',
      toolVersion: 1,
      callDigest: 'digest',
      bindingDigest: 'binding',
      expiresAt: new Date(env.clock.value.getTime() + 60_000),
    });
    assert.equal(approval.status, 'pending');
    const receipt = await store.receipts.beginReceipt(guard, {
      operationKey: 'op-guarded',
      ownerUserId: owner,
      runId,
      callId: 'call-guarded',
      toolName: 'critique.review.cancel',
      toolVersion: 1,
      requestDigest: 'digest',
    });
    assert.equal(receipt.created, true);

    env.clock.advance(16_000); // write_expires_at was start + 15s
    const before = await snapshotTables(env);
    await expectCode(
      store.approvals.decideApproval({
        ownerUserId: owner,
        approvalId: 'appr-guarded',
        decision: 'approve',
        idempotencyKey: 'dec-guarded',
        credential: 'opaque',
        guard,
      }),
      'lease_lost',
    );
    await expectCode(
      store.approvals.consumeApproval({
        guard,
        ownerUserId: owner,
        approvalId: 'appr-guarded',
        bindingDigest: 'binding',
      }),
      'lease_lost',
    );
    await expectCode(
      store.receipts.completeReceipt(guard, owner, 'op-guarded', JSON.stringify({ ok: true })),
      'lease_lost',
    );
    await expectCode(
      store.receipts.failReceipt(guard, owner, 'op-guarded', JSON.stringify({ ok: false })),
      'lease_lost',
    );
    await expectCode(
      store.approvals.createApproval(guard, {
        id: 'appr-guarded-2',
        ownerUserId: owner,
        runId,
        operationId: 'op-guarded-2',
        targetKind: 'asset',
        targetId: 'asset-1',
        definitionId: 'def-1',
        definitionVersion: 1,
        toolName: 'critique.review.cancel',
        toolVersion: 1,
        callDigest: 'digest',
        bindingDigest: 'binding',
        expiresAt: new Date(env.clock.value.getTime() + 60_000),
      }),
      'lease_lost',
    );
    await expectCode(
      store.receipts.beginReceipt(guard, {
        operationKey: 'op-guarded-2',
        ownerUserId: owner,
        runId,
        callId: 'call-guarded-2',
        toolName: 'critique.review.cancel',
        toolVersion: 1,
        requestDigest: 'digest',
      }),
      'lease_lost',
    );
    assert.deepEqual(await snapshotTables(env), before);
    assert.equal((await store.approvals.getApproval(owner, 'appr-guarded')).status, 'pending');
    assert.equal((await store.receipts.getReceipt(owner, 'op-guarded')).status, 'intent');
  } finally {
    await env.close();
  }
});

test('release attempts: 30s..5m backoff, 8th failure abandoned, manual convergence, pending scan', async () => {
  const env = await createTestEnv();
  try {
    const store = env.store;
    const seeded = await seedRunningRun(env);
    const { guard, ownerUserId: owner, runId, taskId, leaseId, workerId, fence } = {
      ...seeded,
      workerId: seeded.guard.workerId,
      fence: seeded.guard.fence,
    };
    const terminal = await store.runs.finishRunTerminal(guard, owner, runId, { status: 'succeeded', errorMessage: 'boom' });
    assert.equal(terminal.releasePending, true);
    assert.equal(terminal.run.control.releaseState, 'pending');
    assert.equal(terminal.run.control.releaseAttempt, 0);
    assert.equal(terminal.run.control.releaseNextAttemptAt, terminal.run.updatedAt);

    let pending = await store.leases.listPendingControlReleases({ limit: 10 });
    assert.equal(pending.length, 1);
    assert.equal(pending[0]!.taskId, taskId);
    assert.equal(pending[0]!.leaseId, leaseId);
    assert.equal(pending[0]!.workerId, workerId);
    assert.equal(pending[0]!.fence, fence);
    assert.equal(pending[0]!.status, 'succeeded');

    const base = {
      ownerUserId: owner,
      runId,
      taskId,
      leaseId,
      workerId,
      fence,
      status: 'succeeded' as const,
      reason: 'succeeded',
    };
    const expectedDelays = [30_000, 60_000, 120_000, 240_000, 300_000, 300_000, 300_000];
    for (let attempt = 1; attempt <= 7; attempt += 1) {
      const result = await store.leases.recordReleaseAttempt({ ...base, converged: false, errorCode: 'finish_failed' });
      assert.equal(result.state, 'pending');
      assert.equal(result.attempt, attempt);
      assert.equal(result.nextAttemptAt, new Date(env.clock.value.getTime() + expectedDelays[attempt - 1]!).toISOString().replace('.000Z', '.000000000Z'));
      // Not due yet.
      assert.equal((await store.leases.listPendingControlReleases({ limit: 10 })).length, 0);
      env.clock.advance(expectedDelays[attempt - 1]!);
      pending = await store.leases.listPendingControlReleases({ limit: 10 });
      assert.equal(pending.length, 1);
    }
    const abandoned = await store.leases.recordReleaseAttempt({ ...base, converged: false, errorCode: 'finish_failed' });
    assert.equal(abandoned.state, 'abandoned');
    assert.equal(abandoned.attempt, 8);
    assert.equal(abandoned.nextAttemptAt, null);
    assert.equal(abandoned.run.control.state, 'abandoned');
    assert.equal(abandoned.run.control.releaseError, 'finish_failed');
    assert.equal((await store.leases.listPendingControlReleases({ limit: 10 })).length, 0);
    // Further failures keep the abandoned evidence and do not retry.
    const stillAbandoned = await store.leases.recordReleaseAttempt({ ...base, converged: false, errorCode: 'x' });
    assert.equal(stillAbandoned.state, 'abandoned');
    assert.equal(stillAbandoned.attempt, 8);

    // A late successful convergence (manual reconciliation) moves the trace to released.
    const converged = await store.leases.recordReleaseAttempt({ ...base, converged: true });
    assert.equal(converged.state, 'released');
    assert.equal(converged.run.control.state, 'released');
    assert.notEqual(converged.run.control.releaseAt, null);
    const again = await store.leases.recordReleaseAttempt({ ...base, converged: false, errorCode: 'x' });
    assert.equal(again.state, 'released');
    assert.equal(again.attempt, converged.attempt);

    // A mismatched task/fence cannot record a release; a non-terminal run cannot either.
    const queued = await seedQueuedRun(env);
    await expectCode(
      store.leases.recordReleaseAttempt({ ...base, runId: queued.runId, converged: true }),
      'conflict',
    );
    await expectCode(
      store.leases.recordReleaseAttempt({ ...base, fence: fence + 1, converged: true }),
      'conflict',
    );
  } finally {
    await env.close();
  }
});

test('maintenance: expire approvals, retry releases, then cleanup; restart rescans immediately', async () => {
  const env = await createTestEnv();
  try {
    const store = env.store;
    const seeded = await seedRunningRun(env);
    const { guard, ownerUserId: owner, runId, taskId, leaseId } = seeded;
    const workerId = seeded.guard.workerId;
    const fence = seeded.guard.fence;
    // Pending approval with a short TTL blocks cleanup until it expires.
    await store.approvals.createApproval(guard, {
      id: 'appr-maint',
      ownerUserId: owner,
      runId,
      operationId: 'op-maint',
      targetKind: 'asset',
      targetId: 'asset-1',
      definitionId: 'def-1',
      definitionVersion: 1,
      toolName: 'critique.review.cancel',
      toolVersion: 1,
      callDigest: 'digest',
      bindingDigest: 'binding',
      expiresAt: new Date(env.clock.value.getTime() + 1000),
    });
    await store.runs.finishRunTerminal(guard, owner, runId, { status: 'succeeded' });
    await store.sessions.softDeleteSession(owner, seeded.sessionId);

    // First pass: release fails -> pending with 30s backoff; approval not yet expired; nothing cleaned.
    const failingPort = {
      async release(): Promise<{ converged: boolean }> {
        throw Object.assign(new Error('platform unavailable'), { code: 'unavailable' });
      },
    };
    let report = await store.maintenance.runMaintenance({ limit: 10, releaseControl: failingPort });
    assert.equal(report.pendingReleasesFailed, 1);
    assert.equal(report.pendingReleasesConverged, 0);
    assert.equal(report.pendingReleasesAbandoned, 0);
    assert.equal(report.expiredApprovals, 0);
    assert.equal(report.cleanedSessions, 0);
    assert.deepEqual(report.errors, []);
    let run = await store.runs.getRun(owner, runId);
    assert.equal(run.control.releaseAttempt, 1);
    assert.equal(run.control.releaseError, 'unavailable');
    assert.equal(run.control.releaseNextAttemptAt, new Date(env.clock.value.getTime() + 30_000).toISOString().replace('.000Z', '.000000000Z'));

    // Before the backoff deadline: not retried, approval still pending.
    env.clock.advance(1000);
    report = await store.maintenance.runMaintenance({ limit: 10, releaseControl: failingPort });
    assert.equal(report.pendingReleasesFailed, 0);
    assert.equal(report.expiredApprovals, 1);
    assert.equal(report.cleanedSessions, 0);

    // At the backoff deadline: successful release then cleanup in the same pass.
    env.clock.advance(30_000);
    const calls: string[] = [];
    const successPort = {
      async release(input: { runId: string; taskId: string; fence: number }): Promise<{ converged: boolean; already: boolean }> {
        calls.push(`${input.runId}:${input.taskId}:${input.fence}`);
        return { converged: true, already: false };
      },
    };
    report = await store.maintenance.runMaintenance({ limit: 10, releaseControl: successPort });
    assert.deepEqual(calls, [`${runId}:${taskId}:${fence}`]);
    assert.equal(report.pendingReleasesConverged, 1);
    assert.equal(report.cleanedSessions, 1);
    assert.equal(report.expiredApprovals, 0);
    await expectCode(store.runs.getRun(owner, runId), 'not_found');
    assert.equal(await store.sessions.getSession(owner, seeded.sessionId).then(() => true, (e: { code?: string }) => e.code), 'not_found');
  } finally {
    await env.close();
  }
});

test('maintenance: startup immediate scan after restart retries durable pending release', async () => {
  const env = await createTestEnv();
  try {
    const seeded = await seedRunningRun(env);
    const { guard, ownerUserId: owner, runId, taskId, leaseId } = seeded;
    const workerId = seeded.guard.workerId;
    const fence = seeded.guard.fence;
    await env.store.runs.finishRunTerminal(guard, owner, runId, { status: 'failed', errorMessage: 'x' });
    // Simulate a crash after the terminal transaction: close and reopen the same Agent file.
    const path = env.path;
    const clock = env.clock;
    await env.store.close();
    const { createAgentStore, createSqliteDb } = await import('../src/store/index.js');
    const db2 = createSqliteDb(path);
    const store2 = await createAgentStore({
      db: db2,
      ownerGate: async () => true,
      runOccupancy: async () => false,
      now: () => clock.value,
      leaseSkewMs: 5000,
    });
    try {
      const pending = await store2.leases.listPendingControlReleases({ limit: 10 });
      assert.equal(pending.length, 1);
      const port = {
        async release(): Promise<{ converged: boolean; already: boolean }> {
          return { converged: true, already: true };
        },
      };
      // Immediate first sweep (no delay) converges the durable row.
      const report = await store2.maintenance.runMaintenance({ limit: 10, releaseControl: port });
      assert.equal(report.pendingReleasesConverged, 1);
      const run = await store2.runs.getRun(owner, runId);
      assert.equal(run.control.releaseState, 'released');
      assert.equal(run.control.state, 'released');
      assert.equal(run.control.taskId, taskId);
      assert.equal(run.control.leaseId, leaseId);
      assert.equal(run.control.fence, fence);
    } finally {
      await store2.close();
    }
  } finally {
    // env.close() would close an already closed db; the temp dir still needs removing.
    const { rmSync } = await import('node:fs');
    rmSync(env.dir, { recursive: true, force: true });
  }
});

test('startMaintenanceLoop: immediate startup sweep retries release then cleans; stop cancels future sweeps', async () => {
  const env = await createTestEnv();
  try {
    const seeded = await seedRunningRun(env);
    await env.store.runs.finishRunTerminal(seeded.guard, seeded.ownerUserId, seeded.runId, { status: 'succeeded' });
    await env.store.sessions.softDeleteSession(seeded.ownerUserId, seeded.sessionId);
    const { startMaintenanceLoop } = await import('../src/store/index.js');
    const calls: string[] = [];
    const loop = startMaintenanceLoop(env.store.maintenance, {
      intervalMs: 60_000,
      limit: 10,
      releaseControl: {
        async release(input: { runId: string }): Promise<{ converged: boolean; already: boolean }> {
          calls.push(input.runId);
          return { converged: true, already: false };
        },
      },
    });
    try {
      // The first sweep starts immediately (no initial interval delay).
      const report = await loop.firstSweep;
      assert.deepEqual(calls, [seeded.runId]);
      assert.equal(report.pendingReleasesConverged, 1);
      assert.equal(report.cleanedSessions, 1);
      assert.equal(report.errors.length, 0);
      await expectCode(env.store.runs.getRun(seeded.ownerUserId, seeded.runId), 'not_found');
    } finally {
      loop.stop();
    }
    // stop() cancels the scheduled interval; no extra release calls arrive.
    await new Promise((resolve) => setTimeout(resolve, 30));
    assert.equal(calls.length, 1);
  } finally {
    await env.close();
  }
});

test('maintenance backoff helpers: 30s..5m maintenance and release schedules', async () => {
  const { maintenanceBackoffMs, releaseBackoffMs } = await import('../src/store/index.js');
  assert.deepEqual(
    [1, 2, 3, 4, 5, 6, 9].map((n) => releaseBackoffMs(n)),
    [30_000, 60_000, 120_000, 240_000, 300_000, 300_000, 300_000],
  );
  assert.deepEqual(
    [1, 2, 3, 4, 5, 6].map((n) => maintenanceBackoffMs(n)),
    [30_000, 60_000, 120_000, 240_000, 300_000, 300_000],
  );
  assert.equal(maintenanceBackoffMs(1, 1000, 5000), 1000);
  assert.equal(maintenanceBackoffMs(4, 1000, 5000), 5000);
});

test('release attempt adopts the first claim observed for an unbound terminal run (late Task claim)', async () => {
  const env = await createTestEnv();
  try {
    const store = env.store;
    const queued = await seedQueuedRun(env);
    const canceled = await store.runs.cancelRun('alice', queued.runId, 'canceled before claim');
    assert.equal(canceled.run.control.taskId, '');
    assert.equal(canceled.run.control.releaseState, '');

    // A queued Task for the already-terminal run is claimed and released; the
    // store adopts the claim so the attempt is durable and E2 can retry it.
    const first = await store.leases.recordReleaseAttempt({
      ownerUserId: 'alice',
      runId: queued.runId,
      taskId: 'late-task',
      leaseId: 'late-lease',
      workerId: 'late-worker',
      fence: 21,
      status: 'canceled',
      reason: 'run already terminal',
      converged: false,
      errorCode: 'unavailable',
    });
    assert.equal(first.state, 'pending');
    assert.equal(first.run.control.taskId, 'late-task');
    assert.equal(first.run.control.leaseId, 'late-lease');
    assert.equal(first.run.control.workerId, 'late-worker');
    assert.equal(first.run.control.fence, 21);
    assert.equal(first.run.control.releaseAttempt, 1);
    assert.equal(first.run.control.releaseError, 'unavailable');
    const pending = await store.leases.listPendingControlReleases({ limit: 10, dueBefore: new Date(env.clock.value.getTime() + 60_000) });
    assert.equal(pending.length, 1);
    assert.equal(pending[0]!.runId, queued.runId);
    assert.equal(pending[0]!.leaseId, 'late-lease');

    const converged = await store.leases.recordReleaseAttempt({
      ownerUserId: 'alice',
      runId: queued.runId,
      taskId: 'late-task',
      leaseId: 'late-lease',
      workerId: 'late-worker',
      fence: 21,
      status: 'canceled',
      reason: 'run already terminal',
      converged: true,
      already: true,
    });
    assert.equal(converged.state, 'released');
    assert.equal(converged.run.control.state, 'released');
    assert.equal((await store.leases.listPendingControlReleases({ limit: 10, dueBefore: new Date(env.clock.value.getTime() + 60_000) })).length, 0);
  } finally {
    await env.close();
  }
});

/** Snapshot every mutable table for zero-mutation assertions. */
async function snapshotTables(env: Awaited<ReturnType<typeof createTestEnv>>): Promise<Record<string, unknown[]>> {
  const tables = [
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
  ];
  const out: Record<string, unknown[]> = {};
  for (const table of tables) {
    const rows = await env.db.query<Record<string, unknown>>(`SELECT * FROM ${table}`);
    out[table] = rows.map((row) => ({ ...row }));
  }
  return out;
}
