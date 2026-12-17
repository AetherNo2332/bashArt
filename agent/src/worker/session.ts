// Leased session scheduler. Resident sessions own leases (not execution
// slots): a bounded number of claim loops reserve capacity before claiming and
// hand a started lease to the run callback. Empty claims wait for the server's
// retry hint or a wake; shutdown stops new claims and drains active runs.

import type { Claim, ClaimResult } from "../frames.js";
import type { RunEvents } from "./event-scheduler.js";

export interface ClaimBridge {
  claim(slotsFree: number, signal?: AbortSignal): Promise<ClaimResult>;
}

export interface LeaseSessionOptions<B extends ClaimBridge> {
  concurrency: number;
  maxSessions: number;
  maxSessionsPerGroup: number;
  signal: AbortSignal;
  createBridge: (index: number) => B;
  run: (bridge: B, claim: Claim, signal: AbortSignal) => Promise<void>;
  onError: (runId: string, error: unknown) => void;
  events: RunEvents;
  /** Group key for resident fairness. Defaults to the run id. */
  groupOf?: (claim: Claim) => string;
  pollIntervalMs?: number;
  onState?: (active: number, reserved: number, maxSessions: number) => void;
}

export async function runLeaseSessions<B extends ClaimBridge>(options: LeaseSessionOptions<B>): Promise<void> {
  const capacity = options.maxSessions;
  const pollIntervalMs = options.pollIntervalMs ?? 5000;
  if (!Number.isSafeInteger(options.concurrency) || options.concurrency < 1 || options.concurrency > 64) {
    throw new Error("invalid scheduling concurrency");
  }
  if (!Number.isSafeInteger(capacity) || capacity < options.concurrency || capacity > 64) {
    throw new Error("invalid maxSessions: must be between concurrency and 64");
  }
  if (!Number.isSafeInteger(options.maxSessionsPerGroup) || options.maxSessionsPerGroup < 1) {
    throw new Error("invalid maxSessionsPerGroup");
  }
  const groupOf = options.groupOf ?? ((claim: Claim) => claim.run_id);
  const active = new Map<string, Promise<void>>();
  const groupCount = new Map<string, number>();
  let reserved = 0;

  const report = () => options.onState?.(active.size, reserved, capacity);

  const loops = Array.from({ length: options.concurrency }, async (_, index) => {
    const bridge = options.createBridge(index);
    while (!options.signal.aborted) {
      if (active.size + reserved >= capacity) {
        await options.events.wait("capacity", 5000, options.signal);
        continue;
      }
      reserved += 1;
      report();
      let result: ClaimResult;
      try {
        result = await bridge.claim(Math.max(1, capacity - active.size - reserved), options.signal);
      } catch (error) {
        reserved -= 1;
        report();
        if (!options.signal.aborted) options.onError("claim", error);
        await options.events.wait("dispatch", pollIntervalMs, options.signal);
        continue;
      }
      reserved -= 1;
      report();
      if (options.signal.aborted) {
        // A claim that arrives after shutdown is never started; the lease
        // expires durably on its own (never fabricate a terminal there).
        break;
      }
      const claim = result.claim;
      if (claim === null) {
        const wait = result.retry_after_ms > 0 ? result.retry_after_ms : pollIntervalMs;
        await options.events.wait("dispatch", wait, options.signal);
        continue;
      }
      const group = groupOf(claim);
      if (active.size >= capacity || (groupCount.get(group) ?? 0) >= options.maxSessionsPerGroup) {
        options.onError(claim.run_id, new Error("claim exceeded resident capacity for its group"));
        continue;
      }
      if (active.has(claim.run_id)) {
        options.onError(claim.run_id, new Error("duplicate active lease for run"));
        continue;
      }
      groupCount.set(group, (groupCount.get(group) ?? 0) + 1);
      const task = Promise.resolve()
        .then(() => options.run(bridge, claim, options.signal))
        .catch((error: unknown) => {
          if (!options.signal.aborted) options.onError(claim.run_id, error);
        })
        .finally(() => {
          active.delete(claim.run_id);
          const remaining = (groupCount.get(group) ?? 1) - 1;
          if (remaining > 0) groupCount.set(group, remaining);
          else groupCount.delete(group);
          options.events.wake("capacity");
          report();
        });
      active.set(claim.run_id, task);
      report();
    }
  });

  await Promise.allSettled(loops);
  // Drain: stop new claims, but let leases already started reach their own
  // terminal/cleanup state before the server exits.
  await Promise.allSettled([...active.values()]);
}
