import { test } from "node:test";
import assert from "node:assert/strict";
import type { Recovery, RecoveryEntry, Snapshot } from "../src/frames.js";
import { CANONICAL_CONTENT_PREFIX, decodeCanonicalContent } from "../src/loop/host/content.js";
import { RecoveryError } from "../src/loop/host/recovery.js";
import {
  assistantTurnsOnBranch,
  planRecovery,
  pendingCallsOnBranch,
  recoveryContent,
  recoveryText,
} from "../src/loop/host/recovery.js";
import { buildPiRestoreEntries } from "../src/loop/pi/pi-recovery.js";

function entry(overrides: Partial<RecoveryEntry> & Pick<RecoveryEntry, "id" | "role">): RecoveryEntry {
  return {
    parent_id: null,
    run_id: "run_01",
    content: [{ type: "text", text: "text" }],
    ...overrides,
  };
}

function recoveryOf(entries: RecoveryEntry[], overrides: Partial<Recovery> = {}): Recovery {
  return {
    format: "agent-recovery/v1",
    entries,
    leaf_id: entries.at(-1)?.id ?? null,
    injected_message_ids: [],
    confirmed_seq: 1,
    ...overrides,
  };
}

function snapshotOf(recovery?: Recovery, inputText = "hi"): Snapshot {
  return {
    run_id: "run_01",
    session_id: "sess_01",
    definition_id: "def_01",
    definition_version: 1,
    scope: { type: "canvas", id: "canvas_01" },
    owner_user_id: "user_01",
    status: "running",
    model: { id: "model_a", context_window: 1000, max_output_tokens: 100 },
    input: { text: inputText },
    history: [{ role: "user", content: "display only" }],
    tools: [],
    budget: { max_steps: 4, max_cost_microcredits: 100 },
    cancel_requested: false,
    ...(recovery ? { recovery } : {}),
  };
}

test("missing recovery is rejected and history is never used as a fallback", () => {
  assert.throws(
    () => planRecovery(snapshotOf()),
    (error: unknown) => error instanceof RecoveryError && error.code === "missing_recovery",
  );
});

test("the active branch ignores siblings, keeps tool pairs and filters by injected markers", () => {
  const e1 = entry({
    id: "e1",
    parent_id: null,
    role: "user",
    message_id: "msg_01",
    content: [{ type: "text", text: "hi" }],
  });
  const e2 = entry({ id: "e2", parent_id: "e1", role: "assistant", content: [{ type: "text", text: "calling" }], tool_calls: [{ call_id: "c1", name: "tool.a", args: {} }] });
  const e3 = entry({ id: "e3", parent_id: "e2", role: "tool", content: [{ type: "text", text: "ok" }], tool_call_id: "c1", name: "tool.a", is_error: false });
  const e4 = entry({ id: "e4", parent_id: "e1", role: "assistant", content: [{ type: "text", text: "sibling" }], tool_calls: [] });
  const e5 = entry({ id: "e5", parent_id: "e3", role: "user", message_id: "msg_02", content: [{ type: "text", text: "not yet injected" }] });
  const e6 = entry({ id: "e6", parent_id: "e5", role: "injected", message_id: "msg_03", content: [{ type: "text", text: "context" }] });
  const recovery = recoveryOf([e1, e2, e3, e4, e5, e6], {
    leaf_id: "e6",
    injected_message_ids: ["msg_01", "msg_03"],
  });

  const plan = planRecovery(snapshotOf(recovery, "hi"));
  assert.deepEqual(plan.branch.map((item) => item.id), ["e1", "e2", "e3", "e5", "e6"]);
  assert.deepEqual(plan.restored.map((item) => item.id), ["e1", "e2", "e3", "e6"]);
  assert.equal(plan.alreadyInjectedInput, true);
  assert.deepEqual(plan.pendingToolCalls, []);
  assert.equal(assistantTurnsOnBranch(plan), 1);

  const restored = buildPiRestoreEntries(snapshotOf(recovery, "hi"), plan);
  assert.deepEqual(restored.map((item) => item.id), ["e1", "e2", "e3", "e6"]);
  // Filtering e5 must not leave a dangling parent in the in-memory Pi tree.
  assert.deepEqual(restored.map((item) => item.parentId), [null, "e1", "e2", "e3"]);
  assert.equal(restored[0]?.type, "message");
  assert.equal(restored[1]?.type, "message");
  if (restored[1]?.type === "message" && restored[1].message.role === "assistant") {
    assert.equal(restored[1].message.stopReason, "toolUse");
    assert.equal(restored[1].message.content[1]?.type, "toolCall");
  }
  assert.equal(restored[3]?.type, "custom_message");
  if (restored[3]?.type === "custom_message") assert.equal(restored[3].display, false);
});

