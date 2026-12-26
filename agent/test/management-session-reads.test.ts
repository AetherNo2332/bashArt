/**
 * B17 read-only session surfaces over the real SQLite store and HTTP handler:
 * transcript (`GET /agent/sessions/{sid}/messages`), context usage
 * (`.../context`) and trace (`.../trace`).
 *
 * Covers auth/owner isolation, transcript ordering/fields/tool-call grouping,
 * cursor pagination boundaries, withdrawn-message and internal-event hiding,
 * credential/delegation non-leakage, and honest empty/unknown projections.
 */
import { test, type TestContext } from 'node:test';
import assert from 'node:assert/strict';
import type { Server } from 'node:http';
import {
  createManagementHandler,
  matchPublicRoute,
  type ManagementHandler,
} from '../src/management/index.js';
import { createTestEnv, type TestEnv } from './store-helpers.js';
import {
  TEST_DELEGATION_KEY,
  closeServer,
  gatewayHeaders,
  httpCall,
  listen,
  signDelegationToken,
  type GatewayHeaderOptions,
  type HttpCallResult,
} from './auth-helpers.js';

interface Harness {
  env: TestEnv;
  server: Server;
  port: number;
  handler: ManagementHandler;
}

async function createHarness(t: TestContext): Promise<Harness> {
  const env = await createTestEnv();
  const handler = createManagementHandler({
    store: env.store,
    config: {
      delegationKey: TEST_DELEGATION_KEY,
      clockSkewMs: 5000,
      now: () => env.clock.value,
      ssePollIntervalMs: 10,
    },
  });
  const server = handler.createServer();
  const port = await listen(server);
  t.after(async () => {
    await closeServer(server);
    await env.close();
  });
  return { env, server, port, handler };
}

function alice(extra: GatewayHeaderOptions = {}): Record<string, string> {
  return gatewayHeaders({ sub: 'alice', ...extra });
}

function bob(extra: GatewayHeaderOptions = {}): Record<string, string> {
  return gatewayHeaders({ sub: 'bob', ...extra });
}

async function request(
  h: Harness,
  method: string,
  path: string,
  headers: Record<string, string>,
  body?: unknown,
): Promise<{ res: HttpCallResult; json: any }> {
  const encoded = body === undefined ? undefined : typeof body === 'string' ? body : JSON.stringify(body);
  const res = await httpCall(h.port, { method, path, headers, body: encoded });
  let json: any;
  try {
    json = JSON.parse(res.body);
  } catch {
    json = undefined;
  }
  return { res, json };
}

interface SeedOpts {
  owner?: string;
  sessionId: string;
  messageId: string;
  runId: string;
  model?: string;
  contextWindow?: number;
  snapshot?: Record<string, unknown>;
}

async function startRun(h: Harness, opts: SeedOpts) {
  const owner = opts.owner ?? 'alice';
  const queue = await h.env.store.sessions.getQueue(owner, opts.sessionId);
  const message = await h.env.store.sessions.getMessage(owner, opts.messageId);
  const revision = message.revision || queue.queue.revision;
  await h.env.store.sessions.claimQueuedMessage(owner, opts.sessionId, opts.messageId, revision);
  const snapshotJson =
    opts.snapshot !== undefined
      ? JSON.stringify(opts.snapshot)
      : opts.contextWindow !== undefined
        ? JSON.stringify({
            run_id: opts.runId,
            session_id: opts.sessionId,
            model: {
              id: opts.model ?? 'model-a',
              context_window: opts.contextWindow,
              max_output_tokens: 100,
            },
          })
        : undefined;
  await h.env.store.runs.startRunForMessage({
    ownerUserId: owner,
    sessionId: opts.sessionId,
    messageId: opts.messageId,
    runId: opts.runId,
    ...(opts.model !== undefined ? { model: opts.model } : {}),
    ...(snapshotJson !== undefined ? { snapshotJson } : {}),
  });
  const taskId = `task-${opts.runId}`;
  const leaseId = `lease-${opts.runId}`;
  const registration = await h.env.store.leases.registerControlClaim({
    ownerUserId: owner,
    runId: opts.runId,
    taskId,
    leaseId,
    fence: 1,
    workerId: 'worker-1',
    expiresAt: new Date(h.env.clock.value.getTime() + 120_000),
  });
  const guard = {
    workerId: 'worker-1',
    fence: 1,
    epoch: registration.epoch,
    taskId,
    leaseId,
  };
  await h.env.store.runs.markRunRunning(guard, owner, opts.runId);
  return { guard, owner };
}

