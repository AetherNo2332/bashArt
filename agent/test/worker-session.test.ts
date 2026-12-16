import { test } from "node:test";
import assert from "node:assert/strict";
import { EventScheduler, RunEvents } from "../src/worker/event-scheduler.js";
import { runLeaseSessions, type ClaimBridge } from "../src/worker/session.js";
import type { Claim, ClaimResult } from "../src/frames.js";

const PROTOCOL = "agentprotocol/v1";

function claimOf(runId: string, fence = 1): Claim {
  return { run_id: runId, lease_id: `lease_${runId}`, fence, lease_expires_at: "2026-12-17T00:00:00Z" };
}

function resultOf(claim: Claim | null, retryAfterMs = 0): ClaimResult {
  return { type: "claim.result", protocol: PROTOCOL, claim, retry_after_ms: retryAfterMs };
}

function deferred<T = void>(): { promise: Promise<T>; resolve: (value?: T) => void } {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((r) => {
    resolve = r;
  });
  return { promise, resolve: (value?: T) => resolve(value as T) };
}

interface VoidGate {
  promise: Promise<void>;
  resolve: (value?: void) => void;
}

async function waitFor(predicate: () => boolean, timeoutMs = 1500): Promise<void> {
  const start = Date.now();
  while (!predicate()) {
    if (Date.now() - start > timeoutMs) throw new Error("waitFor timed out");
    await new Promise((resolve) => setTimeout(resolve, 5));
  }
}

test("EventScheduler is fair, bounded and abort removes a queued step", async () => {
  const scheduler = new EventScheduler(2);
  const gates: VoidGate[] = [deferred(), deferred(), deferred(), deferred()];
  const started: number[] = [];
  const tasks = gates.map((gate, index) =>
    scheduler.step(index % 2 === 0 ? "a" : "b", async () => {
      started.push(index);
      await gate.promise;
      return index;
    }),
  );
  await waitFor(() => scheduler.active === 2);
  assert.equal(started.length, 2);
  assert.ok(scheduler.peak <= 2);
  assert.equal(scheduler.queued, 2);

  const controller = new AbortController();
  const queued = scheduler.step("c", async () => "never", controller.signal);
  assert.equal(scheduler.queued, 3);
  controller.abort(new Error("stop"));
  await assert.rejects(queued, /stop/);
  assert.equal(scheduler.queued, 2);

  for (const gate of gates) gate.resolve();
  const resolved = await Promise.all(tasks);
  assert.deepEqual(resolved, [0, 1, 2, 3]);
  assert.ok(scheduler.peak <= 2);
  assert.equal(scheduler.active, 0);
});

test("RunEvents.wait cleans its listener on wake, abort and timeout", async () => {
  const events = new RunEvents();
  const controller = new AbortController();
  const waiting = events.wait("capacity", 60_000, controller.signal);
  assert.equal(events.size, 1);
  controller.abort();
  await waiting;
  assert.equal(events.size, 0);

  const woke = events.wait("dispatch", 60_000);
  assert.equal(events.size, 1);
  events.wake("dispatch");
  await woke;
  assert.equal(events.size, 0);

  await events.wait("capacity", 5);
  assert.equal(events.size, 0);
});

test("an empty claim waits for the retry hint, and shutdown stops new claims promptly", async () => {
  const events = new RunEvents();
  const controller = new AbortController();
  let claims = 0;
  const bridge: ClaimBridge = {
    async claim() {
      claims++;
      return resultOf(null, 25);
    },
  };
  const errors: unknown[] = [];
  const started = Date.now();
  const pending = runLeaseSessions({
    concurrency: 1,
    maxSessions: 1,
    maxSessionsPerGroup: 1,
    signal: controller.signal,
    createBridge: () => bridge,
    run: async () => {},
    onError: (_runId, error) => errors.push(error),
    events,
  });
  await new Promise((resolve) => setTimeout(resolve, 120));
  controller.abort();
  await pending;
  const elapsed = Date.now() - started;
  assert.deepEqual(errors, []);
  assert.ok(claims >= 1 && claims <= 12, `claim polling was not bounded: ${claims}`);
  assert.ok(elapsed < 1000, `shutdown waited too long: ${elapsed}ms`);
});

