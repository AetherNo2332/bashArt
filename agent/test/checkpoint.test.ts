import { test } from "node:test";
import assert from "node:assert/strict";
import type { CompactionResult, Lease } from "../src/frames.js";
import { CheckpointGate, type CheckpointCandidate, type CompactionBridge } from "../src/loop/host/checkpoint.js";
import { candidateFromPiCompaction } from "../src/loop/pi/pi-compaction.js";
import { RunFailure } from "../src/worker/run-error.js";

const PROTOCOL = "agentprotocol/v1";
const lease: Lease = { run_id: "run_01", lease_id: "lease_01", fence: 1 };

function candidate(overrides: Partial<CheckpointCandidate> = {}): CheckpointCandidate {
  return {
    compactionId: "cmp_01",
    reason: "budget",
    summary: "short summary",
    replacesThroughIndex: 1,
    tokensBefore: 100,
    tokensAfter: 30,
    throughEntryId: "e2",
    ...overrides,
  };
}

function bridgeReturning(result: (id: string) => CompactionResult, calls?: Array<{ id: string; checkpoint: unknown }>): CompactionBridge {
  return {
    async compaction(_lease, compactionId, _reason, checkpoint) {
      calls?.push({ id: compactionId, checkpoint });
      return result(compactionId);
    },
  };
}

test("a candidate is built from Pi's native compaction result", () => {
  const built = candidateFromPiCompaction({
    runId: "run_01",
    summary: "native summary",
    firstKeptEntryId: "e3",
    tokensBefore: 100,
    tokensAfter: 40,
    branchEntryIds: ["e1", "e2", "e3", "e4"],
  });
  assert.equal(built.summary, "native summary");
  assert.equal(built.replacesThroughIndex, 1);
  assert.equal(built.throughEntryId, "e2");
  assert.equal(built.tokensBefore, 100);
  assert.equal(built.tokensAfter, 40);
  assert.equal(built.reason, "budget");
  assert.match(built.compactionId, /^cmp_[0-9a-f]{32}$/);
  assert.equal(
    built.compactionId,
    candidateFromPiCompaction({
      runId: "run_01",
      summary: "native summary",
      firstKeptEntryId: "e3",
      tokensBefore: 100,
      tokensAfter: 40,
      branchEntryIds: ["e1", "e2", "e3", "e4"],
    }).compactionId,
  );
  assert.throws(
    () =>
      candidateFromPiCompaction({
        runId: "run_01",
        summary: "s",
        firstKeptEntryId: "missing",
        tokensBefore: 1,
        branchEntryIds: ["e1"],
      }),
    /not on the active branch/,
  );
});

test("accepted compaction advances the confirmed checkpoint and sends the frozen checkpoint shape", async () => {
  const calls: Array<{ id: string; checkpoint: unknown }> = [];
  const gate = new CheckpointGate({ id: "ck_old", summary: "old", through_entry_id: "e0", confirmed_seq: 3 });
  const result = await gate.submit(
    bridgeReturning((id) => ({ type: "compaction.result", protocol: PROTOCOL, compaction_id: id, status: "accepted", checkpoint_id: "ck_new" }), calls),
    lease,
    candidate(),
    7,
  );
  assert.equal(result.status, "accepted");
  assert.equal(calls.length, 1);
  assert.deepEqual(calls[0], {
    id: "cmp_01",
    checkpoint: { summary: "short summary", replaces_through_index: 1, tokens_before: 100, tokens_after: 30 },
  });
  assert.deepEqual(gate.current, { id: "ck_new", summary: "short summary", throughEntryId: "e2", confirmedSeq: 7 });
});

test("rejected and stale answers fail closed and keep the old confirmed checkpoint", async () => {
  for (const status of ["rejected", "stale"] as const) {
    const gate = new CheckpointGate({ id: "ck_old", summary: "old", through_entry_id: "e0", confirmed_seq: 3 });
    await assert.rejects(
      () =>
        gate.submit(
          bridgeReturning((id) => ({ type: "compaction.result", protocol: PROTOCOL, compaction_id: id, status })),
          lease,
          candidate(),
          7,
        ),
      (error: unknown) => error instanceof RunFailure && error.code === (status === "stale" ? "stale_checkpoint" : "invalid_value"),
    );
    assert.deepEqual(gate.current, { id: "ck_old", summary: "old", throughEntryId: "e0", confirmedSeq: 3 });
  }
});

test("a stale confirmed sequence, missing id or mismatched compaction_id never advances the checkpoint", async () => {
  const gate = new CheckpointGate({ id: "ck_old", summary: "old", through_entry_id: "e0", confirmed_seq: 5 });
  await assert.rejects(
    () => gate.submit(bridgeReturning((id) => ({ type: "compaction.result", protocol: PROTOCOL, compaction_id: id, status: "accepted", checkpoint_id: "ck_new" })), lease, candidate(), 4),
    /move backwards/,
  );
  assert.equal(gate.current?.id, "ck_old");

  await assert.rejects(
    () => gate.submit(bridgeReturning((id) => ({ type: "compaction.result", protocol: PROTOCOL, compaction_id: id, status: "accepted" })), lease, candidate(), 9),
    /no checkpoint_id/,
  );
  assert.equal(gate.current?.id, "ck_old");

  await assert.rejects(
    () => gate.submit(bridgeReturning(() => ({ type: "compaction.result", protocol: PROTOCOL, compaction_id: "cmp_other", status: "accepted", checkpoint_id: "ck_new" })), lease, candidate(), 9),
    /does not match/,
  );
  assert.equal(gate.current?.id, "ck_old");
});

test("the bridge error leaves the old checkpoint in place", async () => {
  const gate = new CheckpointGate({ id: "ck_old", summary: "old", through_entry_id: "e0", confirmed_seq: 1 });
  const failing: CompactionBridge = {
    async compaction() {
      throw new Error("bridge down");
    },
  };
  await assert.rejects(() => gate.submit(failing, lease, candidate(), 2), /bridge down/);
  assert.deepEqual(gate.current, { id: "ck_old", summary: "old", throughEntryId: "e0", confirmedSeq: 1 });
});