async function sendViaHttp(
  h: Harness,
  headers: Record<string, string>,
  key: string,
  text: string,
): Promise<{ sessionId: string; messageId: string }> {
  const sent = await request(h, 'POST', '/agent/conversations/messages', headers, {
    scope: { type: 'asset', id: 'asset-1' },
    idempotency_key: key,
    text,
    selections: [],
    skill_ids: [],
    budget_microcredits: 0,
    queue_mode: 'queue',
  });
  assert.equal(sent.res.status, 200, sent.res.body);
  return { sessionId: sent.json.session_id, messageId: sent.json.message_id };
}

test('session reads: route matcher and auth/method boundaries', async (t) => {
  assert.deepEqual(matchPublicRoute('GET', '/agent/sessions/s1/messages'), {
    kind: 'listSessionMessages',
    sessionId: 's1',
  });
  assert.deepEqual(matchPublicRoute('GET', '/agent/sessions/s1/context'), {
    kind: 'getSessionContext',
    sessionId: 's1',
  });
  assert.deepEqual(matchPublicRoute('GET', '/agent/sessions/s1/trace'), {
    kind: 'getSessionTrace',
    sessionId: 's1',
  });
  assert.deepEqual(matchPublicRoute('POST', '/agent/sessions/s1/messages'), { kind: 'methodNotAllowed' });
  assert.deepEqual(matchPublicRoute('POST', '/agent/sessions/s1/context'), { kind: 'methodNotAllowed' });
  assert.deepEqual(matchPublicRoute('POST', '/agent/sessions/s1/trace'), { kind: 'methodNotAllowed' });
  assert.deepEqual(matchPublicRoute('GET', '/agent/sessions/s1/messages/m2/extra'), { kind: 'notFound' });

  const h = await createHarness(t);
  const header = alice();
  const sent = await sendViaHttp(h, header, 'reads-auth', 'hello');
  const { sessionId } = sent;

  // Every new read route rejects missing/invalid gateway auth with the same
  // legacy public error shape (contract version checked before route lookup).
  for (const suffix of ['messages', 'context', 'trace']) {
    const path = `/agent/sessions/${sessionId}/${suffix}`;
    const missingContract = await request(h, 'GET', path, { 'X-Bashart-Agent-User-ID': 'alice' });
    assert.equal(missingContract.res.status, 426, path);
    assert.deepEqual(missingContract.json, { error: 'contract_version_unsupported' }, path);

    const missingDelegation = await request(h, 'GET', path, gatewayHeaders({ sub: 'alice', token: null }));
    assert.equal(missingDelegation.res.status, 401, path);
    assert.deepEqual(missingDelegation.json, { error: 'unauthorized' }, path);

    const forged = signDelegationToken({ key: 'wrong-key' });
    const badSignature = await request(h, 'GET', path, { ...gatewayHeaders({ token: forged }) });
    assert.equal(badSignature.res.status, 401, path);
    assert.deepEqual(badSignature.json, { error: 'unauthorized' }, path);
    assert.equal(badSignature.res.body.includes(forged), false, path);

    const wrongMethod = await request(h, 'POST', path, header, {});
    assert.equal(wrongMethod.res.status, 405, path);
    assert.deepEqual(wrongMethod.json, { error: 'method_not_allowed' }, path);

    // Cross-owner and missing ids are the same 404 session_not_found.
    for (const [who, id] of [
      [bob(), sessionId],
      [header, 'missing-session'],
    ] as Array<[Record<string, string>, string]>) {
      const other = await request(h, 'GET', `/agent/sessions/${id}/${suffix}`, who);
      assert.equal(other.res.status, 404, `${suffix}:${id}`);
      assert.deepEqual(other.json, { error: 'session_not_found' }, `${suffix}:${id}`);
    }
  }
});

