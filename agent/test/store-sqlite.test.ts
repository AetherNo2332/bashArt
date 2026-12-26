import test from 'node:test';
import assert from 'node:assert/strict';
import { createTestEnv, expectCode, seedQueuedRun, seedRunningRun, unique } from './store-helpers.js';

test('first send: atomic session+queue+message+send_request, replay, conflict, continuation', async () => {
  const env = await createTestEnv();
  try {
    const store = env.store;
    const first = await store.sessions.sendFirst({
      ownerUserId: 'alice',
      idempotencyKey: 'send-1',
      fingerprint: 'fp-1',
      text: 'hello   world',
      scopeType: 'asset',
      scopeId: 'asset-1',
      definitionId: 'def-1',
      definitionVersion: 1,
    });
    assert.equal(first.replayed, false);
    assert.equal(first.revision, 1);
    const session = await store.sessions.getSession('alice', first.sessionId);
    assert.equal(session.ownerUserId, 'alice');
    assert.equal(session.title, 'hello world');
    assert.equal(session.status, 'active');
    assert.equal(session.deletedAt, null);
    const queue = await store.sessions.getQueue('alice', first.sessionId);
    assert.equal(queue.queue.revision, 1);
    assert.equal(queue.queue.paused, false);
    assert.equal(queue.queue.activeRunId, '');
    assert.equal(queue.messages.length, 1);
    assert.equal(queue.messages[0]!.id, first.messageId);
    assert.equal(queue.messages[0]!.status, 'queued');
    const sendRows = await env.db.query<{ n: number }>(`SELECT COUNT(*) AS n FROM agent_send_requests`);
    assert.equal(Number(sendRows[0]!.n), 1);

    // Same key + same body replays the original result without a new message.
    const replay = await store.sessions.sendFirst({
      ownerUserId: 'alice',
      idempotencyKey: 'send-1',
      fingerprint: 'fp-1',
      text: 'hello   world',
      scopeType: 'asset',
      scopeId: 'asset-1',
      definitionId: 'def-1',
      definitionVersion: 1,
    });
    assert.equal(replay.replayed, true);
    assert.equal(replay.sessionId, first.sessionId);
    assert.equal(replay.messageId, first.messageId);
    assert.equal(replay.revision, 1);
    assert.equal((await store.sessions.getQueue('alice', first.sessionId)).messages.length, 1);

    // Same key + different body is refused.
    await expectCode(
      store.sessions.sendFirst({
        ownerUserId: 'alice',
        idempotencyKey: 'send-1',
        fingerprint: 'fp-different',
        text: 'other',
        scopeType: 'asset',
        scopeId: 'asset-1',
        definitionId: 'def-1',
        definitionVersion: 1,
      }),
      'idempotency_conflict',
    );

    // Continuation on the same session increments the queue revision.
    const cont = await store.sessions.sendFirst({
      ownerUserId: 'alice',
      idempotencyKey: 'send-2',
      fingerprint: 'fp-2',
      text: 'follow up',
      sessionId: first.sessionId,
    });
    assert.equal(cont.sessionId, first.sessionId);
    assert.equal(cont.revision, 2);
    assert.equal(cont.replayed, false);
    assert.equal((await store.sessions.getQueue('alice', first.sessionId)).messages.length, 2);

    // A continuation may not silently switch scope or definition binding.
    await expectCode(
      store.sessions.sendFirst({
        ownerUserId: 'alice',
        idempotencyKey: 'send-3',
        fingerprint: 'fp-3',
        text: 'wrong scope',
        sessionId: first.sessionId,
        scopeType: 'asset',
        scopeId: 'asset-other',
      }),
      'conflict',
    );
    await expectCode(
      store.sessions.sendFirst({
        ownerUserId: 'alice',
        idempotencyKey: 'send-4',
        fingerprint: 'fp-4',
        text: 'wrong definition',
        sessionId: first.sessionId,
        definitionId: 'def-1',
        definitionVersion: 2,
      }),
      'conflict',
    );

    // Owner isolation.
    await expectCode(store.sessions.getSession('bob', first.sessionId), 'not_found');
    await expectCode(store.sessions.getQueue('bob', first.sessionId), 'not_found');
    await expectCode(
      store.sessions.sendFirst({
        ownerUserId: 'bob',
        idempotencyKey: 'send-1',
        fingerprint: 'fp-1',
        text: 'hello',
        sessionId: first.sessionId,
      }),
      'not_found',
    );
  } finally {
    await env.close();
  }
});

test('owner gate: suspended owner refused for new work, pause allowed, committed replay returns original', async () => {
  const env = await createTestEnv();
  try {
    const store = env.store;
    const first = await store.sessions.sendFirst({
      ownerUserId: 'alice',
      idempotencyKey: 'k1',
      fingerprint: 'fp1',
      text: 'first',
      scopeType: 'asset',
      scopeId: 'asset-1',
      definitionId: 'def-1',
      definitionVersion: 1,
    });
    const { runId } = await seedQueuedRun(env, 'alice');
    env.ownerActive.value = false;

    // New send and continuation refused; nothing written.
    await expectCode(
      store.sessions.sendFirst({
        ownerUserId: 'alice',
        idempotencyKey: 'k2',
        fingerprint: 'fp2',
        text: 'new',
        scopeType: 'asset',
        scopeId: 'asset-1',
        definitionId: 'def-1',
        definitionVersion: 1,
      }),
      'owner_inactive',
    );
    await expectCode(
      store.sessions.sendFirst({
        ownerUserId: 'alice',
        idempotencyKey: 'k3',
        fingerprint: 'fp3',
        text: 'continue',
        sessionId: first.sessionId,
      }),
      'owner_inactive',
    );
    // Committed replay still returns the original result.
    const replay = await store.sessions.sendFirst({
      ownerUserId: 'alice',
      idempotencyKey: 'k1',
      fingerprint: 'fp1',
      text: 'first',
      scopeType: 'asset',
      scopeId: 'asset-1',
      definitionId: 'def-1',
      definitionVersion: 1,
    });
    assert.equal(replay.replayed, true);
    assert.equal(replay.messageId, first.messageId);

    // Pausing stays allowed; resuming and promoting do not.
    const paused = await store.sessions.updateQueue({
      ownerUserId: 'alice',
      sessionId: first.sessionId,
      expectedRevision: first.revision,
      paused: true,
    });
    assert.equal(paused.paused, true);
    assert.equal(paused.revision, 2);
    await expectCode(
      store.sessions.updateQueue({
        ownerUserId: 'alice',
        sessionId: first.sessionId,
        expectedRevision: 2,
        paused: false,
      }),
      'owner_inactive',
    );
    await expectCode(
      store.sessions.updateQueue({
        ownerUserId: 'alice',
        sessionId: first.sessionId,
        expectedRevision: 2,
        promoteMessageId: first.messageId,
      }),
      'owner_inactive',
    );

    // Claiming / creating / starting are refused.
    await expectCode(store.sessions.claimQueuedMessage('alice', first.sessionId, first.messageId, 2), 'owner_inactive');
    await expectCode(
      store.runs.createRun({
        ownerUserId: 'alice',
        sessionId: first.sessionId,
        scopeType: 'asset',
        scopeId: 'asset-1',
        definitionId: 'def-1',
        definitionVersion: 1,
      }),
      'owner_inactive',
    );
    await expectCode(
      store.runs.startRunForMessage({
        ownerUserId: 'alice',
        sessionId: first.sessionId,
        messageId: first.messageId,
        runId: unique('run'),
      }),
      'owner_inactive',
    );
    // registerControlClaim is also a claim; a suspended owner cannot register.
    await expectCode(
      store.leases.registerControlClaim({
        ownerUserId: 'alice',
        runId,
        taskId: unique('task'),
        leaseId: unique('lease'),
        fence: 3,
        workerId: 'worker-1',
        expiresAt: new Date(env.clock.value.getTime() + 120_000),
      }),
      'owner_inactive',
    );
    // The paused message was not claimed by the rejected calls.
    const queue = await store.sessions.getQueue('alice', first.sessionId);
    assert.equal(queue.queue.revision, 2);
    assert.equal(queue.messages[0]!.status, 'queued');

    // Re-activation resumes normal dispatch exactly once.
    env.ownerActive.value = true;
    const resumed = await store.sessions.updateQueue({
      ownerUserId: 'alice',
      sessionId: first.sessionId,
      expectedRevision: 2,
      paused: false,
    });
    assert.equal(resumed.revision, 3);
    const claimed = await store.sessions.claimQueuedMessage('alice', first.sessionId, first.messageId, 3);
    assert.equal(claimed.status, 'claimed');
    await expectCode(store.sessions.claimQueuedMessage('alice', first.sessionId, first.messageId, 4), 'conflict');
  } finally {
    await env.close();
  }
});

