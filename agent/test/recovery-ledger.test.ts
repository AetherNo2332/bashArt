import { test } from "node:test";
import assert from "node:assert/strict";
import type { Recovery, RecoveryEntry, Snapshot } from "../src/frames.js";
import {
  RecoveryError,
  activeRecoveryBranch,
  checkpointUsable,
  injectedMessageIds,
  pendingToolCalls,
  requireRecovery,
} from "../src/loop/host/recovery.js";

function sampleEntries(): RecoveryEntry[] {
  return [
    {
      id: "e1", parent_id: null, run_id: "run_01", role: "user", message_id: "msg_01",
      content: [{ type: "text", text: "hi" }, { type: "asset", ref: "asset_01", version: "v1", kind: "image" }],
    },
    {
      id: "e2", parent_id: "e1", run_id: "run_01", role: "assistant", content: [],
      tool_calls: [
        { call_id: "c1", name: "canvas.node.set", args: { k: "v" }, receipt_id: "r1" },
        { call_id: "c2", name: "canvas.node.get", args: {} },
      ],
    },
    {
      id: "e3", parent_id: "e2", run_id: "run_01", role: "tool", tool_call_id: "c1",
      name: "canvas.node.set", is_error: false, receipt_id: "r1",
      content: [{ type: "text", text: "ok" }],
    },
    {
      id: "e4", parent_id: "e3", run_id: "run_01", role: "injected", message_id: "msg_02",
      content: [{ type: "text", text: "context" }],
    },
    // Sibling branch from an earlier attempt: persisted but never active.
    {
      id: "e2b", parent_id: "e1", run_id: "run_00", role: "assistant", content: [],
      tool_calls: [{ call_id: "c9", name: "canvas.node.set", args: {} }],
    },
  ];
}

function sampleRecovery(overrides: Partial<Recovery> = {}): Recovery {
  return {
    format: "agent-recovery/v1",
    entries: sampleEntries(),
    leaf_id: "e4",
    injected_message_ids: ["msg_01", "msg_02"],
    confirmed_seq: 10,
    checkpoint: { id: "ck_1", summary: "summary", through_entry_id: "e3", confirmed_seq: 8 },
    ...overrides,
  };
}

function snapshotWith(recovery?: Recovery): Snapshot {
  return {
    run_id: "run_01", session_id: "sess_01", definition_id: "def_canvas", definition_version: 1,
    scope: { type: "canvas", id: "canvas_01" }, owner_user_id: "user_01", status: "running",
    model: { id: "model_a", context_window: 1000, max_output_tokens: 100 },
    input: { text: "hi" }, history: [{ role: "user", content: "display only" }],
    tools: [], budget: { max_steps: 1, max_cost_microcredits: 0 }, cancel_requested: false,
    ...(recovery ? { recovery } : {}),
  };
}

test("active branch follows the leaf parent chain and ignores sibling branches", () => {
  const branch = activeRecoveryBranch(sampleRecovery());
  assert.deepEqual(branch.map((e) => e.id), ["e1", "e2", "e3", "e4"]);
  assert.equal(branch[0]?.content[1]?.type, "asset");
  assert.equal((branch[0]?.content[1] as { version?: string }).version, "v1");
});

test("a null leaf is the explicit empty branch; broken links and cycles stop", () => {
  assert.deepEqual(activeRecoveryBranch(sampleRecovery({ leaf_id: null })), []);
  assert.throws(
    () => activeRecoveryBranch(sampleRecovery({ leaf_id: "e_missing" })),
    (err: unknown) => err instanceof RecoveryError && err.code === "broken_link",
  );
  const broken = sampleEntries();
  broken[1] = { ...broken[1]!, parent_id: "e_gone" };
  assert.throws(
    () => activeRecoveryBranch(sampleRecovery({ entries: broken })),
    (err: unknown) => err instanceof RecoveryError && err.code === "broken_link",
  );
  const cyclic: RecoveryEntry[] = [
    { id: "a", parent_id: "b", run_id: "r", role: "assistant", content: [], tool_calls: [] },
    { id: "b", parent_id: "a", run_id: "r", role: "assistant", content: [], tool_calls: [] },
  ];
  assert.throws(
    () => activeRecoveryBranch(sampleRecovery({ entries: cyclic, leaf_id: "a" })),
    (err: unknown) => err instanceof RecoveryError && err.code === "broken_link",
  );
});

test("pending tool calls exclude completed calls and discarded sibling branches", () => {
  const recovery = sampleRecovery();
  assert.deepEqual(pendingToolCalls(recovery).map((c) => c.call_id), ["c2"]);
  // Once c2 has a result on the active branch it is no longer pending.
  const withC2: Recovery = {
    ...recovery,
    entries: [
      ...recovery.entries,
      {
        id: "e5", parent_id: "e4", run_id: "run_01", role: "assistant", content: [],
        tool_calls: [{ call_id: "c3", name: "canvas.node.list", args: {} }],
      },
      {
        id: "e6", parent_id: "e5", run_id: "run_01", role: "tool", tool_call_id: "c3",
        name: "canvas.node.list", is_error: false, content: [{ type: "text", text: "done" }],
      },
      {
        id: "e7", parent_id: "e6", run_id: "run_01", role: "assistant", content: [],
        tool_calls: [{ call_id: "c4", name: "canvas.node.get", args: {} }],
      },
    ],
    leaf_id: "e7",
  };
  assert.deepEqual(pendingToolCalls(withC2).map((c) => c.call_id), ["c2", "c4"]);
});

test("checkpoint is usable only on the active branch and not ahead of confirmed_seq", () => {
  assert.equal(checkpointUsable(sampleRecovery()), true);
  assert.equal(checkpointUsable(sampleRecovery({ checkpoint: null })), false);
  assert.equal(checkpointUsable(sampleRecovery({ checkpoint: undefined })), false);
  const offBranch: Recovery = sampleRecovery({
    checkpoint: { id: "ck", summary: "s", through_entry_id: "e2b", confirmed_seq: 8 },
  });
  assert.equal(checkpointUsable(offBranch), false);
  const ahead: Recovery = sampleRecovery({
    checkpoint: { id: "ck", summary: "s", through_entry_id: "e3", confirmed_seq: 11 },
  });
  assert.equal(checkpointUsable(ahead), false);
});

test("injected message ids are exposed as a set for no-repeat injection", () => {
  const injected = injectedMessageIds(sampleRecovery());
  assert.equal(injected.has("msg_01"), true);
  assert.equal(injected.has("msg_02"), true);
  assert.equal(injected.has("msg_03"), false);
});

test("missing or unsupported recovery stops; history is never a recovery fallback", () => {
  assert.throws(
    () => requireRecovery(snapshotWith()),
    (err: unknown) => err instanceof RecoveryError && err.code === "missing_recovery",
  );
  const wrong = { ...sampleRecovery(), format: "agent-recovery/v0" } as unknown as Recovery;
  assert.throws(
    () => requireRecovery(snapshotWith(wrong)),
    (err: unknown) => err instanceof RecoveryError && err.code === "unsupported_recovery_format",
  );
  const recovery = sampleRecovery();
  assert.equal(requireRecovery(snapshotWith(recovery)), recovery);
});