test('session transcript/context/trace: real messages, pagination, owner isolation, no credential leakage', async (t) => {
  const h = await createHarness(t);
  const delegateToken = signDelegationToken();
  const aliceHeaders = gatewayHeaders({ sub: 'alice', token: delegateToken });

  // m1 + run r1: multi-step run with text, tool call/result, checkpoint and
  // terminal provider usage. Sent through HTTP so the session delegation is
  // persisted and must never appear in any read response.
  h.env.clock.set(new Date('2026-12-17T12:10:00.000Z'));
  const m1 = await sendViaHttp(h, aliceHeaders, 'reads-m1', 'hello agent');
  const sid = m1.sessionId;
  const r1 = await startRun(h, {
    sessionId: sid,
    messageId: m1.messageId,
    runId: 'run-read-1',
    model: 'model-a',
    contextWindow: 1000,
  });

  // Approval with a stored credential: decide with an opaque credential header.
  await h.env.store.approvals.createApproval(r1.guard, {
    id: 'appr-read-secret',
    ownerUserId: 'alice',
    runId: 'run-read-1',
    operationId: 'call-secret',
    targetKind: 'asset',
    targetId: 'asset-1',
    definitionId: 'platform.agent',
    definitionVersion: 1,
    toolName: 'canvas.write',
    toolVersion: 1,
    callDigest: 'sha256:call-secret',
    bindingDigest: 'sha256:bind-secret',
    summary: 'write node',
    expiresAt: new Date(h.env.clock.value.getTime() + 600_000),
  });
  const secretCredential = 'approval-credential-DO-NOT-LEAK';
  const decided = await request(
    h,
    'POST',
    '/agent/approvals/appr-read-secret/decide',
    alice({ credential: secretCredential }),
    { decision: 'approve', idempotency_key: 'approve-read-secret' },
  );
  assert.equal(decided.res.status, 200, decided.res.body);

  h.env.clock.set(new Date('2026-12-17T12:10:01.000Z'));
  await h.env.store.runs.appendRunEvent(r1.guard, 'alice', 'run-read-1', 'text_delta', JSON.stringify({ text: 'Working' }));
  h.env.clock.set(new Date('2026-12-17T12:10:02.000Z'));
  await h.env.store.runs.appendRunEvent(
    r1.guard,
    'alice',
    'run-read-1',
    'tool_call',
    JSON.stringify({ call_id: 'call-1', name: 'canvas.read' }),
  );
  h.env.clock.set(new Date('2026-12-17T12:10:03.000Z'));
  await h.env.store.runs.appendRunEvent(
    r1.guard,
    'alice',
    'run-read-1',
    'tool_result',
    JSON.stringify({ call_id: 'call-1', name: 'canvas.read', status: 'ok', text: 'node list' }),
  );
  h.env.clock.set(new Date('2026-12-17T12:10:04.000Z'));
  await h.env.store.runs.appendRunEvent(
    r1.guard,
    'alice',
    'run-read-1',
    'text_delta',
    JSON.stringify({ text: 'All done' }),
  );
  h.env.clock.set(new Date('2026-12-17T12:10:05.000Z'));
  await h.env.store.runs.appendRunEvent(
    r1.guard,
    'alice',
    'run-read-1',
    'checkpoint',
    JSON.stringify({ checkpoint_id: 'cp-1', confirmed_seq: 3, replaces_through_index: 0, summary: 'internal summary', tokens_after: 300, tokens_before: 800 }),
  );
  h.env.clock.set(new Date('2026-12-17T12:10:06.000Z'));
  await h.env.store.runs.finishRunTerminal(r1.guard, 'alice', 'run-read-1', {
    status: 'succeeded',
    finalText: 'All done',
    usage: { inputTokens: 400, outputTokens: 50, cachedTokens: 100 },
  });

  // m2 + run r2: single-request run without tools or checkpoint (provider
  // input tokens are an exact context reading for this run).
  h.env.clock.set(new Date('2026-12-17T12:11:00.000Z'));
  const m2 = await h.env.store.sessions.sendFirst({
    ownerUserId: 'alice',
    idempotencyKey: 'reads-m2',
    fingerprint: 'fp-reads-m2',
    text: 'second question',
    sessionId: sid,
    scopeType: 'asset',
    scopeId: 'asset-1',
    definitionId: 'platform.agent',
    definitionVersion: 1,
  });
  const r2 = await startRun(h, {
    sessionId: sid,
    messageId: m2.messageId,
    runId: 'run-read-2',
    model: 'model-b',
    contextWindow: 2000,
  });
  h.env.clock.set(new Date('2026-12-17T12:11:01.000Z'));
  await h.env.store.runs.appendRunEvent(r2.guard, 'alice', 'run-read-2', 'text_delta', JSON.stringify({ text: 'Hello again' }));
  h.env.clock.set(new Date('2026-12-17T12:11:02.000Z'));
  await h.env.store.runs.finishRunTerminal(r2.guard, 'alice', 'run-read-2', {
    status: 'succeeded',
    finalText: 'Hello again',
    usage: { inputTokens: 500, outputTokens: 20, cachedTokens: 50 },
  });

  // m3 queued (not dispatched) is a real user message; m4 withdrawn is not.
  h.env.clock.set(new Date('2026-12-17T12:12:00.000Z'));
  const m3 = await h.env.store.sessions.sendFirst({
    ownerUserId: 'alice',
    idempotencyKey: 'reads-m3',
    fingerprint: 'fp-reads-m3',
    text: 'queued third',
    sessionId: sid,
    scopeType: 'asset',
    scopeId: 'asset-1',
    definitionId: 'platform.agent',
    definitionVersion: 1,
  });
  h.env.clock.set(new Date('2026-12-17T12:13:00.000Z'));
  const m4 = await h.env.store.sessions.sendFirst({
    ownerUserId: 'alice',
    idempotencyKey: 'reads-m4',
    fingerprint: 'fp-reads-m4',
    text: 'withdrawn secret draft',
    sessionId: sid,
    scopeType: 'asset',
    scopeId: 'asset-1',
    definitionId: 'platform.agent',
    definitionVersion: 1,
  });
  await h.env.store.sessions.withdrawMessage('alice', sid, m4.messageId, m4.revision);

  // Full transcript: user messages + assistant turns in creation order.
  const full = await request(h, 'GET', `/agent/sessions/${sid}/messages`, aliceHeaders);
  assert.equal(full.res.status, 200, full.res.body);
  assert.deepEqual(Object.keys(full.json), ['messages']);
  assert.deepEqual(
    full.json.messages.map((message: any) => [message.id, message.kind, message.author]),
    [
      [m1.messageId, 'user', 'user'],
      ['run:run-read-1', 'assistant', 'agent'],
      [m2.messageId, 'user', 'user'],
      ['run:run-read-2', 'assistant', 'agent'],
      [m3.messageId, 'user', 'user'],
    ],
  );
  assert.deepEqual(full.json.messages[0], {
    id: m1.messageId,
    session_id: sid,
    kind: 'user',
    author: 'user',
    text: 'hello agent',
    created_at: '2026-12-17T12:10:00Z',
    status: 'completed',
  });
  assert.deepEqual(full.json.messages[1], {
    id: 'run:run-read-1',
    session_id: sid,
    kind: 'assistant',
    author: 'agent',
    text: 'Working\n\nAll done',
    created_at: '2026-12-17T12:10:00Z',
    run_id: 'run-read-1',
    run_status: 'succeeded',
    started_at: '2026-12-17T12:10:00Z',
    completed_at: '2026-12-17T12:10:06Z',
    tool_calls: [
      {
        id: 'call-1',
        name: 'canvas.read',
        result_status: 'ok',
        result_text: 'node list',
      },
    ],
  });
  assert.deepEqual(full.json.messages[3], {
    id: 'run:run-read-2',
    session_id: sid,
    kind: 'assistant',
    author: 'agent',
    text: 'Hello again',
    created_at: '2026-12-17T12:11:00Z',
    run_id: 'run-read-2',
    run_status: 'succeeded',
    started_at: '2026-12-17T12:11:00Z',
    completed_at: '2026-12-17T12:11:02Z',
  });
  assert.equal(full.json.messages[4].status, 'queued');
  assert.equal(full.json.messages[4].text, 'queued third');
  // Withdrawn user message, internal checkpoint summary and secrets never leak.
  const fullBody = full.res.body;
  for (const hidden of [
    'withdrawn secret draft',
    'internal summary',
    'checkpoint_id',
    'tool_batch',
    secretCredential,
    delegateToken,
    'credential',
  ]) {
    assert.equal(fullBody.includes(hidden), false, `transcript leaked ${hidden}`);
  }

  // Cursor pagination: 5 messages, limit=2 -> pages of 2,2,1 with no overlap or gap.
  const first = await request(h, 'GET', `/agent/sessions/${sid}/messages?limit=2`, aliceHeaders);
  assert.equal(first.res.status, 200, first.res.body);
  assert.equal(first.json.messages.length, 2);
  assert.equal(typeof first.json.next_cursor, 'string');
  const second = await request(
    h,
    'GET',
    `/agent/sessions/${sid}/messages?limit=2&cursor=${encodeURIComponent(first.json.next_cursor)}`,
    aliceHeaders,
  );
  assert.equal(second.res.status, 200, second.res.body);
  assert.equal(second.json.messages.length, 2);
  assert.equal(typeof second.json.next_cursor, 'string');
  const third = await request(
    h,
    'GET',
    `/agent/sessions/${sid}/messages?limit=2&cursor=${encodeURIComponent(second.json.next_cursor)}`,
    aliceHeaders,
  );
  assert.equal(third.res.status, 200, third.res.body);
  assert.equal(third.json.messages.length, 1);
  assert.equal(third.json.next_cursor, undefined);
  assert.deepEqual(
    [...first.json.messages, ...second.json.messages, ...third.json.messages],
    full.json.messages,
  );
  // Exact boundary: limit == remaining count returns no next_cursor.
  const exact = await request(h, 'GET', `/agent/sessions/${sid}/messages?limit=5`, aliceHeaders);
  assert.equal(exact.json.messages.length, 5);
  assert.equal(exact.json.next_cursor, undefined);
  // A cursor past the end yields an empty page, not a reset to page one.
  const pastCursor = Buffer.from(
    JSON.stringify(['9999-12-31T23:59:59.999Z', '9', 'zzzz', '', '']),
    'utf8',
  ).toString('base64url');
  const past = await request(
    h,
    'GET',
    `/agent/sessions/${sid}/messages?limit=2&cursor=${encodeURIComponent(pastCursor)}`,
    aliceHeaders,
  );
  assert.equal(past.res.status, 200, past.res.body);
  assert.deepEqual(past.json, { messages: [] });

  // Validation errors use the shared page contract.
  for (const query of ['limit=0', 'limit=-3', 'limit=abc', 'limit=1.5']) {
    const bad = await request(h, 'GET', `/agent/sessions/${sid}/messages?${query}`, aliceHeaders);
    assert.equal(bad.res.status, 400, query);
    assert.deepEqual(bad.json, { error: 'invalid_limit' }, query);
  }
  for (const cursor of ['not-a-cursor', Buffer.from('[]', 'utf8').toString('base64url')]) {
    const bad = await request(
      h,
      'GET',
      `/agent/sessions/${sid}/messages?cursor=${encodeURIComponent(cursor)}`,
      aliceHeaders,
    );
    assert.equal(bad.res.status, 400, cursor);
    assert.deepEqual(bad.json, { error: 'invalid_cursor' }, cursor);
  }
  const foreignMessages = await request(h, 'GET', `/agent/sessions/${sid}/messages`, bob());
  assert.equal(foreignMessages.res.status, 404);
  assert.deepEqual(foreignMessages.json, { error: 'session_not_found' });
  assert.equal(foreignMessages.res.body.includes('hello agent'), false);

  // Context: newest reading run r2 is single-request -> provider input tokens.
  const context = await request(h, 'GET', `/agent/sessions/${sid}/context`, aliceHeaders);
  assert.equal(context.res.status, 200, context.res.body);
  assert.deepEqual(context.json, {
    session_id: sid,
    measured: true,
    used: 500,
    budget: 2000,
    remaining: 1500,
    cache_hit_ratio: 0.1,
    source: 'provider',
    run_id: 'run-read-2',
    model: { id: 'model-b', context_window: 2000, max_output_tokens: 100 },
    usage: { input_tokens: 500, output_tokens: 20, cached_tokens: 50 },
  });
  assert.equal(context.res.body.includes(secretCredential), false);
  assert.equal(context.res.body.includes(delegateToken), false);

  // Trace: newest measured run first; rows are run aggregates, missing
  // step/request fields stay absent rather than being fabricated.
  const trace = await request(h, 'GET', `/agent/sessions/${sid}/trace`, aliceHeaders);
  assert.equal(trace.res.status, 200, trace.res.body);
  assert.deepEqual(trace.json, {
    session_id: sid,
    scope: 'run_total',
    rows: [
      {
        id: 'run:run-read-2',
        run_id: 'run-read-2',
        model_id: 'model-b',
        used: 500,
        input_tokens: 500,
        output_tokens: 20,
        cached_tokens: 50,
        cache_hit_ratio: 0.1,
        at: '2026-12-17T12:11:02Z',
        phase: 'after',
      },
      {
        id: 'run:run-read-1',
        run_id: 'run-read-1',
        model_id: 'model-a',
        used: 400,
        input_tokens: 400,
        output_tokens: 50,
        cached_tokens: 100,
        cache_hit_ratio: 0.25,
        at: '2026-12-17T12:10:06Z',
        phase: 'after',
      },
    ],
    stats: {
      requests: 2,
      total_used: 900,
      cache_hit_ratio: 150 / 900,
      recent_input_tokens: 500,
      recent_cache_hit_ratio: 0.1,
    },
  });
  const newestRow = trace.json.rows[0] as Record<string, unknown>;
  for (const absent of ['step', 'request_id', 'system_tokens', 'tool_tokens', 'message_tokens', 'total_bytes', 'delta']) {
    assert.equal(absent in newestRow, false, `trace row fabricated ${absent}`);
  }
  assert.equal(trace.res.body.includes(secretCredential), false);
  assert.equal(trace.res.body.includes(delegateToken), false);

  // Owner isolation on context/trace also returns 404 session_not_found.
  for (const suffix of ['context', 'trace']) {
    const foreign = await request(h, 'GET', `/agent/sessions/${sid}/${suffix}`, bob());
    assert.equal(foreign.res.status, 404, suffix);
    assert.deepEqual(foreign.json, { error: 'session_not_found' }, suffix);
    assert.equal(foreign.res.body.includes('model-b'), false, suffix);
  }
});