test('queue revision CAS: edit, withdraw, pause, promote, paused claim', async () => {
  const env = await createTestEnv();
  try {
    const store = env.store;
    const send = await store.sessions.sendFirst({
      ownerUserId: 'alice',
      idempotencyKey: 'k',
      fingerprint: 'fp',
      text: 'original',
      scopeType: 'asset',
      scopeId: 'asset-1',
      definitionId: 'def-1',
      definitionVersion: 1,
    });
    let revision = send.revision;

    // Edit under revision CAS.
    await expectCode(
      store.sessions.editQueuedMessage({
        ownerUserId: 'alice',
        sessionId: send.sessionId,
        messageId: send.messageId,
        expectedRevision: revision + 1,
        text: 'nope',
      }),
      'conflict',
    );
    const edited = await store.sessions.editQueuedMessage({
      ownerUserId: 'alice',
      sessionId: send.sessionId,
      messageId: send.messageId,
      expectedRevision: revision,
      text: 'edited',
      selectionsJson: '[{"id":"x"}]',
    });
    assert.equal(edited.text, 'edited');
    assert.equal(edited.selectionsJson, '[{"id":"x"}]');
    revision = edited.revision;
    assert.equal(revision, 2);

    // Pause under CAS; a normal claim is refused while paused.
    const paused = await store.sessions.updateQueue({
      ownerUserId: 'alice',
      sessionId: send.sessionId,
      expectedRevision: revision,
      paused: true,
    });
    revision = paused.revision;
    await expectCode(
      store.sessions.claimQueuedMessage('alice', send.sessionId, send.messageId, revision),
      'queue_paused',
    );
    // Explicit promotion passes through the paused queue.
    const promoted = await store.sessions.updateQueue({
      ownerUserId: 'alice',
      sessionId: send.sessionId,
      expectedRevision: revision,
      promoteMessageId: send.messageId,
    });
    revision = promoted.revision;
    const claimed = await store.sessions.claimQueuedMessage('alice', send.sessionId, send.messageId, revision);
    assert.equal(claimed.status, 'claimed');
    revision = claimed.revision;
    // Claimed messages are not editable/withdrawable.
    await expectCode(
      store.sessions.editQueuedMessage({
        ownerUserId: 'alice',
        sessionId: send.sessionId,
        messageId: send.messageId,
        expectedRevision: revision,
        text: 'too late',
      }),
      'conflict',
    );
    await expectCode(
      store.sessions.withdrawMessage('alice', send.sessionId, send.messageId, revision),
      'conflict',
    );

    // A fresh queued message can be withdrawn under CAS and disappears from the queue view.
    const send2 = await store.sessions.sendFirst({
      ownerUserId: 'alice',
      idempotencyKey: 'k2',
      fingerprint: 'fp2',
      text: 'to withdraw',
      sessionId: send.sessionId,
    });
    await expectCode(
      store.sessions.withdrawMessage('alice', send.sessionId, send2.messageId, send2.revision + 5),
      'conflict',
    );
    const withdrawn = await store.sessions.withdrawMessage('alice', send.sessionId, send2.messageId, send2.revision);
    assert.equal(withdrawn.revision, send2.revision + 1);
    const view = await store.sessions.getQueue('alice', send.sessionId);
    assert.deepEqual(
      view.messages.map((m) => m.id),
      [send.messageId],
    );
    const raw = await store.sessions.getMessage('alice', send2.messageId);
    assert.equal(raw.status, 'withdrawn');
    assert.notEqual(raw.withdrawnAt, null);
  } finally {
    await env.close();
  }
});

test('archive and soft delete are idempotent; deleted sessions cannot continue', async () => {
  const env = await createTestEnv();
  try {
    const store = env.store;
    const send = await store.sessions.sendFirst({
      ownerUserId: 'alice',
      idempotencyKey: 'k',
      fingerprint: 'fp',
      text: 'archivable',
      scopeType: 'asset',
      scopeId: 'asset-1',
      definitionId: 'def-1',
      definitionVersion: 1,
    });
    const archived = await store.sessions.archiveSession('alice', send.sessionId);
    assert.equal(archived.status, 'archived');
    assert.notEqual(archived.archivedAt, null);
    const archivedAgain = await store.sessions.archiveSession('alice', send.sessionId);
    assert.equal(archivedAgain.archivedAt, archived.archivedAt);
    await expectCode(
      store.sessions.sendFirst({
        ownerUserId: 'alice',
        idempotencyKey: 'k-cont',
        fingerprint: 'fp-cont',
        text: 'nope',
        sessionId: send.sessionId,
      }),
      'conflict',
    );

    // A fresh session for the delete path.
    const send2 = await store.sessions.sendFirst({
      ownerUserId: 'alice',
      idempotencyKey: 'k2',
      fingerprint: 'fp2',
      text: 'deletable',
      scopeType: 'asset',
      scopeId: 'asset-1',
      definitionId: 'def-1',
      definitionVersion: 1,
    });
    const deleted = await store.sessions.softDeleteSession('alice', send2.sessionId);
    assert.notEqual(deleted.deletedAt, null);
    const deletedAgain = await store.sessions.softDeleteSession('alice', send2.sessionId);
    assert.equal(deletedAgain.deletedAt, deleted.deletedAt);
    await expectCode(
      store.sessions.sendFirst({
        ownerUserId: 'alice',
        idempotencyKey: 'k2-cont',
        fingerprint: 'fp2-cont',
        text: 'nope',
        sessionId: send2.sessionId,
      }),
      'not_found',
    );
    await expectCode(store.sessions.archiveSession('alice', send2.sessionId), 'not_found');
    const page = await store.sessions.listSessionsPage('alice');
    assert.equal(
      page.sessions.some((s) => s.id === send2.sessionId),
      false,
    );
    // Marked runs cleanup_pending.
    const runs = await env.db.query<{ cleanup_pending: number }>(
      `SELECT cleanup_pending FROM agent_runs WHERE session_id=?`,
      [send2.sessionId],
    );
    assert.equal(runs.length, 0); // no run was created for this session
  } finally {
    await env.close();
  }
});

