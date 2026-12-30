/**
 * B07 SSE contract tests over the real B03 SQLite store: Run SSE (stored-seq
 * replay) and Session SSE (queue + active-run full-state stream).
 *
 * Verifies snapshot framing, strict seq>after resume precedence, public-only
 * event visibility (internal/unknown kinds never leak), terminal-last close,
 * already-terminal close without hanging, live streaming, client abort, and
 * the Session SSE snapshot/state fingerprint, 15s heartbeat, pending-approval
 * projection, 404/405 fail-closed errors, clean closure on delete and wake-hub
 * cleanup. Run on VM3/main with `node --test dist/test/management-sse.test.js`.
 */
import { test, type TestContext } from 'node:test';
import assert from 'node:assert/strict';
import type { Server } from 'node:http';
import {
  DEFAULT_SESSION_EVENTS_FALLBACK_POLL_MS,
  DEFAULT_SESSION_EVENTS_HEARTBEAT_MS,
  createManagementHandler,
  matchPublicRoute,
  resolveManagementConfig,
  sessionEventsFingerprint,
  type SessionEventsState,
} from '../src/management/index.js';
import { RunEvents } from '../src/worker/event-scheduler.js';
import { createTestEnv, seedRunningRun, type TestEnv } from './store-helpers.js';
import {
  TEST_DELEGATION_KEY,
  closeServer,
  gatewayHeaders,
  httpCall,
  listen,
  openStream,
  parseSseFrames,
  sleep,
  type OpenStream,
  type SseFrame,
} from './auth-helpers.js';

interface Harness {
  env: TestEnv;
  server: Server;
  port: number;
  events: RunEvents;
  wakeKeys: string[];
}

async function createHarness(
  t: TestContext,
  options: {
    ssePollIntervalMs?: number;
    sessionEventsHeartbeatMs?: number;
    sessionEventsFallbackPollMs?: number;
    /** false -> construct the handler without a wake hub (fallback poll only). */
    withHub?: boolean;
  } = {},
): Promise<Harness> {
  const env = await createTestEnv();
  const events = new RunEvents();
  const wakeKeys: string[] = [];
  const originalWake = events.wake.bind(events);
  events.wake = (key: string) => {
    wakeKeys.push(key);
    originalWake(key);
  };
  const withHub = options.withHub !== false;
  const handler = createManagementHandler({
    store: env.store,
    config: {
      delegationKey: TEST_DELEGATION_KEY,
      clockSkewMs: 5000,
      now: () => env.clock.value,
      ssePollIntervalMs: options.ssePollIntervalMs ?? 10,
      ...(options.sessionEventsHeartbeatMs !== undefined
        ? { sessionEventsHeartbeatMs: options.sessionEventsHeartbeatMs }
        : {}),
      ...(options.sessionEventsFallbackPollMs !== undefined
        ? { sessionEventsFallbackPollMs: options.sessionEventsFallbackPollMs }
        : {}),
    },
    ...(withHub ? { sessionEvents: events } : {}),
  });
  const server = handler.createServer();
  const port = await listen(server);
  t.after(async () => {
    await closeServer(server);
    await env.close();
  });
  return { env, server, port, events, wakeKeys };
}

function alice(): Record<string, string> {
  return gatewayHeaders({ sub: 'alice' });
}

function bob(): Record<string, string> {
  return gatewayHeaders({ sub: 'bob' });
}

async function readAllEvents(
  h: Harness,
  runId: string,
  headers: Record<string, string> = alice(),
): Promise<{ status: number; frames: SseFrame[]; raw: string; headers: Record<string, unknown> }> {
  const stream = await openStream(h.port, { path: `/agent/runs/${runId}/events`, headers });
  const raw = await stream.waitEnd(5000);
  return {
    status: stream.status,
    frames: parseSseFrames(raw),
    raw,
    headers: stream.headers as Record<string, unknown>,
  };
}

function connectionCount(server: Server): Promise<number> {
  return new Promise((resolve, reject) => {
    server.getConnections((error, count) => (error ? reject(error) : resolve(count)));
  });
}

async function waitUntil(predicate: () => Promise<boolean> | boolean, timeoutMs = 3000, intervalMs = 20): Promise<boolean> {
  const deadline = Date.now() + timeoutMs;
  for (;;) {
    if (await predicate()) return true;
    if (Date.now() >= deadline) return false;
    await sleep(intervalMs);
  }
}

const SESSION_FRAME_KEYS = ['kind', 'session_id', 'revision', 'at', 'queue', 'active_run'];

/** Parsed SSE frames carrying a Session snapshot/state payload (heartbeats skipped). */
function sessionFrames(raw: string): SseFrame[] {
  return parseSseFrames(raw).filter((frame) => frame.event === 'snapshot' || frame.event === 'state');
}

function stateFrames(raw: string): SseFrame[] {
  return sessionFrames(raw).filter((frame) => frame.event === 'state');
}

