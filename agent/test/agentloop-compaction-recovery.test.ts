import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import type { Lease, Recovery, Snapshot } from "../src/frames.js";
import type { LoopCapabilities, LoopRunInput } from "../src/loop/contract/generated.js";
import type { LoopHost, LoopProvider } from "../src/loop/contract/ports.js";
import { HostLoopSession } from "../src/loop/host/run-session.js";
import { candidateFromPiCompaction } from "../src/loop/pi/pi-compaction.js";
import { assistantTurnsOnBranch, planRecovery } from "../src/loop/host/recovery.js";
import { stepIdFor } from "../src/loop/host/model-stream.js";
import { buildPiSessionEntriesFromLoopInput } from "../src/loop/pi/pi-recovery.js";

const PROTOCOL = "agentprotocol/v1";
const lease: Lease = { run_id: "run_after", lease_id: "lease_01", fence: 1 };
const capabilities: LoopCapabilities = {
  tool_ordering: "sequential",
  durable_session: "none",
  resume_from_transcript: true,
  compaction: "external",
  parallel_tool_calls: false,
};

function snapshotAfterCompaction(): Snapshot {
  const recovery: Recovery = {
    format: "agent-recovery/v1",
    entries: [
      { id: "e1", parent_id: null, run_id: "run_prev", role: "user", content: [{ type: "text", text: "first question" }] },
      { id: "e2", parent_id: "e1", run_id: "run_prev", role: "assistant", content: [{ type: "text", text: "the recent answer" }] },
      { id: "e3", parent_id: "e2", run_id: "run_after", role: "user", content: [{ type: "text", text: "next question" }] },
    ],
    leaf_id: "e3",
    injected_message_ids: [],
    confirmed_seq: 12,
    checkpoint: {
      id: "ck_confirmed",
      summary: "SINGLE_CONFIRMED_SUMMARY",
      through_entry_id: "e1",
      confirmed_seq: 10,
    },
  };
  return {
    run_id: "run_after",
    session_id: "sess_01",
    definition_id: "def_01",
    definition_version: 1,
    scope: { type: "canvas", id: "canvas_01" },
    owner_user_id: "user_01",
    status: "running",
    model: { id: "model_a", context_window: 1000, max_output_tokens: 100 },
    input: { text: "next question" },
    history: [],
    tools: [],
    budget: { max_steps: 8, max_cost_microcredits: 0 },
    cancel_requested: false,
    recovery,
  };
}

test("after a confirmed checkpoint the restored request has one summary and one recent answer", async () => {
  const base = await mkdtemp(join(tmpdir(), "bashart-compaction-recovery-"));
  const snapshot = snapshotAfterCompaction();
  let captured: LoopRunInput | undefined;
  const provider: LoopProvider = {
    id: "fake-loop",
    capabilities,
    async run(input: LoopRunInput): Promise<{ status: "succeeded"; final_text: string }> {
      captured = input;
      return { status: "succeeded", final_text: "ok" };
    },
  };
  const session = new HostLoopSession({
    snapshot,
    bridge: {
      async modelStep() {
        throw new Error("the captured provider does not issue model steps");
      },
    },
    lease,
    workRoot: join(base, "work"),
    provider,
  });
  try {
    const outcome = await session.execute(new AbortController().signal);
    assert.deepEqual(outcome, { status: "succeeded", finalText: "ok" });
    assert.ok(captured);
    assert.equal(captured.recovery_checkpoint?.summary, "SINGLE_CONFIRMED_SUMMARY");
    assert.equal(captured.recovery_checkpoint?.through_entry_id, "e1");
    assert.equal(captured.continue, true, "the current run's input was already injected");
    assert.deepEqual(
      captured.transcript.map((message) => message.role),
      ["assistant", "user"],
    );
    const transcriptText = JSON.stringify(captured.transcript);
    assert.equal(transcriptText.includes("SINGLE_CONFIRMED_SUMMARY"), false, "the summary is not duplicated as a message");
    assert.equal(transcriptText.split("the recent answer").length - 1, 1);

    const entries = buildPiSessionEntriesFromLoopInput(captured);
    const compactionEntries = entries.filter((entry) => entry.type === "compaction");
    assert.equal(compactionEntries.length, 1);
    if (compactionEntries[0]?.type === "compaction") {
      assert.equal(compactionEntries[0].summary, "SINGLE_CONFIRMED_SUMMARY");
    }
    const serialized = JSON.stringify(entries);
    assert.equal(serialized.split("SINGLE_CONFIRMED_SUMMARY").length - 1, 1);
    assert.equal(serialized.split("the recent answer").length - 1, 1);
    assert.equal(serialized.includes("first question"), false, "the replaced turn is gone");
  } finally {
    await session.dispose();
    await rm(base, { recursive: true, force: true });
  }
});