test('listSessionsPage: keyset pagination, owner isolation and bad cursor refusal', async () => {
  const env = await createTestEnv();
  try {
    const store = env.store;
    const ids: string[] = [];
    for (let i = 0; i < 3; i += 1) {
      env.clock.advance(1000);
      const send = await store.sessions.sendFirst({
        ownerUserId: 'alice',
        idempotencyKey: `k-${i}`,
        fingerprint: `fp-${i}`,
        text: `session ${i}`,
        scopeType: 'asset',
        scopeId: 'asset-1',
        definitionId: 'def-1',
        definitionVersion: 1,
      });
      ids.push(send.sessionId);
    }
    const page1 = await store.sessions.listSessionsPage('alice', { limit: 2 });
    assert.equal(page1.sessions.length, 2);
    assert.ok(page1.nextCursor !== '');
    const page2 = await store.sessions.listSessionsPage('alice', { limit: 2, cursor: page1.nextCursor });
    assert.equal(page2.sessions.length, 1);
    assert.equal(page2.nextCursor, '');
    const all = [...page1.sessions, ...page2.sessions].map((s) => s.id).sort();
    assert.deepEqual(all, [...ids].sort());
    assert.equal((await store.sessions.listSessionsPage('bob')).sessions.length, 0);
    await expectCode(store.sessions.listSessionsPage('alice', { cursor: 'not-a-cursor' }), 'invalid');
  } finally {
    await env.close();
  }
});

test('run lifecycle: events seq/idempotency, confirm, snapshot, terminal CAS and cleanup', async () => {
  const env = await createTestEnv();
  try {
    const store = env.store;
    const seeded = await seedRunningRun(env);
    const { guard, ownerUserId: owner, runId } = seeded;
    const run = await store.runs.getRun(owner, runId);
    assert.equal(run.status, 'running');
    assert.equal(run.control.state, 'active');
    assert.equal(run.control.fence, 7);
    assert.equal(run.control.epoch, 1);
    assert.ok(run.control.writeExpiresAt !== null);
    assert.equal(
      (await store.runs.getRunSnapshot(owner, runId)).includes(runId),
      true,
    );
    const queue = await store.sessions.getQueue(owner, seeded.sessionId);
    assert.equal(queue.queue.activeRunId, runId);
    assert.equal(queue.messages[0]!.status, 'claimed');

    // Worker events: monotonic seq, idempotent replay, confirmed_seq.
    const first = await store.runs.appendWorkerEvents(guard, owner, runId, [
      { eventId: 'ev-1', kind: 'text_delta', text: 'hel' },
      { eventId: 'ev-2', kind: 'tool_call', callId: 'call-1', name: 'critique.read' },
    ]);
    assert.deepEqual(first, { accepted: 2, latestSeq: 2 });
    const replay = await store.runs.appendWorkerEvents(guard, owner, runId, [
      { eventId: 'ev-1', kind: 'text_delta', text: 'hel' },
    ]);
    assert.deepEqual(replay, { accepted: 1, latestSeq: 2 });
    assert.equal((await store.runs.getRun(owner, runId)).eventCount, 2);
    assert.equal((await store.runs.getRun(owner, runId)).confirmedSeq, 2);

    // Reusing an id with different content rolls back the whole batch (no ev-3).
    await expectCode(
      store.runs.appendWorkerEvents(guard, owner, runId, [
        { eventId: 'ev-3', kind: 'text_delta', text: 'new' },
        { eventId: 'ev-1', kind: 'text_delta', text: 'tampered' },
      ]),
      'duplicate_event',
    );
    assert.equal((await store.runs.getRun(owner, runId)).latestSeq, 2);
    assert.equal((await store.runs.listRunEventsAfter(owner, runId, 0)).length, 2);

    // Raw event append + confirm watermark.
    const seq3 = await store.runs.appendRunEvent(guard, owner, runId, 'status', JSON.stringify({ status: 'working' }));
    assert.equal(seq3, 3);
    const confirmed = await store.runs.confirmRunSeq(guard, owner, runId, 3);
    assert.equal(confirmed.confirmedSeq, 3);
    const lower = await store.runs.confirmRunSeq(guard, owner, runId, 2);
    assert.equal(lower.confirmedSeq, 3);
    await expectCode(store.runs.confirmRunSeq(guard, owner, runId, 4), 'invalid');

    // Strictly seq > after.
    const after = await store.runs.listRunEventsAfter(owner, runId, 1);
    assert.deepEqual(
      after.map((e) => e.seq),
      [2, 3],
    );
    await expectCode(store.runs.listRunEventsAfter('bob', runId, 0), 'not_found');

    // Unique guarded terminal transition.
    const terminal = await store.runs.finishRunTerminal(guard, owner, runId, {
      status: 'succeeded',
      finalText: 'all done',
      usage: { inputTokens: 10, outputTokens: 5, cachedTokens: 2 },
    });
    assert.equal(terminal.duplicate, false);
    assert.equal(terminal.run.status, 'succeeded');
    assert.equal(terminal.run.latestSeq, 4);
    assert.equal(terminal.run.confirmedSeq, 3);
    assert.equal(terminal.releasePending, true);
    assert.equal(terminal.run.control.releaseState, 'pending');
    assert.equal(terminal.run.control.releaseAttempt, 0);
    assert.equal(terminal.run.control.taskId, seeded.taskId);

    const events = await store.runs.listRunEventsAfter(owner, runId, 0);
    const terminalEvent = events[events.length - 1]!;
    assert.equal(terminalEvent.kind, 'terminal');
    assert.equal(terminalEvent.seq, 4);
    const payload = JSON.parse(terminalEvent.payloadJson) as Record<string, unknown>;
    assert.equal(payload.status, 'succeeded');
    assert.equal(payload.final_text, 'all done');
    assert.deepEqual(payload.usage, { input_tokens: 10, output_tokens: 5, cached_tokens: 2 });

    // Queue/message cleanup happened in the same transaction.
    const q2 = await store.sessions.getQueue(owner, seeded.sessionId);
    assert.equal(q2.queue.activeRunId, '');
    assert.equal(q2.messages[0]!.status, 'completed');
    assert.notEqual(q2.messages[0]!.completedAt, null);

    // Same terminal replay is read-only; a different terminal is refused.
    const duplicate = await store.runs.finishRunTerminal(guard, owner, runId, { status: 'succeeded' });
    assert.equal(duplicate.duplicate, true);
    assert.equal(duplicate.run.latestSeq, 4);
    await expectCode(store.runs.finishRunTerminal(guard, owner, runId, { status: 'failed' }), 'lease_lost');

    // Old generation writes all fail with zero mutation.
    const before = await store.runs.listRunEventsAfter(owner, runId, 0);
    await expectCode(store.runs.appendRunEvent(guard, owner, runId, 'status', '{}'), 'lease_lost');
    await expectCode(
      store.runs.appendWorkerEvents(guard, owner, runId, [{ eventId: 'ev-x', kind: 'status', status: 'x' }]),
      'lease_lost',
    );
    await expectCode(store.runs.saveRunSnapshot(guard, owner, runId, '{"x":1}'), 'lease_lost');
    await expectCode(store.runs.confirmRunSeq(guard, owner, runId, 3), 'lease_lost');
    await expectCode(
      store.runs.saveRunCheckpoint(guard, owner, runId, {
        compactionId: 'c-x',
        summary: 'x',
        replacesThroughIndex: 0,
        tokensBefore: 1,
        tokensAfter: 1,
      }),
      'lease_lost',
    );
    assert.deepEqual(await store.runs.listRunEventsAfter(owner, runId, 0), before);
    assert.equal((await store.runs.getRun(owner, runId)).latestSeq, 4);

    // Cancel on an already terminal run returns the existing terminal unchanged.
    const cancel = await store.runs.cancelRun(owner, runId, 'too late');
    assert.equal(cancel.duplicate, true);
    assert.equal(cancel.status, 'succeeded');
    assert.equal(cancel.run.latestSeq, 4);
  } finally {
    await env.close();
  }
});

