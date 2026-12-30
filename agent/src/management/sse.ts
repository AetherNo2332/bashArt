/**
 * Persistent SSE streams over the Node store (B02 §2, B01 §2).
 *
 * Run SSE (`GET /agent/runs/{id}/events`) is the stored-event replay stream.
 * Session SSE (`GET /agent/sessions/{sid}/events`) is the full-state stream:
 * a `snapshot` frame on connect, then a `state` frame only when the queue /
 * active-Run fingerprint changes, plus idle `: ping` heartbeats. Run SSE keeps
 * strict `seq` replay; Session SSE never carries delta event payloads.
 *
 * Wire semantics preserved from the retired Go `streamRunEvents`:
 *  - `GET /agent/runs/{id}/events` starts with a `snapshot` frame (no `id:`
 *    line) carrying the current Run view; `seq` echoes the resume cursor;
 *  - stored events strictly `seq > after` are emitted in ascending order with
 *    `id: <seq>`; `after` wins over `after_seq`, which wins over
 *    `Last-Event-ID`;
 *  - only public worker kinds (`text_delta`, `tool_call`, `tool_result`,
 *    `status`, `terminal`) are exposed; `control_*`, `tool_batch`,
 *    `checkpoint` and any unknown kind stay server-side;
 *  - a `terminal` event is always last (carrying the latest Run view) and the
 *    stream then ends; an already-terminal run closes after replaying to
 *    `latest_seq` without hanging;
 *  - client disconnect aborts the polling sleep and all timers/listeners are
 *    released (no second cursor is kept anywhere).
 */
import type { IncomingMessage, ServerResponse } from 'node:http';
import { isPublicRunEventKind, type Run, type RunEvent } from '../store/index.js';
import { isTerminalRunStatus } from '../store/types.js';
import { eventDTO, rfc3339Nano, runDTO, type EventDTO, type QueueDTO, type RunDTO } from './dto.js';

export interface RunStreamPort {
  getRun(ownerUserId: string, runId: string): Promise<Run>;
  listRunEventsAfter(ownerUserId: string, runId: string, afterSeq: number, limit: number): Promise<RunEvent[]>;
}

export interface StreamRunEventsOptions {
  port: RunStreamPort;
  ownerUserId: string;
  runId: string;
  /** Strict resume cursor: only stored events with `seq > afterSeq` are sent. */
  afterSeq: number;
  /** Run loaded before headers were committed (snapshot and terminal check). */
  initialRun: Run;
  req: IncomingMessage;
  res: ServerResponse;
  /** Clock for the snapshot `at` field (RFC3339Nano UTC). */
  now: () => Date;
  pollIntervalMs: number;
  batchLimit: number;
}

function sseFrame(event: string, id: string | null, payload: unknown): string {
  const data = JSON.stringify(payload);
  return id === null ? `event: ${event}\ndata: ${data}\n\n` : `id: ${id}\nevent: ${event}\ndata: ${data}\n\n`;
}

/** Abort-aware sleep; resolves early when the client disconnects. */
function sleep(ms: number, signal: AbortSignal): Promise<void> {
  return new Promise((resolve) => {
    if (signal.aborted) {
      resolve();
      return;
    }
    let settled = false;
    const done = (): void => {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      signal.removeEventListener('abort', done);
      resolve();
    };
    const timer = setTimeout(done, ms);
    signal.addEventListener('abort', done, { once: true });
  });
}

/** Wait for socket drain with abort support; resolves false when the stream is gone. */
function waitForDrain(res: ServerResponse, signal: AbortSignal): Promise<boolean> {
  return new Promise((resolve) => {
    if (signal.aborted || res.destroyed || res.writableEnded) {
      resolve(false);
      return;
    }
    let settled = false;
    const finish = (ok: boolean): void => {
      if (settled) return;
      settled = true;
      res.removeListener('drain', onDrain);
      res.removeListener('close', onClose);
      res.removeListener('error', onClose);
      signal.removeEventListener('abort', onAbort);
      resolve(ok);
    };
    const onDrain = (): void => finish(true);
    const onClose = (): void => finish(false);
    const onAbort = (): void => finish(false);
    res.on('drain', onDrain);
    res.on('close', onClose);
    res.on('error', onClose);
    signal.addEventListener('abort', onAbort, { once: true });
  });
}

