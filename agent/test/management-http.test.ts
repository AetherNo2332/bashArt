/**
 * B07 private management HTTP contract tests over the real B03 SQLite store.
 *
 * These tests exercise the mounted Node handler through real HTTP requests:
 * gateway header/token auth, send idempotency/delegation persistence, queue
 * CAS/edit/withdraw, archive/delete cleanup flags, Run read/list/cancel,
 * approval decide and the gateway-only approval introspection route.
 * Run on VM3/main with `node --test dist/test/management-http.test.js`.
 */
import { test, type TestContext } from 'node:test';
import assert from 'node:assert/strict';
import type { Server } from 'node:http';
import {
  createManagementHandler,
  decodeRevision,
  matchPublicRoute,
  readManagementConfigFromEnv,
  rfc3339Nano,
  sendFingerprint,
  sendFingerprintBody,
  type ManagementHandler,
} from '../src/management/index.js';
import { createTestEnv, seedRunningRun, type TestEnv } from './store-helpers.js';
import { DEFAULT_PROFILE, createFakePlatform } from './scheduler-helpers.js';
import {
  TEST_DELEGATION_KEY,
  TEST_NOW,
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

async function createHarness(
  t: TestContext,
  options: {
    ssePollIntervalMs?: number;
    platform?: ReturnType<typeof createFakePlatform>['platform'];
  } = {},
): Promise<Harness> {
  const env = await createTestEnv();
  const handler = createManagementHandler({
    store: env.store,
    config: {
      delegationKey: TEST_DELEGATION_KEY,
      clockSkewMs: 5000,
      now: () => env.clock.value,
      ssePollIntervalMs: options.ssePollIntervalMs ?? 10,
    },
    ...(options.platform ? { platform: options.platform } : {}),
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

const JSON_HEADERS = { 'Content-Type': 'application/json' };

test('routing and auth contract: contract version, trusted user, delegation, old error shape, 404/405', async (t) => {
  const h = await createHarness(t);

  // Missing contract version -> 426 contract_version_unsupported (legacy error shape on /agent/*).
  {
    const { res, json } = await request(
      h,
      'POST',
      '/agent/conversations/messages',
      { 'X-Bashart-Agent-User-ID': 'alice', 'X-Bashart-Agent-Delegation': signDelegationToken() },
      '{}',
    );
    assert.equal(res.status, 426);
    assert.equal(res.headers['content-type'], 'application/json');
    assert.deepEqual(json, { error: 'contract_version_unsupported' });
  }
  // Wrong version value.
  {
    const { res, json } = await request(
      h,
      'POST',
      '/agent/conversations/messages',
      gatewayHeaders({ version: '2' }),
      '{}',
    );
    assert.equal(res.status, 426);
    assert.deepEqual(json, { error: 'contract_version_unsupported' });
  }
  // Missing trusted user header.
  {
    const { res, json } = await request(
      h,
      'POST',
      '/agent/conversations/messages',
      gatewayHeaders({ user: '', token: null }),
      '{}',
    );
    assert.equal(res.status, 401);
    assert.deepEqual(json, { error: 'unauthenticated' });
  }
  // Missing delegation.
  {
    const { res, json } = await request(h, 'POST', '/agent/conversations/messages', gatewayHeaders({ token: null }), '{}');
    assert.equal(res.status, 401);
    assert.deepEqual(json, { error: 'unauthorized' });
  }
  // Forged delegation signature is 401 unauthorized and the body never echoes the token.
  {
    const forged = signDelegationToken({ key: 'wrong-key' });
    const headers = { ...gatewayHeaders({ token: forged }), ...JSON_HEADERS };
    const { res, json } = await request(h, 'GET', '/agent/sessions/any/queue', headers);
    assert.equal(res.status, 401);
    assert.deepEqual(json, { error: 'unauthorized' });
    assert.equal(res.body.includes(forged), false);
  }
  // Token subject must equal the trusted user header.
  {
    const { res, json } = await request(h, 'GET', '/agent/sessions/any/queue', gatewayHeaders({ sub: 'alice', user: 'bob' }));
    assert.equal(res.status, 401);
    assert.deepEqual(json, { error: 'unauthorized' });
  }
  // Expired delegation beyond clock skew.
  {
    const expired = signDelegationToken({
      iat: Math.floor(TEST_NOW.getTime() / 1000) - 7200,
      exp: Math.floor(TEST_NOW.getTime() / 1000) - 30,
    });
    const { res, json } = await request(h, 'GET', '/agent/runs/any', gatewayHeaders({ token: expired }));
    assert.equal(res.status, 401);
    assert.deepEqual(json, { error: 'unauthorized' });
  }

  // Unknown paths: legacy 404 not_found after auth.
  for (const [method, path] of [
    ['GET', '/agent/unknown'],
    ['GET', '/agent/sessions/'],
    ['GET', '/agent/sessions/sess-1/archive'],
    ['GET', '/agent/sessions/sess-1/history/extra'],
    ['POST', '/agent/sessions/sess-1/runs'],
    ['POST', '/agent/runs/run-1/events'],
    ['GET', '/agent/approvals/appr-1/decide'],
    ['GET', '/health'],
  ] as Array<[string, string]>) {
    const { res, json } = await request(h, method, path, alice());
    assert.equal(res.status, 404, `${method} ${path}`);
    assert.deepEqual(json, { error: 'not_found' }, `${method} ${path}`);
  }
  // Wrong methods that the legacy session/queue router answered with 405.
  for (const [method, path] of [
    ['PUT', '/agent/sessions/sess-1/queue'],
    ['DELETE', '/agent/sessions/sess-1/queue'],
    ['POST', '/agent/sessions/sess-1/events'],
    ['PUT', '/agent/sessions/sess-1/events'],
    ['PUT', '/agent/sessions/sess-1/messages/msg-1'],
    ['POST', '/agent/sessions/sess-1/messages/msg-1'],
  ] as Array<[string, string]>) {
    const { res, json } = await request(h, method, path, alice(), '{}');
    assert.equal(res.status, 405, `${method} ${path}`);
    assert.deepEqual(json, { error: 'method_not_allowed' }, `${method} ${path}`);
  }

  // Internal introspection uses the B02 platform envelope for auth/contract errors.
  {
    const { res, json } = await request(h, 'GET', '/internal/agent/approvals/appr-1', {});
    assert.equal(res.status, 426);
    assert.equal(json.error.code, 'contract_version_unsupported');
    assert.equal(json.error.retryable, false);
  }
  {
    const { res, json } = await request(h, 'GET', '/internal/agent/approvals/appr-1', gatewayHeaders({ user: '' }));
    assert.equal(res.status, 401);
    assert.equal(json.error.code, 'unauthorized');
    assert.equal(typeof json.error.message, 'string');
    assert.equal(json.error.retryable, false);
  }
  // SSE invalid resume cursor is rejected before run lookup.
  {
    const { res, json } = await request(h, 'GET', '/agent/runs/missing/events?after=abc', alice());
    assert.equal(res.status, 400);
    assert.deepEqual(json, { error: 'invalid_after' });
  }
});

test('route matcher mirrors the legacy Go TrimSuffix(TrimPrefix(...)) id extraction', () => {
  assert.deepEqual(matchPublicRoute('POST', '/agent/conversations/messages'), { kind: 'send' });
  assert.deepEqual(matchPublicRoute('POST', '/agent/runs/r1/cancel'), { kind: 'cancel', runId: 'r1' });
  // Full-path suffix match with prefix-overlapping slash yields id "cancel" / "events".
  assert.deepEqual(matchPublicRoute('POST', '/agent/runs/cancel'), { kind: 'cancel', runId: 'cancel' });
  assert.deepEqual(matchPublicRoute('GET', '/agent/runs/events'), { kind: 'events', runId: 'events' });
  assert.deepEqual(matchPublicRoute('GET', '/agent/runs/r1/events'), { kind: 'events', runId: 'r1' });
  assert.deepEqual(matchPublicRoute('GET', '/agent/runs/r1'), { kind: 'getRun', runId: 'r1' });
  assert.deepEqual(matchPublicRoute('GET', '/agent/runs/r1/cancel'), { kind: 'notFound' });
  assert.deepEqual(matchPublicRoute('GET', '/agent/runs/'), { kind: 'notFound' });
  assert.deepEqual(matchPublicRoute('POST', '/agent/runs//cancel'), { kind: 'notFound' });
  assert.deepEqual(matchPublicRoute('POST', '/agent/approvals/a1/decide'), { kind: 'decide', approvalId: 'a1' });
  assert.deepEqual(matchPublicRoute('POST', '/agent/approvals/decide'), { kind: 'decide', approvalId: 'decide' });
  assert.deepEqual(matchPublicRoute('POST', '/agent/approvals//decide'), { kind: 'notFound' });
  assert.deepEqual(matchPublicRoute('POST', '/agent/approvals/a/b/decide'), { kind: 'notFound' });
  assert.deepEqual(matchPublicRoute('GET', '/agent/sessions/s1/runs'), { kind: 'listSessionRuns', sessionId: 's1' });
  assert.deepEqual(matchPublicRoute('GET', '/agent/sessions/runs'), { kind: 'listSessionRuns', sessionId: 'runs' });
  assert.deepEqual(matchPublicRoute('GET', '/agent/sessions/s1/queue'), { kind: 'getQueue', sessionId: 's1' });
  assert.deepEqual(matchPublicRoute('GET', '/agent/sessions/s1/events'), { kind: 'sessionEvents', sessionId: 's1' });
  assert.deepEqual(matchPublicRoute('POST', '/agent/sessions/s1/events'), { kind: 'methodNotAllowed' });
  assert.deepEqual(matchPublicRoute('GET', '/agent/sessions/s1/events/extra'), { kind: 'notFound' });
  assert.deepEqual(matchPublicRoute('POST', '/agent/sessions/s1/queue'), { kind: 'updateQueue', sessionId: 's1' });
  assert.deepEqual(matchPublicRoute('PATCH', '/agent/sessions/s1/queue'), { kind: 'updateQueue', sessionId: 's1' });
  assert.deepEqual(matchPublicRoute('DELETE', '/agent/sessions/s1/queue'), { kind: 'methodNotAllowed' });
  assert.deepEqual(matchPublicRoute('PATCH', '/agent/sessions/s1/messages/m1'), {
    kind: 'editMessage',
    sessionId: 's1',
    messageId: 'm1',
  });
  assert.deepEqual(matchPublicRoute('DELETE', '/agent/sessions/s1/messages/m1'), {
    kind: 'withdrawMessage',
    sessionId: 's1',
    messageId: 'm1',
  });
  assert.deepEqual(matchPublicRoute('PUT', '/agent/sessions/s1/messages/m1'), { kind: 'methodNotAllowed' });
  assert.deepEqual(matchPublicRoute('POST', '/agent/sessions/s1/messages/m1/withdraw'), {
    kind: 'withdrawMessage',
    sessionId: 's1',
    messageId: 'm1',
  });
  assert.deepEqual(matchPublicRoute('GET', '/agent/sessions/s1/messages/m1/withdraw'), { kind: 'notFound' });
  assert.deepEqual(matchPublicRoute('POST', '/agent/sessions/s1/archive'), { kind: 'archiveSession', sessionId: 's1' });
  assert.deepEqual(matchPublicRoute('DELETE', '/agent/sessions/s1'), { kind: 'deleteSession', sessionId: 's1' });
  assert.deepEqual(matchPublicRoute('GET', '/agent/sessions'), { kind: 'listSessions' });
  assert.deepEqual(matchPublicRoute('GET', '/agent/sessions/'), { kind: 'notFound' });
  assert.deepEqual(matchPublicRoute('GET', '/agent/sessions/s1'), { kind: 'getSession', sessionId: 's1' });
  assert.deepEqual(matchPublicRoute('PATCH', '/agent/sessions/s1'), { kind: 'renameSession', sessionId: 's1' });
  assert.deepEqual(matchPublicRoute('POST', '/agent/sessions/s1'), { kind: 'methodNotAllowed' });
  assert.deepEqual(matchPublicRoute('GET', '/agent/sessions/s1/history'), { kind: 'sessionHistory', sessionId: 's1' });
  assert.deepEqual(matchPublicRoute('POST', '/agent/sessions/s1/history'), { kind: 'methodNotAllowed' });
  assert.deepEqual(matchPublicRoute('GET', '/agent/sessions/s1/history/extra'), { kind: 'notFound' });

  assert.deepEqual(decodeRevision(3, undefined), { ok: true, revision: 3 });
  assert.deepEqual(decodeRevision(undefined, 4), { ok: true, revision: 4 });
  assert.deepEqual(decodeRevision(3, 3), { ok: true, revision: 3 });
  assert.deepEqual(decodeRevision(3, 4), { ok: false, reason: 'revision_mismatch' });
  assert.deepEqual(decodeRevision(-1, undefined), { ok: false, reason: 'invalid_revision' });
  assert.deepEqual(decodeRevision(undefined, -2), { ok: false, reason: 'invalid_revision' });
  assert.deepEqual(decodeRevision(undefined, undefined), { ok: false, reason: 'revision_required' });

  // Timestamps are rendered like Go time.Time.MarshalJSON (RFC3339Nano: trailing fractional zeros trimmed).
  assert.equal(rfc3339Nano('2026-12-17T12:00:00.000000000Z'), '2026-12-17T12:00:00Z');
  assert.equal(rfc3339Nano('2026-12-17T12:00:00.500000000Z'), '2026-12-17T12:00:00.5Z');
  assert.equal(rfc3339Nano('2026-12-17T12:00:00.123456789Z'), '2026-12-17T12:00:00.123456789Z');
  assert.equal(rfc3339Nano('2026-12-17T12:00:00Z'), '2026-12-17T12:00:00Z');
});

test('send fingerprint matches the Go sha256 vectors byte-for-byte', () => {
  // Vectors generated with Go encoding/json + sha256 over the frozen sendFingerprintBody.
  const rich: Parameters<typeof sendFingerprint>[0] = {
    scope: { type: 'drama', id: 'work_1' },
    sessionId: '',
    text: 'hello <world> & "quotes"',
    selections: [{ id: 'ref-1', kind: 'asset', ref: 'asset://img/1' }],
    modelId: 'agent-text',
    skillIds: ['skill-a', 'skill-b'],
    budgetMicrocredits: 1234,
    queueMode: '',
  };
  assert.equal(
    sendFingerprintBody(rich),
    '{"scope":{"type":"drama","id":"work_1"},"session_id":"","text":"hello \\u003cworld\\u003e \\u0026 \\"quotes\\"","selections":[{"id":"ref-1","kind":"asset","ref":"asset://img/1"}],"model_id":"agent-text","skill_ids":["skill-a","skill-b"],"budget_microcredits":1234,"queue_mode":""}',
  );
  assert.equal(sendFingerprint(rich), 'da8eeb6da7be8d73a5b164b42f361ffa6c7c57e55f4693002d42180ca451f633');

  const empty: Parameters<typeof sendFingerprint>[0] = {
    scope: { type: 'drama', id: 'w' },
    sessionId: '',
    text: 'hi',
    selections: [],
    modelId: '',
    skillIds: [],
    budgetMicrocredits: 0,
    queueMode: '',
  };
  assert.equal(
    sendFingerprintBody(empty),
    '{"scope":{"type":"drama","id":"w"},"session_id":"","text":"hi","selections":[],"model_id":"","skill_ids":[],"budget_microcredits":0,"queue_mode":""}',
  );
  assert.equal(sendFingerprint(empty), '9b5cba5b1df9791bc135a13030b77865780634c4a1835b09426e7167dc10d1ed');
});

test('send persists the Go-compatible fingerprint so migrated legacy keys replay', async (t) => {
  const h = await createHarness(t);
  const body = {
    scope: { type: 'drama', id: 'work_1' },
    idempotency_key: 'legacy-fp-key',
    text: 'hello <world> & "quotes"',
    selections: [{ id: 'ref-1', kind: 'asset', ref: 'asset://img/1' }],
    model_id: 'agent-text',
    skill_ids: ['skill-a', 'skill-b'],
    budget_microcredits: 1234,
    queue_mode: '',
  };
  const first = await request(h, 'POST', '/agent/conversations/messages', alice(), body);
  assert.equal(first.res.status, 200, first.res.body);
  const rows = await h.env.db.query<{ fingerprint: string }>(
    'SELECT fingerprint FROM agent_send_requests WHERE user_id=? AND idempotency_key=?',
    ['alice', 'legacy-fp-key'],
  );
  assert.equal(rows.length, 1);
  assert.equal(rows[0]!.fingerprint, 'da8eeb6da7be8d73a5b164b42f361ffa6c7c57e55f4693002d42180ca451f633');
  // Exact replay keeps the original ids.
  const again = await request(h, 'POST', '/agent/conversations/messages', alice(), body);
  assert.equal(again.res.status, 200);
  assert.equal(again.json.session_id, first.json.session_id);
  assert.equal(again.json.message_id, first.json.message_id);
  assert.equal(again.json.replayed, true);
  assert.equal(again.json.revision, 1);
});

test('send: first send, replay, delegation persistence, continuation, validation, owner/cross-owner isolation', async (t) => {
  const h = await createHarness(t);
  const tokenA = signDelegationToken({ sid: 'login-1' });
  const tokenB = signDelegationToken({ sid: 'login-2', iat: Math.floor(TEST_NOW.getTime() / 1000) + 1, exp: Math.floor(TEST_NOW.getTime() / 1000) + 1800 });
  const firstBody = {
    scope: { type: 'drama', id: 'work_1' },
    idempotency_key: 'send-k1',
    text: 'hello world',
    selections: [{ id: 'ref-1', kind: 'asset', ref: 'asset://img/1' }],
    model_id: 'agent-text',
    skill_ids: ['skill-a'],
    budget_microcredits: 500,
    queue_mode: '',
  };

  const first = await request(h, 'POST', '/agent/conversations/messages', { ...alice({ token: tokenA }), ...JSON_HEADERS }, firstBody);
  assert.equal(first.res.status, 200, first.res.body);
  assert.deepEqual(Object.keys(first.json), ['session_id', 'message_id', 'revision', 'replayed']);
  assert.equal(first.json.revision, 1);
  assert.equal(first.json.replayed, false);
  assert.equal('run_id' in first.json, false);
  assert.equal(first.res.body.includes(tokenA), false);
  const sid: string = first.json.session_id;
  const mid: string = first.json.message_id;

  // Session: static default definition platform.agent@v1 frozen on first send; no Run created.
  const session = await h.env.store.sessions.getSession('alice', sid);
  assert.equal(session.scopeType, 'drama');
  assert.equal(session.scopeId, 'work_1');
  assert.equal(session.definitionId, 'platform.agent');
  assert.equal(session.definitionVersion, 1);
  assert.equal(session.title, 'hello world');
  assert.equal(session.status, 'active');
  const message = await h.env.store.sessions.getMessage('alice', mid);
  assert.equal(message.status, 'queued');
  assert.equal(message.selectionsJson, '[{"id":"ref-1","kind":"asset","ref":"asset://img/1"}]');
  assert.equal(message.modelId, 'agent-text');
  assert.equal(message.skillIdsJson, '["skill-a"]');
  assert.equal(message.budgetMicrocredits, 500);
  assert.equal(message.mode, 'queue'); // empty wire queue_mode defaults to "queue"
  assert.deepEqual(await h.env.store.runs.listSessionRuns('alice', sid), []);
  // The verified delegation is persisted for restart continuation and never returned.
  const savedA = await h.env.store.delegations.getSessionDelegation('alice', sid);
  assert.ok(savedA);
  assert.equal(savedA.delegation, tokenA);
  assert.equal(savedA.issuedAt, '2026-12-17T12:00:00.000000000Z');
  assert.equal(savedA.expiresAt, '2026-12-17T13:00:00.000000000Z');
  assert.equal(await h.env.store.delegations.getSessionDelegation('bob', sid), null);

  // Queue GET: exact legacy Queue DTO shape (active_run_id omitted when empty).
  const queue = await request(h, 'GET', `/agent/sessions/${sid}/queue`, alice());
  assert.equal(queue.res.status, 200);
  assert.deepEqual(Object.keys(queue.json), ['session_id', 'paused', 'revision', 'items']);
  assert.equal(queue.json.session_id, sid);
  assert.equal(queue.json.paused, false);
  assert.equal(queue.json.revision, 1);
  assert.equal(queue.json.items.length, 1);
  assert.deepEqual(Object.keys(queue.json.items[0]), ['id', 'session_id', 'text', 'status', 'mode', 'revision', 'created_at']);
  assert.equal(queue.json.items[0].id, mid);
  assert.equal(queue.json.items[0].status, 'queued');
  assert.equal(queue.json.items[0].mode, 'queue');
  assert.equal(queue.json.items[0].created_at, '2026-12-17T12:00:00Z');

  // Same key + same body with a fresh delegation: replay original receipt, no duplicate, delegation refreshed.
  const replay = await request(h, 'POST', '/agent/conversations/messages', alice({ token: tokenB }), firstBody);
  assert.equal(replay.res.status, 200, replay.res.body);
  assert.deepEqual(replay.json, { session_id: sid, message_id: mid, revision: 1, replayed: true });
  assert.equal((await h.env.store.sessions.getQueue('alice', sid)).messages.length, 1);
  const savedB = await h.env.store.delegations.getSessionDelegation('alice', sid);
  assert.ok(savedB);
  assert.equal(savedB.delegation, tokenB);
  assert.equal(savedB.expiresAt, '2026-12-17T12:30:00.000000000Z');

  // Same key + different body -> 409 idempotency conflict (legacy reason send_failed).
  const conflict = await request(h, 'POST', '/agent/conversations/messages', alice(), { ...firstBody, text: 'changed' });
  assert.equal(conflict.res.status, 409);
  assert.deepEqual(conflict.json, { error: 'send_failed' });

  // Continuation pins the session scope and bumps the queue revision.
  // Advance the fake clock so the second message's created_at orders after the
  // first (queue/list ordering is (created_at, id); ids are random UUIDs).
  h.env.clock.advance(1000);
  const second = await request(h, 'POST', '/agent/conversations/messages', alice(), {
    session_id: sid,
    scope: { type: 'drama', id: 'work_1' },
    idempotency_key: 'send-k2',
    text: 'second message',
  });
  assert.equal(second.res.status, 200, second.res.body);
  assert.equal(second.json.session_id, sid);
  assert.notEqual(second.json.message_id, mid);
  assert.equal(second.json.revision, 2);
  assert.equal(second.json.replayed, false);
  const queue2 = await request(h, 'GET', `/agent/sessions/${sid}/queue`, alice());
  assert.equal(queue2.json.revision, 2);
  assert.equal(queue2.json.items.length, 2);
  assert.equal(queue2.json.items[1].mode, 'queue');

  // Continuation with a mismatched scope -> 409 conflict.
  const scopeMismatch = await request(h, 'POST', '/agent/conversations/messages', alice(), {
    session_id: sid,
    scope: { type: 'asset', id: 'other' },
    idempotency_key: 'send-k3',
    text: 'bad scope',
  });
  assert.equal(scopeMismatch.res.status, 409);
  assert.deepEqual(scopeMismatch.json, { error: 'send_failed' });
  // Unknown session -> 404.
  const unknownSession = await request(h, 'POST', '/agent/conversations/messages', alice(), {
    session_id: 'no-such-session',
    idempotency_key: 'send-k4',
    text: 'x',
  });
  assert.equal(unknownSession.res.status, 404);
  assert.deepEqual(unknownSession.json, { error: 'send_failed' });

  // Another account cannot continue alice's session; its own same key is a separate receipt.
  const bobContinue = await request(h, 'POST', '/agent/conversations/messages', bob(), {
    session_id: sid,
    idempotency_key: 'send-k2',
    text: 'bob tries',
  });
  assert.equal(bobContinue.res.status, 404);
  assert.deepEqual(bobContinue.json, { error: 'send_failed' });
  const bobOwn = await request(h, 'POST', '/agent/conversations/messages', bob(), {
    scope: { type: 'drama', id: 'work_1' },
    idempotency_key: 'send-k1',
    text: 'bob own session',
  });
  assert.equal(bobOwn.res.status, 200);
  assert.notEqual(bobOwn.json.session_id, sid);
  assert.equal(bobOwn.json.replayed, false);

  // Validation / decode errors keep legacy status + reason.
  const badCases: Array<[string, unknown, number, string]> = [
    ['missing key', { scope: { type: 'drama', id: 'work_1' }, text: 'hello' }, 400, 'send_failed'],
    ['blank text', { scope: { type: 'drama', id: 'work_1' }, idempotency_key: 'v1', text: '   ' }, 400, 'send_failed'],
    [
      'blank selection ref',
      { scope: { type: 'drama', id: 'work_1' }, idempotency_key: 'v2', text: 'x', selections: [{ id: 'a', kind: 'b', ref: '  ' }] },
      400,
      'send_failed',
    ],
    ['negative budget', { scope: { type: 'drama', id: 'work_1' }, idempotency_key: 'v3', text: 'x', budget_microcredits: -1 }, 400, 'send_failed'],
    ['first send without scope', { idempotency_key: 'v4', text: 'x' }, 400, 'send_failed'],
    ['invalid JSON', '{', 400, 'invalid_json'],
    ['array body', '[]', 400, 'invalid_json'],
    ['null body', 'null', 400, 'send_failed'],
    ['wrong budget type', { scope: { type: 'drama', id: 'work_1' }, idempotency_key: 'v5', text: 'x', budget_microcredits: '5' }, 400, 'invalid_json'],
  ];
  for (const [label, body, status, reason] of badCases) {
    const { res, json } = await request(h, 'POST', '/agent/conversations/messages', alice(), body);
    assert.equal(res.status, status, label);
    assert.deepEqual(json, { error: reason }, label);
  }
  // Trailing bytes after the first JSON value are ignored, like Go's Decoder.Decode.
  {
    const trailing = `${JSON.stringify({ scope: { type: 'drama', id: 'work_1' }, idempotency_key: 'trailing-k', text: 'trailing' })} trailing-bytes`;
    const { res, json } = await request(h, 'POST', '/agent/conversations/messages', alice(), trailing);
    assert.equal(res.status, 200);
    assert.equal(json.replayed, false);
  }

  // Suspended owner: a new send is refused (403), but a committed replay still answers 200.
  h.env.ownerActive.value = false;
  const inactiveNew = await request(h, 'POST', '/agent/conversations/messages', alice(), {
    scope: { type: 'drama', id: 'work_2' },
    idempotency_key: 'send-inactive',
    text: 'should not queue',
  });
  assert.equal(inactiveNew.res.status, 403);
  assert.deepEqual(inactiveNew.json, { error: 'send_failed' });
  const inactiveReplay = await request(h, 'POST', '/agent/conversations/messages', alice(), firstBody);
  assert.equal(inactiveReplay.res.status, 200);
  assert.deepEqual(inactiveReplay.json, { session_id: sid, message_id: mid, revision: 1, replayed: true });
  h.env.ownerActive.value = true;
});

test('queue: pause/resume/promote CAS, edit, withdraw, revision errors, inactive pause and no-op bump', async (t) => {
  const h = await createHarness(t);
  const first = await request(h, 'POST', '/agent/conversations/messages', alice(), {
    scope: { type: 'drama', id: 'work_1' },
    idempotency_key: 'q-k1',
    text: 'one',
  });
  const sid: string = first.json.session_id;
  const mid1: string = first.json.message_id;
  // Advance the fake clock so queue ordering by (created_at, id) is deterministic
  // even though the store generates random UUID message ids.
  h.env.clock.advance(1000);
  const second = await request(h, 'POST', '/agent/conversations/messages', alice(), {
    session_id: sid,
    idempotency_key: 'q-k2',
    text: 'two',
  });
  const mid2: string = second.json.message_id;

  let queue = await request(h, 'GET', `/agent/sessions/${sid}/queue`, alice());
  assert.equal(queue.json.revision, 2);
  assert.equal(queue.json.items.length, 2);

  // Edit queued message text under revision CAS; only queued messages and DTO fields.
  const edited = await request(h, 'PATCH', `/agent/sessions/${sid}/messages/${mid1}`, alice(), {
    revision: 2,
    text: 'one edited',
  });
  assert.equal(edited.res.status, 200, edited.res.body);
  assert.deepEqual(Object.keys(edited.json), ['id', 'session_id', 'text', 'status', 'mode', 'revision', 'created_at']);
  assert.equal(edited.json.id, mid1);
  assert.equal(edited.json.text, 'one edited');
  assert.equal(edited.json.status, 'queued');
  assert.equal(edited.json.revision, 3);
  queue = await request(h, 'GET', `/agent/sessions/${sid}/queue`, alice());
  assert.equal(queue.json.revision, 3);
  assert.equal(queue.json.items[0].text, 'one edited');
  assert.equal(queue.json.items[0].revision, 3);
  assert.equal(queue.json.items[1].revision, 2);

  const editErrors: Array<[unknown, number, string]> = [
    [{ revision: 2, text: 'stale' }, 409, 'message_edit_failed'],
    [{ revision: 4, expected_revision: 3, text: 'x' }, 400, 'revision_mismatch'],
    [{}, 400, 'revision_required'],
    [{ revision: -1, text: 'x' }, 400, 'invalid_revision'],
    ['{', 400, 'invalid_json'],
    [{ revision: 3, text: 7 }, 400, 'invalid_json'],
    [{ revision: 3, text: '   ' }, 400, 'message_edit_failed'],
  ];
  for (const [body, status, reason] of editErrors) {
    const { res, json } = await request(h, 'PATCH', `/agent/sessions/${sid}/messages/${mid1}`, alice(), body);
    assert.equal(res.status, status, JSON.stringify(body));
    assert.deepEqual(json, { error: reason }, JSON.stringify(body));
  }
  // Editing a missing message under the right queue revision -> 404.
  {
    const { res, json } = await request(h, 'PATCH', `/agent/sessions/${sid}/messages/no-such-message`, alice(), {
      revision: 3,
      text: 'x',
    });
    assert.equal(res.status, 404);
    assert.deepEqual(json, { error: 'message_edit_failed' });
  }

  // Pause at revision 3 -> revision 4; stale pause -> 409.
  let paused = await request(h, 'POST', `/agent/sessions/${sid}/queue`, alice(), { revision: 3, paused: true });
  assert.equal(paused.res.status, 200, paused.res.body);
  assert.equal(paused.json.paused, true);
  assert.equal(paused.json.revision, 4);
  assert.equal(paused.json.items.length, 2);
  {
    const stale = await request(h, 'POST', `/agent/sessions/${sid}/queue`, alice(), { revision: 3, paused: false });
    assert.equal(stale.res.status, 409);
    assert.deepEqual(stale.json, { error: 'queue_update_failed' });
  }

  // Promote message 1 while paused -> paused stays true, revision 5, promoted flag persisted.
  const promoted = await request(h, 'PATCH', `/agent/sessions/${sid}/queue`, alice(), {
    revision: 4,
    promote_message_id: mid1,
  });
  assert.equal(promoted.res.status, 200, promoted.res.body);
  assert.equal(promoted.json.paused, true);
  assert.equal(promoted.json.revision, 5);
  assert.equal((await h.env.store.sessions.getMessage('alice', mid1)).promoted, true);

  // Suspended owner: pause stays allowed; resume and promote are refused (403).
  h.env.ownerActive.value = false;
  {
    const resume = await request(h, 'POST', `/agent/sessions/${sid}/queue`, alice(), { revision: 5, paused: false });
    assert.equal(resume.res.status, 403);
    assert.deepEqual(resume.json, { error: 'queue_update_failed' });
    const promote = await request(h, 'POST', `/agent/sessions/${sid}/queue`, alice(), {
      revision: 5,
      promote_message_id: mid2,
    });
    assert.equal(promote.res.status, 403);
    const pauseAgain = await request(h, 'POST', `/agent/sessions/${sid}/queue`, alice(), { revision: 5, paused: true });
    assert.equal(pauseAgain.res.status, 200, pauseAgain.res.body);
    assert.equal(pauseAgain.json.revision, 6);
    assert.equal(pauseAgain.json.paused, true);
    // Revision-only no-op while suspended: no work becomes dispatchable, legacy bump succeeds.
    const noopInactive = await request(h, 'POST', `/agent/sessions/${sid}/queue`, alice(), { revision: 6 });
    assert.equal(noopInactive.res.status, 200, noopInactive.res.body);
    assert.equal(noopInactive.json.revision, 7);
    assert.equal(noopInactive.json.paused, true);
  }
  h.env.ownerActive.value = true;

  // Resume at revision 7 -> revision 8, paused false.
  const resumed = await request(h, 'POST', `/agent/sessions/${sid}/queue`, alice(), { revision: 7, paused: false });
  assert.equal(resumed.res.status, 200, resumed.res.body);
  assert.equal(resumed.json.paused, false);
  assert.equal(resumed.json.revision, 8);

  // Revision-only no-op keeps legacy semantics (bump, paused unchanged).
  const noop = await request(h, 'POST', `/agent/sessions/${sid}/queue`, alice(), { revision: 8 });
  assert.equal(noop.res.status, 200, noop.res.body);
  assert.equal(noop.json.revision, 9);
  assert.equal(noop.json.paused, false);
  // Whitespace-only promote id is treated as absent (legacy TrimSpace check).
  const blankPromote = await request(h, 'POST', `/agent/sessions/${sid}/queue`, alice(), {
    revision: 9,
    promote_message_id: '   ',
  });
  assert.equal(blankPromote.res.status, 200, blankPromote.res.body);
  assert.equal(blankPromote.json.revision, 10);

  // Queue update decode/revision errors.
  const queueErrors: Array<[unknown, number, string]> = [
    [{ revision: 10, paused: 'yes' }, 400, 'invalid_json'],
    ['{', 400, 'invalid_json'],
    [{ revision: 10, expected_revision: 9, paused: true }, 400, 'revision_mismatch'],
    [{ paused: true }, 400, 'revision_required'],
    [{ revision: -1, paused: true }, 400, 'invalid_revision'],
    [{ revision: 10, promote_message_id: 'missing-message' }, 404, 'queue_update_failed'],
    [{ revision: 9, paused: true }, 409, 'queue_update_failed'],
  ];
  for (const [body, status, reason] of queueErrors) {
    const { res, json } = await request(h, 'PATCH', `/agent/sessions/${sid}/queue`, alice(), body);
    assert.equal(res.status, status, JSON.stringify(body));
    assert.deepEqual(json, { error: reason }, JSON.stringify(body));
  }

  // Withdraw message 2 via DELETE (same handler as POST .../withdraw): queue revision bumps and excludes it.
  const withdrawn = await request(h, 'DELETE', `/agent/sessions/${sid}/messages/${mid2}`, alice(), { revision: 10 });
  assert.equal(withdrawn.res.status, 200, JSON.stringify(withdrawn.res));
  assert.deepEqual(Object.keys(withdrawn.json), ['queue']);
  assert.deepEqual(Object.keys(withdrawn.json.queue), ['session_id', 'paused', 'revision', 'items']);
  assert.equal(withdrawn.json.queue.revision, 11);
  assert.equal(withdrawn.json.queue.items.length, 1);
  assert.equal(withdrawn.json.queue.items[0].id, mid1);
  assert.equal((await h.env.store.sessions.getMessage('alice', mid2)).status, 'withdrawn');

  // Withdrawing a non-queued message -> 409; revision checks precede.
  {
    const again = await request(h, 'POST', `/agent/sessions/${sid}/messages/${mid2}/withdraw`, alice(), { revision: 11 });
    assert.equal(again.res.status, 409);
    assert.deepEqual(again.json, { error: 'message_withdraw_failed' });
    const stale = await request(h, 'POST', `/agent/sessions/${sid}/messages/${mid1}/withdraw`, alice(), { revision: 10 });
    assert.equal(stale.res.status, 409);
    const noRev = await request(h, 'POST', `/agent/sessions/${sid}/messages/${mid1}/withdraw`, alice(), {});
    assert.equal(noRev.res.status, 400);
    assert.deepEqual(noRev.json, { error: 'revision_required' });
    const badJson = await request(h, 'POST', `/agent/sessions/${sid}/messages/${mid1}/withdraw`, alice(), '{');
    assert.equal(badJson.res.status, 400);
    assert.deepEqual(badJson.json, { error: 'invalid_json' });
    // Empty message id on the /withdraw suffix route -> legacy not_found outcome.
    const emptyId = await request(h, 'POST', `/agent/sessions/${sid}/messages//withdraw`, alice(), { revision: 11 });
    assert.equal(emptyId.res.status, 404);
    assert.deepEqual(emptyId.json, { error: 'message_withdraw_failed' });
  }

  // Another account sees owner-scoped not_found for every queue operation.
  for (const [method, path, body, reason] of [
    ['GET', `/agent/sessions/${sid}/queue`, undefined, 'queue_read_failed'],
    ['POST', `/agent/sessions/${sid}/queue`, { revision: 11, paused: true }, 'queue_update_failed'],
    ['PATCH', `/agent/sessions/${sid}/messages/${mid1}`, { revision: 11, text: 'hacked' }, 'message_edit_failed'],
    ['POST', `/agent/sessions/${sid}/messages/${mid1}/withdraw`, { revision: 11 }, 'message_withdraw_failed'],
  ] as Array<[string, string, unknown, string]>) {
    const { res, json } = await request(h, method, path, bob(), body);
    assert.equal(res.status, 404, `${method} ${path}`);
    assert.deepEqual(json, { error: reason }, `${method} ${path}`);
  }
  assert.equal((await h.env.store.sessions.getMessage('alice', mid1)).text, 'one edited');
});

test('archive is idempotent; delete soft-deletes then cleans up once evidence resolves; cancel drives the run', async (t) => {
  const h = await createHarness(t);
  const sent = await request(h, 'POST', '/agent/conversations/messages', alice(), {
    scope: { type: 'drama', id: 'work_1' },
    idempotency_key: 'del-k1',
    text: 'delete me',
  });
  const sid: string = sent.json.session_id;
  const mid: string = sent.json.message_id;

  // Archive: exact legacy Session DTO shape (queue_depth 0; deleted rows never archived).
  const archived = await request(h, 'POST', `/agent/sessions/${sid}/archive`, alice());
  assert.equal(archived.res.status, 200, archived.res.body);
  assert.deepEqual(Object.keys(archived.json), [
    'id',
    'scope',
    'definition_id',
    'definition_version',
    'title',
    'status',
    'queue_depth',
    'created_at',
    'updated_at',
    'archived_at',
  ]);
  assert.equal(archived.json.id, sid);
  assert.deepEqual(archived.json.scope, { type: 'drama', id: 'work_1' });
  assert.equal(archived.json.definition_id, 'platform.agent');
  assert.equal(archived.json.definition_version, 1);
  assert.equal(archived.json.title, 'delete me');
  assert.equal(archived.json.status, 'archived');
  assert.equal(archived.json.queue_depth, 0);
  assert.equal(archived.json.created_at, '2026-12-17T12:00:00Z');
  assert.equal(archived.json.updated_at, '2026-12-17T12:00:00Z');
  assert.equal(archived.json.archived_at, '2026-12-17T12:00:00Z');
  const archivedAgain = await request(h, 'POST', `/agent/sessions/${sid}/archive`, alice());
  assert.equal(archivedAgain.res.status, 200);
  assert.deepEqual(archivedAgain.json, archived.json);
  // Cross-owner / unknown archive -> 404.
  for (const [headers, target] of [
    [bob(), sid],
    [alice(), 'missing-session'],
  ] as Array<[Record<string, string>, string]>) {
    const { res, json } = await request(h, 'POST', `/agent/sessions/${target}/archive`, headers);
    assert.equal(res.status, 404);
    assert.deepEqual(json, { error: 'session_archive_failed' });
  }

  // A non-terminal run blocks cleanup; delete writes the marker and reports cleanup_pending.
  await h.env.store.runs.createRun({
    id: 'run_del_1',
    ownerUserId: 'alice',
    sessionId: sid,
    messageId: mid,
    scopeType: 'drama',
    scopeId: 'work_1',
    definitionId: 'platform.agent',
    definitionVersion: 1,
  });
  const deleted1 = await request(h, 'DELETE', `/agent/sessions/${sid}`, alice());
  assert.equal(deleted1.res.status, 200, deleted1.res.body);
  assert.deepEqual(deleted1.json, { session_id: sid, deleted: true, cleanup_pending: true });
  const soft = await h.env.store.sessions.getSession('alice', sid);
  assert.equal(soft.deletedAt, '2026-12-17T12:00:00.000000000Z');
  assert.equal((await h.env.store.runs.getRun('alice', 'run_del_1')).cleanupPending, true);
  // Re-entrant delete while evidence is unresolved is still 200 cleanup_pending:true.
  const deleted2 = await request(h, 'DELETE', `/agent/sessions/${sid}`, alice());
  assert.equal(deleted2.res.status, 200);
  assert.deepEqual(deleted2.json, { session_id: sid, deleted: true, cleanup_pending: true });
  // Another account cannot delete or see it.
  {
    const { res, json } = await request(h, 'DELETE', `/agent/sessions/${sid}`, bob());
    assert.equal(res.status, 404);
    assert.deepEqual(json, { error: 'session_delete_failed' });
  }
  // Runs are still listed for the owner while the soft-deleted session/run evidence exists.
  const listed = await request(h, 'GET', `/agent/sessions/${sid}/runs`, alice());
  assert.equal(listed.res.status, 200, listed.res.body);
  assert.deepEqual(Object.keys(listed.json), ['runs']);
  assert.equal(listed.json.runs.length, 1);
  assert.equal(listed.json.runs[0].id, 'run_del_1');
  assert.equal(listed.json.runs[0].status, 'queued');

  // Owner cancel of the queued run needs no worker generation; terminal transition unblocks cleanup.
  const canceled = await request(h, 'POST', '/agent/runs/run_del_1/cancel', alice(), { reason: 'cleanup now' });
  assert.equal(canceled.res.status, 200, canceled.res.body);
  assert.deepEqual(canceled.json, { run_id: 'run_del_1', status: 'canceled' });
  const run = await h.env.store.runs.getRun('alice', 'run_del_1');
  assert.equal(run.status, 'canceled');
  assert.equal(run.errorCode, 'canceled');
  assert.equal(run.errorMessage, 'cleanup now');

  // Next delete attempt purges the session and its run rows.
  const deleted3 = await request(h, 'DELETE', `/agent/sessions/${sid}`, alice());
  assert.equal(deleted3.res.status, 200, deleted3.res.body);
  assert.deepEqual(deleted3.json, { session_id: sid, deleted: true, cleanup_pending: false });
  await assert.rejects(() => h.env.store.sessions.getSession('alice', sid), (error: any) => error.code === 'not_found');
  await assert.rejects(() => h.env.store.runs.getRun('alice', 'run_del_1'), (error: any) => error.code === 'not_found');
  // Queue GET after purge -> 404; delete after purge -> 404 (legacy GetSession not found).
  {
    const q = await request(h, 'GET', `/agent/sessions/${sid}/queue`, alice());
    assert.equal(q.res.status, 404);
    assert.deepEqual(q.json, { error: 'queue_read_failed' });
    const d = await request(h, 'DELETE', `/agent/sessions/${sid}`, alice());
    assert.equal(d.res.status, 404);
    assert.deepEqual(d.json, { error: 'session_delete_failed' });
    const unknown = await request(h, 'DELETE', '/agent/sessions/no-such-session', alice());
    assert.equal(unknown.res.status, 404);
    assert.deepEqual(unknown.json, { error: 'session_delete_failed' });
  }

  // A session with no runs cleans up immediately on delete.
  const empty = await request(h, 'POST', '/agent/conversations/messages', alice(), {
    scope: { type: 'drama', id: 'work_1' },
    idempotency_key: 'del-k2',
    text: 'empty session',
  });
  const emptySid: string = empty.json.session_id;
  const immediate = await request(h, 'DELETE', `/agent/sessions/${emptySid}`, alice());
  assert.equal(immediate.res.status, 200, immediate.res.body);
  assert.deepEqual(immediate.json, { session_id: emptySid, deleted: true, cleanup_pending: false });
  await assert.rejects(() => h.env.store.sessions.getSession('alice', emptySid), (error: any) => error.code === 'not_found');
});

test('runs: GET run DTO has no events/lease state, list by session, approvals view, owner cancel idempotency', async (t) => {
  const h = await createHarness(t);
  const seed = await seedRunningRun(h.env);
  const runId = seed.runId;
  const sid = seed.sessionId;

  // Events exist but are never embedded in GET run.
  await h.env.store.runs.appendRunEvent(seed.guard, 'alice', runId, 'text_delta', JSON.stringify({ text: 'hi' }));
  await h.env.store.runs.appendRunEvent(seed.guard, 'alice', runId, 'status', JSON.stringify({ status: 'running' }));

  // A bound active run appears as active_run_id + active_run_message_id on the queue; claimed messages stay visible.
  const queueWithRun = await request(h, 'GET', `/agent/sessions/${sid}/queue`, alice());
  assert.equal(queueWithRun.res.status, 200, queueWithRun.res.body);
  assert.deepEqual(Object.keys(queueWithRun.json), ['session_id', 'paused', 'revision', 'active_run_id', 'active_run_message_id', 'items']);
  assert.equal(queueWithRun.json.active_run_id, runId);
  assert.equal(queueWithRun.json.active_run_message_id, queueWithRun.json.items[0].id);
  assert.equal(queueWithRun.json.items.length, 1);
  assert.equal(queueWithRun.json.items[0].status, 'claimed');
  // mode was empty for this message, so omitempty drops it.
  assert.deepEqual(Object.keys(queueWithRun.json.items[0]), ['id', 'session_id', 'text', 'status', 'revision', 'created_at']);

  const got = await request(h, 'GET', `/agent/runs/${runId}`, alice());
  assert.equal(got.res.status, 200, got.res.body);
  assert.deepEqual(Object.keys(got.json), ['run', 'approvals']);
  assert.deepEqual(got.json.approvals, []);
  assert.deepEqual(Object.keys(got.json.run), [
    'id',
    'session_id',
    'message_id',
    'scope',
    'status',
    'latest_seq',
    'event_count',
    'cleanup_pending',
    'created_at',
    'updated_at',
    'started_at',
  ]);
  assert.equal(got.json.run.id, runId);
  assert.equal(got.json.run.session_id, sid);
  assert.deepEqual(got.json.run.scope, { type: 'asset', id: 'asset-1' });
  assert.equal(got.json.run.status, 'running');
  assert.equal(got.json.run.latest_seq, 2);
  assert.equal(got.json.run.event_count, 2);
  assert.equal(got.json.run.cleanup_pending, false);
  assert.equal(got.json.run.created_at, '2026-12-17T12:00:00Z');
  assert.equal(got.json.run.started_at, '2026-12-17T12:00:00Z');
  for (const leaked of ['events', 'control', 'control_task_id', 'lease_id', 'fence', 'epoch', 'confirmed_seq', 'write_expires_at', 'definition_id']) {
    assert.equal(leaked in got.json.run, false, `run DTO leaked ${leaked}`);
  }
  assert.equal('events' in got.json, false);

  // Session runs list (newest first, RunPage with no next_cursor).
  const listed = await request(h, 'GET', `/agent/sessions/${sid}/runs`, alice());
  assert.equal(listed.res.status, 200, listed.res.body);
  assert.deepEqual(Object.keys(listed.json), ['runs']);
  assert.equal(listed.json.runs.length, 1);
  assert.equal(listed.json.runs[0].id, runId);

  // Owner isolation and unknown ids.
  for (const [method, path, reason] of [
    ['GET', `/agent/runs/${runId}`, 'run_not_found'],
    ['POST', `/agent/runs/${runId}/cancel`, 'cancel_failed'],
    ['GET', `/agent/sessions/${sid}/runs`, 'session_not_found'],
  ] as Array<[string, string, string]>) {
    const { res, json } = await request(h, method, path, bob(), method === 'POST' ? '{}' : undefined);
    assert.equal(res.status, 404, `${method} ${path}`);
    assert.deepEqual(json, { error: reason }, `${method} ${path}`);
  }
  {
    const { res, json } = await request(h, 'GET', '/agent/sessions/no-such-session/runs', alice());
    assert.equal(res.status, 404);
    assert.deepEqual(json, { error: 'session_not_found' });
  }
  {
    const { res, json } = await request(h, 'GET', '/agent/runs/no-such-run', alice());
    assert.equal(res.status, 404);
    assert.deepEqual(json, { error: 'run_not_found' });
  }
  {
    const { res, json } = await request(h, 'POST', '/agent/runs/no-such-run/cancel', alice(), {});
    assert.equal(res.status, 404);
    assert.deepEqual(json, { error: 'cancel_failed' });
  }

  // Pending approval appears as the legacy credential-free ApprovalView only.
  const created = await h.env.store.approvals.createApproval(seed.guard, {
    id: 'appr_run_view',
    ownerUserId: 'alice',
    runId,
    operationId: 'call_view',
    targetKind: 'asset',
    targetId: 'asset-1',
    definitionId: 'platform.agent',
    definitionVersion: 1,
    toolName: 'critique.report.read',
    toolVersion: 1,
    callDigest: 'sha256:call-view',
    bindingDigest: 'sha256:bind-view',
    summary: 'Read the report?',
    expiresAt: new Date(h.env.clock.value.getTime() + 600_000),
  });
  assert.equal(created.status, 'pending');
  const withApproval = await request(h, 'GET', `/agent/runs/${runId}`, alice());
  assert.equal(withApproval.res.status, 200);
  assert.equal(withApproval.json.approvals.length, 1);
  const view = withApproval.json.approvals[0];
  assert.deepEqual(Object.keys(view), ['id', 'run_id', 'tool_name', 'call_id', 'status', 'summary', 'requested_at']);
  assert.equal(view.id, 'appr_run_view');
  assert.equal(view.run_id, runId);
  assert.equal(view.tool_name, 'critique.report.read');
  assert.equal(view.call_id, 'call_view');
  assert.equal(view.status, 'pending');
  assert.equal(view.summary, 'Read the report?');
  assert.equal(view.requested_at, '2026-12-17T12:00:00Z');
  assert.equal('decided_at' in view, false);
  for (const forbidden of ['credential', 'hasCredential', 'binding_digest', 'bindingDigest', 'definition_id', 'target_kind', 'consumed_at']) {
    assert.equal(forbidden in view, false, `approval view leaked ${forbidden}`);
  }

  // Cancel: owner-authority terminal transition with exact legacy {run_id, status}.
  const canceled = await request(h, 'POST', `/agent/runs/${runId}/cancel`, alice(), { reason: 'user stop' });
  assert.equal(canceled.res.status, 200, canceled.res.body);
  assert.deepEqual(Object.keys(canceled.json), ['run_id', 'status']);
  assert.deepEqual(canceled.json, { run_id: runId, status: 'canceled' });
  const afterCancel = await h.env.store.runs.getRun('alice', runId);
  assert.equal(afterCancel.status, 'canceled');
  assert.equal(afterCancel.errorCode, 'canceled');
  assert.equal(afterCancel.errorMessage, 'user stop');
  assert.equal(afterCancel.completedAt, '2026-12-17T12:00:00.000000000Z');
  assert.equal(afterCancel.latestSeq, 3);
  assert.equal(afterCancel.eventCount, 3);
  // Queue active run released and the claimed message completed.
  assert.equal((await h.env.store.sessions.getQueue('alice', sid)).queue.activeRunId, '');
  assert.equal((await h.env.store.sessions.getMessage('alice', seed.messageId)).status, 'completed');
  const events = await h.env.store.runs.listRunEventsAfter('alice', runId, 0, 100);
  assert.equal(events.filter((event) => event.kind === 'terminal').length, 1);
  assert.equal(events[events.length - 1]!.kind, 'terminal');

  // GET run after cancel exposes the classified error; second cancel is idempotent with no new terminal event.
  const gotAfter = await request(h, 'GET', `/agent/runs/${runId}`, alice());
  assert.equal(gotAfter.res.status, 200);
  assert.deepEqual(gotAfter.json.run.error, { code: 'canceled', message: 'user stop', retryable: false });
  assert.equal(gotAfter.json.run.status, 'canceled');
  assert.equal(gotAfter.json.run.completed_at, '2026-12-17T12:00:00Z');
  assert.deepEqual(Object.keys(gotAfter.json.run.error), ['code', 'message', 'retryable']);
  const canceledAgain = await request(h, 'POST', `/agent/runs/${runId}/cancel`, alice(), { reason: 'again' });
  assert.equal(canceledAgain.res.status, 200);
  assert.deepEqual(canceledAgain.json, { run_id: runId, status: 'canceled' });
  assert.equal((await h.env.store.runs.getRun('alice', runId)).latestSeq, 3);
  assert.equal((await h.env.store.runs.listRunEventsAfter('alice', runId, 0, 100)).filter((e) => e.kind === 'terminal').length, 1);

  // Legacy tolerant cancel body: invalid JSON / blank reason default to "canceled by user"; queued run without guard cancels.
  await h.env.store.runs.createRun({
    id: 'run_q_cancel',
    ownerUserId: 'alice',
    sessionId: sid,
    scopeType: 'asset',
    scopeId: 'asset-1',
    definitionId: 'platform.agent',
    definitionVersion: 1,
  });
  const tolerant = await request(h, 'POST', '/agent/runs/run_q_cancel/cancel', alice(), 'not json at all');
  assert.equal(tolerant.res.status, 200, tolerant.res.body);
  assert.deepEqual(tolerant.json, { run_id: 'run_q_cancel', status: 'canceled' });
  assert.equal((await h.env.store.runs.getRun('alice', 'run_q_cancel')).errorMessage, 'canceled by user');

  // Non-default run fields (model/skill_ids/budget_microcredits) are included in the legacy DTO order;
  // a queued run has no started_at/completed_at and no error object.
  const richSend = await h.env.store.sessions.sendFirst({
    ownerUserId: 'alice',
    idempotencyKey: 'runs-rich-k',
    fingerprint: 'runs-rich-fp',
    text: 'rich run',
    scopeType: 'drama',
    scopeId: 'work_rich',
    definitionId: 'platform.agent',
    definitionVersion: 1,
    modelId: 'agent-text',
    skillIdsJson: '["skill-a","skill-b"]',
    budgetMicrocredits: 700,
  });
  await h.env.store.sessions.claimQueuedMessage('alice', richSend.sessionId, richSend.messageId, richSend.revision);
  await h.env.store.runs.startRunForMessage({
    ownerUserId: 'alice',
    sessionId: richSend.sessionId,
    messageId: richSend.messageId,
    runId: 'run_rich',
  });
  const rich = await request(h, 'GET', '/agent/runs/run_rich', alice());
  assert.equal(rich.res.status, 200, rich.res.body);
  assert.deepEqual(Object.keys(rich.json.run), [
    'id',
    'session_id',
    'message_id',
    'scope',
    'status',
    'model',
    'skill_ids',
    'budget_microcredits',
    'latest_seq',
    'event_count',
    'cleanup_pending',
    'created_at',
    'updated_at',
  ]);
  assert.deepEqual(rich.json.run.scope, { type: 'drama', id: 'work_rich' });
  assert.equal(rich.json.run.status, 'queued');
  assert.equal(rich.json.run.model, 'agent-text');
  assert.deepEqual(rich.json.run.skill_ids, ['skill-a', 'skill-b']);
  assert.equal(rich.json.run.budget_microcredits, 700);
  assert.equal('started_at' in rich.json.run, false);
  assert.equal('completed_at' in rich.json.run, false);
  assert.equal('error' in rich.json.run, false);
  assert.deepEqual(rich.json.approvals, []);

  // Owner cancel is management authority, not a worker-generation write: a run whose
  // worker lease/write generation has expired (dead worker) is still cancellable via HTTP.
  const dead = await seedRunningRun(h.env, 'alice', { ttlMs: 120_000 });
  h.env.clock.advance(120_000);
  assert.equal(await h.env.store.leases.currentGuard('alice', dead.runId), null);
  const deadCancel = await request(h, 'POST', `/agent/runs/${dead.runId}/cancel`, alice(), '{}');
  assert.equal(deadCancel.res.status, 200, deadCancel.res.body);
  assert.deepEqual(deadCancel.json, { run_id: dead.runId, status: 'canceled' });
  assert.equal((await h.env.store.runs.getRun('alice', dead.runId)).status, 'canceled');
});

test('approvals: decide idempotency, opaque credential storage, expiry, deny clears credential, owner isolation', async (t) => {
  const h = await createHarness(t);
  const seed = await seedRunningRun(h.env);
  const runId = seed.runId;
  const expiresAt = new Date(h.env.clock.value.getTime() + 600_000);

  const makeApproval = async (id: string, operationId: string, expiry: Date = expiresAt): Promise<void> => {
    await h.env.store.approvals.createApproval(seed.guard, {
      id,
      ownerUserId: 'alice',
      runId,
      operationId,
      targetKind: 'asset',
      targetId: 'asset-1',
      definitionId: 'platform.agent',
      definitionVersion: 1,
      toolName: 'critique.review.start',
      toolVersion: 1,
      callDigest: `sha256:${operationId}`,
      bindingDigest: `sha256:bind-${operationId}`,
      summary: `Approve ${operationId}?`,
      expiresAt: expiry,
    });
  };

  await makeApproval('appr_1', 'call_1');

  // Internal introspection: direct binding object, exactly the B04 fields, never credential/binding_digest.
  const binding = await request(h, 'GET', '/internal/agent/approvals/appr_1', alice());
  assert.equal(binding.res.status, 200, binding.res.body);
  assert.deepEqual(Object.keys(binding.json), [
    'id',
    'owner_user_id',
    'run_id',
    'operation_id',
    'target',
    'definition_id',
    'definition_version',
    'tool_name',
    'tool_version',
    'call_digest',
    'status',
    'expires_at',
    'summary',
  ]);
  assert.deepEqual(binding.json.target, { type: 'asset', id: 'asset-1' });
  assert.equal(binding.json.id, 'appr_1');
  assert.equal(binding.json.owner_user_id, 'alice');
  assert.equal(binding.json.run_id, runId);
  assert.equal(binding.json.operation_id, 'call_1');
  assert.equal(binding.json.definition_id, 'platform.agent');
  assert.equal(binding.json.definition_version, 1);
  assert.equal(binding.json.tool_name, 'critique.review.start');
  assert.equal(binding.json.tool_version, 1);
  assert.equal(binding.json.call_digest, 'sha256:call_1');
  assert.equal(binding.json.status, 'pending');
  assert.equal(binding.json.expires_at, '2026-12-17T12:10:00Z');
  assert.equal(binding.json.summary, 'Approve call_1?');
  for (const forbidden of ['credential', 'hasCredential', 'credential_expires_at', 'binding_digest', 'bindingDigest']) {
    assert.equal(forbidden in binding.json, false, `binding leaked ${forbidden}`);
    assert.equal(binding.res.body.includes(forbidden), false, `binding body leaked ${forbidden}`);
  }
  // Cross-owner and unknown approvals are indistinguishable 404 not_found (B02 envelope).
  for (const [headers, id] of [
    [bob(), 'appr_1'],
    [alice(), 'no-such-approval'],
  ] as Array<[Record<string, string>, string]>) {
    const { res, json } = await request(h, 'GET', `/internal/agent/approvals/${id}`, headers);
    assert.equal(res.status, 404);
    assert.deepEqual(json, { error: { code: 'not_found', message: 'approval not found', retryable: false } });
  }
  {
    const { res, json } = await request(h, 'GET', '/internal/agent/approvals/appr_1/extra', alice());
    assert.equal(res.status, 404);
    assert.equal(json.error.code, 'not_found');
    const post = await request(h, 'POST', '/internal/agent/approvals/appr_1', alice(), '{}');
    assert.equal(post.res.status, 405);
    assert.deepEqual(post.json, { error: 'method_not_allowed' });
    const other = await request(h, 'GET', '/internal/agent/other', alice());
    assert.equal(other.res.status, 404);
    assert.equal(other.json.error.code, 'not_found');
  }

  // Decide validation: legacy invalid_json / invalid_decision and decode types.
  const decideErrors: Array<[string, Record<string, string>, unknown, number, string]> = [
    ['invalid JSON', alice(), '{', 400, 'invalid_json'],
    ['missing both', alice(), '{}', 400, 'invalid_decision'],
    ['bad decision', alice(), { decision: 'maybe', idempotency_key: 'k' }, 400, 'invalid_decision'],
    ['missing key', alice(), { decision: 'approve' }, 400, 'invalid_decision'],
    ['blank key', alice(), { decision: 'approve', idempotency_key: '   ' }, 400, 'invalid_decision'],
    ['wrong decision type', alice(), { decision: 1, idempotency_key: 'k' }, 400, 'invalid_json'],
    ['wrong key type', alice(), { decision: 'approve', idempotency_key: 5 }, 400, 'invalid_json'],
  ];
  for (const [label, headers, body, status, reason] of decideErrors) {
    const { res, json } = await request(h, 'POST', '/agent/approvals/appr_1/decide', headers, body);
    assert.equal(res.status, status, label);
    assert.deepEqual(json, { error: reason }, label);
  }
  // Cross-owner decide -> 404; unknown approval -> 404.
  {
    const cross = await request(h, 'POST', '/agent/approvals/appr_1/decide', bob(), {
      decision: 'approve',
      idempotency_key: 'bob-decide',
    });
    assert.equal(cross.res.status, 404);
    assert.deepEqual(cross.json, { error: 'approval_decision_failed' });
    const missing = await request(h, 'POST', '/agent/approvals/no-such/decide', alice(), {
      decision: 'approve',
      idempotency_key: 'missing-decide',
    });
    assert.equal(missing.res.status, 404);
    assert.deepEqual(missing.json, { error: 'approval_decision_failed' });
  }

  // Approve with the gateway credential: response is the legacy ApprovalView; credential is stored internally only.
  const CREDENTIAL_1 = 'sealed-approval-credential-1.opaque';
  const approved = await request(
    h,
    'POST',
    '/agent/approvals/appr_1/decide',
    alice({ credential: CREDENTIAL_1 }),
    { decision: 'approve', idempotency_key: 'decide-k1' },
  );
  assert.equal(approved.res.status, 200, approved.res.body);
  assert.deepEqual(Object.keys(approved.json), [
    'id',
    'run_id',
    'tool_name',
    'call_id',
    'status',
    'summary',
    'requested_at',
    'decided_at',
  ]);
  assert.equal(approved.json.id, 'appr_1');
  assert.equal(approved.json.run_id, runId);
  assert.equal(approved.json.tool_name, 'critique.review.start');
  assert.equal(approved.json.call_id, 'call_1');
  assert.equal(approved.json.status, 'approved');
  assert.equal(approved.json.summary, 'Approve call_1?');
  assert.equal(approved.json.requested_at, '2026-12-17T12:00:00Z');
  assert.equal(approved.json.decided_at, '2026-12-17T12:00:00Z');
  assert.equal(approved.res.body.includes(CREDENTIAL_1), false);
  assert.equal(approved.res.body.includes('credential'), false);
  const stored = await h.env.store.approvals.getApprovalWithCredential('alice', 'appr_1');
  assert.equal(stored.status, 'approved');
  assert.equal(stored.credential, CREDENTIAL_1);
  assert.equal(stored.credentialExpiresAt, '2026-12-17T12:10:00.000000000Z');
  assert.equal(stored.decidedBy, 'alice');
  assert.equal(stored.decidedAt, '2026-12-17T12:00:00.000000000Z');
  const safeView = await h.env.store.approvals.getApproval('alice', 'appr_1');
  assert.equal(safeView.hasCredential, true);
  assert.equal('credential' in safeView, false);
  // Run view reflects the decided approval without credential fields.
  {
    const runView = await request(h, 'GET', `/agent/runs/${runId}`, alice());
    assert.equal(runView.json.approvals[0].status, 'approved');
    assert.equal(runView.json.approvals[0].decided_at, '2026-12-17T12:00:00Z');
    assert.equal(runView.res.body.includes(CREDENTIAL_1), false);
    const bindingAfter = await request(h, 'GET', '/internal/agent/approvals/appr_1', alice());
    assert.equal(bindingAfter.json.status, 'approved');
    assert.equal(bindingAfter.res.body.includes(CREDENTIAL_1), false);
  }
  // Internal replay: same key + same decision (gateway attaches no credential to an already-decided approval).
  {
    const replay = await request(h, 'POST', '/agent/approvals/appr_1/decide', alice(), {
      decision: 'approve',
      idempotency_key: 'decide-k1',
    });
    assert.equal(replay.res.status, 200, replay.res.body);
    assert.equal(replay.json.status, 'approved');
    assert.equal(replay.json.decided_at, '2026-12-17T12:00:00Z');
    assert.equal(replay.res.body.includes(CREDENTIAL_1), false);
    const still = await h.env.store.approvals.getApprovalWithCredential('alice', 'appr_1');
    assert.equal(still.credential, CREDENTIAL_1);
    assert.equal(still.decidedAt, '2026-12-17T12:00:00.000000000Z');
  }
  // Same key + different decision -> 409 idempotency conflict.
  {
    const conflict = await request(h, 'POST', '/agent/approvals/appr_1/decide', alice(), {
      decision: 'deny',
      idempotency_key: 'decide-k1',
    });
    assert.equal(conflict.res.status, 409);
    assert.deepEqual(conflict.json, { error: 'approval_decision_failed' });
  }
  // Same decision + different key -> idempotent replay; different decision -> conflict.
  {
    const sameDecision = await request(h, 'POST', '/agent/approvals/appr_1/decide', alice(), {
      decision: 'approve',
      idempotency_key: 'decide-k2',
    });
    assert.equal(sameDecision.res.status, 200);
    assert.equal(sameDecision.json.status, 'approved');
    const opposite = await request(h, 'POST', '/agent/approvals/appr_1/decide', alice(), {
      decision: 'deny',
      idempotency_key: 'decide-k3',
    });
    assert.equal(opposite.res.status, 409);
    assert.deepEqual(opposite.json, { error: 'approval_decision_failed' });
  }

  // Deny: Idempotency-Key header fallback; a credential header on deny is ignored/cleared, never stored/returned.
  await makeApproval('appr_2', 'call_2');
  {
    const denied = await request(
      h,
      'POST',
      '/agent/approvals/appr_2/decide',
      { ...alice({ credential: 'must-not-be-stored-on-deny' }), 'Idempotency-Key': 'deny-key-1' },
      { decision: 'deny' },
    );
    assert.equal(denied.res.status, 200, denied.res.body);
    assert.equal(denied.json.status, 'denied');
    assert.equal(denied.json.decided_at, '2026-12-17T12:00:00Z');
    assert.equal(denied.res.body.includes('credential'), false);
    const storedDenied = await h.env.store.approvals.getApprovalWithCredential('alice', 'appr_2');
    assert.equal(storedDenied.credential, '');
    assert.equal(storedDenied.credentialExpiresAt, null);
    assert.equal(storedDenied.status, 'denied');
    // Replaying deny with a different key is idempotent; approve on a denied row conflicts.
    const replayDeny = await request(h, 'POST', '/agent/approvals/appr_2/decide', alice(), {
      decision: 'deny',
      idempotency_key: 'deny-key-2',
    });
    assert.equal(replayDeny.res.status, 200);
    assert.equal(replayDeny.json.status, 'denied');
    const tryApprove = await request(h, 'POST', '/agent/approvals/appr_2/decide', alice(), {
      decision: 'approve',
      idempotency_key: 'deny-key-3',
    });
    assert.equal(tryApprove.res.status, 409);
    assert.deepEqual(tryApprove.json, { error: 'approval_decision_failed' });
  }

  // Expired pending approval: marked expired and refused with 409 approval_decision_failed.
  await makeApproval('appr_expired', 'call_expired', new Date(h.env.clock.value.getTime() - 1000));
  {
    const expired = await request(
      h,
      'POST',
      '/agent/approvals/appr_expired/decide',
      alice({ credential: 'cred-expired' }),
      { decision: 'approve', idempotency_key: 'expired-k' },
    );
    assert.equal(expired.res.status, 409);
    assert.deepEqual(expired.json, { error: 'approval_decision_failed' });
    const row = await h.env.store.approvals.getApprovalWithCredential('alice', 'appr_expired');
    assert.equal(row.status, 'expired');
    assert.equal(row.credential, '');
  }

  // Approve without a credential: decision is recorded (gateway decides eligibility) but fails closed at checkApproval.
  await makeApproval('appr_nocred', 'call_nocred');
  {
    const noCred = await request(h, 'POST', '/agent/approvals/appr_nocred/decide', alice(), {
      decision: 'approve',
      idempotency_key: 'nocred-k',
    });
    assert.equal(noCred.res.status, 200, noCred.res.body);
    assert.equal(noCred.json.status, 'approved');
    const row = await h.env.store.approvals.getApprovalWithCredential('alice', 'appr_nocred');
    assert.equal(row.credential, '');
    assert.equal((await h.env.store.approvals.getApprovalView('alice', 'appr_nocred')).hasCredential, false);
    await assert.rejects(
      () => h.env.store.approvals.checkApproval('alice', 'appr_nocred', 'sha256:bind-call_nocred'),
      (error: any) => error.code === 'approval_invalid',
    );
  }
});

test('approvals: a new decision needs a live generation; pure replays need none; a re-claimed run can decide again', async (t) => {
  const h = await createHarness(t);
  const seed = await seedRunningRun(h.env, 'alice', { ttlMs: 120_000 });
  const runId = seed.runId;
  const expiresAt = new Date(h.env.clock.value.getTime() + 600_000);
  const create = async (id: string, operationId: string): Promise<void> => {
    await h.env.store.approvals.createApproval(seed.guard, {
      id,
      ownerUserId: 'alice',
      runId,
      operationId,
      targetKind: 'asset',
      targetId: 'asset-1',
      definitionId: 'platform.agent',
      definitionVersion: 1,
      toolName: 'critique.review.start',
      toolVersion: 1,
      callDigest: `sha256:${operationId}`,
      bindingDigest: `sha256:bind-${operationId}`,
      summary: `Approve ${operationId}?`,
      expiresAt,
    });
  };
  await create('appr_lost', 'call_lost');
  await create('appr_replay', 'call_replay');

  // While the worker generation is live, both decide normally.
  const first = await request(
    h,
    'POST',
    '/agent/approvals/appr_replay/decide',
    alice({ credential: 'credential-replay' }),
    { decision: 'approve', idempotency_key: 'replay-k' },
  );
  assert.equal(first.res.status, 200, first.res.body);
  assert.equal(first.json.status, 'approved');

  // Advance past write_expires_at (Task expiry 120s - skew 5s = 115s): no live generation remains.
  h.env.clock.advance(116_000);
  assert.equal(await h.env.store.leases.currentGuard('alice', runId), null);

  // A new approve/deny decision is refused (409) and writes nothing until a worker re-registers.
  {
    const approve = await request(
      h,
      'POST',
      '/agent/approvals/appr_lost/decide',
      alice({ credential: 'credential-lost' }),
      { decision: 'approve', idempotency_key: 'lost-approve-k' },
    );
    assert.equal(approve.res.status, 409, approve.res.body);
    assert.deepEqual(approve.json, { error: 'approval_decision_failed' });
    const deny = await request(h, 'POST', '/agent/approvals/appr_lost/decide', alice(), {
      decision: 'deny',
      idempotency_key: 'lost-deny-k',
    });
    assert.equal(deny.res.status, 409);
    const pending = await h.env.store.approvals.getApprovalWithCredential('alice', 'appr_lost');
    assert.equal(pending.status, 'pending');
    assert.equal(pending.credential, '');
    assert.equal(pending.decidedAt, null);
  }
  // Replaying the already-recorded decision succeeds without a live generation and keeps the stored credential.
  {
    const replay = await request(h, 'POST', '/agent/approvals/appr_replay/decide', alice(), {
      decision: 'approve',
      idempotency_key: 'replay-k',
    });
    assert.equal(replay.res.status, 200, replay.res.body);
    assert.equal(replay.json.status, 'approved');
    assert.equal(replay.res.body.includes('credential'), false);
    const row = await h.env.store.approvals.getApprovalWithCredential('alice', 'appr_replay');
    assert.equal(row.credential, 'credential-replay');
    assert.equal(row.decidedAt, '2026-12-17T12:00:00.000000000Z');
  }

  // A worker re-claims/re-registers the run (new monotonic epoch); decisions are accepted again.
  const reg = await h.env.store.leases.registerControlClaim({
    ownerUserId: 'alice',
    runId,
    taskId: seed.taskId,
    leaseId: seed.leaseId,
    fence: seed.guard.fence + 1,
    workerId: seed.guard.workerId,
    expiresAt: new Date(h.env.clock.value.getTime() + 120_000),
  });
  assert.equal(reg.epoch, 2);
  {
    const recovered = await request(
      h,
      'POST',
      '/agent/approvals/appr_lost/decide',
      alice({ credential: 'credential-after-reclaim' }),
      { decision: 'approve', idempotency_key: 'reclaimed-k' },
    );
    assert.equal(recovered.res.status, 200, recovered.res.body);
    assert.equal(recovered.json.status, 'approved');
    assert.equal(recovered.res.body.includes('credential'), false);
    const row = await h.env.store.approvals.getApprovalWithCredential('alice', 'appr_lost');
    assert.equal(row.credential, 'credential-after-reclaim');
    assert.equal(row.credentialExpiresAt, '2026-12-17T12:10:00.000000000Z');
  }
});

test('createManagementHandler fails closed on missing configuration before serving', async () => {
  const env = await createTestEnv();
  try {
    assert.throws(() => createManagementHandler({ store: undefined as any, config: { delegationKey: 'k' } }), /store/);
    assert.throws(() => createManagementHandler({ store: env.store, config: undefined as any }), /config/);
    for (const key of ['', '   ', new Uint8Array(0)]) {
      assert.throws(
        () => createManagementHandler({ store: env.store, config: { delegationKey: key as any } }),
        /delegationKey/,
      );
    }
    for (const skew of [-1, Number.NaN, Number.POSITIVE_INFINITY]) {
      assert.throws(
        () => createManagementHandler({ store: env.store, config: { delegationKey: 'k', clockSkewMs: skew } }),
        /clockSkewMs/,
      );
    }
    assert.throws(
      () => createManagementHandler({ store: env.store, config: { delegationKey: 'k', ssePollIntervalMs: 0 } }),
      /ssePollIntervalMs/,
    );
    assert.throws(
      () => createManagementHandler({ store: env.store, config: { delegationKey: 'k', sseBatchLimit: 0 } }),
      /sseBatchLimit/,
    );
    for (const bad of [0, -5, Number.NaN, Number.POSITIVE_INFINITY]) {
      assert.throws(
        () => createManagementHandler({ store: env.store, config: { delegationKey: 'k', sessionEventsHeartbeatMs: bad } }),
        /sessionEventsHeartbeatMs/,
      );
      assert.throws(
        () =>
          createManagementHandler({ store: env.store, config: { delegationKey: 'k', sessionEventsFallbackPollMs: bad } }),
        /sessionEventsFallbackPollMs/,
      );
    }
    assert.throws(
      () => createManagementHandler({ store: env.store, config: { delegationKey: 'k', defaultDefinitionId: ' ' } }),
      /defaultDefinitionId/,
    );
    assert.throws(
      () => createManagementHandler({ store: env.store, config: { delegationKey: 'k', defaultDefinitionVersion: 0 } }),
      /defaultDefinitionVersion/,
    );
    // A store missing required facades is refused.
    assert.throws(
      () => createManagementHandler({ store: { sessions: {} } as any, config: { delegationKey: 'k' } }),
      /store\./,
    );
  } finally {
    await env.close();
  }
});

test('readManagementConfigFromEnv reads the frozen Node env names, defaults skew to 5000 and never echoes the key', () => {
  const cfg = readManagementConfigFromEnv(
    { BASHART_AGENT_DELEGATION_KEY: 'env-key-value', BASHART_AGENT_CLOCK_SKEW_MS: '250' },
    { now: () => TEST_NOW, ssePollIntervalMs: 15, defaultDefinitionVersion: 2 },
  );
  assert.equal(cfg.delegationKey, 'env-key-value');
  assert.equal(cfg.clockSkewMs, 250);
  assert.equal(cfg.ssePollIntervalMs, 15);
  assert.equal(cfg.defaultDefinitionVersion, 2);
  assert.equal(cfg.now?.(), TEST_NOW);

  const defaults = readManagementConfigFromEnv({ BASHART_AGENT_DELEGATION_KEY: 'env-key-value' });
  assert.equal(defaults.clockSkewMs, 5000);
  const zero = readManagementConfigFromEnv({ BASHART_AGENT_DELEGATION_KEY: 'k', BASHART_AGENT_CLOCK_SKEW_MS: '0' });
  assert.equal(zero.clockSkewMs, 0);

  assert.throws(() => readManagementConfigFromEnv({}), /BASHART_AGENT_DELEGATION_KEY/);
  assert.throws(() => readManagementConfigFromEnv({ BASHART_AGENT_DELEGATION_KEY: '   ' }), /BASHART_AGENT_DELEGATION_KEY/);
  for (const bad of ['-1', '5.5', 'abc', '1e3', '']) {
    if (bad === '') continue; // empty means default
    assert.throws(
      () => readManagementConfigFromEnv({ BASHART_AGENT_DELEGATION_KEY: 'k', BASHART_AGENT_CLOCK_SKEW_MS: bad }),
      /BASHART_AGENT_CLOCK_SKEW_MS/,
    );
  }
  // Error text never contains the secret key value.
  try {
    readManagementConfigFromEnv({ BASHART_AGENT_DELEGATION_KEY: 'secret-key-value', BASHART_AGENT_CLOCK_SKEW_MS: 'bad' });
    assert.fail('expected configuration error');
  } catch (error) {
    assert.equal(String(error).includes('secret-key-value'), false);
  }
  // Invalid overrides fail during env parsing (handler creation would otherwise defer it).
  assert.throws(
    () => readManagementConfigFromEnv({ BASHART_AGENT_DELEGATION_KEY: 'k' }, { ssePollIntervalMs: 0 }),
    /ssePollIntervalMs/,
  );
});

test('Sessions.List/Get/History/Rename: scope filter, cursor pages, owner isolation and validation', async (t) => {
  const h = await createHarness(t);

  async function seedSession(owner: string, key: string, text: string, scopeType: string, scopeId: string, at: string) {
    h.env.clock.set(new Date(at));
    const out = await h.env.store.sessions.sendFirst({
      ownerUserId: owner,
      idempotencyKey: key,
      fingerprint: `fp-${key}`,
      text,
      scopeType,
      scopeId,
      definitionId: 'platform.agent',
      definitionVersion: 1,
    });
    return out.sessionId;
  }

  const s1 = await seedSession('alice', 'sessions-list-a', 'first session', 'asset', 'asset-1', '2026-12-17T12:01:00Z');
  const s2 = await seedSession('alice', 'sessions-list-b', 'second session', 'asset', 'asset-1', '2026-12-17T12:02:00Z');
  const s3 = await seedSession('alice', 'sessions-list-c', 'drama session', 'drama', 'drama-1', '2026-12-17T12:03:00Z');
  const bobSession = await seedSession('bob', 'sessions-list-bob', 'bob session', 'asset', 'asset-1', '2026-12-17T12:03:30Z');

  // List is owner-scoped. The scope filter narrows to one scope and the
  // newest-updated-first keyset cursor advances without dropping later rows.
  {
    const first = await request(
      h,
      'GET',
      '/agent/sessions?scope_type=asset&scope_id=asset-1&limit=1',
      alice(),
    );
    assert.equal(first.res.status, 200, first.res.body);
    assert.equal(first.json.sessions.length, 1);
    assert.equal(first.json.sessions[0].id, s2);
    assert.equal(first.json.sessions[0].title, 'second session');
    assert.deepEqual(first.json.sessions[0].scope, { type: 'asset', id: 'asset-1' });
    assert.equal(first.json.sessions[0].user_id, undefined);
    assert.equal(first.json.sessions[0].delegation, undefined);
    assert.equal(typeof first.json.next_cursor, 'string');

    const second = await request(
      h,
      'GET',
      `/agent/sessions?scope_type=asset&scope_id=asset-1&limit=1&cursor=${encodeURIComponent(first.json.next_cursor)}`,
      alice(),
    );
    assert.equal(second.res.status, 200, second.res.body);
    assert.deepEqual(
      second.json.sessions.map((session: any) => session.id),
      [s1],
    );
    assert.equal(second.json.next_cursor, undefined);

    const all = await request(h, 'GET', '/agent/sessions?limit=10', alice());
    assert.equal(all.res.status, 200, all.res.body);
    assert.deepEqual(
      all.json.sessions.map((session: any) => session.id),
      [s3, s2, s1],
    );

    const bobAll = await request(h, 'GET', '/agent/sessions?limit=10', bob());
    assert.equal(bobAll.res.status, 200, bobAll.res.body);
    assert.deepEqual(
      bobAll.json.sessions.map((session: any) => session.id),
      [bobSession],
    );
    assert.equal(bobAll.res.body.includes('alice'), false);

    for (const query of ['limit=0', 'limit=-1', 'limit=abc', 'limit=1.5']) {
      const bad = await request(h, 'GET', `/agent/sessions?${query}`, alice());
      assert.equal(bad.res.status, 400, query);
      assert.deepEqual(bad.json, { error: 'invalid_limit' }, query);
    }
    const badCursor = await request(h, 'GET', '/agent/sessions?cursor=not-a-cursor', alice());
    assert.equal(badCursor.res.status, 400);
    assert.deepEqual(badCursor.json, { error: 'invalid_cursor' });
  }

  // Get returns one owner-scoped session; a foreign owner sees the same 404
  // as a missing id (no existence oracle).
  {
    const own = await request(h, 'GET', `/agent/sessions/${s2}`, alice());
    assert.equal(own.res.status, 200, own.res.body);
    assert.equal(own.json.id, s2);
    assert.equal(own.json.status, 'active');

    for (const [path, headers] of [
      [`/agent/sessions/${s2}`, bob()],
      ['/agent/sessions/missing-session', alice()],
      [`/agent/sessions/${bobSession}`, alice()],
    ] as Array<[string, Record<string, string>]>) {
      const res = await request(h, 'GET', path, headers);
      assert.equal(res.res.status, 404, path);
      assert.deepEqual(res.json, { error: 'session_not_found' }, path);
    }
  }

  // History is a cursor page of the session's runs; foreign owners get the
  // same session_not_found and malformed cursors are rejected before reading.
  h.env.clock.set(new Date('2026-12-17T12:05:00Z'));
  await h.env.store.runs.createRun({
    id: 'run_history_a',
    ownerUserId: 'alice',
    sessionId: s1,
    scopeType: 'asset',
    scopeId: 'asset-1',
    definitionId: 'platform.agent',
    definitionVersion: 1,
  });
  h.env.clock.set(new Date('2026-12-17T12:06:00Z'));
  await h.env.store.runs.createRun({
    id: 'run_history_b',
    ownerUserId: 'alice',
    sessionId: s1,
    scopeType: 'asset',
    scopeId: 'asset-1',
    definitionId: 'platform.agent',
    definitionVersion: 1,
  });

  {
    const first = await request(h, 'GET', `/agent/sessions/${s1}/history?limit=1`, alice());
    assert.equal(first.res.status, 200, first.res.body);
    assert.equal(first.json.runs.length, 1);
    assert.equal(first.json.runs[0].id, 'run_history_b');
    assert.equal(first.json.runs[0].session_id, s1);
    assert.equal(typeof first.json.next_cursor, 'string');

    const second = await request(
      h,
      'GET',
      `/agent/sessions/${s1}/history?limit=1&cursor=${encodeURIComponent(first.json.next_cursor)}`,
      alice(),
    );
    assert.equal(second.res.status, 200, second.res.body);
    assert.deepEqual(
      second.json.runs.map((run: any) => run.id),
      ['run_history_a'],
    );
    assert.equal(second.json.next_cursor, undefined);

    const foreign = await request(h, 'GET', `/agent/sessions/${s1}/history`, bob());
    assert.equal(foreign.res.status, 404);
    assert.deepEqual(foreign.json, { error: 'session_not_found' });

    const missing = await request(h, 'GET', '/agent/sessions/missing-session/history', alice());
    assert.equal(missing.res.status, 404);
    assert.deepEqual(missing.json, { error: 'session_not_found' });

    const badCursor = await request(h, 'GET', `/agent/sessions/${s1}/history?cursor=not-a-cursor`, alice());
    assert.equal(badCursor.res.status, 400);
    assert.deepEqual(badCursor.json, { error: 'invalid_cursor' });

    const badLimit = await request(h, 'GET', `/agent/sessions/${s1}/history?limit=0`, alice());
    assert.equal(badLimit.res.status, 400);
    assert.deepEqual(badLimit.json, { error: 'invalid_limit' });
  }

  // Rename is PATCH /agent/sessions/{id} with {"title": "..."}; only the
  // owner may write, whitespace is trimmed, empty/wrong-typed titles fail.
  {
    h.env.clock.set(new Date('2026-12-17T12:07:00Z'));
    const foreign = await request(h, 'PATCH', `/agent/sessions/${s2}`, bob(), { title: 'hijacked' });
    assert.equal(foreign.res.status, 404);
    assert.deepEqual(foreign.json, { error: 'session_not_found' });

    const renamed = await request(h, 'PATCH', `/agent/sessions/${s2}`, alice(), {
      title: '  Renamed session  ',
    });
    assert.equal(renamed.res.status, 200, renamed.res.body);
    assert.equal(renamed.json.id, s2);
    assert.equal(renamed.json.title, 'Renamed session');
    assert.equal(renamed.json.updated_at, '2026-12-17T12:07:00Z');

    const reread = await request(h, 'GET', `/agent/sessions/${s2}`, alice());
    assert.equal(reread.json.title, 'Renamed session');

    for (const [body, reason] of [
      ['{', 'invalid_json'],
      [JSON.stringify({ title: 5 }), 'invalid_json'],
      [JSON.stringify({}), 'invalid_title'],
      [JSON.stringify({ title: '   ' }), 'invalid_title'],
    ] as Array<[string, string]>) {
      const bad = await request(h, 'PATCH', `/agent/sessions/${s2}`, alice(), body);
      assert.equal(bad.res.status, 400, body);
      assert.deepEqual(bad.json, { error: reason }, body);
    }

    const wrongMethod = await request(h, 'PUT', `/agent/sessions/${s2}`, alice(), { title: 'x' });
    assert.equal(wrongMethod.res.status, 405);
    assert.deepEqual(wrongMethod.json, { error: 'method_not_allowed' });
  }
});

test('send freezes skill_versions from the resolved profile defaults and explicit selection; replay preserves them', async (t) => {
  const fake = createFakePlatform({
    async profile() {
      return {
        ...DEFAULT_PROFILE,
        limits: { ...DEFAULT_PROFILE.limits, max_read_calls_per_run: 6 },
        skills: [
          {
            id: 'skill-a',
            name: 'Skill A',
            version: '1.0',
            version_id: 'ver-a-1',
            summary: 'Skill A summary',
            entry_path: 'SKILL.md',
            source: 'default',
            files: ['SKILL.md'],
          },
          {
            id: 'skill-b',
            name: 'Skill B',
            version: '2.0',
            version_id: 'ver-b-2',
            summary: 'Skill B summary',
            entry_path: 'SKILL.md',
            source: 'user',
            files: ['SKILL.md', 'references/b.md'],
          },
        ],
      };
    },
  });
  const h = await createHarness(t, { platform: fake.platform });
  const firstBody = {
    scope: { type: 'drama', id: 'work_1' },
    idempotency_key: 'send-freeze-1',
    text: 'use defaults',
    selections: [],
    model_id: '',
    reasoning_level: '',
    skill_ids: [],
    budget_microcredits: 0,
    queue_mode: '',
  };
  const first = await request(h, 'POST', '/agent/conversations/messages', alice(), firstBody);
  assert.equal(first.res.status, 200, first.res.body);
  const sid: string = first.json.session_id;
  const firstMessage = await h.env.store.sessions.getMessage('alice', first.json.message_id);
  assert.deepEqual(JSON.parse(firstMessage.skillIdsJson), ['skill-a']);
  assert.deepEqual(JSON.parse(firstMessage.skillVersionsJson), { 'skill-a': 'ver-a-1' });
  assert.equal(firstMessage.skillVersionsJson, '{"skill-a":"ver-a-1"}');

  const second = await request(h, 'POST', '/agent/conversations/messages', alice(), {
    ...firstBody,
    session_id: sid,
    idempotency_key: 'send-freeze-2',
    text: 'add user skill',
    skill_ids: ['skill-b'],
  });
  assert.equal(second.res.status, 200, second.res.body);
  const secondMessage = await h.env.store.sessions.getMessage('alice', second.json.message_id);
  assert.deepEqual(JSON.parse(secondMessage.skillIdsJson), ['skill-a', 'skill-b']);
  assert.deepEqual(JSON.parse(secondMessage.skillVersionsJson), { 'skill-a': 'ver-a-1', 'skill-b': 'ver-b-2' });

  // Exact replay returns the original receipt and never re-resolves against a
  // changed profile (frozen skill ids and version pins stay intact).
  const replay = await request(h, 'POST', '/agent/conversations/messages', alice(), firstBody);
  assert.equal(replay.res.status, 200, replay.res.body);
  assert.deepEqual(replay.json, { session_id: sid, message_id: first.json.message_id, revision: 1, replayed: true });
  const firstAfterReplay = await h.env.store.sessions.getMessage('alice', first.json.message_id);
  assert.equal(firstAfterReplay.skillVersionsJson, '{"skill-a":"ver-a-1"}');
});
