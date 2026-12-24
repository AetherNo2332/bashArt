import { test } from "node:test";
import assert from "node:assert/strict";
import type { SessionEntry } from "@earendil-works/pi-coding-agent";
import { BridgeError } from "../src/bridge.js";
import type {
  EventsResult,
  Lease,
  Snapshot,
  ToolAdvanceResult,
  ToolBatchResult,
  ToolCall,
  ToolResult,
} from "../src/frames.js";
import { EventOutbox } from "../src/loop/host/events.js";
import { stepIdFor } from "../src/loop/host/model-stream.js";
import { planRecovery } from "../src/loop/host/recovery.js";
import {
  pendingBatchInfo,
  toolBatchIdFor,
  ToolTurnCoordinator,
  type PendingBatchInfo,
  type ToolBridge,
} from "../src/loop/host/tools.js";
import {
  appendRecoveredToolResultEntries,
  buildPiToolDefinitions,
} from "../src/loop/pi/pi-tools.js";

const PROTOCOL = "agentprotocol/v1";
const lease: Lease = { run_id: "run_01", lease_id: "lease_01", fence: 1 };
const STEP0 = stepIdFor("run_01", 0);

function snapshotOf(overrides: Partial<Snapshot> = {}): Snapshot {
  return {
    run_id: "run_01",
    session_id: "sess_01",
    definition_id: "def_01",
    definition_version: 1,
    scope: { type: "canvas", id: "canvas_01" },
    owner_user_id: "user_01",
    status: "running",
    model: { id: "model_a", context_window: 1000, max_output_tokens: 100 },
    input: { text: "hi" },
    history: [],
    tools: [
      { name: "tool.a", version: 1, input_schema: { type: "object" }, write: false, approval: "none" },
      { name: "tool.b", version: 1, input_schema: { type: "object" }, write: true, approval: "always" },
    ],
    budget: { max_steps: 8, max_cost_microcredits: 0 },
    cancel_requested: false,
    ...overrides,
  };
}

function callsOf(): ToolCall[] {
  return [
    { call_id: "c1", name: "tool.a", args: { x: 1 } },
    { call_id: "c2", name: "tool.b", args: { y: 2 } },
  ];
}

function advanceOf(
  batchId: string,
  status: ToolAdvanceResult["status"],
  results: ToolResult[],
  nextIndex: number,
  approval?: ToolAdvanceResult["approval"],
): ToolAdvanceResult {
  return {
    type: "tool-advance.result",
    protocol: PROTOCOL,
    batch_id: batchId,
    status,
    results,
    next_index: nextIndex,
    ...(approval ? { approval } : {}),
  };
}

function batchOf(batchId: string, decisions: ToolBatchResult["decisions"], nextIndex = 0): ToolBatchResult {
  return { type: "tool-batch.result", protocol: PROTOCOL, batch_id: batchId, decisions, next_index: nextIndex };
}

function okResult(callId: string, text: string): ToolResult {
  return { call_id: callId, status: "ok", content: [{ kind: "json", text }] };
}

const unused = async (): Promise<never> => {
  throw new Error("unexpected bridge call");
};

function bridgeWith(handlers: {
  batch?: (batchId: string, stepId: string, calls: ToolCall[]) => Promise<ToolBatchResult> | ToolBatchResult;
  advance?: (batchId: string, afterIndex: number) => Promise<ToolAdvanceResult> | ToolAdvanceResult;
}): { bridge: ToolBridge; batchCalls: Array<{ batchId: string; stepId: string; calls: ToolCall[] }>; advanceCalls: Array<{ batchId: string; afterIndex: number }> } {
  const batchCalls: Array<{ batchId: string; stepId: string; calls: ToolCall[] }> = [];
  const advanceCalls: Array<{ batchId: string; afterIndex: number }> = [];
  const bridge: ToolBridge = {
    async toolBatch(_lease, batchId, stepId, calls) {
      batchCalls.push({ batchId, stepId, calls });
      return handlers.batch ? handlers.batch(batchId, stepId, calls) : unused();
    },
    async toolAdvance(_lease, batchId, afterIndex) {
      advanceCalls.push({ batchId, afterIndex });
      return handlers.advance ? handlers.advance(batchId, afterIndex) : unused();
    },
  };
  return { bridge, batchCalls, advanceCalls };
}