test('session reads: multi-step run without checkpoint stays unmeasured; failed run yields error message, no fake trace row', async (t) => {
  const h = await createHarness(t);
  const headers = alice();

  // Session A: multi-step run (tool activity) with terminal usage but no
  // checkpoint and no snapshot window -> context must stay unmeasured, while
  // raw usage remains visible and the trace row still carries real usage.
  h.env.clock.set(new Date('2026-12-17T12:20:00.000Z'));
  const a = await sendViaHttp(h, headers, 'no-checkpoint-m1', 'question');
  const aRun = await startRun(h, {
    sessionId: a.sessionId,
    messageId: a.messageId,
    runId: 'run-multistep',
    model: 'model-x',
  });
  await h.env.store.runs.appendRunEvent(
    aRun.guard,
    'alice',
    'run-multistep',
    'tool_call',
    JSON.stringify({ call_id: 'c1', name: 'canvas.read' }),
  );
  await h.env.store.runs.appendRunEvent(
    aRun.guard,
    'alice',
    'run-multistep',
    'tool_result',
    JSON.stringify({ call_id: 'c1', name: 'canvas.read', status: 'ok', text: 'ok' }),
  );
  await h.env.store.runs.finishRunTerminal(aRun.guard, 'alice', 'run-multistep', {
    status: 'succeeded',
    usage: { inputTokens: 120, outputTokens: 30 },
  });

  const contextA = await request(h, 'GET', `/agent/sessions/${a.sessionId}/context`, headers);
  assert.equal(contextA.res.status, 200, contextA.res.body);
  assert.deepEqual(contextA.json, {
    session_id: a.sessionId,
    measured: false,
    used: 0,
    budget: 0,
    remaining: 0,
    cache_hit_ratio: null,
    run_id: 'run-multistep',
    usage: { input_tokens: 120, output_tokens: 30 },
  });
  const traceA = await request(h, 'GET', `/agent/sessions/${a.sessionId}/trace`, headers);
  assert.equal(traceA.res.status, 200, traceA.res.body);
  assert.equal(traceA.json.rows.length, 1);
  assert.equal(traceA.json.rows[0].model_id, 'model-x');
  assert.equal(traceA.json.rows[0].cache_hit_ratio, null);
  assert.equal(traceA.json.rows[0].cached_tokens, undefined);
  assert.equal('cached_tokens' in traceA.json.rows[0], false);
  assert.equal(traceA.json.stats.cache_hit_ratio, null);

  // Session B: failed run with error and no provider usage -> error is kept on
  // the assistant turn (for the error card), trace stays empty (no zero row),
  // and context reports an honest empty reading.
  h.env.clock.set(new Date('2026-12-17T12:21:00.000Z'));
  const b = await sendViaHttp(h, headers, 'failed-m1', 'will fail');
  const bRun = await startRun(h, {
    sessionId: b.sessionId,
    messageId: b.messageId,
    runId: 'run-failed',
    model: 'model-y',
    contextWindow: 4000,
  });
  await h.env.store.runs.finishRunTerminal(bRun.guard, 'alice', 'run-failed', {
    status: 'failed',
    errorCode: 'provider_error',
    errorMessage: 'upstream failed',
    errorRetryable: true,
  });

  const transcriptB = await request(h, 'GET', `/agent/sessions/${b.sessionId}/messages`, headers);
  assert.equal(transcriptB.res.status, 200, transcriptB.res.body);
  assert.equal(transcriptB.json.messages.length, 2);
  assert.deepEqual(transcriptB.json.messages[1], {
    id: 'run:run-failed',
    session_id: b.sessionId,
    kind: 'assistant',
    author: 'agent',
    text: '',
    created_at: '2026-12-17T12:21:00Z',
    run_id: 'run-failed',
    run_status: 'failed',
    started_at: '2026-12-17T12:21:00Z',
    completed_at: '2026-12-17T12:21:00Z',
    error: { code: 'provider_error', message: 'upstream failed', retryable: true },
  });

  const traceB = await request(h, 'GET', `/agent/sessions/${b.sessionId}/trace`, headers);
  assert.equal(traceB.res.status, 200, traceB.res.body);
  assert.deepEqual(traceB.json, {
    session_id: b.sessionId,
    scope: 'run_total',
    rows: [],
    stats: { requests: 0, total_used: 0, cache_hit_ratio: null },
  });

  const contextB = await request(h, 'GET', `/agent/sessions/${b.sessionId}/context`, headers);
  assert.equal(contextB.res.status, 200, contextB.res.body);
  assert.deepEqual(contextB.json, {
    session_id: b.sessionId,
    measured: false,
    used: 0,
    budget: 0,
    remaining: 0,
    cache_hit_ratio: null,
    run_id: 'run-failed',
    model: { id: 'model-y', context_window: 4000, max_output_tokens: 100 },
  });

  // Session C: a session with only a queued message and no runs.
  h.env.clock.set(new Date('2026-12-17T12:22:00.000Z'));
  const c = await sendViaHttp(h, headers, 'empty-m1', 'draft queued');
  const contextC = await request(h, 'GET', `/agent/sessions/${c.sessionId}/context`, headers);
  assert.equal(contextC.res.status, 200, contextC.res.body);
  assert.deepEqual(contextC.json, {
    session_id: c.sessionId,
    measured: false,
    used: 0,
    budget: 0,
    remaining: 0,
    cache_hit_ratio: null,
  });
  const traceC = await request(h, 'GET', `/agent/sessions/${c.sessionId}/trace`, headers);
  assert.deepEqual(traceC.json, {
    session_id: c.sessionId,
    scope: 'run_total',
    rows: [],
    stats: { requests: 0, total_used: 0, cache_hit_ratio: null },
  });
  const messagesC = await request(h, 'GET', `/agent/sessions/${c.sessionId}/messages`, headers);
  assert.equal(messagesC.res.status, 200, messagesC.res.body);
  assert.equal(messagesC.json.messages.length, 1);
  assert.equal(messagesC.json.messages[0].kind, 'user');
  assert.equal(messagesC.json.messages[0].status, 'queued');
});