/** Write one SSE frame, waiting if the socket signals backpressure. */
async function writeFrame(res: ServerResponse, frame: string, signal: AbortSignal): Promise<boolean> {
  if (signal.aborted || res.destroyed || res.writableEnded) return false;
  let ok = false;
  try {
    ok = res.write(frame);
  } catch {
    return false;
  }
  if (ok) return true;
  return waitForDrain(res, signal);
}

/**
 * Open the SSE response and pump events until terminal delivery, terminal
 * state caught up to the cursor, or client disconnect. Always ends the
 * response and releases listeners/timers.
 */
export async function streamRunEvents(options: StreamRunEventsOptions): Promise<void> {
  const { port, ownerUserId, runId, afterSeq, initialRun, req, res, now } = options;
  const controller = new AbortController();
  const signal = controller.signal;
  const onDisconnect = (): void => controller.abort();
  res.on('close', onDisconnect);
  req.on('aborted', onDisconnect);

  try {
    if (res.destroyed || res.writableEnded) return;
    res.writeHead(200, {
      'Content-Type': 'text/event-stream',
      'Cache-Control': 'no-cache',
      Connection: 'keep-alive',
      'X-Accel-Buffering': 'no',
    });
    if (res.socket && typeof res.socket.setNoDelay === 'function') res.socket.setNoDelay(true);
    res.flushHeaders();

    let run: Run = initialRun;
    let cursor = afterSeq;
    const snapshotAt = now();
    const snapshot: EventDTO = {
      seq: afterSeq,
      run_id: run.id,
      kind: 'snapshot',
      at: rfc3339Nano(snapshotAt.toISOString()),
      run: runDTO(run),
    };
    if (!(await writeFrame(res, sseFrame('snapshot', null, snapshot), signal))) return;

    for (;;) {
      if (signal.aborted || res.destroyed || res.writableEnded) return;
      let events: RunEvent[];
      try {
        events = await port.listRunEventsAfter(ownerUserId, runId, cursor, options.batchLimit);
      } catch {
        // Headers are already committed; closing is the only honest signal.
        return;
      }
      for (const event of events) {
        if (signal.aborted || res.destroyed || res.writableEnded) return;
        if (event.seq <= cursor) continue;
        const terminal = event.kind === 'terminal';
        if (!isPublicRunEventKind(event.kind)) {
          // Internal/unknown event: advance the cursor but never emit it.
          cursor = event.seq;
          continue;
        }
        let payload: EventDTO;
        if (terminal) {
          let latest: Run | undefined;
          try {
            latest = await port.getRun(ownerUserId, runId);
          } catch {
            latest = undefined;
          }
          payload = eventDTO(event, latest);
        } else {
          payload = eventDTO(event);
        }
        const wrote = await writeFrame(res, sseFrame(event.kind, String(event.seq), payload), signal);
        if (!wrote) return;
        cursor = event.seq;
        if (terminal) return; // terminal is always the last frame
      }
      if (signal.aborted || res.destroyed) return;
      if (isTerminalRunStatus(run.status) && cursor >= run.latestSeq) return;
      await sleep(options.pollIntervalMs, signal);
      if (signal.aborted || res.destroyed) return;
      try {
        run = await port.getRun(ownerUserId, runId);
      } catch {
        return;
      }
    }
  } finally {
    res.removeListener('close', onDisconnect);
    req.removeListener('aborted', onDisconnect);
    controller.abort();
    if (!res.writableEnded && !res.destroyed) {
      try {
        res.end();
      } catch {
        // The peer is already gone; nothing left to close.
      }
    }
  }
}