function coordinatorWith(
  bridge: ToolBridge,
  snapshot: Snapshot = snapshotOf(),
  extra: {
    outbox?: EventOutbox;
    signal?: AbortSignal;
    maxAttempts?: number;
    approvalPollMs?: number;
    sleep?: (ms: number, signal?: AbortSignal) => Promise<void>;
  } = {},
): ToolTurnCoordinator {
  return new ToolTurnCoordinator({
    bridge,
    lease,
    snapshot,
    signal: extra.signal ?? new AbortController().signal,
    ...(extra.outbox ? { outbox: extra.outbox } : {}),
    ...(extra.maxAttempts ? { maxAttempts: extra.maxAttempts } : {}),
    ...(extra.approvalPollMs !== undefined ? { approvalPollMs: extra.approvalPollMs } : {}),
    retryDelayMs: 0,
    sleep: extra.sleep ?? (async () => {}),
  });
}

test("a complete execute batch runs toolBatch once then ordered toolAdvance and reuses results", async () => {
  const calls = callsOf();
  let batchId = "";
  const { bridge, batchCalls, advanceCalls } = bridgeWith({
    batch(id) {
      batchId = id;
      return batchOf(id, [
        { call_id: "c1", status: "execute" },
        { call_id: "c2", status: "execute" },
      ]);
    },
    advance(id, afterIndex) {
      assert.equal(afterIndex, 0);
      return advanceOf(id, "complete", [okResult("c1", "first"), okResult("c2", "second")], 2);
    },
  });
  const coordinator = coordinatorWith(bridge);
  coordinator.registerModelToolCalls(STEP0, 0, calls);
  const first = await coordinator.executeToolCall("c1", "tool.a");
  assert.equal(first.status, "ok");
  assert.equal(first.text, "first");
  assert.equal(first.terminate, false);
  const second = await coordinator.executeToolCall("c2", "tool.b");
  assert.equal(second.text, "second");
  assert.equal(second.status, "ok");
  assert.equal(batchCalls.length, 1);
  assert.equal(advanceCalls.length, 1);
  assert.equal(batchCalls[0]?.stepId, STEP0);
  assert.equal(batchCalls[0]?.batchId, batchId);
  assert.deepEqual(batchCalls[0]?.calls, calls);
  assert.equal(advanceCalls[0]?.batchId, batchId);
  assert.equal(coordinator.failure, undefined);
});

test("pending approval pauses on the first unfinished index and continues polling until it is approved", async () => {
  const calls = callsOf();
  let batchId = "";
  let approved = false;
  const { bridge, batchCalls, advanceCalls } = bridgeWith({
    batch(id) {
      batchId = id;
      return batchOf(id, [
        { call_id: "c1", status: "execute" },
        { call_id: "c2", status: "pending_approval", approval_id: "ap_1" },
      ]);
    },
    advance(id, afterIndex) {
      if (!approved) {
        assert.equal(afterIndex, 0);
        approved = true;
        return advanceOf(
          id,
          "pending_approval",
          [okResult("c1", "first"), { call_id: "c2", status: "pending_approval" }],
          1,
          { approval_id: "ap_1", status: "pending" },
        );
      }
      assert.equal(afterIndex, 1);
      return advanceOf(id, "complete", [okResult("c2", "second")], 2, { approval_id: "ap_1", status: "approved" });
    },
  });
  const coordinator = coordinatorWith(bridge, snapshotOf(), { approvalPollMs: 0 });
  coordinator.registerModelToolCalls(STEP0, 0, calls);
  const c1 = await coordinator.executeToolCall("c1", "tool.a");
  assert.equal(c1.text, "first");
  assert.equal(c1.terminate, false);
  const c2 = await coordinator.executeToolCall("c2", "tool.b");
  assert.equal(c2.status, "ok");
  assert.equal(c2.text, "second");
  assert.equal(c2.terminate, false);
  assert.equal(batchCalls.length, 1);
  assert.deepEqual(advanceCalls.map((call) => call.afterIndex), [0, 1]);
  assert.equal(batchCalls[0]?.batchId, batchId);
});

