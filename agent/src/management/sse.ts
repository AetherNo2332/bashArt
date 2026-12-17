/**
 * Persistent Run SSE stream over the Node store (B02 §2, B01 §2).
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
import { eventDTO, rfc3339Nano, runDTO, type EventDTO } from './dto.js';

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

function runTerminal(status: string): boolean {
  return status === 'succeeded' || status === 'failed' || status === 'canceled';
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
      if (runTerminal(run.status) && cursor >= run.latestSeq) return;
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