test('createRun: queued run with optional snapshot, no message binding; invalid snapshot refused', async () => {
  const env = await createTestEnv();
  try {
    const store = env.store;
    const send = await store.sessions.sendFirst({
      ownerUserId: 'alice',
      idempotencyKey: 'k-direct',
      fingerprint: 'fp-direct',
      text: 'direct run',
      scopeType: 'asset',
      scopeId: 'asset-1',
      definitionId: 'def-1',
      definitionVersion: 1,
    });
    const runId = unique('direct-run');
    await expectCode(
      store.runs.createRun({
        ownerUserId: 'alice',
        sessionId: send.sessionId,
        scopeType: 'asset',
        scopeId: 'asset-1',
        definitionId: 'def-1',
        definitionVersion: 1,
        id: runId,
        snapshotJson: JSON.stringify({ run_id: 'other-run', session_id: send.sessionId }),
      }),
      'invalid',
    );
    const run = await store.runs.createRun({
      ownerUserId: 'alice',
      sessionId: send.sessionId,
      scopeType: 'asset',
      scopeId: 'asset-1',
      definitionId: 'def-1',
      definitionVersion: 1,
      id: runId,
      snapshotJson: JSON.stringify({ run_id: runId, session_id: send.sessionId, messages: [] }),
    });
    assert.equal(run.status, 'queued');
    assert.equal(run.messageId, '');
    assert.equal(run.control.state, 'none');
    assert.equal((await store.sessions.getQueue('alice', send.sessionId)).queue.activeRunId, '');
    assert.equal((await store.runs.getRunSnapshot('alice', runId)).includes(runId), true);

    const reg = await store.leases.registerControlClaim({
      ownerUserId: 'alice',
      runId,
      taskId: 'direct-task',
      leaseId: 'direct-lease',
      fence: 3,
      workerId: 'worker-1',
      expiresAt: new Date(env.clock.value.getTime() + 120_000),
    });
    const guard = { workerId: 'worker-1', fence: 3, epoch: reg.epoch };
    assert.equal((await store.runs.markRunRunning(guard, 'alice', runId)).status, 'running');
    const terminal = await store.runs.finishRunTerminal(guard, 'alice', runId, { status: 'failed', errorCode: 'x', errorMessage: 'boom' });
    assert.equal(terminal.run.status, 'failed');
    assert.equal(terminal.releasePending, true);
    // No message binding means nothing to close on the queue.
    assert.equal((await store.sessions.getQueue('alice', send.sessionId)).messages[0]!.status, 'queued');
  } finally {
    await env.close();
  }
});

test('checkpoint: idempotent replay, stale replacement and confirmed-seq guard', async () => {
  const env = await createTestEnv();
  try {
    const store = env.store;
    const { guard, ownerUserId: owner, runId } = await seedRunningRun(env);
    await store.runs.appendWorkerEvents(guard, owner, runId, [
      { eventId: 'e1', kind: 'text_delta', text: 'a' },
      { eventId: 'e2', kind: 'text_delta', text: 'b' },
    ]);
    const input = { compactionId: 'comp-1', summary: 'summary 1', replacesThroughIndex: 2, tokensBefore: 10, tokensAfter: 4 };
    const accepted = await store.runs.saveRunCheckpoint(guard, owner, runId, input);
    assert.deepEqual(accepted, { status: 'accepted', checkpointId: 'comp-1' });
    const cp = await store.runs.getRunCheckpoint(owner, runId);
    assert.equal(cp?.checkpointId, 'comp-1');
    assert.equal(cp?.throughEntryId, 'index:2');
    assert.equal(cp?.confirmedSeq, 2);
    const seqAfterFirst = (await store.runs.getRun(owner, runId)).latestSeq;

    // Same id + same content is an idempotent replay (no new event).
    const replay = await store.runs.saveRunCheckpoint(guard, owner, runId, input);
    assert.deepEqual(replay, { status: 'accepted', checkpointId: 'comp-1' });
    assert.equal((await store.runs.getRun(owner, runId)).latestSeq, seqAfterFirst);

    // Same id + different content is stale.
    const stale = await store.runs.saveRunCheckpoint(guard, owner, runId, { ...input, summary: 'changed' });
    assert.equal(stale.status, 'stale');
    assert.equal((await store.runs.getRun(owner, runId)).latestSeq, seqAfterFirst);
    assert.equal((await store.runs.getRunCheckpoint(owner, runId))?.summary, 'summary 1');

    // A new id is stale while the old checkpoint already reflects the confirmed head.
    const stale2 = await store.runs.saveRunCheckpoint(guard, owner, runId, { ...input, compactionId: 'comp-2' });
    assert.equal(stale2.status, 'stale');

    // Advance the confirmed head, then a replacement is accepted.
    await store.runs.appendWorkerEvents(guard, owner, runId, [{ eventId: 'e3', kind: 'text_delta', text: 'c' }]);
    const accepted2 = await store.runs.saveRunCheckpoint(guard, owner, runId, {
      ...input,
      compactionId: 'comp-2',
      replacesThroughIndex: 3,
    });
    assert.deepEqual(accepted2, { status: 'accepted', checkpointId: 'comp-2' });
    const cp2 = await store.runs.getRunCheckpoint(owner, runId);
    assert.equal(cp2?.checkpointId, 'comp-2');
    assert.equal(cp2?.confirmedSeq, 4);
    const events = await store.runs.listRunEventsAfter(owner, runId, 0);
    assert.equal(events.filter((e) => e.kind === 'checkpoint').length, 2);
    await expectCode(store.runs.getRunCheckpoint('bob', runId), 'not_found');
  } finally {
    await env.close();
  }
});

test('tool batch state: append-only latest lookup and payload validation', async () => {
  const env = await createTestEnv();
  try {
    const store = env.store;
    const { guard, ownerUserId: owner, runId } = await seedRunningRun(env);
    await expectCode(
      store.runs.saveToolBatch(guard, owner, runId, 'batch-1', JSON.stringify({ batch_id: 'other' })),
      'invalid',
    );
    await expectCode(store.runs.saveToolBatch(guard, owner, runId, 'batch-1', 'not-json'), 'invalid');
    const seq1 = await store.runs.saveToolBatch(guard, owner, runId, 'batch-1', JSON.stringify({ batch_id: 'batch-1', state: 1 }));
    const seq2 = await store.runs.saveToolBatch(guard, owner, runId, 'batch-1', JSON.stringify({ batch_id: 'batch-1', state: 2 }));
    assert.equal(seq2, seq1 + 1);
    const latest = await store.runs.getToolBatch(owner, runId, 'batch-1');
    assert.equal(JSON.parse(latest ?? '{}').state, 2);
    assert.equal(await store.runs.getToolBatch(owner, runId, 'missing'), null);
    await expectCode(store.runs.getToolBatch('bob', runId, 'batch-1'), 'not_found');
  } finally {
    await env.close();
  }
});