test("new input for a later run is not treated as already injected", () => {
  const oldUser = entry({ id: "e1", role: "user", run_id: "run_00", message_id: "msg_01", content: [{ type: "text", text: "old" }] });
  const oldAnswer = entry({ id: "e2", parent_id: "e1", role: "assistant", run_id: "run_00", content: [{ type: "text", text: "done" }], tool_calls: [] });
  const recovery = recoveryOf([oldUser, oldAnswer], { leaf_id: "e2", injected_message_ids: ["msg_01"] });
  const plan = planRecovery(snapshotOf(recovery, "new question"));
  assert.equal(plan.alreadyInjectedInput, false);
  assert.deepEqual(plan.restored.map((item) => item.id), ["e1", "e2"]);
});

test("a current-run user entry without the injected marker is neither delivered nor treated as injected", () => {
  const pending = entry({ id: "e1", role: "user", message_id: "msg_01", content: [{ type: "text", text: "hi" }] });
  const recovery = recoveryOf([pending], { leaf_id: "e1", injected_message_ids: [] });
  const plan = planRecovery(snapshotOf(recovery, "hi"));
  assert.equal(plan.alreadyInjectedInput, false);
  assert.deepEqual(plan.restored, []);
  assert.deepEqual(buildPiRestoreEntries(snapshotOf(recovery, "hi"), plan), []);
});

test("current-run injected input whose text differs from snapshot.input stops recovery", () => {
  const current = entry({ id: "e1", role: "user", message_id: "msg_01", content: [{ type: "text", text: "something else" }] });
  const recovery = recoveryOf([current], { leaf_id: "e1", injected_message_ids: ["msg_01"] });
  assert.throws(
    () => planRecovery(snapshotOf(recovery, "hi")),
    (error: unknown) => error instanceof RecoveryError && error.code === "input_conflict",
  );
});

test("pending tool calls are reported and mismatched pairs stop recovery", () => {
  const assistant = entry({
    id: "e1",
    role: "assistant",
    content: [],
    tool_calls: [
      { call_id: "c1", name: "tool.a", args: {} },
      { call_id: "c2", name: "tool.b", args: {} },
    ],
  });
  const result = entry({ id: "e2", parent_id: "e1", role: "tool", content: [{ type: "text", text: "ok" }], tool_call_id: "c1", name: "tool.a", is_error: false });
  const branch = [assistant, result];
  assert.deepEqual(pendingCallsOnBranch(branch).map((call) => call.call_id), ["c2"]);

  const wrongName = entry({ id: "e2", parent_id: "e1", role: "tool", content: [{ type: "text", text: "ok" }], tool_call_id: "c1", name: "tool.b", is_error: false });
  assert.throws(
    () => pendingCallsOnBranch([assistant, wrongName]),
    (error: unknown) => error instanceof RecoveryError && error.code === "tool_call_mismatch",
  );

  const orphan = entry({ id: "e3", role: "tool", content: [{ type: "text", text: "ok" }], tool_call_id: "nope", name: "tool.a", is_error: false });
  assert.throws(
    () => pendingCallsOnBranch([orphan]),
    (error: unknown) => error instanceof RecoveryError && error.code === "tool_call_mismatch",
  );

  const duplicate = entry({ id: "e3", parent_id: "e2", role: "tool", content: [{ type: "text", text: "ok" }], tool_call_id: "c1", name: "tool.a", is_error: false });
  assert.throws(
    () => pendingCallsOnBranch([assistant, result, duplicate]),
    (error: unknown) => error instanceof RecoveryError && error.code === "tool_call_mismatch",
  );
});

