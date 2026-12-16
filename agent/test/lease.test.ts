import { test } from "node:test";
import assert from "node:assert/strict";
import { BridgeError } from "../src/bridge.js";
import { LeaseKeeper, type RenewingBridge } from "../src/worker/lease.js";
import type { Lease, RenewResult } from "../src/frames.js";

const PROTOCOL = "agentprotocol/v1";
const lease: Lease = { run_id: "run_01", lease_id: "lease_01", fence: 1 };

class FakeTimers {
  time = 0;
  now = (): number => this.time;
  private sequence = 0;
  private timers = new Map<number, { at: number; fn: () => void }>();

  setTimeout = (fn: () => void, ms: number): unknown => {
    const id = ++this.sequence;
    this.timers.set(id, { at: this.time + ms, fn });
    return id;
  };

  clearTimeout = (handle: unknown): void => {
    this.timers.delete(handle as number);
  };

  get pending(): number {
    return this.timers.size;
  }

  async advance(ms: number): Promise<void> {
    const target = this.time + ms;
    for (;;) {
      const due = [...this.timers.entries()]
        .filter(([, timer]) => timer.at <= target)
        .sort((a, b) => a[1].at - b[1].at)[0];
      if (!due) break;
      this.time = due[1].at;
      this.timers.delete(due[0]);
      due[1].fn();
      for (let i = 0; i < 10; i++) await Promise.resolve();
    }
    this.time = target;
  }
}

function okRenew(timers: FakeTimers, cancelRequested = false): RenewingBridge {
  return {
    async renew(): Promise<RenewResult> {
      return {
        type: "renew.result",
        protocol: PROTOCOL,
        lease_expires_at: new Date(timers.now() + 3000).toISOString(),
        cancel_requested: cancelRequested,
      };
    },
  };
}

test("renews before expiry, keeps the run alive and releases its timer on stop", async () => {
  const timers = new FakeTimers();
  let calls = 0;
  const bridge: RenewingBridge = {
    async renew() {
      calls++;
      return {
        type: "renew.result",
        protocol: PROTOCOL,
        lease_expires_at: new Date(timers.now() + 3000).toISOString(),
        cancel_requested: false,
      };
    },
  };
  const keeper = new LeaseKeeper({ bridge, lease, ttlMs: 3000, timers });
  keeper.start();
  assert.equal(timers.pending, 1);
  await timers.advance(1000);
  assert.equal(calls, 1);
  assert.equal(keeper.signal.aborted, false);
  await timers.advance(1000);
  assert.equal(calls, 2);
  keeper.stop();
  assert.equal(timers.pending, 0);
  await timers.advance(10_000);
  assert.equal(calls, 2, "no renewal after stop");
});

test("cancel_requested aborts local work with a stop error", async () => {
  const timers = new FakeTimers();
  const keeper = new LeaseKeeper({ bridge: okRenew(timers, true), lease, ttlMs: 3000, timers });
  keeper.start();
  await timers.advance(1000);
  assert.equal(keeper.signal.aborted, true);
  assert.equal((keeper.signal.reason as BridgeError).code, "canceled");
  keeper.stop();
  assert.equal(timers.pending, 0);
});

test("a stop-class renew failure aborts immediately and keeps its code", async () => {
  const timers = new FakeTimers();
  const bridge: RenewingBridge = {
    async renew() {
      throw new BridgeError("lease_lost", "fence rejected", false);
    },
  };
  const keeper = new LeaseKeeper({ bridge, lease, ttlMs: 3000, timers });
  keeper.start();
  await timers.advance(1000);
  assert.equal(keeper.signal.aborted, true);
  assert.equal((keeper.signal.reason as BridgeError).code, "lease_lost");
  assert.equal(timers.pending, 0);
});

test("retryable renewal failures retry inside the ttl", async () => {
  const timers = new FakeTimers();
  let calls = 0;
  const bridge: RenewingBridge = {
    async renew() {
      calls++;
      if (calls === 1) throw new BridgeError("unavailable", "bridge down", true);
      return {
        type: "renew.result",
        protocol: PROTOCOL,
        lease_expires_at: new Date(timers.now() + 3000).toISOString(),
        cancel_requested: false,
      };
    },
  };
  const keeper = new LeaseKeeper({ bridge, lease, ttlMs: 3000, timers });
  keeper.start();
  await timers.advance(1000);
  assert.equal(calls, 1);
  assert.equal(keeper.signal.aborted, false);
  await timers.advance(250);
  assert.equal(calls, 2);
  assert.equal(keeper.signal.aborted, false);
  keeper.stop();
});

test("exhausted lease expiry aborts with lease_lost and clears timers", async () => {
  const timers = new FakeTimers();
  let calls = 0;
  const bridge: RenewingBridge = {
    async renew() {
      calls++;
      throw new BridgeError("unavailable", "bridge down", true);
    },
  };
  const keeper = new LeaseKeeper({ bridge, lease, ttlMs: 900, timers });
  keeper.start();
  await timers.advance(3000);
  assert.equal(keeper.signal.aborted, true);
  assert.equal((keeper.signal.reason as BridgeError).code, "lease_lost");
  assert.equal(timers.pending, 0);
  const callsAtExpiry = calls;
  await timers.advance(10_000);
  assert.equal(calls, callsAtExpiry);
  keeper.stop();
});