test('approvals: binding, owner+key idempotency, credential storage, check/consume', async () => {
  const env = await createTestEnv();
  try {
    const store = env.store;
    const { guard, ownerUserId: owner, runId } = await seedRunningRun(env);
    const base = {
      ownerUserId: owner,
      runId,
      operationId: 'op-1',
      targetKind: 'asset',
      targetId: 'asset-1',
      definitionId: 'def-1',
      definitionVersion: 1,
      toolName: 'critique.review.cancel',
      toolVersion: 1,
      callDigest: 'digest-1',
      bindingDigest: 'binding-1',
      summary: 'cancel review',
      expiresAt: new Date(env.clock.value.getTime() + 60_000),
    };
    const approval = await store.approvals.createApproval(guard, { id: 'appr-1', ...base });
    assert.equal(approval.status, 'pending');
    assert.equal(approval.hasCredential, false);
    await expectCode(
      store.approvals.createApproval(guard, { id: 'appr-2', ...base }),
      'conflict',
    );
    // View never exposes credential fields.
    const view = await store.approvals.getApprovalView(owner, 'appr-1');
    assert.equal(view.hasCredential, false);
    assert.equal('credential' in view, false);
    const list = await store.approvals.listRunApprovals(owner, runId);
    assert.equal(list.length, 1);
    assert.equal('credential' in list[0]!, false);
    await expectCode(store.approvals.getApprovalView('bob', 'appr-1'), 'not_found');

    // Decision requires a live guard; a stale guard writes nothing.
    const staleGuard = { ...guard, epoch: guard.epoch + 9 };
    await expectCode(
      store.approvals.decideApproval({
        ownerUserId: owner,
        approvalId: 'appr-1',
        decision: 'approve',
        idempotencyKey: 'dec-1',
        credential: 'opaque-credential',
        guard: staleGuard,
      }),
      'lease_lost',
    );
    const stillPending = await store.approvals.getApproval(owner, 'appr-1');
    assert.equal(stillPending.status, 'pending');
    const decisionsAfterFail = await env.db.query<{ n: number }>(`SELECT COUNT(*) AS n FROM agent_approval_decisions`);
    assert.equal(Number(decisionsAfterFail[0]!.n), 0);

    // Approve with credential.
    const decided = await store.approvals.decideApproval({
      ownerUserId: owner,
      approvalId: 'appr-1',
      decision: 'approve',
      idempotencyKey: 'dec-1',
      credential: 'opaque-credential',
      credentialExpiresAt: new Date(env.clock.value.getTime() + 30_000),
      guard,
    });
    assert.equal(decided.replayed, false);
    assert.equal(decided.approval.status, 'approved');
    assert.equal(decided.approval.hasCredential, true);
    const raw = await store.approvals.getApprovalWithCredential(owner, 'appr-1');
    assert.equal(raw.credential, 'opaque-credential');
    assert.equal(raw.decidedBy, owner);
    // The default read is credential-free as well.
    const safe = await store.approvals.getApproval(owner, 'appr-1');
    assert.equal('credential' in safe, false);
    assert.equal(safe.hasCredential, true);

    // Same owner+key+decision replays; same key different decision is a conflict.
    const replay = await store.approvals.decideApproval({
      ownerUserId: owner,
      approvalId: 'appr-1',
      decision: 'approve',
      idempotencyKey: 'dec-1',
      credential: 'opaque-credential',
      guard,
    });
    assert.equal(replay.replayed, true);
    assert.equal(replay.approval.status, 'approved');
    await expectCode(
      store.approvals.decideApproval({
        ownerUserId: owner,
        approvalId: 'appr-1',
        decision: 'deny',
        idempotencyKey: 'dec-1',
        guard,
      }),
      'idempotency_conflict',
    );
    // Check / consume view.
    const check = await store.approvals.checkApproval(owner, 'appr-1', 'binding-1');
    assert.equal(check.credential, 'opaque-credential');
    assert.equal(check.alreadyConsumed, false);
    await expectCode(store.approvals.checkApproval(owner, 'appr-1', 'wrong-binding'), 'approval_mismatch');
    await expectCode(store.approvals.checkApproval('bob', 'appr-1', 'binding-1'), 'not_found');
    const consumed = await store.approvals.consumeApproval({
      guard,
      ownerUserId: owner,
      approvalId: 'appr-1',
      bindingDigest: 'binding-1',
    });
    assert.equal(consumed.alreadyConsumed, false);
    assert.equal(consumed.credential, 'opaque-credential');
    const consumedAgain = await store.approvals.consumeApproval({
      guard,
      ownerUserId: owner,
      approvalId: 'appr-1',
      bindingDigest: 'binding-1',
    });
    assert.equal(consumedAgain.alreadyConsumed, true);
    assert.equal((await store.approvals.checkApproval(owner, 'appr-1', 'binding-1')).alreadyConsumed, true);

    // Deny clears any credential and cannot be approved afterwards.
    const denyApproval = await store.approvals.createApproval(guard, {
      id: 'appr-2',
      ...base,
      operationId: 'op-2',
      callDigest: 'digest-2',
      bindingDigest: 'binding-2',
    });
    assert.equal(denyApproval.status, 'pending');
    // A key already committed for another approval cannot be reused.
    await expectCode(
      store.approvals.decideApproval({
        ownerUserId: owner,
        approvalId: 'appr-2',
        decision: 'approve',
        idempotencyKey: 'dec-1',
        guard,
      }),
      'idempotency_conflict',
    );
    const denied = await store.approvals.decideApproval({
      ownerUserId: owner,
      approvalId: 'appr-2',
      decision: 'deny',
      idempotencyKey: 'dec-2',
      credential: 'must-be-cleared',
      guard,
    });
    assert.equal(denied.approval.status, 'denied');
    assert.equal(denied.approval.hasCredential, false);
    assert.equal((await store.approvals.getApprovalWithCredential(owner, 'appr-2')).credential, '');
    await expectCode(store.approvals.checkApproval(owner, 'appr-2', 'binding-2'), 'approval_denied');
    await expectCode(
      store.approvals.decideApproval({
        ownerUserId: owner,
        approvalId: 'appr-2',
        decision: 'approve',
        idempotencyKey: 'dec-3',
        credential: 'x',
        guard,
      }),
      'conflict',
    );

    // Expired pending approval is marked expired and refused.
    const expiring = await store.approvals.createApproval(guard, {
      id: 'appr-3',
      ...base,
      operationId: 'op-3',
      callDigest: 'digest-3',
      bindingDigest: 'binding-3',
      expiresAt: new Date(env.clock.value.getTime() + 1000),
    });
    assert.equal(expiring.status, 'pending');
    env.clock.advance(2000);
    await expectCode(
      store.approvals.decideApproval({
        ownerUserId: owner,
        approvalId: 'appr-3',
        decision: 'approve',
        idempotencyKey: 'dec-4',
        credential: 'x',
        guard,
      }),
      'approval_expired',
    );
    assert.equal((await store.approvals.getApprovalView(owner, 'appr-3')).status, 'expired');
    await expectCode(store.approvals.checkApproval(owner, 'appr-3', 'binding-3'), 'approval_expired');

    // Replaying a committed decision after the lease is gone still returns the original result.
    await store.runs.finishRunTerminal(guard, owner, runId, { status: 'succeeded' });
    const replayAfterTerminal = await store.approvals.decideApproval({
      ownerUserId: owner,
      approvalId: 'appr-1',
      decision: 'approve',
      idempotencyKey: 'dec-1',
      guard,
    });
    assert.equal(replayAfterTerminal.replayed, true);
    assert.equal(replayAfterTerminal.approval.status, 'approved');
  } finally {
    await env.close();
  }
});

