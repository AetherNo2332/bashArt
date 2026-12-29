import { test } from "node:test";
import assert from "node:assert/strict";
import { BridgeError } from "../src/bridge.js";
import type { BridgeEvent, EventsResult, Lease } from "../src/frames.js";
import { EventOutbox, eventIdFor } from "../src/loop/host/events.js";

const PROTOCOL = "agentprotocol/v1";
const lease: Lease = { run_id: "run_01", lease_id: "lease_01", fence: 1 };

function eventResult(accepted: number, latestSeq: number): EventsResult {
  return { type: "events.result", protocol: PROTOCOL, accepted, latest_seq: latestSeq };
}

test("event ids are deterministic per (run, scope, ordinal)", () => {
  const a = eventIdFor("run_01", "step:s1", 0);
  assert.equal(a, eventIdFor("run_01", "step:s1", 0));
  assert.notEqual(a, eventIdFor("run_01", "step:s1", 1));
  assert.notEqual(a, eventIdFor("run_01", "step:s2", 0));
  assert.notEqual(a, eventIdFor("run_02", "step:s1", 0));
  assert.match(a, /^ev_[0-9a-f]{32}$/);
  assert.throws(() => eventIdFor("run_01", "s", -1), RangeError);
});

test("the outbox deduplicates identical ids and rejects different content under the same id", () => {
  const outbox = new EventOutbox({
    bridge: {
      async events() {
        return eventResult(0, 0);
      },
    },
    lease,
    runId: "run_01",
  });
  const first = outbox.add("step:s1", 0, { kind: "text_delta", text: "a" });
  assert.equal(first, outbox.add("step:s1", 0, { kind: "text_delta", text: "a" }));
  assert.equal(outbox.pendingCount, 1);
  assert.throws(() => outbox.add("step:s1", 0, { kind: "text_delta", text: "b" }), /different content/);
  assert.equal(outbox.pendingCount, 1);
});

test("flush sends bounded batches and applies only accepted counts and latest_seq", async () => {
  const batches: BridgeEvent[][] = [];
  const results = [eventResult(1, 10), eventResult(1, 11), eventResult(0, 11)];
  const outbox = new EventOutbox({
    bridge: {
      async events(_lease, events) {
        batches.push(events);
        return results.shift() ?? eventResult(0, 0);
      },
    },
    lease,
    runId: "run_01",
    maxBatch: 2,
  });
  outbox.add("s", 0, { kind: "text_delta", text: "a" });
  outbox.add("s", 1, { kind: "text_delta", text: "b" });
  outbox.add("s", 2, { kind: "text_delta", text: "c" });
  const outcome = await outbox.flush();
  assert.deepEqual(outcome, { accepted: 2, latestSeq: 11 });
  assert.equal(outbox.confirmedSeq, 11);
  assert.equal(outbox.pendingCount, 1);
  assert.deepEqual(batches[0]?.map((event) => event.text), ["a", "b"]);
  assert.deepEqual(batches[1]?.map((event) => event.text), ["b", "c"]);
});

test("zero accepted stops without a busy loop and keeps pending events", async () => {
  let calls = 0;
  const outbox = new EventOutbox({
    bridge: {
      async events() {
        calls += 1;
        return eventResult(0, 5);
      },
    },
    lease,
    runId: "run_01",
  });
  outbox.add("s", 0, { kind: "status", status: "waiting" });
  const outcome = await outbox.flush();
  assert.equal(calls, 1);
  assert.deepEqual(outcome, { accepted: 0, latestSeq: 5 });
  assert.equal(outbox.confirmedSeq, 5);
  assert.equal(outbox.pendingCount, 1);
});

test("out-of-range accepted counts and regressed latest_seq are rejected", async () => {
  const tooMany = new EventOutbox({
    bridge: {
      async events() {
        return eventResult(2, 1);
      },
    },
    lease,
    runId: "run_01",
  });
  tooMany.add("s", 0, { kind: "text_delta", text: "a" });
  await assert.rejects(() => tooMany.flush(), /accepted count is out of range/);

  const regressing = new EventOutbox({
    bridge: {
      async events() {
        return eventResult(0, 3);
      },
    },
    lease,
    runId: "run_01",
  });
  regressing.add("s", 0, { kind: "text_delta", text: "a" });
  await regressing.flush();
  // A second bridge response may not move latest_seq backwards.
  (regressing as unknown as { bridge: { events: () => Promise<EventsResult> } }).bridge = {
    async events() {
      return eventResult(0, 2);
    },
  };
  await assert.rejects(() => regressing.flush(), /latest_seq regressed/);
});

test("flush refuses to send after the run signal was aborted", async () => {
  let calls = 0;
  const controller = new AbortController();
  const outbox = new EventOutbox({
    bridge: {
      async events() {
        calls += 1;
        return eventResult(1, 1);
      },
    },
    lease,
    runId: "run_01",
  });
  outbox.add("s", 0, { kind: "text_delta", text: "a" });
  controller.abort();
  await assert.rejects(
    () => outbox.flush(controller.signal),
    (error: unknown) => error instanceof BridgeError && error.code === "canceled",
  );
  assert.equal(calls, 0);
});