test("asset content is serialized in order and validated instead of being dropped", () => {
  const user = entry({
    id: "e1",
    role: "user",
    message_id: "msg_01",
    content: [
      { type: "text", text: "look" },
      { type: "asset", ref: "asset_01", version: "v1", kind: "image" },
    ],
  });
  const recovery = recoveryOf([user], { leaf_id: "e1", injected_message_ids: ["msg_01"] });
  const snapshot = snapshotOf(recovery, "look");
  const plan = planRecovery(snapshot);
  assert.equal(plan.alreadyInjectedInput, true);
  assert.equal(recoveryText(user.content), "look");
  assert.equal(
    recoveryContent(user.content),
    CANONICAL_CONTENT_PREFIX +
      JSON.stringify({
        parts: [
          { type: "text", text: "look" },
          { type: "asset", ref: "asset_01", version: "v1", kind: "image" },
        ],
      }),
  );
  const restored = buildPiRestoreEntries(snapshot, plan);
  assert.equal(restored[0]?.type, "message");
  if (restored[0]?.type === "message" && restored[0].message.role === "user") {
    const content = restored[0].message.content;
    const text = typeof content === "string" ? content : content[0]?.type === "text" ? content[0].text : "";
    assert.deepEqual(decodeCanonicalContent(text), [
      { type: "text", text: "look" },
      { type: "asset", ref: "asset_01", version: "v1", kind: "image" },
    ]);
  } else {
    assert.fail("restored user entry was not projected as a Pi message");
  }
  assert.throws(
    () => recoveryContent([{ type: "asset", ref: "not a valid id", version: "v", kind: "file" }]),
    /not a valid id/,
  );
});

test("a usable checkpoint prepends a Pi compaction summary and drops the entries it replaced", () => {
  const e1 = entry({ id: "e1", role: "user", run_id: "run_00", message_id: "msg_01", content: [{ type: "text", text: "first" }] });
  const e2 = entry({ id: "e2", parent_id: "e1", role: "assistant", run_id: "run_00", content: [{ type: "text", text: "one" }], tool_calls: [] });
  const e3 = entry({ id: "e3", parent_id: "e2", role: "user", run_id: "run_00", message_id: "msg_02", content: [{ type: "text", text: "second" }] });
  const e4 = entry({ id: "e4", parent_id: "e3", role: "assistant", run_id: "run_00", content: [{ type: "text", text: "two" }], tool_calls: [] });
  const recovery = recoveryOf([e1, e2, e3, e4], {
    leaf_id: "e4",
    injected_message_ids: ["msg_01", "msg_02"],
    confirmed_seq: 9,
    checkpoint: { id: "ck_1", summary: "summary text", through_entry_id: "e2", confirmed_seq: 8 },
  });
  const snapshot = snapshotOf(recovery, "new question");
  const plan = planRecovery(snapshot);
  assert.equal(plan.checkpoint?.id, "ck_1");
  const entries = buildPiRestoreEntries(snapshot, plan);
  assert.equal(entries.length, 3);
  const compaction = entries[0];
  assert.equal(compaction?.type, "compaction");
  if (compaction?.type === "compaction") {
    assert.equal(compaction.summary, "summary text");
    assert.equal(compaction.firstKeptEntryId, "e3");
  }
  assert.deepEqual(entries.slice(1).map((item) => item.id), ["e3", "e4"]);
  assert.equal(entries[1]?.parentId, compaction?.id);
  assert.equal(entries[2]?.parentId, "e3");
});

test("a checkpoint that is off the active branch or ahead of confirmed_seq is rejected", () => {
  const e1 = entry({ id: "e1", role: "user", run_id: "run_00", message_id: "msg_01", content: [{ type: "text", text: "hi" }] });
  const e2 = entry({ id: "e2", parent_id: "e1", role: "assistant", run_id: "run_00", content: [{ type: "text", text: "ok" }], tool_calls: [] });
  const offBranch = recoveryOf([e1, e2], {
    leaf_id: "e2",
    injected_message_ids: ["msg_01"],
    confirmed_seq: 5,
    checkpoint: { id: "ck_bad", summary: "s", through_entry_id: "e_missing", confirmed_seq: 4 },
  });
  assert.throws(
    () => planRecovery(snapshotOf(offBranch, "new")),
    (error: unknown) => error instanceof RecoveryError && error.code === "stale_checkpoint",
  );
  const ahead = recoveryOf([e1, e2], {
    leaf_id: "e2",
    injected_message_ids: ["msg_01"],
    confirmed_seq: 5,
    checkpoint: { id: "ck_ahead", summary: "s", through_entry_id: "e1", confirmed_seq: 6 },
  });
  assert.throws(
    () => planRecovery(snapshotOf(ahead, "new")),
    (error: unknown) => error instanceof RecoveryError && error.code === "stale_checkpoint",
  );
});

test("injected markers must refer to a user or injected entry on the active branch", () => {
  const user = entry({ id: "e1", role: "user", message_id: "msg_01", content: [{ type: "text", text: "hi" }] });
  const recovery = recoveryOf([user], { leaf_id: "e1", injected_message_ids: ["msg_missing"] });
  assert.throws(
    () => planRecovery(snapshotOf(recovery, "hi")),
    (error: unknown) => error instanceof RecoveryError && error.code === "invalid_value",
  );
});