test('session reads: multi-step run with a checkpoint reports an estimate reading (not provider)', async (t) => {
  const h = await createHarness(t);
  const headers = alice();
  h.env.clock.set(new Date('2026-12-17T12:30:00.000Z'));
  const sent = await sendViaHttp(h, headers, 'estimate-m1', 'compact me');
  const run = await startRun(h, {
    sessionId: sent.sessionId,
    messageId: sent.messageId,
    runId: 'run-estimate',
    model: 'model-a',
    contextWindow: 1000,
  });
  await h.env.store.runs.appendRunEvent(
    run.guard,
    'alice',
    'run-estimate',
    'tool_call',
    JSON.stringify({ call_id: 'c1', name: 'canvas.read' }),
  );
  await h.env.store.runs.appendRunEvent(
    run.guard,
    'alice',
    'run-estimate',
    'tool_result',
    JSON.stringify({ call_id: 'c1', name: 'canvas.read', status: 'ok', text: 'ok' }),
  );
  h.env.clock.set(new Date('2026-12-17T12:30:01.000Z'));
  await h.env.store.runs.saveRunCheckpoint(run.guard, 'alice', 'run-estimate', {
    compactionId: 'compaction-1',
    summary: 'compacted summary',
    replacesThroughIndex: 1,
    tokensBefore: 800,
    tokensAfter: 300,
  });
  h.env.clock.set(new Date('2026-12-17T12:30:02.000Z'));
  await h.env.store.runs.finishRunTerminal(run.guard, 'alice', 'run-estimate', {
    status: 'succeeded',
    finalText: 'done',
    usage: { inputTokens: 900, outputTokens: 50, cachedTokens: 90 },
  });

  const context = await request(h, 'GET', `/agent/sessions/${sent.sessionId}/context`, headers);
  assert.equal(context.res.status, 200, context.res.body);
  assert.deepEqual(context.json, {
    session_id: sent.sessionId,
    measured: true,
    used: 300,
    budget: 1000,
    remaining: 700,
    cache_hit_ratio: 0.1,
    source: 'estimate',
    run_id: 'run-estimate',
    model: { id: 'model-a', context_window: 1000, max_output_tokens: 100 },
    usage: { input_tokens: 900, output_tokens: 50, cached_tokens: 90 },
    checkpoint: { tokens_before: 800, tokens_after: 300, created_at: '2026-12-17T12:30:01Z' },
  });
  // Internal checkpoint summary text never reaches the context DTO.
  assert.equal(context.res.body.includes('compacted summary'), false);

  // The same run still appears in trace as a run total (source usage is real).
  const trace = await request(h, 'GET', `/agent/sessions/${sent.sessionId}/trace`, headers);
  assert.equal(trace.res.status, 200, trace.res.body);
  assert.equal(trace.json.rows.length, 1);
  assert.equal(trace.json.rows[0].used, 900);
  assert.equal(trace.json.rows[0].input_tokens, 900);
  assert.equal(trace.json.rows[0].output_tokens, 50);
  assert.equal(trace.json.rows[0].cache_hit_ratio, 0.1);
  assert.equal(trace.json.stats.requests, 1);
  assert.equal(trace.json.stats.total_used, 900);
});