test("a failed claim returns its reserved slot", async () => {
  const events = new RunEvents();
  const controller = new AbortController();
  let calls = 0;
  const bridge: ClaimBridge = {
    async claim() {
      calls++;
      if (calls === 1) throw new Error("boom");
      return resultOf(null, 10);
    },
  };
  const states: Array<[number, number, number]> = [];
  const errors: unknown[] = [];
  const pending = runLeaseSessions({
    concurrency: 1,
    maxSessions: 1,
    maxSessionsPerGroup: 1,
    signal: controller.signal,
    createBridge: () => bridge,
    run: async () => {},
    onError: (_runId, error) => errors.push(error),
    events,
    pollIntervalMs: 10,
    onState: (active, reserved, maxSessions) => states.push([active, reserved, maxSessions]),
  });
  await waitFor(() => calls >= 2);
  controller.abort();
  await pending;
  assert.equal(errors.length, 1);
  assert.ok(states.some(([active, reserved]) => active === 0 && reserved === 1), "reservation was not observed");
  assert.equal(states.at(-1)?.[1], 0, "reserved slot must be returned after a failed claim");
});

test("group limit refuses an excess lease for the same group while another group proceeds", async () => {
  const events = new RunEvents();
  const controller = new AbortController();
  const queue: Array<Claim | null> = [claimOf("a1"), claimOf("b1"), claimOf("c1"), null];
  let index = 0;
  const bridge: ClaimBridge = {
    async claim() {
      const next = queue[Math.min(index, queue.length - 1)] ?? null;
      index++;
      return resultOf(next, next === null ? 50 : 0);
    },
  };
  const gates = new Map<string, VoidGate>();
  const started: string[] = [];
  const errors: string[] = [];
  const pending = runLeaseSessions({
    concurrency: 3,
    maxSessions: 3,
    maxSessionsPerGroup: 1,
    signal: controller.signal,
    createBridge: () => bridge,
    run: async (_bridge, claim) => {
      started.push(claim.run_id);
      const gate = deferred();
      gates.set(claim.run_id, gate);
      await gate.promise;
    },
    onError: (runId, error) => errors.push(`${runId}:${error instanceof Error ? error.message : String(error)}`),
    events,
    groupOf: (claim) => (claim.run_id.startsWith("a") || claim.run_id.startsWith("b") ? "g1" : "g2"),
  });
  await waitFor(() => started.length >= 2 && errors.length >= 1);
  await new Promise((resolve) => setTimeout(resolve, 30));
  assert.deepEqual([...started].sort(), ["a1", "c1"]);
  assert.ok(errors.some((message) => message.includes("capacity")), `unexpected errors: ${errors.join(",")}`);
  for (const gate of gates.values()) gate.resolve();
  controller.abort();
  await pending;
});

test("shutdown drains an active run and never starts a lease claimed after abort", async () => {
  const events = new RunEvents();
  const controller = new AbortController();
  const gate = deferred();
  const started: string[] = [];
  const claimGate = deferred<ClaimResult>();
  const bridge: ClaimBridge = {
    async claim() {
      return claimGate.promise;
    },
  };
  const pending = runLeaseSessions({
    concurrency: 1,
    maxSessions: 1,
    maxSessionsPerGroup: 1,
    signal: controller.signal,
    createBridge: () => bridge,
    run: async (_bridge, claim) => {
      started.push(claim.run_id);
      await gate.promise;
    },
    onError: () => {},
    events,
  });
  // First claim resolves with a lease, wait until the run actually starts.
  claimGate.resolve(resultOf(claimOf("r1")));
  await waitFor(() => started.length === 1);

  // While the run is draining, abort: no new claim may start a run.
  controller.abort();
  gate.resolve();
  await pending;
  assert.deepEqual(started, ["r1"]);
});