test("a resumed pending call polls from its first unfinished index until approval", async () => {
  const calls = callsOf();
  const step = STEP0;
  const batchId = toolBatchIdFor("run_01", step);
  let polls = 0;
  const { bridge, advanceCalls } = bridgeWith({
    batch(id) {
      return batchOf(id, [
        { call_id: "c1", status: "execute" },
        { call_id: "c2", status: "pending_approval", approval_id: "ap_1" },
      ]);
    },
    advance(id, afterIndex) {
      polls += 1;
      if (polls === 1) {
        assert.equal(afterIndex, 1);
        return advanceOf(id, "pending_approval", [{ call_id: "c2", status: "pending_approval" }], 1, { approval_id: "ap_1", status: "pending" });
      }
      assert.equal(afterIndex, 1);
      return advanceOf(id, "complete", [okResult("c2", "second")], 2, { approval_id: "ap_1", status: "approved" });
    },
  });
  const coordinator = coordinatorWith(bridge, snapshotOf(), { approvalPollMs: 0 });
  const outcome = await coordinator.resumeBatch({ batchId, stepId: step, stepIndex: 0, calls, afterIndex: 1 });
  assert.equal(outcome.results[1]?.status, "ok");
  assert.equal(outcome.results[1]?.call_id, "c2");
  assert.equal(polls, 2);
  assert.deepEqual(advanceCalls.map((call) => call.afterIndex), [1, 1]);
});

test("a denied decision stops the batch; remaining calls are reported as not executed, never success", async () => {
  const calls = callsOf();
  const { bridge, advanceCalls } = bridgeWith({
    batch(id) {
      return batchOf(id, [
        { call_id: "c1", status: "denied", reason: "not in frozen catalog" },
        { call_id: "c2", status: "execute" },
      ]);
    },
    advance(id) {
      return advanceOf(id, "denied", [{ call_id: "c1", status: "denied", error: { class: "denied", message: "not allowed" } }], 1);
    },
  });
  const coordinator = coordinatorWith(bridge);
  coordinator.registerModelToolCalls(STEP0, 0, calls);
  const c1 = await coordinator.executeToolCall("c1", "tool.a");
  assert.equal(c1.status, "denied");
  assert.match(c1.text, /not allowed/);
  assert.equal(c1.terminate, false);
  const c2 = await coordinator.executeToolCall("c2", "tool.b");
  assert.match(c2.text, /not executed because an earlier tool call was denied/);
  assert.equal(c2.status, "denied");
  assert.equal(c2.terminate, false);
  assert.equal(advanceCalls.length, 1);
  assert.equal(coordinator.failure, undefined);
});

test("an unknown tool outcome (partial with no progress) surfaces the error once and stops the remainder", async () => {
  const calls = callsOf();
  const { bridge, advanceCalls } = bridgeWith({
    batch(id) {
      return batchOf(id, [
        { call_id: "c1", status: "execute" },
        { call_id: "c2", status: "execute" },
      ]);
    },
    advance(id) {
      return advanceOf(id, "partial", [{ call_id: "c1", status: "error", error: { class: "internal", message: "tool operation outcome is unknown; not re-dispatched" } }], 0);
    },
  });
  const coordinator = coordinatorWith(bridge);
  coordinator.registerModelToolCalls(STEP0, 0, calls);
  const c1 = await coordinator.executeToolCall("c1", "tool.a");
  assert.equal(c1.status, "error");
  assert.match(c1.text, /outcome is unknown/);
  assert.equal(c1.terminate, false);
  const c2 = await coordinator.executeToolCall("c2", "tool.b");
  assert.match(c2.text, /not executed because an earlier tool call has an unknown outcome/);
  assert.equal(advanceCalls.length, 1);
  assert.equal(coordinator.failure, undefined);
});