/** Parse `after`/`after_seq`/`Last-Event-ID` in the legacy precedence order. */
export function parseAfterCursor(
  query: { after: string | null; afterSeq: string | null },
  lastEventId: string | undefined | string[],
): { ok: true; afterSeq: number } | { ok: false } {
  let raw = (query.after ?? '').trim();
  if (raw === '') raw = (query.afterSeq ?? '').trim();
  if (raw === '') {
    const header = Array.isArray(lastEventId) ? lastEventId.join(', ') : lastEventId ?? '';
    raw = header.trim();
  }
  if (raw === '') return { ok: true, afterSeq: 0 };
  if (!/^[+-]?\d+$/.test(raw)) return { ok: false };
  const value = Number(raw);
  if (!Number.isSafeInteger(value) || value < 0) return { ok: false };
  return { ok: true, afterSeq: value };
}

// ---------------------------------------------------------------------------
// Session SSE: full-state snapshots of one session's queue + active run.
// ---------------------------------------------------------------------------

/** Idle heartbeat cadence for Session SSE (below the Go gateway 30s write timeout). */
export const DEFAULT_SESSION_EVENTS_HEARTBEAT_MS = 15_000;
/** Fallback truth re-read cadence when no wake hint arrives for a session. */
export const DEFAULT_SESSION_EVENTS_FALLBACK_POLL_MS = 5_000;

/** Full state carried by a session `snapshot` / `state` frame (existing DTOs only). */
export interface SessionEventsState {
  queue: QueueDTO;
  /** Active Run view; a running run with a pending approval reports status `pending_approval`. */
  activeRun: RunDTO | null;
}

/** Wire payload of one session SSE frame. */
export interface SessionEventDTO {
  kind: 'snapshot' | 'state';
  session_id: string;
  revision: number;
  at: string;
  queue: QueueDTO;
  active_run: RunDTO | null;
}

/** Truth source re-read on every wake/timeout after headers are committed. */
export interface SessionEventsPort {
  readState(ownerUserId: string, sessionId: string): Promise<SessionEventsState>;
}

/** Wake-hint source for session streams (`RunEvents` satisfies this shape). */
export interface SessionEventsWakeSource {
  wait(key: string, milliseconds: number, signal?: AbortSignal): Promise<void>;
}

/** Notification side of the wake hub (`RunEvents.wake`). */
export interface SessionEventsWakeHub {
  wake(key: string): void;
}

/** Combined wait + wake hub used by the handler (`RunEvents` satisfies it). */
export interface SessionEventsHub extends SessionEventsWakeHub, SessionEventsWakeSource {}

export interface StreamSessionEventsOptions {
  port: SessionEventsPort;
  ownerUserId: string;
  sessionId: string;
  /** State read before headers were committed (first snapshot and fingerprint baseline). */
  initialState: SessionEventsState;
  req: IncomingMessage;
  res: ServerResponse;
  /** Clock for the `at` field (RFC3339Nano UTC). */
  now: () => Date;
  /** Optional wake hub; without it the fallback poll still re-reads the truth periodically. */
  events?: SessionEventsWakeSource;
  /** Idle heartbeat interval; default 15000ms. */
  heartbeatMs?: number;
  /** Fallback truth re-read interval without a wake hint; default 5000ms. */
  fallbackPollMs?: number;
}

/**
 * Fingerprint that decides whether a `state` frame is due:
 * `(revision, paused, active_run_id, active_run.status, items[id:revision])`.
 * Items are compared in server (queue) order; anything else in the payload is
 * carried with the frame but never triggers one by itself.
 */
export function sessionEventsFingerprint(state: SessionEventsState): string {
  return JSON.stringify([
    state.queue.revision,
    state.queue.paused,
    state.queue.active_run_id ?? '',
    state.activeRun?.status ?? '',
    state.queue.items.map((item) => [item.id, item.revision]),
  ]);
}

function positiveIntervalMs(value: number | undefined, fallback: number): number {
  return typeof value === 'number' && Number.isFinite(value) && value > 0 ? value : fallback;
}

