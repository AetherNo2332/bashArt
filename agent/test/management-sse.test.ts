/**
 * B07 Run SSE contract tests over the real B03 SQLite store.
 *
 * Verifies snapshot framing, strict seq>after resume precedence, public-only
 * event visibility (internal/unknown kinds never leak), terminal-last close,
 * already-terminal close without hanging, live streaming, and client abort.
 * Run on VM3/main with `node --test dist/test/management-sse.test.js`.
 */
import { test, type TestContext } from 'node:test';
import assert from 'node:assert/strict';
import type { Server } from 'node:http';
import { createManagementHandler } from '../src/management/index.js';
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
}

async function createHarness(t: TestContext, options: { ssePollIntervalMs?: number } = {}): Promise<Harness> {
  const env = await createTestEnv();
  const handler = createManagementHandler({
    store: env.store,
    config: {
      delegationKey: TEST_DELEGATION_KEY,
      clockSkewMs: 5000,
      now: () => env.clock.value,
      ssePollIntervalMs: options.ssePollIntervalMs ?? 10,
    },
  });
  const server = handler.createServer();
  const port = await listen(server);
  t.after(async () => {
    await closeServer(server);
    await env.close();
  });
  return { env, server, port };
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