test("retryable tool bridge failures retry the same batch/advance without changing ids", async () => {
  const calls = callsOf();
  let batchAttempts = 0;
  let advanceAttempts = 0;
  let batchId = "";
  const { bridge } = bridgeWith({
    async batch(id) {
      batchId = id;
      batchAttempts += 1;
      if (batchAttempts === 1) throw new BridgeError("unavailable", "temporary", true);
      return batchOf(id, [
        { call_id: "c1", status: "execute" },
        { call_id: "c2", status: "execute" },
      ]);
    },
    async advance(id, afterIndex) {
      advanceAttempts += 1;
      if (advanceAttempts === 1) throw new BridgeError("unavailable", "temporary", true, 0);
      assert.equal(afterIndex, 0);
      return advanceOf(id, "complete", [okResult("c1", "first"), okResult("c2", "second")], 2);
    },
  });
  const coordinator = coordinatorWith(bridge, snapshotOf(), { maxAttempts: 3 });
  coordinator.registerModelToolCalls(STEP0, 0, calls);
  const result = await coordinator.executeToolCall("c1", "tool.a");
  assert.equal(result.status, "ok");
  assert.equal(batchAttempts, 2);
  assert.equal(advanceAttempts, 2);
  assert.equal(batchId, toolBatchIdFor("run_01", STEP0));
});

test("a stop-class tool bridge failure sets the classified failure, aborts local work and does not fabricate success", async () => {
  const calls = callsOf();
  const { bridge } = bridgeWith({
    async batch() {
      throw new BridgeError("scope_not_enabled", "scope is disabled", false);
    },
  });
  let aborted = 0;
  const coordinator = coordinatorWith(bridge);
  coordinator.setAbortHandler(() => {
    aborted += 1;
  });
  coordinator.registerModelToolCalls(STEP0, 0, calls);
  const result = await coordinator.executeToolCall("c1", "tool.a");
  assert.equal(result.terminate, true);
  assert.match(result.text, /failed|scope/);
  assert.equal(coordinator.failure?.code, "scope_not_enabled");
  assert.equal(aborted, 1);
});

test("an aborted run signal stops approval polling without executing the pending call", async () => {
  const calls: ToolCall[] = [{ call_id: "c1", name: "tool.a", args: {} }];
  const controller = new AbortController();
  let advanceCalls = 0;
  const { bridge } = bridgeWith({
    batch(id) {
      return batchOf(id, [{ call_id: "c1", status: "pending_approval", approval_id: "ap_1" }]);
    },
    advance(id, afterIndex) {
      advanceCalls += 1;
      assert.equal(afterIndex, 0);
      return advanceOf(id, "pending_approval", [{ call_id: "c1", status: "pending_approval" }], 0, { approval_id: "ap_1", status: "pending" });
    },
  });
  const coordinator = coordinatorWith(bridge, snapshotOf(), {
    signal: controller.signal,
    approvalPollMs: 0,
    sleep: async () => {
      controller.abort(new Error("lease lost"));
    },
  });
  coordinator.registerModelToolCalls(STEP0, 0, calls);
  const result = await coordinator.executeToolCall("c1", "tool.a");
  assert.equal(result.terminate, true);
  assert.equal(result.status, "canceled");
  assert.equal(advanceCalls, 1);
  assert.equal(coordinator.failure, undefined);
});

test("lease_lost from tool advance becomes a stop-class failure", async () => {
  const calls: ToolCall[] = [{ call_id: "c1", name: "tool.a", args: {} }];
  const { bridge } = bridgeWith({
    batch(id) {
      return batchOf(id, [{ call_id: "c1", status: "execute" }]);
    },
    async advance() {
      throw new BridgeError("lease_lost", "old lease", false);
    },
  });
  const coordinator = coordinatorWith(bridge);
  coordinator.registerModelToolCalls(STEP0, 0, calls);
  const result = await coordinator.executeToolCall("c1", "tool.a");
  assert.equal(result.terminate, true);
  assert.equal(coordinator.failure?.code, "lease_lost");
});