test('session transcript: projects model_id and reasoning_level on user messages when stored', async (t) => {
  const h = await createHarness(t);
  const headers = alice();
  h.env.clock.set(new Date('2026-12-17T12:40:00.000Z'));
  const sent1 = await request(h, 'POST', '/agent/conversations/messages', headers, {
    scope: { type: 'asset', id: 'asset-1' },
    idempotency_key: 'reads-model-1',
    text: 'first message',
    model_id: 'deepseek-flash',
    reasoning_level: 'high',
    selections: [],
    skill_ids: [],
    budget_microcredits: 0,
    queue_mode: 'queue',
  });
  assert.equal(sent1.res.status, 200, sent1.res.body);
  const sid = sent1.json.session_id;

  h.env.clock.set(new Date('2026-12-17T12:40:01.000Z'));
  const sent2 = await request(h, 'POST', '/agent/conversations/messages', headers, {
    session_id: sid,
    scope: { type: 'asset', id: 'asset-1' },
    idempotency_key: 'reads-model-2',
    text: 'second message without selection',
    selections: [],
    skill_ids: [],
    budget_microcredits: 0,
    queue_mode: 'queue',
  });
  assert.equal(sent2.res.status, 200, sent2.res.body);

  const page = await request(h, 'GET', `/agent/sessions/${sid}/messages`, headers);
  assert.equal(page.res.status, 200, page.res.body);
  assert.equal(page.json.messages.length, 2);
  assert.equal(page.json.messages[0].model_id, 'deepseek-flash');
  assert.equal(page.json.messages[0].reasoning_level, 'high');
  assert.equal('model_id' in page.json.messages[1], false);
  assert.equal('reasoning_level' in page.json.messages[1], false);
});

