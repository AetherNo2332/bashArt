// Confirmed event outbox for the frozen events.request/events.result frames.
//
// Event ids are deterministic for (run, scope, ordinal) so replaying a step or
// a restarted run regenerates the same ids and the server can deduplicate.
// Local sequence state only advances from a validated server response:
// `accepted` removes exactly that many in-order pending events, and
// `latest_seq` is the only source of the confirmed cursor (it may never go
// backwards). Pending events stay queued until the server accepts them.

import { createHash } from "node:crypto";
import { BridgeError } from "../../bridge.js";
import type { BridgeEvent, EventsResult, Lease } from "../../frames.js";
import { RunFailure } from "../../worker/run-error.js";

export interface EventsBridge {
  events(lease: Lease, events: BridgeEvent[], signal?: AbortSignal): Promise<EventsResult>;
}

export interface EventOutboxOptions {
  bridge: EventsBridge;
  lease: Lease;
  runId: string;
  maxBatch?: number;
  /** Server-confirmed cursor already known from the snapshot (monotonic floor). */
  initialConfirmedSeq?: number;
}

export interface FlushOutcome {
  /** Number of this outbox's pending events accepted by this flush call. */
  accepted: number;
  /** Latest server-confirmed event sequence (monotonic). */
  latestSeq: number;
}

export function eventIdFor(runId: string, scope: string, ordinal: number): string {
  if (!Number.isSafeInteger(ordinal) || ordinal < 0) throw new RangeError("event ordinal must be a non-negative integer");
  const digest = createHash("sha256")
    .update(`${runId}\u0000${scope}\u0000${ordinal}`)
    .digest("hex")
    .slice(0, 32);
  return `ev_${digest}`;
}

type EventDraft = Omit<BridgeEvent, "event_id">;

export class EventOutbox {
  private readonly bridge: EventsBridge;
  private readonly lease: Lease;
  private readonly runId: string;
  private readonly maxBatch: number;
  private readonly pending: BridgeEvent[] = [];
  private readonly seen = new Map<string, string>();
  private latestSeqValue = 0;

  constructor(options: EventOutboxOptions) {
    this.bridge = options.bridge;
    this.lease = options.lease;
    this.runId = options.runId;
    const maxBatch = options.maxBatch ?? 64;
    if (!Number.isSafeInteger(maxBatch) || maxBatch < 1 || maxBatch > 256) {
      throw new Error("invalid event outbox batch size");
    }
    this.maxBatch = maxBatch;
    const initial = options.initialConfirmedSeq ?? 0;
    if (!Number.isSafeInteger(initial) || initial < 0) throw new Error("invalid initial confirmed sequence");
    this.latestSeqValue = initial;
  }

  /** Server-confirmed latest event sequence; starts at 0 (nothing confirmed). */
  get confirmedSeq(): number {
    return this.latestSeqValue;
  }

  get pendingCount(): number {
    return this.pending.length;
  }

  /**
   * Enqueues one event under a deterministic id. Re-adding the same id with
   * the same body is a no-op (idempotent replay); a different body under an
   * existing id is rejected before it can reach the server.
   */
  add(scope: string, ordinal: number, draft: EventDraft): string {
    const eventId = eventIdFor(this.runId, scope, ordinal);
    const body = JSON.stringify(draft);
    const previous = this.seen.get(eventId);
    if (previous !== undefined) {
      if (previous !== body) {
        throw new RunFailure("duplicate_id", `event ${eventId} was already queued with different content`);
      }
      return eventId;
    }
    this.seen.set(eventId, body);
    this.pending.push({ event_id: eventId, ...draft });
    return eventId;
  }

  /**
   * Sends pending events in bounded batches and applies only server-confirmed
   * results. If the server accepts zero events the flush stops (no busy loop)
   * and leaves the pending queue intact for a later retry.
   */
  async flush(signal?: AbortSignal): Promise<FlushOutcome> {
    let totalAccepted = 0;
    while (this.pending.length > 0) {
      if (signal?.aborted) throw new BridgeError("canceled", "run stopped", false);
      const batch = this.pending.slice(0, this.maxBatch);
      const result = await this.bridge.events(this.lease, batch, signal);
      const accepted = result.accepted;
      if (!Number.isSafeInteger(accepted) || accepted < 0 || accepted > batch.length) {
        throw new RunFailure("invalid_frame", "events.result accepted count is out of range");
      }
      if (!Number.isSafeInteger(result.latest_seq) || result.latest_seq < this.latestSeqValue) {
        throw new RunFailure("invalid_frame", "events.result latest_seq regressed or is invalid");
      }
      this.latestSeqValue = result.latest_seq;
      if (accepted === 0) break;
      this.pending.splice(0, accepted);
      totalAccepted += accepted;
    }
    return { accepted: totalAccepted, latestSeq: this.latestSeqValue };
  }
}