test("tool_result and status events are confirmed in order through the outbox", async () => {
  const calls = callsOf();
  const sent: Array<Array<{ event_id: string; kind: string; call_id?: string; name?: string; status?: string; text?: string }>> = [];
  const outbox = new EventOutbox({
    bridge: {
      async events(_lease, events: Array<{ event_id: string; kind: string; call_id?: string; name?: string; status?: string; text?: string }>): Promise<EventsResult> {
        sent.push(events);
        return { type: "events.result", protocol: PROTOCOL, accepted: events.length, latest_seq: sent.length };
      },
    },
    lease,
    runId: "run_01",
    initialConfirmedSeq: 0,
  });
  const { bridge } = bridgeWith({
    batch(id) {
      return batchOf(id, [
        { call_id: "c1", status: "execute" },
        { call_id: "c2", status: "execute" },
      ]);
    },
    advance(id) {
      return advanceOf(id, "complete", [okResult("c1", "first"), okResult("c2", "second")], 2);
    },
  });
  const coordinator = coordinatorWith(bridge, snapshotOf(), { outbox });
  coordinator.registerModelToolCalls(STEP0, 0, calls);
  await coordinator.executeToolCall("c1", "tool.a");
  await coordinator.executeToolCall("c2", "tool.b");
  const flat = sent.flat();
  assert.equal(flat.length, 3);
  assert.equal(flat[0]?.kind, "tool_result");
  assert.equal(flat[0]?.call_id, "c1");
  assert.equal(flat[0]?.status, "ok");
  assert.equal(flat[0]?.text, "first");
  assert.equal(flat[1]?.kind, "tool_result");
  assert.equal(flat[1]?.call_id, "c2");
  assert.equal(flat[2]?.kind, "status");
  assert.equal(flat[2]?.status, "complete");
  assert.equal(outbox.pendingCount, 0);
  assert.equal(outbox.confirmedSeq, 3);
});

test("pending approval emits a status event but no tool_result before the approval decision", async () => {
  const calls: ToolCall[] = [{ call_id: "c1", name: "tool.a", args: {} }];
  const sent: Array<Array<{ kind: string; call_id?: string; status?: string }>> = [];
  let seenAtPause: Array<{ kind: string; status?: string }> = [];
  let polls = 0;
  const outbox = new EventOutbox({
    bridge: {
      async events(_lease, events: Array<{ kind: string; call_id?: string; status?: string }>): Promise<EventsResult> {
        sent.push(events);
        return { type: "events.result", protocol: PROTOCOL, accepted: events.length, latest_seq: sent.length };
      },
    },
    lease,
    runId: "run_01",
  });
  const { bridge } = bridgeWith({
    batch(id) {
      return batchOf(id, [
        { call_id: "c1", status: "pending_approval", approval_id: "ap_1" },
      ]);
    },
    advance(id) {
      polls += 1;
      if (polls === 1) {
        return advanceOf(id, "pending_approval", [{ call_id: "c1", status: "pending_approval" }], 0, { approval_id: "ap_1", status: "pending" });
      }
      return advanceOf(id, "denied", [{ call_id: "c1", status: "denied", error: { class: "denied", message: "approval was denied" } }], 1);
    },
  });
  const coordinator = coordinatorWith(bridge, snapshotOf(), {
    outbox,
    approvalPollMs: 0,
    sleep: async () => {
      seenAtPause = sent.flat().map((event) => ({ kind: event.kind, ...(event.status ? { status: event.status } : {}) }));
    },
  });
  coordinator.registerModelToolCalls(STEP0, 0, calls);
  const result = await coordinator.executeToolCall("c1", "tool.a");
  assert.equal(result.status, "denied");
  assert.match(result.text, /approval was denied/);
  assert.equal(result.terminate, false);
  assert.equal(seenAtPause.length, 1);
  assert.equal(seenAtPause[0]?.kind, "status");
  assert.equal(seenAtPause[0]?.status, "pending_approval");
  const flat = sent.flat();
  assert.equal(flat[0]?.kind, "status");
  assert.equal(flat[0]?.status, "pending_approval");
  assert.ok(flat.some((event) => event.kind === "tool_result" && event.status === "denied"));
  assert.ok(flat.some((event) => event.kind === "status" && event.status === "denied"));
});