function sessionEventPayload(
  kind: 'snapshot' | 'state',
  sessionId: string,
  state: SessionEventsState,
  at: Date,
): SessionEventDTO {
  return {
    kind,
    session_id: sessionId,
    revision: state.queue.revision,
    at: rfc3339Nano(at.toISOString()),
    queue: state.queue,
    active_run: state.activeRun,
  };
}

function sessionEventFrame(kind: 'snapshot' | 'state', sessionId: string, state: SessionEventsState, at: Date): string {
  const data = JSON.stringify(sessionEventPayload(kind, sessionId, state, at));
  return `id: ${state.queue.revision}\nevent: ${kind}\ndata: ${data}\n\n`;
}

/**
 * Open the session event stream: a `snapshot` frame immediately, then a
 * `state` frame only when the fingerprint changes, an idle `: ping` heartbeat
 * every `heartbeatMs`, and clean closure when the session is deleted/gone.
 * Every wake/timeout re-reads the store (wakeups are only hints). Client
 * disconnect aborts the wait and releases every listener/timer.
 */
export async function streamSessionEvents(options: StreamSessionEventsOptions): Promise<void> {
  const { port, ownerUserId, sessionId, initialState, req, res, now, events } = options;
  const heartbeatMs = positiveIntervalMs(options.heartbeatMs, DEFAULT_SESSION_EVENTS_HEARTBEAT_MS);
  const fallbackPollMs = positiveIntervalMs(options.fallbackPollMs, DEFAULT_SESSION_EVENTS_FALLBACK_POLL_MS);
  const controller = new AbortController();
  const signal = controller.signal;
  const onDisconnect = (): void => controller.abort();
  res.on('close', onDisconnect);
  req.on('aborted', onDisconnect);

  try {
    if (res.destroyed || res.writableEnded) return;
    res.writeHead(200, {
      'Content-Type': 'text/event-stream',
      'Cache-Control': 'no-cache',
      Connection: 'keep-alive',
      'X-Accel-Buffering': 'no',
    });
    if (res.socket && typeof res.socket.setNoDelay === 'function') res.socket.setNoDelay(true);
    res.flushHeaders();

    let fingerprint = sessionEventsFingerprint(initialState);
    let lastFrameAt = Date.now();
    let lastPollAt = lastFrameAt;

    if (!(await writeFrame(res, sessionEventFrame('snapshot', sessionId, initialState, now()), signal))) return;

    // Arm the wake listener before each truth read so a write committed while
    // this iteration reads/writes resolves the wait immediately instead of
    // being slept through until the fallback poll.
    const armWait = (): Promise<void> => {
      const dueAt = Math.min(lastFrameAt + heartbeatMs, lastPollAt + fallbackPollMs);
      const waitMs = Math.max(1, dueAt - Date.now());
      return events ? events.wait(sessionId, waitMs, signal) : sleep(waitMs, signal);
    };

    let wake = armWait();
    for (;;) {
      let next: SessionEventsState;
      try {
        next = await port.readState(ownerUserId, sessionId);
      } catch {
        // Headers are committed; a deleted/gone session (or unreadable truth)
        // closes the stream without fabricating an event.
        return;
      }
      lastPollAt = Date.now();
      const nextFingerprint = sessionEventsFingerprint(next);
      if (nextFingerprint !== fingerprint) {
        if (!(await writeFrame(res, sessionEventFrame('state', sessionId, next, now()), signal))) return;
        fingerprint = nextFingerprint;
        lastFrameAt = Date.now();
      } else if (Date.now() - lastFrameAt >= heartbeatMs) {
        if (!(await writeFrame(res, ': ping\n\n', signal))) return;
        lastFrameAt = Date.now();
      }

      await wake;
      if (signal.aborted || res.destroyed || res.writableEnded) return;
      wake = armWait();
    }
  } finally {
    res.removeListener('close', onDisconnect);
    req.removeListener('aborted', onDisconnect);
    controller.abort();
    if (!res.writableEnded && !res.destroyed) {
      try {
        res.end();
      } catch {
        // The peer is already gone; nothing left to close.
      }
    }
  }
}