async function sendMessage(
  h: Harness,
  body: Record<string, unknown>,
  headers: Record<string, string> = alice(),
): Promise<{ session_id: string; message_id: string; revision: number; replayed: boolean }> {
  const res = await httpCall(h.port, {
    method: 'POST',
    path: '/agent/conversations/messages',
    headers: { ...headers, 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  });
  assert.equal(res.status, 200, res.body);
  return JSON.parse(res.body);
}

async function getQueue(h: Harness, sid: string, headers: Record<string, string> = alice()): Promise<any> {
  const res = await httpCall(h.port, { path: `/agent/sessions/${sid}/queue`, headers });
  assert.equal(res.status, 200, res.body);
  return JSON.parse(res.body);
}

async function openSessionStream(h: Harness, sid: string, headers: Record<string, string> = alice()): Promise<OpenStream> {
  const stream = await openStream(h.port, { path: `/agent/sessions/${sid}/events`, headers });
  assert.equal(stream.status, 200);
  await stream.waitFor((text) => text.includes('event: snapshot') && text.includes('\n\n'), 3000);
  return stream;
}

async function waitForStateRevision(stream: OpenStream, revision: number, timeoutMs = 3000): Promise<SseFrame> {
  const raw = await stream.waitFor(
    (text) => stateFrames(text).some((frame) => (frame.data as any).revision === revision),
    timeoutMs,
  );
  const frame = stateFrames(raw).find((candidate) => (candidate.data as any).revision === revision);
  assert.ok(frame, `state frame for revision ${revision} not found in ${raw.slice(-500)}`);
  return frame!;
}

async function assertSession404JSON(res: { status: number; headers: Record<string, unknown>; body: string }): Promise<void> {
  assert.equal(res.status, 404);
  // The JSON error is written before any SSE header is committed.
  assert.equal(res.headers['content-type'], 'application/json');
  assert.equal(res.headers['cache-control'], undefined);
  assert.equal(res.headers['x-accel-buffering'], undefined);
  assert.deepEqual(JSON.parse(res.body), { error: 'session_not_found' });
}

test('SSE replay: snapshot then public events only, terminal last closes; strict resume precedence', async (t) => {
  const h = await createHarness(t);
  const seed = await seedRunningRun(h.env);
  const runId = seed.runId;
  const guard = seed.guard;
  const append = (kind: string, payload: unknown): Promise<number> =>
    h.env.store.runs.appendRunEvent(guard, 'alice', runId, kind, JSON.stringify(payload));

  // seq 1: internal control; seq 2 public text; 3 internal tool_batch; 4 unknown/internal; 5 public tool_call;
  // 6 internal checkpoint; 7 public tool_result; 8 public status; 9 public text; 10 terminal.
  await append('control_task', { task_id: 'task_internal_secret', secret: 'internal_only' });
  await append('text_delta', { text: 'Hel' });
  await append('tool_batch', { batch_id: 'batch_internal', calls: [] });
  await append('debug_internal', { text: 'unknown_internal_marker' });
  await append('tool_call', { call_id: 'call_1', name: 'critique.report.read', status: 'started' });
  await append('checkpoint', { checkpoint_id: 'cmp_internal', summary: 'checkpoint_internal_marker' });
  await append('tool_result', { call_id: 'call_1', name: 'critique.report.read', status: 'ok', text: 'result-text' });
  await append('status', { status: 'running', message: 'working' });
  await append('text_delta', { text: 'lo' });
  await h.env.store.runs.finishRunTerminal(guard, 'alice', runId, {
    status: 'succeeded',
    finalText: 'done <final>',
    usage: { inputTokens: 3, outputTokens: 2 },
  });

  // Full replay from 0.
  const full = await readAllEvents(h, runId);
  assert.equal(full.status, 200);
  assert.equal(full.headers['content-type'], 'text/event-stream');
  assert.equal(full.headers['cache-control'], 'no-cache');
  assert.equal(full.headers['x-accel-buffering'], 'no');
  // Raw frames: snapshot has no id line; ids/events are ordered; terminal is the last frame.
  assert.ok(full.raw.startsWith('event: snapshot\ndata: '), full.raw.slice(0, 80));
  assert.equal(full.raw.includes('id: '), true);
  const frames = full.frames;
  assert.equal(frames.length, 7); // snapshot + 5 public events + terminal
  assert.equal(frames[0]!.event, 'snapshot');
  assert.equal('id' in frames[0]!, false);
  assert.deepEqual(Object.keys(frames[0]!.data as object), ['seq', 'run_id', 'kind', 'at', 'run']);
  const snap = frames[0]!.data as any;
  assert.equal(snap.seq, 0);
  assert.equal(snap.run_id, runId);
  assert.equal(snap.kind, 'snapshot');
  assert.equal(snap.at, '2026-12-17T12:00:00Z');
  assert.equal(snap.run.id, runId);
  assert.equal(snap.run.status, 'succeeded');
  assert.equal(snap.run.latest_seq, 10);
  assert.equal(snap.run.event_count, 10);
  assert.equal(snap.run.completed_at, '2026-12-17T12:00:00Z');

  const rest = frames.slice(1);
  assert.deepEqual(
    rest.map((frame) => frame.event),
    ['text_delta', 'tool_call', 'tool_result', 'status', 'text_delta', 'terminal'],
  );
  assert.deepEqual(
    rest.map((frame) => frame.id),
    ['2', '5', '7', '8', '9', '10'],
  );
  // Every non-snapshot data has seq == id, run_id, kind and the RFC3339Nano timestamp.
  for (const frame of rest) {
    const data = frame.data as any;
    assert.equal(data.seq, Number(frame.id));
    assert.equal(data.run_id, runId);
    assert.equal(data.kind, frame.event);
    assert.equal(data.at, '2026-12-17T12:00:00Z');
  }
  const [text1, call, result, statusEv, text2, terminal] = rest as [SseFrame, SseFrame, SseFrame, SseFrame, SseFrame, SseFrame];
  assert.deepEqual(Object.keys(text1.data as object), ['seq', 'run_id', 'kind', 'at', 'text']);
  assert.equal((text1.data as any).text, 'Hel');
  const callData = call.data as any;
  assert.deepEqual(Object.keys(callData), ['seq', 'run_id', 'kind', 'at', 'call_id', 'name', 'status']);
  assert.equal(callData.call_id, 'call_1');
  assert.equal(callData.name, 'critique.report.read');
  assert.equal(callData.status, 'started');
  const resultData = result.data as any;
  assert.deepEqual(Object.keys(resultData), ['seq', 'run_id', 'kind', 'at', 'text', 'call_id', 'name', 'status']);
  assert.equal(resultData.text, 'result-text');
  assert.equal(resultData.call_id, 'call_1');
  assert.equal(resultData.status, 'ok');
  // `message` is the text fallback when text/final_text are absent.
  const statusData = statusEv.data as any;
  assert.deepEqual(Object.keys(statusData), ['seq', 'run_id', 'kind', 'at', 'text', 'status']);
  assert.equal(statusData.text, 'working');
  assert.equal(statusData.status, 'running');
  assert.equal((text2.data as any).text, 'lo');

  // Terminal event: latest Run view, final_text exposed as text, status carried; nothing follows it.
  const terminalData = terminal.data as any;
  assert.equal(terminal.id, '10');
  assert.deepEqual(Object.keys(terminalData), ['seq', 'run_id', 'kind', 'at', 'run', 'text', 'status']);
  assert.equal(terminalData.text, 'done <final>');
  assert.equal(terminalData.status, 'succeeded');
  assert.equal(terminalData.run.status, 'succeeded');
  assert.equal(terminalData.run.latest_seq, 10);
  assert.equal(terminalData.run.completed_at, '2026-12-17T12:00:00Z');
  assert.equal(frames[frames.length - 1]!.event, 'terminal');
  // Internal/unknown kinds and payload markers never reach the public stream.
  for (const hidden of [
    'control_task',
    'control_lease_release',
    'tool_batch',
    'checkpoint',
    'debug_internal',
    'task_internal_secret',
    'internal_only',
    'batch_internal',
    'cmp_internal',
    'unknown_internal_marker',
    'checkpoint_internal_marker',
  ]) {
    assert.equal(full.raw.includes(hidden), false, `SSE leaked internal marker ${hidden}`);
  }

  // Resume with Last-Event-ID=7 -> snapshot(seq 7) then strictly seq 8,9,10.
  {
    const resumed = await readAllEvents(h, runId, { ...alice(), 'Last-Event-ID': '7' });
    assert.equal(resumed.status, 200);
    const rs = resumed.frames;
    assert.equal(rs[0]!.event, 'snapshot');
    assert.equal((rs[0]!.data as any).seq, 7);
    assert.deepEqual(rs.slice(1).map((f) => f.id), ['8', '9', '10']);
    assert.deepEqual(rs.slice(1).map((f) => f.event), ['status', 'text_delta', 'terminal']);
    assert.equal(resumed.raw.includes('id: 7\n'), false);
  }
  // after=8 -> ids 9,10; snapshot seq 8.
  {
    const stream = await openStream(h.port, { path: `/agent/runs/${runId}/events?after=8`, headers: alice() });
    const raw = await stream.waitEnd(5000);
    const framesAfter8 = parseSseFrames(raw);
    assert.equal((framesAfter8[0]!.data as any).seq, 8);
    assert.deepEqual(framesAfter8.slice(1).map((f) => f.id), ['9', '10']);
  }
  // after_seq=9 -> only terminal; snapshot seq 9.
  {
    const stream = await openStream(h.port, { path: `/agent/runs/${runId}/events?after_seq=9`, headers: alice() });
    const raw = await stream.waitEnd(5000);
    const framesAfterSeq = parseSseFrames(raw);
    assert.equal((framesAfterSeq[0]!.data as any).seq, 9);
    assert.deepEqual(framesAfterSeq.slice(1).map((f) => ({ id: f.id, event: f.event })), [{ id: '10', event: 'terminal' }]);
  }
  // Precedence: after beats after_seq beats Last-Event-ID.
  {
    const stream = await openStream(h.port, {
      path: `/agent/runs/${runId}/events?after=9&after_seq=2`,
      headers: { ...alice(), 'Last-Event-ID': '5' },
    });
    const raw = await stream.waitEnd(5000);
    const precedence = parseSseFrames(raw);
    assert.equal((precedence[0]!.data as any).seq, 9);
    assert.deepEqual(precedence.slice(1).map((f) => f.id), ['10']);
  }
  {
    const stream = await openStream(h.port, {
      path: `/agent/runs/${runId}/events?after_seq=8`,
      headers: { ...alice(), 'Last-Event-ID': '5' },
    });
    const raw = await stream.waitEnd(5000);
    const precedence2 = parseSseFrames(raw);
    assert.equal((precedence2[0]!.data as any).seq, 8);
    assert.deepEqual(precedence2.slice(1).map((f) => f.id), ['9', '10']);
  }
  // `+5` parses as 5 (Go strconv.ParseInt): snapshot seq 5, next public event is seq 7.
  {
    const stream = await openStream(h.port, { path: `/agent/runs/${runId}/events?after=%2B5`, headers: alice() });
    const raw = await stream.waitEnd(5000);
    const plus = parseSseFrames(raw);
    assert.equal((plus[0]!.data as any).seq, 5);
    assert.deepEqual(plus.slice(1).map((f) => f.id), ['7', '8', '9', '10']);
  }
  // Resume at/after the terminal seq: snapshot only, closes immediately (no hang).
  for (const testCase of [
    { headers: { ...alice(), 'Last-Event-ID': '10' }, path: `/agent/runs/${runId}/events`, seq: 10 },
    { headers: alice(), path: `/agent/runs/${runId}/events?after=999`, seq: 999 },
  ]) {
    const stream = await openStream(h.port, { path: testCase.path, headers: testCase.headers });
    const raw = await stream.waitEnd(2000);
    const only = parseSseFrames(raw);
    assert.equal(only.length, 1);
    assert.equal(only[0]!.event, 'snapshot');
    assert.equal((only[0]!.data as any).seq, testCase.seq);
    assert.equal((only[0]!.data as any).run.status, 'succeeded');
  }

  // Invalid cursors -> 400 invalid_after (JSON, before run lookup); cross-owner -> 404 run_not_found.
  for (const path of [
    '/agent/runs/missing/events?after=abc',
    '/agent/runs/missing/events?after=-1',
    '/agent/runs/missing/events?after=1.5',
    '/agent/runs/missing/events?after_seq=abc',
  ]) {
    const res = await httpCall(h.port, { path, headers: alice() });
    assert.equal(res.status, 400, path);
    assert.deepEqual(JSON.parse(res.body), { error: 'invalid_after' });
    assert.equal(res.headers['content-type'], 'application/json');
  }
  {
    const res = await httpCall(h.port, { path: `/agent/runs/${runId}/events`, headers: { ...alice(), 'Last-Event-ID': 'abc' } });
    assert.equal(res.status, 400);
    assert.deepEqual(JSON.parse(res.body), { error: 'invalid_after' });
  }
  {
    const res = await httpCall(h.port, { path: `/agent/runs/${runId}/events`, headers: bob() });
    assert.equal(res.status, 404);
    assert.deepEqual(JSON.parse(res.body), { error: 'run_not_found' });
    assert.equal(res.headers['content-type'], 'application/json');
    const missing = await httpCall(h.port, { path: '/agent/runs/no-such-run/events', headers: alice() });
    assert.equal(missing.status, 404);
    assert.deepEqual(JSON.parse(missing.body), { error: 'run_not_found' });
    const unauth = await httpCall(h.port, { path: `/agent/runs/${runId}/events`, headers: { 'X-Bashart-Agent-User-ID': 'alice' } });
    assert.equal(unauth.status, 426);
    assert.deepEqual(JSON.parse(unauth.body), { error: 'contract_version_unsupported' });
    const noDelegation = await httpCall(h.port, { path: `/agent/runs/${runId}/events`, headers: gatewayHeaders({ token: null }) });
    assert.equal(noDelegation.status, 401);
    assert.deepEqual(JSON.parse(noDelegation.body), { error: 'unauthorized' });
  }
});

test('SSE live: streams new public events promptly, hides internal ones, closes on terminal', async (t) => {
  const h = await createHarness(t, { ssePollIntervalMs: 10 });
  const seed = await seedRunningRun(h.env);
  const runId = seed.runId;
  const stream: OpenStream = await openStream(h.port, {
    path: `/agent/runs/${runId}/events`,
    headers: alice(),
  });
  assert.equal(stream.status, 200);
  await stream.waitFor((text) => text.includes('event: snapshot'));
  // The live stream stays open after the snapshot; no terminal yet.
  assert.equal(stream.read().includes('event: terminal'), false);

  await h.env.store.runs.appendRunEvent(seed.guard, 'alice', runId, 'control_task', JSON.stringify({ task_id: 'hidden_live' }));
  await h.env.store.runs.appendRunEvent(seed.guard, 'alice', runId, 'text_delta', JSON.stringify({ text: 'live-1' }));
  const afterText = await stream.waitFor((text) => text.includes('"text":"live-1"'), 3000);
  assert.equal(afterText.includes('hidden_live'), false);
  assert.equal(afterText.includes('event: terminal'), false);

  await h.env.store.runs.appendRunEvent(seed.guard, 'alice', runId, 'tool_call', JSON.stringify({ call_id: 'call_live', name: 'critique.report.read', status: 'started' }));
  await stream.waitFor((text) => text.includes('call_live'), 3000);

  await h.env.store.runs.finishRunTerminal(seed.guard, 'alice', runId, {
    status: 'failed',
    errorCode: 'model_failed',
    errorMessage: 'boom',
    errorRetryable: true,
  });
  const raw = await stream.waitEnd(3000);
  const frames = parseSseFrames(raw);
  assert.equal(frames[0]!.event, 'snapshot');
  assert.deepEqual(frames.slice(1).map((f) => f.event), ['text_delta', 'tool_call', 'terminal']);
  assert.deepEqual(frames.slice(1).map((f) => f.id), ['2', '3', '4']);
  const terminal = frames[frames.length - 1]!.data as any;
  assert.equal(terminal.status, 'failed');
  assert.equal('text' in terminal, false);
  assert.deepEqual(terminal.run.error, { code: 'model_failed', message: 'boom', retryable: true });
  assert.equal(terminal.run.status, 'failed');
  assert.equal(terminal.run.latest_seq, 4);
  assert.equal(raw.includes('control_task'), false);
  assert.equal(raw.includes('hidden_live'), false);
  assert.equal(frames[frames.length - 1]!.event, 'terminal');
});

test('SSE client abort ends the handler cleanly and releases timers; server stays healthy', async (t) => {
  // Polling interval longer than the abort wait: disconnect must wake the sleep.
  const h = await createHarness(t, { ssePollIntervalMs: 200 });
  const seed = await seedRunningRun(h.env);
  const runId = seed.runId;
  const stream = await openStream(h.port, { path: `/agent/runs/${runId}/events`, headers: alice() });
  assert.equal(stream.status, 200);
  await stream.waitFor((text) => text.includes('event: snapshot'));
  // Append one public event and make sure it arrives before disconnecting.
  await h.env.store.runs.appendRunEvent(seed.guard, 'alice', runId, 'text_delta', JSON.stringify({ text: 'before-abort' }));
  await stream.waitFor((text) => text.includes('before-abort'), 3000);
  stream.abort();
  const gone = await waitUntil(async () => (await connectionCount(h.server)) === 0, 2000);
  assert.equal(gone, true, 'SSE connection was not released after client abort');
  await sleep(50);
  // Server still serves ordinary requests after the aborted stream; run remains usable.
  const res = await httpCall(h.port, { path: `/agent/runs/${runId}`, headers: alice() });
  assert.equal(res.status, 200);
  assert.equal(JSON.parse(res.body).run.status, 'running');
  // A new SSE request can be opened and receives events written after the abort.
  await h.env.store.runs.appendRunEvent(seed.guard, 'alice', runId, 'status', JSON.stringify({ status: 'running' }));
  const second = await openStream(h.port, { path: `/agent/runs/${runId}/events`, headers: alice() });
  assert.equal(second.status, 200);
  const raw = await second.waitFor(
    (text) => text.includes('event: status') && text.includes('id: 2\n'),
    3000,
  );
  assert.equal(raw.includes('before-abort'), true);
  assert.equal(raw.includes('event: terminal'), false);
  second.abort();
});

test('SSE sends snapshot only for a live run with no events and then waits until aborted', async (t) => {
  const h = await createHarness(t, { ssePollIntervalMs: 20 });
  const seed = await seedRunningRun(h.env);
  const stream = await openStream(h.port, { path: `/agent/runs/${seed.runId}/events`, headers: alice() });
  const raw = await stream.waitFor((text) => text.includes('event: snapshot'), 3000);
  assert.equal(raw.includes('event: text_delta'), false);
  assert.equal(stream.read().includes('event: terminal'), false);
  stream.abort();
});

// ---------------------------------------------------------------------------
// Session SSE: GET /agent/sessions/{sid}/events
// ---------------------------------------------------------------------------

test('Session SSE snapshot: SSE headers, id/revision, full QueueDTO + null active_run; 15s default heartbeat with idle ping', async (t) => {
  // The contract defaults are 15000ms heartbeat / 5000ms fallback poll.
  assert.equal(DEFAULT_SESSION_EVENTS_HEARTBEAT_MS, 15000);
  assert.equal(DEFAULT_SESSION_EVENTS_FALLBACK_POLL_MS, 5000);
  const defaults = resolveManagementConfig({ delegationKey: TEST_DELEGATION_KEY });
  assert.equal(defaults.sessionEventsHeartbeatMs, 15000);
  assert.equal(defaults.sessionEventsFallbackPollMs, 5000);

  // Test seam: tiny intervals through the resolved config for a fast real-HTTP check.
  const h = await createHarness(t, { sessionEventsHeartbeatMs: 40, sessionEventsFallbackPollMs: 25 });
  const sent = await sendMessage(h, {
    scope: { type: 'drama', id: 'work_1' },
    idempotency_key: 'session-sse-snapshot-1',
    text: 'hello session',
  });
  const sid = sent.session_id;
  const queue = await getQueue(h, sid);
  const stream = await openSessionStream(h, sid);
  try {
    assert.equal(stream.status, 200);
    assert.equal(stream.headers['content-type'], 'text/event-stream');
    assert.equal(stream.headers['cache-control'], 'no-cache');
    assert.equal(stream.headers['connection'], 'keep-alive');
    assert.equal(stream.headers['x-accel-buffering'], 'no');

    const raw = stream.read();
    assert.ok(raw.startsWith(`id: ${queue.revision}\nevent: snapshot\ndata: `), raw.slice(0, 120));
    const frames = sessionFrames(raw);
    assert.equal(frames.length, 1);
    const frame = frames[0]!;
    assert.equal(frame.event, 'snapshot');
    assert.equal(frame.id, String(queue.revision));
    const data = frame.data as any;
    // Strict field order/shape: kind, session_id, revision, at, queue, active_run.
    assert.deepEqual(Object.keys(data), SESSION_FRAME_KEYS);
    assert.equal(data.kind, 'snapshot');
    assert.equal(data.session_id, sid);
    assert.equal(data.revision, queue.revision);
    assert.equal(data.at, '2026-12-17T12:00:00Z');
    assert.deepEqual(data.queue, queue);
    assert.equal(data.queue.paused, false);
    assert.equal(data.queue.items.length, 1);
    assert.equal(data.queue.items[0].id, sent.message_id);
    assert.equal(data.queue.items[0].text, 'hello session');
    assert.equal(data.active_run, null);

    // Idle: a heartbeat `: ping` frame is written on the timer, with no state frame.
    const withPing = await stream.waitFor((text) => text.includes(': ping\n\n'), 3000);
    assert.ok(withPing.includes(': ping\n\n'));
    assert.equal(stateFrames(withPing).length, 0, 'unchanged fingerprint never produces a state frame');
    // After the ping, writing another frame restarts the timer; still no duplicate snapshot/state.
    await sleep(60);
    assert.equal(sessionFrames(stream.read()).length, 1);
    assert.equal(stateFrames(stream.read()).length, 0);
  } finally {
    stream.abort();
  }
});

test('Session SSE state: send/updateQueue(including revision-only)/edit/withdraw wake the hub and push exactly one state per fingerprint change', async (t) => {
  // Keep the contract defaults (5000ms fallback, 15000ms heartbeat): prompt
  // state frames below must come from the wake hub, not from polling.
  const h = await createHarness(t);
  const sent = await sendMessage(h, {
    scope: { type: 'drama', id: 'work_1' },
    idempotency_key: 'session-sse-state-1',
    text: 'first',
  });
  const sid = sent.session_id;
  const mid1 = sent.message_id;
  h.wakeKeys.length = 0;
  const stream = await openSessionStream(h, sid);
  try {
    assert.equal(sessionFrames(stream.read())[0]!.id, '1');
    const wakesFor = (): number => h.wakeKeys.filter((key) => key === sid).length;

    // send continuation -> queue revision 2, second item.
    h.env.clock.advance(1000);
    const second = await sendMessage(h, {
      session_id: sid,
      scope: { type: 'drama', id: 'work_1' },
      idempotency_key: 'session-sse-state-2',
      text: 'second',
    });
    const mid2 = second.message_id;
    assert.equal(second.revision, 2);
    assert.equal(wakesFor(), 1, 'send wakes the session key');
    const s2 = await waitForStateRevision(stream, 2);
    assert.equal(s2.id, '2');
    assert.equal(s2.event, 'state');
    assert.deepEqual(Object.keys(s2.data as object), SESSION_FRAME_KEYS);
    const d2 = s2.data as any;
    assert.equal(d2.kind, 'state');
    assert.equal(d2.session_id, sid);
    assert.equal(d2.revision, 2);
    assert.equal(d2.at, '2026-12-17T12:00:01Z');
    assert.equal(d2.queue.paused, false);
    assert.deepEqual(d2.queue.items.map((item: any) => item.id), [mid1, mid2]);
    assert.deepEqual(d2.queue.items.map((item: any) => item.text), ['first', 'second']);
    assert.equal(d2.active_run, null);
    await sleep(60);
    assert.equal(stateFrames(stream.read()).length, 1, 'identical fingerprint is not re-pushed');

    // Pause -> revision 3.
    let queue = await getQueue(h, sid);
    let res = await httpCall(h.port, {
      method: 'POST',
      path: `/agent/sessions/${sid}/queue`,
      headers: alice(),
      body: JSON.stringify({ revision: queue.revision, paused: true }),
    });
    assert.equal(res.status, 200, res.body);
    assert.equal(wakesFor(), 2, 'updateQueue wakes the session key');
    let state = await waitForStateRevision(stream, 3);
    assert.equal((state.data as any).queue.paused, true);
    assert.deepEqual((state.data as any).queue.items.map((item: any) => item.id), [mid1, mid2]);

    // Edit message -> revision 4 (item revision + text change).
    queue = await getQueue(h, sid);
    res = await httpCall(h.port, {
      method: 'PATCH',
      path: `/agent/sessions/${sid}/messages/${mid2}`,
      headers: alice(),
      body: JSON.stringify({ revision: queue.revision, text: 'second edited' }),
    });
    assert.equal(res.status, 200, res.body);
    assert.equal(wakesFor(), 3, 'editMessage wakes the session key');
    state = await waitForStateRevision(stream, 4);
    assert.equal((state.data as any).queue.items[1].text, 'second edited');
    assert.equal((state.data as any).queue.items[1].revision, 4);

    // Revision-only updateQueue (neither paused nor promote): bumps revision, keeps paused.
    queue = await getQueue(h, sid);
    res = await httpCall(h.port, {
      method: 'POST',
      path: `/agent/sessions/${sid}/queue`,
      headers: alice(),
      body: JSON.stringify({ revision: queue.revision }),
    });
    assert.equal(res.status, 200, res.body);
    assert.equal(JSON.parse(res.body).revision, 5);
    assert.equal(wakesFor(), 4, 'revision-only updateQueue wakes the session key');
    state = await waitForStateRevision(stream, 5);
    assert.equal((state.data as any).queue.paused, true, 'revision-only keeps paused');
    assert.deepEqual((state.data as any).queue.items.map((item: any) => item.id), [mid1, mid2]);

    // Withdraw -> revision 6, item removed.
    queue = await getQueue(h, sid);
    res = await httpCall(h.port, {
      method: 'POST',
      path: `/agent/sessions/${sid}/messages/${mid2}/withdraw`,
      headers: alice(),
      body: JSON.stringify({ revision: queue.revision }),
    });
    assert.equal(res.status, 200, res.body);
    assert.equal(wakesFor(), 5, 'withdrawMessage wakes the session key');
    state = await waitForStateRevision(stream, 6);
    assert.deepEqual((state.data as any).queue.items.map((item: any) => item.id), [mid1]);

    // Exactly one state per changed fingerprint; no repeats while nothing changes.
    await sleep(80);
    assert.deepEqual(
      stateFrames(stream.read()).map((frame) => frame.id),
      ['2', '3', '4', '5', '6'],
    );
    assert.equal(wakesFor(), 5);
  } finally {
    stream.abort();
  }
});

test('Session SSE active_run: carries RunDTO (message_id/status), cancel wakes and clears it; pending approval projects pending_approval -> running at the same revision', async (t) => {
  // Small fallback so a direct (unwoken) store write is observed via polling;
  // hub wakes still drive the decide path.
  const h = await createHarness(t, { sessionEventsFallbackPollMs: 25 });

  // -- cancel clears the active run and pushes state -------------------------
  const seed = await seedRunningRun(h.env);
  h.wakeKeys.length = 0;
  const stream = await openSessionStream(h, seed.sessionId);
  try {
    const queueBefore = await getQueue(h, seed.sessionId);
    const snap = sessionFrames(stream.read())[0]!;
    const snapData = snap.data as any;
    assert.equal(snap.event, 'snapshot');
    assert.equal(snap.id, String(queueBefore.revision));
    assert.deepEqual(snapData.queue, queueBefore);
    assert.equal(snapData.queue.active_run_id, seed.runId);
    assert.equal(snapData.queue.active_run_message_id, seed.messageId);
    assert.equal(snapData.active_run.id, seed.runId);
    assert.equal(snapData.active_run.session_id, seed.sessionId);
    assert.equal(snapData.active_run.message_id, seed.messageId);
    assert.equal(snapData.active_run.status, 'running');
    assert.deepEqual(snapData.active_run.scope, { type: 'asset', id: 'asset-1' });
    assert.equal(snapData.active_run.cleanup_pending, false);

    const canceled = await httpCall(h.port, {
      method: 'POST',
      path: `/agent/runs/${seed.runId}/cancel`,
      headers: alice(),
      body: JSON.stringify({ reason: 'stop from session stream test' }),
    });
    assert.equal(canceled.status, 200, canceled.body);
    assert.deepEqual(JSON.parse(canceled.body), { run_id: seed.runId, status: 'canceled' });
    assert.ok(h.wakeKeys.includes(seed.sessionId), 'cancelRun wakes the run session');

    const raw = await stream.waitFor(
      (text) => stateFrames(text).some((frame) => (frame.data as any).active_run === null),
      2500,
    );
    const frame = stateFrames(raw).find((candidate) => (candidate.data as any).active_run === null)!;
    const data = frame.data as any;
    assert.equal(frame.event, 'state');
    assert.equal(frame.id, String(queueBefore.revision), 'active_run release does not bump queue.revision');
    assert.equal(data.kind, 'state');
    assert.equal(data.revision, queueBefore.revision);
    assert.equal('active_run_id' in data.queue, false);
    assert.equal(data.active_run, null);
    await sleep(80);
    assert.equal(stateFrames(stream.read()).length, 1, 'the active-run change is pushed once');
  } finally {
    stream.abort();
  }

  // -- pending approval projection at an unchanged queue revision ------------
  const seed2 = await seedRunningRun(h.env);
  h.wakeKeys.length = 0;
  const stream2 = await openSessionStream(h, seed2.sessionId);
  try {
    const snap2 = sessionFrames(stream2.read())[0]!;
    const snapData2 = snap2.data as any;
    const revision = snapData2.revision as number;
    assert.equal(snapData2.active_run.status, 'running');

    const approvalId = 'apr_session_sse_pending_1';
    h.env.clock.advance(1000);
    await h.env.store.approvals.createApproval(seed2.guard, {
      id: approvalId,
      ownerUserId: 'alice',
      runId: seed2.runId,
      operationId: 'tb:0',
      targetKind: 'asset',
      targetId: 'asset-1',
      definitionId: 'definition-1',
      definitionVersion: 1,
      toolName: 'critique.review.cancel',
      toolVersion: 1,
      callDigest: 'call-digest',
      bindingDigest: 'binding-digest',
      summary: 'cancel a review',
      expiresAt: new Date(h.env.clock.value.getTime() + 600_000),
    });
    const wakesBeforePoll = h.wakeKeys.length;
    // Direct store write has no wake hint: the fallback poll must still converge.
    const rawPending = await stream2.waitFor(
      (text) => stateFrames(text).some((frame) => (frame.data as any).active_run?.status === 'pending_approval'),
      2500,
    );
    assert.equal(h.wakeKeys.length, wakesBeforePoll, 'pending approval row written directly to the store emits no hub wake');
    const pendingFrame = stateFrames(rawPending).find(
      (frame) => (frame.data as any).active_run?.status === 'pending_approval',
    )!;
    const pending = pendingFrame.data as any;
    assert.equal(pendingFrame.id, String(revision), 'projection changes under the same queue.revision');
    assert.equal(pending.revision, revision);
    assert.equal(pending.kind, 'state');
    assert.deepEqual(pending.queue, snapData2.queue, 'queue payload is unchanged');
    assert.equal(pending.active_run.id, seed2.runId);
    assert.equal(pending.active_run.message_id, seed2.messageId, 'RunDTO.message_id is preserved');
    assert.equal(pending.active_run.status, 'pending_approval');
    assert.equal(pending.at, '2026-12-17T12:00:01Z');

    // Deciding the approval commits + wakes; with no pending approval left the
    // projection returns to the stored `running` at the same revision.
    const decided = await httpCall(h.port, {
      method: 'POST',
      path: `/agent/approvals/${approvalId}/decide`,
      headers: gatewayHeaders({ sub: 'alice', credential: 'opaque-approval-credential' }),
      body: JSON.stringify({ decision: 'approve', idempotency_key: 'session-sse-decide-1' }),
    });
    assert.equal(decided.status, 200, decided.body);
    assert.equal(JSON.parse(decided.body).status, 'approved');
    assert.ok(h.wakeKeys.includes(seed2.sessionId), 'decideApproval wakes the approval run session');
    const rawRunning = await stream2.waitFor(
      (text) =>
        stateFrames(text).some(
          (frame) =>
            (frame.data as any).active_run?.status === 'running' &&
            (frame.data as any).active_run?.id === seed2.runId,
        ),
      2500,
    );
    const states = stateFrames(rawRunning);
    assert.deepEqual(
      states.map((frame) => (frame.data as any).active_run.status),
      ['pending_approval', 'running'],
    );
    assert.deepEqual(
      states.map((frame) => frame.id),
      [String(revision), String(revision)],
    );
    const back = states[1]!.data as any;
    assert.equal(back.active_run.message_id, seed2.messageId);
    assert.equal(back.active_run.status, 'running');
    await sleep(80);
    assert.deepEqual(
      stateFrames(stream2.read()).map((frame) => (frame.data as any).active_run.status),
      ['pending_approval', 'running'],
      'the projection transitions are each pushed exactly once',
    );
  } finally {
    stream2.abort();
  }
});

test('Session SSE fail-closed: missing/foreign sessions are 404 JSON before SSE headers; wrong method is 405; auth precedes the route', async (t) => {
  const h = await createHarness(t);
  await assertSession404JSON(
    await httpCall(h.port, { path: '/agent/sessions/missing-session/events', headers: alice() }),
  );
  const sent = await sendMessage(h, {
    scope: { type: 'drama', id: 'work_1' },
    idempotency_key: 'session-sse-404-1',
    text: 'owned by alice',
  });
  const sid = sent.session_id;
  await assertSession404JSON(await httpCall(h.port, { path: `/agent/sessions/${sid}/events`, headers: bob() }));

  for (const method of ['POST', 'PUT', 'PATCH', 'DELETE']) {
    const res = await httpCall(h.port, {
      method,
      path: `/agent/sessions/${sid}/events`,
      headers: alice(),
      body: '{}',
    });
    assert.equal(res.status, 405, `${method} /events`);
    assert.equal(res.headers['content-type'], 'application/json');
    assert.deepEqual(JSON.parse(res.body), { error: 'method_not_allowed' });
  }

  const noContract = await httpCall(h.port, {
    path: `/agent/sessions/${sid}/events`,
    headers: { 'X-Bashart-Agent-User-ID': 'alice' },
  });
  assert.equal(noContract.status, 426);
  assert.equal(noContract.headers['content-type'], 'application/json');
  assert.deepEqual(JSON.parse(noContract.body), { error: 'contract_version_unsupported' });

  const noDelegation = await httpCall(h.port, {
    path: `/agent/sessions/${sid}/events`,
    headers: gatewayHeaders({ token: null }),
  });
  assert.equal(noDelegation.status, 401);
  assert.equal(noDelegation.headers['content-type'], 'application/json');
  assert.deepEqual(JSON.parse(noDelegation.body), { error: 'unauthorized' });

  assert.deepEqual(matchPublicRoute('GET', '/agent/sessions/s1/events'), { kind: 'sessionEvents', sessionId: 's1' });
  assert.deepEqual(matchPublicRoute('POST', '/agent/sessions/s1/events'), { kind: 'methodNotAllowed' });
  assert.deepEqual(matchPublicRoute('DELETE', '/agent/sessions/s1/events'), { kind: 'methodNotAllowed' });
  assert.deepEqual(matchPublicRoute('GET', '/agent/sessions/s1/events/extra'), { kind: 'notFound' });
  // Single-segment `/agent/sessions/events` stays the session read for id "events".
  assert.deepEqual(matchPublicRoute('GET', '/agent/sessions/events'), { kind: 'getSession', sessionId: 'events' });
});

test('Session SSE closes cleanly on session delete (purged or soft-deleted) with no fabricated event', async (t) => {
  const h = await createHarness(t, { sessionEventsFallbackPollMs: 40 });

  // No runs: delete soft-deletes, then cleanup purges the session row.
  const sent = await sendMessage(h, {
    scope: { type: 'drama', id: 'work_1' },
    idempotency_key: 'session-sse-delete-1',
    text: 'delete me',
  });
  const sid = sent.session_id;
  h.wakeKeys.length = 0;
  const stream = await openSessionStream(h, sid);
  await sleep(60); // at least one idle fallback poll while the session is alive
  assert.equal(stateFrames(stream.read()).length, 0);
  const deleted = await httpCall(h.port, { method: 'DELETE', path: `/agent/sessions/${sid}`, headers: alice() });
  assert.equal(deleted.status, 200, deleted.body);
  assert.deepEqual(JSON.parse(deleted.body), { session_id: sid, deleted: true, cleanup_pending: false });
  assert.ok(h.wakeKeys.includes(sid), 'delete wakes the session key so subscribers close promptly');
  const raw = await stream.waitEnd(3000);
  const frames = sessionFrames(raw);
  assert.equal(frames.length, 1, 'only the pre-delete snapshot was written');
  assert.equal(frames[0]!.event, 'snapshot');
  assert.equal((frames[0]!.data as any).session_id, sid);
  assert.equal(raw.includes('event: state'), false);
  assert.equal(raw.includes('session_not_found'), false);
  await assertSession404JSON(await httpCall(h.port, { path: `/agent/sessions/${sid}/events`, headers: alice() }));

  // With a live run: cleanup retains evidence, the session is soft-deleted
  // (deleted_at set) and the stream still ends without emitting the row.
  const seed = await seedRunningRun(h.env);
  const stream2 = await openSessionStream(h, seed.sessionId);
  const deletedSoft = await httpCall(h.port, {
    method: 'DELETE',
    path: `/agent/sessions/${seed.sessionId}`,
    headers: alice(),
  });
  assert.equal(deletedSoft.status, 200, deletedSoft.body);
  const parsedSoft = JSON.parse(deletedSoft.body);
  assert.equal(parsedSoft.deleted, true);
  const raw2 = await stream2.waitEnd(3000);
  assert.equal(stateFrames(raw2).length, 0);
  assert.equal(sessionFrames(raw2).length, 1);
  assert.equal(raw2.includes('event: state'), false);
  await assertSession404JSON(
    await httpCall(h.port, { path: `/agent/sessions/${seed.sessionId}/events`, headers: alice() }),
  );
});

test('Session SSE client disconnect releases the wake listener/timer and leaves the server healthy', async (t) => {
  // Keep long default intervals: a leaked wait listener or timer would keep
  // RunEvents.size > 0 and hold the connection open.
  const h = await createHarness(t);
  const sent = await sendMessage(h, {
    scope: { type: 'drama', id: 'work_1' },
    idempotency_key: 'session-sse-abort-1',
    text: 'abort me',
  });
  const sid = sent.session_id;
  const stream = await openSessionStream(h, sid);
  assert.equal(await waitUntil(() => h.events.size === 1, 2000), true, 'stream subscribed to the session wake hub');
  stream.abort();
  assert.equal(await waitUntil(() => h.events.size === 0, 2000), true, 'wake listener/timer released after disconnect');
  assert.equal(
    await waitUntil(async () => (await connectionCount(h.server)) === 0, 2000),
    true,
    'connection released after client abort',
  );
  // The server still serves ordinary requests and new streams after the abort.
  const queue = await getQueue(h, sid);
  assert.equal(queue.session_id, sid);
  const second = await openSessionStream(h, sid);
  assert.equal(sessionFrames(second.read())[0]!.event, 'snapshot');
  second.abort();
  assert.equal(await waitUntil(() => h.events.size === 0, 2000), true);
});

test('Session SSE without a wake hub still converges through the fallback poll', async (t) => {
  const h = await createHarness(t, { withHub: false, sessionEventsFallbackPollMs: 25 });
  const sent = await sendMessage(h, {
    scope: { type: 'drama', id: 'work_1' },
    idempotency_key: 'session-sse-fallback-1',
    text: 'original',
  });
  const sid = sent.session_id;
  const stream = await openSessionStream(h, sid);
  try {
    // Direct store write: no hub exists for this handler at all.
    await h.env.store.sessions.editQueuedMessage({
      ownerUserId: 'alice',
      sessionId: sid,
      messageId: sent.message_id,
      expectedRevision: 1,
      text: 'fallback edited',
    });
    const raw = await stream.waitFor(
      (text) => stateFrames(text).some((frame) => (frame.data as any).revision === 2),
      2500,
    );
    const frame = stateFrames(raw).find((candidate) => (candidate.data as any).revision === 2)!;
    const data = frame.data as any;
    assert.equal(data.kind, 'state');
    assert.equal(data.queue.items[0].text, 'fallback edited');
    assert.equal(h.wakeKeys.length, 0, 'no hub was wired or woken');
  } finally {
    stream.abort();
  }
});

test('Session fingerprint covers revision, paused, active_run_id, active_run.status and ordered items[id:revision]', () => {
  const base: SessionEventsState = {
    queue: {
      session_id: 's1',
      paused: false,
      revision: 3,
      active_run_id: 'r1',
      active_run_message_id: 'm1',
      items: [
        { id: 'm1', session_id: 's1', text: 'a', status: 'queued', revision: 3, created_at: '2026-12-17T12:00:00Z' },
        { id: 'm2', session_id: 's1', text: 'b', status: 'queued', revision: 3, created_at: '2026-12-17T12:00:00Z' },
      ],
    },
    activeRun: {
      id: 'r1',
      session_id: 's1',
      message_id: 'm1',
      scope: { type: 'asset', id: 'asset-1' },
      status: 'running',
      latest_seq: 0,
      event_count: 0,
      cleanup_pending: false,
      created_at: '2026-12-17T12:00:00Z',
      updated_at: '2026-12-17T12:00:00Z',
    },
  };
  const clone = (): SessionEventsState => JSON.parse(JSON.stringify(base)) as SessionEventsState;
  const fingerprint = sessionEventsFingerprint(base);
  assert.equal(sessionEventsFingerprint(clone()), fingerprint, 'stable for identical state');

  // Payload-only fields (text, latest_seq, updated_at, ...) do not change it.
  const cosmetic = clone();
  cosmetic.queue.items[0]!.text = 'changed text';
  cosmetic.activeRun!.latest_seq = 9;
  cosmetic.activeRun!.updated_at = '2026-12-17T12:00:09Z';
  assert.equal(sessionEventsFingerprint(cosmetic), fingerprint);

  const changed: Array<[string, SessionEventsState]> = [];
  let next = clone();
  next.queue.revision += 1;
  changed.push(['queue.revision', next]);
  next = clone();
  next.queue.paused = true;
  changed.push(['queue.paused', next]);
  next = clone();
  next.queue.active_run_id = 'r2';
  changed.push(['queue.active_run_id', next]);
  next = clone();
  next.activeRun = null;
  changed.push(['active_run removed', next]);
  next = clone();
  next.activeRun!.status = 'pending_approval';
  changed.push(['active_run.status', next]);
  next = clone();
  next.queue.items[0]!.revision += 1;
  changed.push(['item revision', next]);
  next = clone();
  next.queue.items.reverse();
  changed.push(['item order', next]);
  next = clone();
  next.queue.items.push({
    id: 'm3',
    session_id: 's1',
    text: 'c',
    status: 'queued',
    revision: 3,
    created_at: '2026-12-17T12:00:00Z',
  });
  changed.push(['item added', next]);
  next = clone();
  next.queue.items = [];
  changed.push(['items cleared', next]);
  for (const [label, state] of changed) {
    assert.notEqual(sessionEventsFingerprint(state), fingerprint, `${label} must change the fingerprint`);
  }
});