test("pendingBatchInfo derives the stable step id, batch id and first unfinished index from recovery", () => {
  const assistant = {
    id: "e1",
    parent_id: null,
    run_id: "run_01",
    role: "assistant" as const,
    content: [],
    tool_calls: [
      { call_id: "c1", name: "tool.a", args: {} },
      { call_id: "c2", name: "tool.b", args: {} },
    ],
  };
  const result = { id: "e2", parent_id: "e1", run_id: "run_01", role: "tool" as const, content: [{ type: "text" as const, text: "ok" }], tool_call_id: "c1", name: "tool.a", is_error: false };
  const recovery = {
    format: "agent-recovery/v1" as const,
    entries: [assistant, result],
    leaf_id: "e2",
    injected_message_ids: [],
    confirmed_seq: 1,
  };
  const snapshot = snapshotOf({ recovery });
  const plan = planRecovery(snapshot);
  const info = pendingBatchInfo("run_01", plan);
  assert.ok(info);
  assert.equal(info?.stepId, stepIdFor("run_01", 0));
  assert.equal(info?.stepIndex, 0);
  assert.equal(info?.afterIndex, 1);
  assert.deepEqual(info?.calls.map((call) => call.call_id), ["c1", "c2"]);
  assert.match(info?.batchId ?? "", /^tb_[0-9a-f]{32}$/);

  const gap = {
    format: "agent-recovery/v1" as const,
    entries: [assistant, { ...result, tool_call_id: "c2", name: "tool.b" }],
    leaf_id: "e2",
    injected_message_ids: [],
    confirmed_seq: 1,
  };
  assert.throws(
    () => pendingBatchInfo("run_01", planRecovery(snapshotOf({ recovery: gap }))),
    /not a prefix/,
  );
});

test("Pi tool definitions are sequential and route execute through the coordinator", async () => {
  const calls = callsOf();
  const { bridge } = bridgeWith({
    batch(id) {
      return batchOf(id, [
        { call_id: "c1", status: "execute" },
        { call_id: "c2", status: "execute" },
      ]);
    },
    advance(id) {
      return advanceOf(id, "complete", [okResult("c1", "first"), okResult("c2", "second")], 2);
    },
  });
  const coordinator = coordinatorWith(bridge);
  const snapshot = snapshotOf();
  const definitions = buildPiToolDefinitions(snapshot, coordinator);
  assert.deepEqual(definitions.map((definition) => definition.name), ["tool.a", "tool.b"]);
  assert.ok(definitions.every((definition) => definition.executionMode === "sequential"));
  coordinator.registerModelToolCalls(STEP0, 0, calls);
  const result = (await definitions[0]?.execute("c1", { x: 1 }, undefined, undefined, {} as never)) as {
    content: Array<{ type: string; text?: string }>;
    terminate?: boolean;
  };
  assert.equal(result.content[0]?.text, "first");
  assert.equal(result.terminate, undefined);
  assert.throws(
    () => buildPiToolDefinitions(snapshotOf({ tools: [{ name: "tool.a", version: 1, input_schema: null, write: false, approval: "none" }] }), coordinator),
    /input_schema/,
  );
});

test("appendRecoveredToolResultEntries appends only missing results with stable ids and honest failure text", () => {
  const entries: SessionEntry[] = [];
  const calls = callsOf();
  const results: Array<ToolResult | undefined> = [undefined, undefined];
  appendRecoveredToolResultEntries(entries, "tb_abc", calls, results, 0, "denied");
  assert.equal(entries.length, 2);
  const first = entries[0];
  assert.equal(first?.type, "message");
  if (first?.type === "message" && first.message.role === "toolResult") {
    assert.equal(first.message.toolCallId, "c1");
    assert.equal(first.message.toolName, "tool.a");
    assert.equal(first.message.isError, true);
    assert.match(first.message.content[0]?.type === "text" ? first.message.content[0].text : "", /denied/);
  }
  assert.equal(entries[1]?.parentId, entries[0]?.id);
  assert.notEqual(entries[1]?.id, entries[0]?.id);
});