test('receipts: intent idempotency, request identity conflicts, complete/fail immutability', async () => {
  const env = await createTestEnv();
  try {
    const store = env.store;
    const { guard, ownerUserId: owner, runId } = await seedRunningRun(env);
    const intent = {
      operationKey: 'op-key-1',
      ownerUserId: owner,
      runId,
      callId: 'call-1',
      toolName: 'critique.review.cancel',
      toolVersion: 1,
      requestDigest: 'digest-1',
      intentJson: JSON.stringify({ args: { review_id: 'r1' } }),
    };
    const begun = await store.receipts.beginReceipt(guard, intent);
    assert.equal(begun.created, true);
    assert.equal(begun.receipt.status, 'intent');
    const replay = await store.receipts.beginReceipt(guard, intent);
    assert.equal(replay.created, false);
    assert.equal(replay.receipt.operationKey, 'op-key-1');
    await expectCode(
      store.receipts.beginReceipt(guard, { ...intent, requestDigest: 'digest-other' }),
      'conflict',
    );
    await expectCode(
      store.receipts.beginReceipt(guard, { ...intent, operationKey: 'op-key-other' }),
      'conflict',
    );
    assert.equal((await store.receipts.listPendingReceipts(owner, runId)).length, 1);
    assert.equal((await store.receipts.listRunReceipts(owner, runId)).length, 1);
    await expectCode(store.receipts.getReceipt('bob', 'op-key-1'), 'not_found');

    const completed = await store.receipts.completeReceipt(guard, owner, 'op-key-1', JSON.stringify({ ok: true }));
    assert.equal(completed.status, 'succeeded');
    assert.equal(completed.resultJson, JSON.stringify({ ok: true }));
    const completedAgain = await store.receipts.completeReceipt(guard, owner, 'op-key-1', JSON.stringify({ ok: false }));
    assert.equal(completedAgain.resultJson, JSON.stringify({ ok: true }));
    await expectCode(store.receipts.failReceipt(guard, owner, 'op-key-1', '{}'), 'conflict');

    const failedBegin = await store.receipts.beginReceipt(guard, {
      ...intent,
      operationKey: 'op-key-2',
      callId: 'call-2',
      requestDigest: 'digest-2',
    });
    assert.equal(failedBegin.created, true);
    const failed = await store.receipts.failReceipt(guard, owner, 'op-key-2', JSON.stringify({ error: 'denied' }));
    assert.equal(failed.status, 'failed');
    assert.equal((await store.receipts.failReceipt(guard, owner, 'op-key-2', '{}')).resultJson, JSON.stringify({ error: 'denied' }));
    await expectCode(store.receipts.completeReceipt(guard, owner, 'op-key-2', '{}'), 'conflict');

    // A receipt completed after the terminal transition is refused; the intent stays unresolved.
    const pending = await store.receipts.beginReceipt(guard, {
      ...intent,
      operationKey: 'op-key-3',
      callId: 'call-3',
      requestDigest: 'digest-3',
    });
    assert.equal(pending.created, true);
    await store.runs.finishRunTerminal(guard, owner, runId, { status: 'succeeded' });
    await expectCode(
      store.receipts.completeReceipt(guard, owner, 'op-key-3', JSON.stringify({ ok: true })),
      'lease_lost',
    );
    assert.equal((await store.receipts.getReceipt(owner, 'op-key-3')).status, 'intent');
    assert.equal((await store.receipts.listPendingReceipts(owner, runId)).length, 1);
  } finally {
    await env.close();
  }
});

test('memory: owner+scope namespace, CAS versioning, expiry, pagination and purge', async () => {
  const env = await createTestEnv();
  try {
    const store = env.store;
    const first = await store.memories.putMemory({
      ownerUserId: 'alice',
      scopeType: 'asset',
      scopeId: 'asset-1',
      key: 'pref',
      content: 'dark',
      expectedVersion: 0,
    });
    assert.equal(first.version, 1);
    assert.equal(first.namespace, 'default');
    assert.equal((await store.memories.getMemory('alice', 'asset', 'asset-1', 'pref'))?.content, 'dark');
    assert.equal(await store.memories.getMemory('bob', 'asset', 'asset-1', 'pref'), null);
    assert.equal(await store.memories.getMemory('alice', 'asset', 'asset-2', 'pref'), null);
    await expectCode(
      store.memories.putMemory({ ownerUserId: 'alice', scopeType: 'asset', scopeId: 'asset-1', key: 'pref', content: 'x', expectedVersion: 0 }),
      'conflict',
    );
    const second = await store.memories.putMemory({
      ownerUserId: 'alice',
      scopeType: 'asset',
      scopeId: 'asset-1',
      key: 'pref',
      content: 'light',
      expectedVersion: 1,
    });
    assert.equal(second.version, 2);
    await expectCode(
      store.memories.putMemory({ ownerUserId: 'alice', scopeType: 'asset', scopeId: 'asset-1', key: 'pref', content: 'x', expectedVersion: 1 }),
      'conflict',
    );
    const third = await store.memories.putMemory({
      ownerUserId: 'alice',
      scopeType: 'asset',
      scopeId: 'asset-1',
      key: 'pref',
      content: 'system',
    });
    assert.equal(third.version, 3);

    // Expiry hides by default.
    env.clock.advance(1000);
    const expiring = await store.memories.putMemory({
      ownerUserId: 'alice',
      scopeType: 'asset',
      scopeId: 'asset-1',
      key: 'temp',
      content: 'temporary',
      expiresAt: new Date(env.clock.value.getTime() + 5000),
    });
    assert.equal(expiring.version, 1);
    assert.notEqual(await store.memories.getMemory('alice', 'asset', 'asset-1', 'temp'), null);
    env.clock.advance(6000);
    assert.equal(await store.memories.getMemory('alice', 'asset', 'asset-1', 'temp'), null);
    assert.notEqual(
      await store.memories.getMemory('alice', 'asset', 'asset-1', 'temp', { includeExpired: true }),
      null,
    );

    // Namespaced keys + pagination.
    await store.memories.putMemory({ ownerUserId: 'alice', scopeType: 'asset', scopeId: 'asset-1', namespace: 'notes', key: 'a', content: '1' });
    await store.memories.putMemory({ ownerUserId: 'alice', scopeType: 'asset', scopeId: 'asset-1', namespace: 'notes', key: 'b', content: '2' });
    await store.memories.putMemory({ ownerUserId: 'alice', scopeType: 'asset', scopeId: 'asset-1', namespace: 'notes', key: 'c', content: '3' });
    const page1 = await store.memories.listMemories({
      ownerUserId: 'alice',
      scopeType: 'asset',
      scopeId: 'asset-1',
      namespace: 'notes',
      limit: 2,
    });
    assert.equal(page1.items.length, 2);
    assert.ok(page1.nextCursor !== '');
    const page2 = await store.memories.listMemories({
      ownerUserId: 'alice',
      scopeType: 'asset',
      scopeId: 'asset-1',
      namespace: 'notes',
      limit: 2,
      cursor: page1.nextCursor,
    });
    assert.equal(page2.items.length, 1);
    assert.equal(page2.nextCursor, '');
    assert.deepEqual(
      [...page1.items, ...page2.items].map((m) => m.key),
      ['a', 'b', 'c'],
    );
    const prefix = await store.memories.listMemories({
      ownerUserId: 'alice',
      scopeType: 'asset',
      scopeId: 'asset-1',
      namespace: 'notes',
      keyPrefix: 'b',
    });
    assert.deepEqual(
      prefix.items.map((m) => m.key),
      ['b'],
    );
    await expectCode(
      store.memories.listMemories({ ownerUserId: 'alice', scopeType: 'asset', scopeId: 'asset-1', cursor: 'bad' }),
      'invalid',
    );

    // Delete + purge.
    assert.equal(await store.memories.deleteMemory('alice', 'asset', 'asset-1', 'pref'), true);
    assert.equal(await store.memories.deleteMemory('alice', 'asset', 'asset-1', 'pref'), false);
    assert.equal(await store.memories.deleteMemory('bob', 'asset', 'asset-1', 'pref'), false);
    const purgedExpired = await store.memories.purgeMemories({
      ownerUserId: 'alice',
      expiredBefore: env.clock.value,
    });
    assert.equal(purgedExpired, 1);
    const purgedAll = await store.memories.purgeMemories({ ownerUserId: 'alice' });
    assert.equal(purgedAll, 3);
    assert.equal((await store.memories.listMemories({ ownerUserId: 'alice', scopeType: 'asset', scopeId: 'asset-1' })).items.length, 0);
  } finally {
    await env.close();
  }
});