test('session context: multi-step run uses terminal last_usage when no checkpoint exists', async (t) => {
  const h = await createHarness(t);
  const headers = alice();
  h.env.clock.set(new Date('2026-12-17T12:50:00.000Z'));
  const sent = await sendViaHttp(h, headers, 'last-usage-m1', 'inspect');
  const seeded = await startRun(h, {
    sessionId: sent.sessionId,
    messageId: sent.messageId,
    runId: 'run-last-usage',
    model: 'model-x',
    contextWindow: 10000,
  });
  await h.env.store.runs.appendRunEvent(
    seeded.guard,
    'alice',
    'run-last-usage',
    'tool_call',
    JSON.stringify({ call_id: 'c1', name: 'skill.file.read' }),
  );
  await h.env.store.runs.appendRunEvent(
    seeded.guard,
    'alice',
    'run-last-usage',
    'tool_result',
    JSON.stringify({ call_id: 'c1', name: 'skill.file.read', status: 'ok', text: 'content' }),
  );
  await h.env.store.runs.finishRunTerminal(seeded.guard, 'alice', 'run-last-usage', {
    status: 'succeeded',
    usage: { inputTokens: 1164, outputTokens: 200, cachedTokens: 512 },
    lastUsage: { inputTokens: 640, outputTokens: 80, cachedTokens: 512 },
  });

  const context = await request(h, 'GET', `/agent/sessions/${sent.sessionId}/context`, headers);
  assert.equal(context.res.status, 200, context.res.body);
  assert.deepEqual(context.json, {
    session_id: sent.sessionId,
    measured: true,
    used: 640,
    budget: 10000,
    remaining: 9360,
    cache_hit_ratio: 512 / 640,
    source: 'provider',
    run_id: 'run-last-usage',
    model: { id: 'model-x', context_window: 10000, max_output_tokens: 100 },
    usage: { input_tokens: 1164, output_tokens: 200, cached_tokens: 512 },
  });
});