test("the first post-compaction step index counts only restored assistant turns", async () => {
  const base = await mkdtemp(join(tmpdir(), "bashart-compaction-step-"));
  const snapshot = snapshotAfterCompaction();
  const plan = planRecovery(snapshot);
  assert.equal(assistantTurnsOnBranch(plan), 1);
  assert.ok(plan.checkpoint);
  const seen: Array<{ stepId: string; stepIndex: number; text: string }> = [];
  const provider: LoopProvider = {
    id: "fake-loop",
    capabilities,
    async run(input, host: LoopHost) {
      const turn = await host.modelTurn({
        messages: input.transcript.filter((message) => message.role === "user" || message.role === "assistant"),
        tools: [],
      });
      return { status: "succeeded", final_text: turn.text };
    },
  };
  const session = new HostLoopSession({
    snapshot,
    bridge: {
      async modelStep(_lease: Lease, stepId: string, stepIndex: number, request: { messages: Array<{ content: string }> }) {
        seen.push({ stepId, stepIndex, text: request.messages.map((message) => message.content).join("\n") });
        return {
          type: "model-step.result" as const,
          protocol: PROTOCOL,
          step_id: stepId,
          status: "completed" as const,
          message: { text: "ok", tool_calls: [] },
          usage: { input_tokens: 1, output_tokens: 1 },
          stop_reason: "stop" as const,
          cost_microcredits: 0,
        };
      },
    },
    lease,
    workRoot: join(base, "work"),
    provider,
  });
  try {
    const outcome = await session.execute(new AbortController().signal);
    assert.deepEqual(outcome, { status: "succeeded", finalText: "ok" });
    assert.equal(seen.length, 1);
    assert.equal(seen[0]?.stepIndex, 1);
    assert.equal(seen[0]?.stepId, stepIdFor("run_after", 1));
    // One compacted transcript: only the recent answer and the current input
    // enter this new model request; the replaced turn and the summary as a
    // second copy are both absent.
    assert.equal(seen[0]?.text.includes("SINGLE_CONFIRMED_SUMMARY"), false);
    assert.equal(seen[0]?.text.split("the recent answer").length - 1, 1);
    assert.equal(seen[0]?.text.includes("first question"), false);
  } finally {
    await session.dispose();
    await rm(base, { recursive: true, force: true });
  }
});

test("pi compaction replacesThroughIndex ignores non-message branch metadata entries", () => {
  // Mirrors real Pi sessions: model_change + thinking_level_change precede the
  // first restored message. Counting them shifts index:5 to index:7 and drops
  // the kept turn verbatim (live acceptance session 16b90edc, turn 4).
  const branchEntries = [
    { id: "mc_0", type: "model_change" },
    { id: "tl_0", type: "thinking_level_change" },
    { id: "m_0", type: "message" },
    { id: "m_1", type: "message" },
    { id: "m_2", type: "message" },
    { id: "m_3", type: "message" },
    { id: "m_4", type: "message" },
    { id: "m_5", type: "message" },
    { id: "m_6", type: "message" },
    { id: "m_7", type: "message" },
  ];
  const candidate = candidateFromPiCompaction({
    runId: "run_cutpoint",
    summary: "SUMMARY_WITHOUT_BATCH_B",
    firstKeptEntryId: "m_6",
    tokensBefore: 112201,
    tokensAfter: 23374,
    branchEntryIds: branchEntries.map((entry) => entry.id),
    branchEntries,
  });
  assert.equal(candidate.replacesThroughIndex, 5);
  assert.equal(candidate.throughEntryId, "m_5");

  // Even when a metadata entry sits immediately before the kept turn, the
  // replaced index still points at the last summarized message entry.
  const withMidMeta = [
    ...branchEntries.slice(0, 8),
    { id: "mc_mid", type: "model_change" },
    ...branchEntries.slice(8),
  ];
  const midCandidate = candidateFromPiCompaction({
    runId: "run_cutpoint",
    summary: "SUMMARY_WITHOUT_BATCH_B",
    firstKeptEntryId: "mc_mid",
    tokensBefore: 112201,
    tokensAfter: 23374,
    branchEntryIds: withMidMeta.map((entry) => entry.id),
    branchEntries: withMidMeta,
  });
  assert.equal(midCandidate.replacesThroughIndex, 5);
  assert.equal(midCandidate.throughEntryId, "m_5");
});