test('per-session delegation: owner isolation, expiry and delete', async () => {
  const env = await createTestEnv();
  try {
    const store = env.store;
    const { sessionId } = await seedQueuedRun(env);
    const saved = await store.delegations.saveSessionDelegation({
      sessionId,
      ownerUserId: 'alice',
      delegation: 'opaque-delegation-token',
      expiresAt: new Date(env.clock.value.getTime() + 60_000),
    });
    assert.equal(saved.delegation, 'opaque-delegation-token');
    assert.equal((await store.delegations.getSessionDelegation('alice', sessionId))?.delegation, 'opaque-delegation-token');
    assert.equal(await store.delegations.getSessionDelegation('bob', sessionId), null);
    assert.notEqual(await store.delegations.getValidSessionDelegation('alice', sessionId), null);
    env.clock.advance(61_000);
    assert.equal(await store.delegations.getValidSessionDelegation('alice', sessionId), null);
    assert.notEqual(await store.delegations.getSessionDelegation('alice', sessionId), null);
    // Replacement under the same owner.
    const replaced = await store.delegations.saveSessionDelegation({
      sessionId,
      ownerUserId: 'alice',
      delegation: 'opaque-delegation-token-2',
      expiresAt: new Date(env.clock.value.getTime() + 60_000),
    });
    assert.equal(replaced.delegation, 'opaque-delegation-token-2');
    await expectCode(
      store.delegations.saveSessionDelegation({
        sessionId,
        ownerUserId: 'bob',
        delegation: 'bob-token',
        expiresAt: new Date(env.clock.value.getTime() + 60_000),
      }),
      'not_found',
    );
    assert.equal(await store.delegations.deleteSessionDelegation('alice', sessionId), true);
    assert.equal(await store.delegations.getSessionDelegation('alice', sessionId), null);
  } finally {
    await env.close();
  }
});

test('dispatch scans: dispatchable messages, claimed-without-run, queued run without control task', async () => {
  const env = await createTestEnv();
  try {
    const store = env.store;
    const send = await store.sessions.sendFirst({
      ownerUserId: 'alice',
      idempotencyKey: 'k',
      fingerprint: 'fp',
      text: 'dispatch me',
      scopeType: 'asset',
      scopeId: 'asset-1',
      definitionId: 'def-1',
      definitionVersion: 1,
    });
    let dispatchable = await store.sessions.nextDispatchableMessages(10);
    assert.equal(dispatchable.length, 1);
    assert.equal(dispatchable[0]!.messageId, send.messageId);
    assert.equal(dispatchable[0]!.queueRevision, send.revision);

    const claimed = await store.sessions.claimQueuedMessage('alice', send.sessionId, send.messageId, send.revision);
    dispatchable = await store.sessions.nextDispatchableMessages(10);
    assert.equal(dispatchable.length, 0);
    const claimedWithoutRun = await store.sessions.nextClaimedMessagesWithoutRun(10);
    assert.equal(claimedWithoutRun.length, 1);
    assert.equal(claimedWithoutRun[0]!.messageId, claimed.id);

    const runId = unique('run');
    await store.runs.startRunForMessage({
      ownerUserId: 'alice',
      sessionId: send.sessionId,
      messageId: send.messageId,
      runId,
      snapshotJson: JSON.stringify({ run_id: runId, session_id: send.sessionId, messages: [] }),
    });
    assert.equal((await store.sessions.nextClaimedMessagesWithoutRun(10)).length, 0);
    let queuedWithoutTask = await store.runs.nextQueuedRunsWithoutControlTask(10);
    assert.equal(queuedWithoutTask.length, 1);
    assert.equal(queuedWithoutTask[0]!.id, runId);
    await store.leases.registerControlClaim({
      ownerUserId: 'alice',
      runId,
      taskId: unique('task'),
      leaseId: unique('lease'),
      fence: 1,
      workerId: 'worker-1',
      expiresAt: new Date(env.clock.value.getTime() + 120_000),
    });
    queuedWithoutTask = await store.runs.nextQueuedRunsWithoutControlTask(10);
    assert.equal(queuedWithoutTask.length, 0);
    assert.equal((await store.runs.listSessionRuns('alice', send.sessionId)).length, 1);
    assert.equal((await store.runs.listSessionRuns('bob', send.sessionId)).length, 0);
  } finally {
    await env.close();
  }
});

test('cancelRun: management terminal transition, release pending, idempotent and guarded writes fail', async () => {
  const env = await createTestEnv();
  try {
    const store = env.store;
    const seeded = await seedRunningRun(env);
    const { guard, ownerUserId: owner, runId } = seeded;

    // Durable cancel intent does not terminate the run by itself.
    const intent = await store.runs.requestCancel(owner, runId, 'user asked');
    assert.equal(intent.control.cancelRequested, true);
    assert.equal(intent.status, 'running');

    const canceled = await store.runs.cancelRun(owner, runId, 'user asked');
    assert.equal(canceled.duplicate, false);
    assert.equal(canceled.status, 'canceled');
    assert.equal(canceled.run.status, 'canceled');
    assert.equal(canceled.run.errorCode, 'canceled');
    assert.equal(canceled.run.control.releaseState, 'pending');
    assert.equal(canceled.run.control.releaseStatus, 'canceled');
    assert.equal(canceled.run.control.releaseNextAttemptAt !== null, true);
    const events = await store.runs.listRunEventsAfter(owner, runId, 0);
    assert.equal(events[events.length - 1]!.kind, 'terminal');
    const q = await store.sessions.getQueue(owner, seeded.sessionId);
    assert.equal(q.queue.activeRunId, '');
    assert.equal(q.messages[0]!.status, 'completed');

    // Old worker generation cannot write or finish after cancel.
    await expectCode(store.runs.appendRunEvent(guard, owner, runId, 'status', '{}'), 'lease_lost');
    await expectCode(store.runs.finishRunTerminal(guard, owner, runId, { status: 'succeeded' }), 'lease_lost');
    await expectCode(store.runs.markRunRunning(guard, owner, runId), 'lease_lost');
    const again = await store.runs.cancelRun(owner, runId, 'again');
    assert.equal(again.duplicate, true);
    assert.equal(again.status, 'canceled');
    assert.equal((await store.runs.listRunEventsAfter(owner, runId, 0)).length, events.length);

    // A queued run canceled before any control task exists needs no release.
    const queued = await seedQueuedRun(env);
    const canceledQueued = await store.runs.cancelRun('alice', queued.runId, 'cancel queued');
    assert.equal(canceledQueued.duplicate, false);
    assert.equal(canceledQueued.run.status, 'canceled');
    assert.equal(canceledQueued.run.control.releaseState, '');
    assert.equal(canceledQueued.run.control.taskId, '');
    assert.equal((await store.runs.getRunSnapshot('alice', queued.runId)).includes(queued.runId), true);
  } finally {
    await env.close();
  }
});