test('session context: checkpoint keeps estimate source while using last_usage cache ratio', async (t) => {
  const h = await createHarness(t);
  const headers = alice();
  h.env.clock.set(new Date('2026-12-17T12:55:00.000Z'));
  const sent = await sendViaHttp(h, headers, 'last-usage-cp-m1', 'compact');
  const seeded = await startRun(h, {
    sessionId: sent.sessionId,
    messageId: sent.messageId,
    runId: 'run-last-usage-cp',
    model: 'model-x',
    contextWindow: 10000,
  });
  await h.env.store.runs.appendRunEvent(
    seeded.guard,
    'alice',
    'run-last-usage-cp',
    'tool_call',
    JSON.stringify({ call_id: 'c1', name: 'skill.file.read' }),
  );
  await h.env.store.runs.appendRunEvent(
    seeded.guard,
    'alice',
    'run-last-usage-cp',
    'checkpoint',
    JSON.stringify({ tokens_before: 8000, tokens_after: 1200 }),
  );
  await h.env.store.runs.finishRunTerminal(seeded.guard, 'alice', 'run-last-usage-cp', {
    status: 'succeeded',
    usage: { inputTokens: 1500, outputTokens: 200, cachedTokens: 300 },
    lastUsage: { inputTokens: 600, outputTokens: 80, cachedTokens: 300 },
  });

  const context = await request(h, 'GET', `/agent/sessions/${sent.sessionId}/context`, headers);
  assert.equal(context.res.status, 200, context.res.body);
  assert.equal(context.json.measured, true);
  assert.equal(context.json.source, 'estimate');
  assert.equal(context.json.used, 1200);
  assert.equal(context.json.remaining, 8800);
  assert.equal(context.json.cache_hit_ratio, 0.5);
});