test('same-store SQLite concurrency: queued transactions serialize; concurrent sends and events both commit', async () => {
  const env = await createTestEnv();
  try {
    const store = env.store;
    const [a, b] = await Promise.all([
      store.sessions.sendFirst({
        ownerUserId: 'alice',
        idempotencyKey: 'concurrent-a',
        fingerprint: 'fp-a',
        text: 'a',
        scopeType: 'asset',
        scopeId: 'asset-1',
        definitionId: 'def-1',
        definitionVersion: 1,
      }),
      store.sessions.sendFirst({
        ownerUserId: 'alice',
        idempotencyKey: 'concurrent-b',
        fingerprint: 'fp-b',
        text: 'b',
        scopeType: 'asset',
        scopeId: 'asset-1',
        definitionId: 'def-1',
        definitionVersion: 1,
      }),
    ]);
    assert.equal(a.replayed, false);
    assert.equal(b.replayed, false);
    assert.notEqual(a.sessionId, b.sessionId);
    const sessions = await store.sessions.listSessionsPage('alice', { limit: 10 });
    assert.equal(sessions.sessions.length, 2);

    // Concurrent guarded event appends on the same run are serialized by the
    // SQLite write lock; both get distinct monotonic seq values.
    const seeded = await seedRunningRun(env);
    const results = await Promise.all([
      store.runs.appendWorkerEvents(seeded.guard, seeded.ownerUserId, seeded.runId, [
        { eventId: 'c-1', kind: 'status', status: 'one' },
      ]),
      store.runs.appendWorkerEvents(seeded.guard, seeded.ownerUserId, seeded.runId, [
        { eventId: 'c-2', kind: 'status', status: 'two' },
      ]),
    ]);
    assert.deepEqual(results.map((r) => r.latestSeq).sort(), [1, 2]);
    const events = await store.runs.listRunEventsAfter(seeded.ownerUserId, seeded.runId, 0);
    assert.deepEqual(events.map((e) => e.seq), [1, 2]);
    assert.equal((await store.runs.getRun(seeded.ownerUserId, seeded.runId)).eventCount, 2);
  } finally {
    await env.close();
  }
});

test('cancelRun with an explicit guard enforces the generation check; a stale guard writes nothing', async () => {
  const env = await createTestEnv();
  try {
    const store = env.store;
    const seeded = await seedRunningRun(env);
    const { guard, ownerUserId: owner, runId } = seeded;
    // A stale guard is refused with zero mutation.
    await expectCode(store.runs.cancelRun(owner, runId, 'stale cancel', { guard: { ...guard, epoch: guard.epoch + 5 } }), 'lease_lost');
    let run = await store.runs.getRun(owner, runId);
    assert.equal(run.status, 'running');
    assert.equal(run.control.cancelRequested, false);
    // The live guard succeeds.
    const canceled = await store.runs.cancelRun(owner, runId, 'guarded cancel', { guard });
    assert.equal(canceled.status, 'canceled');
    assert.equal(canceled.duplicate, false);
    run = await store.runs.getRun(owner, runId);
    assert.equal(run.status, 'canceled');
    assert.equal(run.control.releaseState, 'pending');
  } finally {
    await env.close();
  }
});

test('failDispatchMessage: revision CAS, active-run guard, paused/promoted and status guards', async () => {
  const env = await createTestEnv();
  try {
    const store = env.store;
    // 1. Stale expectedQueueRevision returns false and never clobbers a concurrent edit.
    const send = await store.sessions.sendFirst({
      ownerUserId: 'alice',
      idempotencyKey: 'k-fail-1',
      fingerprint: 'fp-fail-1',
      text: 'original',
      scopeType: 'asset',
      scopeId: 'asset-1',
      definitionId: 'def-1',
      definitionVersion: 1,
    });
    const edited = await store.sessions.editQueuedMessage({
      ownerUserId: 'alice',
      sessionId: send.sessionId,
      messageId: send.messageId,
      expectedRevision: send.revision,
      text: 'updated concurrently',
    });
    assert.equal(
      await store.sessions.failDispatchMessage('alice', send.sessionId, send.messageId, send.revision),
      false,
    );
    const afterStale = await store.sessions.getQueue('alice', send.sessionId);
    assert.equal(afterStale.queue.revision, edited.revision);
    assert.equal(afterStale.messages[0]!.status, 'queued');
    assert.equal(afterStale.messages[0]!.text, 'updated concurrently');

    // 2. Paused queue rejects non-promoted failDispatchMessage; promoted passes.
    const paused = await store.sessions.updateQueue({
      ownerUserId: 'alice',
      sessionId: send.sessionId,
      expectedRevision: edited.revision,
      paused: true,
    });
    assert.equal(
      await store.sessions.failDispatchMessage('alice', send.sessionId, send.messageId, paused.revision),
      false,
    );
    assert.equal((await store.sessions.getMessage('alice', send.messageId)).status, 'queued');

    const promoted = await store.sessions.updateQueue({
      ownerUserId: 'alice',
      sessionId: send.sessionId,
      expectedRevision: paused.revision,
      promoteMessageId: send.messageId,
    });
    assert.equal(
      await store.sessions.failDispatchMessage('alice', send.sessionId, send.messageId, promoted.revision),
      true,
    );
    const failedMsg = await store.sessions.getMessage('alice', send.messageId);
    assert.equal(failedMsg.status, 'failed');
    assert.notEqual(failedMsg.completedAt, null);
    assert.equal((await store.sessions.getQueue('alice', send.sessionId)).queue.revision, promoted.revision + 1);

    // 3. Re-failing an already failed message returns false.
    assert.equal(
      await store.sessions.failDispatchMessage('alice', send.sessionId, send.messageId, promoted.revision + 1),
      false,
    );

    // 4. Orphaned claimed message without an active run can be failed with matching revision.
    const send2 = await store.sessions.sendFirst({
      ownerUserId: 'alice',
      idempotencyKey: 'k-fail-2',
      fingerprint: 'fp-fail-2',
      text: 'orphan claimed',
      scopeType: 'asset',
      scopeId: 'asset-1',
      definitionId: 'def-1',
      definitionVersion: 1,
    });
    const claimed = await store.sessions.claimQueuedMessage('alice', send2.sessionId, send2.messageId, send2.revision);
    assert.equal(
      await store.sessions.failDispatchMessage('alice', send2.sessionId, send2.messageId, claimed.revision),
      true,
    );
    assert.equal((await store.sessions.getMessage('alice', send2.messageId)).status, 'failed');

    // 5. Active run protects both the active claimed message and queued followers.
    const active = await seedRunningRun(env);
    const activeQueue = await store.sessions.getQueue(active.ownerUserId, active.sessionId);
    assert.notEqual(activeQueue.queue.activeRunId, '');
    const activeMessage = activeQueue.messages[0]!;
    assert.equal(
      await store.sessions.failDispatchMessage(active.ownerUserId, active.sessionId, activeMessage.id, activeQueue.queue.revision),
      false,
    );
    assert.equal((await store.sessions.getMessage(active.ownerUserId, activeMessage.id)).status, 'claimed');

    const queuedBehind = await store.sessions.sendFirst({
      ownerUserId: active.ownerUserId,
      idempotencyKey: 'k-fail-behind',
      fingerprint: 'fp-fail-behind',
      text: 'behind active run',
      sessionId: active.sessionId,
    });
    assert.equal(
      await store.sessions.failDispatchMessage(active.ownerUserId, active.sessionId, queuedBehind.messageId, queuedBehind.revision),
      false,
    );
    const afterActiveGuard = await store.sessions.getQueue(active.ownerUserId, active.sessionId);
    assert.equal(afterActiveGuard.queue.revision, queuedBehind.revision);
    assert.equal((await store.sessions.getMessage(active.ownerUserId, queuedBehind.messageId)).status, 'queued');
  } finally {
    await env.close();
  }
});
