import { test } from "node:test";
import assert from "node:assert/strict";
import {
  AgentCoreError,
  DENIED_NOT_EXECUTED_TEXT,
  MAX_RECOVERY_PRIOR_RUNS,
  PRIOR_NOT_EXECUTED_TEXT,
  PRIOR_UNKNOWN_OUTCOME_TEXT,
  buildContinuationRecovery,
  buildInitialSnapshot,
  createRecoverySnapshotProvider,
  recoverRunSnapshot,
  recoveryBatchId,
  recoveryStepId,
  type AgentCoreErrorCode,
} from "../src/agentcore/index.js";
import { PROTOCOL, validateFrame } from "../src/protocol.js";
import type { Snapshot } from "../src/frames.js";
import type { Run, RunCheckpoint, RunEvent } from "../src/store/index.js";
import type { SnapshotBuildRequest } from "../src/scheduler/types.js";
import {
  MESSAGE,
  OWNER,
  RUN,
  SESSION,
  makeMessage,
  makePlatform,
  makeRun,
  makeSession,
  makeStore,
  rawEvent,
  receiptFixture,
  workerEvent,
} from "./agentcore-helpers.js";

const OP1 = `op_${"a".repeat(32)}`;
const OP2 = `op_${"b".repeat(32)}`;

async function initialSnapshot(runId = RUN, messageId = MESSAGE, store = makeStore().store): Promise<Snapshot> {
  const fake = makePlatform();
  const input: SnapshotBuildRequest = {
    runId,
    ownerUserId: OWNER,
    sessionId: SESSION,
    messageId,
    session: makeSession(),
    message: makeMessage({ id: messageId }),
    delegation: "delegation.token",
    store,
    platform: fake.platform,
  };
  return (await buildInitialSnapshot(input)).snapshot;
}

type TestBatchCall = { call_id: string; name: string; args: Record<string, unknown>; [key: string]: unknown };

function stepAndBatch(runId: string, stepIndex: number, calls: TestBatchCall[]) {
  const stepId = recoveryStepId(runId, stepIndex);
  const batchId = recoveryBatchId(runId, stepId);
  return { stepId, batchId, calls };
}

function batchEvent(seq: number, batchId: string, stepId: string, calls: TestBatchCall[], runId = RUN): RunEvent {
  return rawEvent(
    seq,
    "tool_batch",
    {
      batch_id: batchId,
      step_id: stepId,
      calls,
      decisions: calls.map((call) => ({ call_id: call.call_id, status: "execute" })),
      next_index: calls.length,
    },
    runId,
  );
}

async function expectCodeAsync(fn: () => Promise<unknown>, code: AgentCoreErrorCode): Promise<void> {
  await assert.rejects(fn, (error: unknown) => error instanceof AgentCoreError && error.code === code);
}

function assertValid(snapshot: Snapshot): void {
  const validation = validateFrame({ type: "snapshot.result", protocol: PROTOCOL, snapshot });
  assert.deepEqual(validation, { valid: true });
}

test("recovery: no durable progress returns the stored snapshot unchanged (same reference)", async () => {
  const snapshot = await initialSnapshot();
  const run = makeRun({ confirmedSeq: 0, latestSeq: 0 });
  const store = makeStore().store;
  const out = await recoverRunSnapshot({ run, snapshot, store });
  assert.equal(out, snapshot);

  // Even a minimal/legacy stored snapshot without recovery is untouched when there is no progress.
  const legacy = { ...snapshot } as Snapshot;
  delete (legacy as { recovery?: unknown }).recovery;
  const legacyOut = await recoverRunSnapshot({ run, snapshot: legacy, store });
  assert.equal(legacyOut, legacy);

  const provider = createRecoverySnapshotProvider();
  const fake = makePlatform();
  const viaProvider = await provider({ run, snapshot, guard: {} as never, store, platform: fake.platform });
  assert.equal(viaProvider, snapshot);
});

test("recovery: same-run text + confirmed tool call + receipt project into the ledger", async () => {
  const snapshot = await initialSnapshot();
  const { stepId, batchId } = stepAndBatch(RUN, 0, []);
  const events: RunEvent[] = [
    workerEvent(1, "text_delta", { text: "I will read the report." }),
    workerEvent(2, "tool_call", { call_id: "call_1", name: "critique.report.read" }),
    batchEvent(3, batchId, stepId, [{ call_id: "call_1", name: "critique.report.read", args: { review_id: "rev_1" } }]),
    workerEvent(4, "tool_result", { call_id: "call_1", name: "critique.report.read", status: "ok", text: "report ready" }),
    workerEvent(5, "text_delta", { text: "Final answer." }),
  ];
  const receipts = [
    receiptFixture({
      operationKey: OP1,
      callId: "call_1",
      status: "succeeded",
      result: { call_id: "call_1", status: "ok", content: [{ kind: "text", text: "report ready" }] },
    }),
  ];
  const run = makeRun({ confirmedSeq: 5, latestSeq: 5 });
  const store = makeStore({ events: { [RUN]: events }, receipts: { [RUN]: receipts } }).store;
  const out = await recoverRunSnapshot({ run, snapshot, store });
  assertValid(out);

  // Frozen fields preserved verbatim.
  assert.equal(out.run_id, snapshot.run_id);
  assert.deepEqual(out.model, snapshot.model);
  assert.deepEqual(out.tools, snapshot.tools);
  assert.deepEqual(out.budget, snapshot.budget);
  assert.deepEqual(out.scope, snapshot.scope);
  assert.deepEqual(out.input, snapshot.input);
  assert.deepEqual(out.history, snapshot.history);
  assert.equal(out.cancel_requested, snapshot.cancel_requested);

  const recovery = out.recovery!;
  assert.equal(recovery.confirmed_seq, 5);
  assert.deepEqual(recovery.injected_message_ids, [MESSAGE]);
  assert.equal(recovery.leaf_id, "e_4");
  assert.deepEqual(recovery.entries, [
    {
      id: "e_1",
      parent_id: null,
      run_id: RUN,
      role: "user",
      message_id: MESSAGE,
      content: [{ type: "text", text: "please review the selected asset" }],
    },
    {
      id: "e_2",
      parent_id: "e_1",
      run_id: RUN,
      role: "assistant",
      content: [{ type: "text", text: "I will read the report." }],
      tool_calls: [{ call_id: "call_1", name: "critique.report.read", args: { review_id: "rev_1" }, receipt_id: OP1 }],
    },
    {
      id: "e_3",
      parent_id: "e_2",
      run_id: RUN,
      role: "tool",
      content: [{ type: "text", text: "report ready" }],
      tool_call_id: "call_1",
      name: "critique.report.read",
      is_error: false,
      receipt_id: OP1,
    },
    {
      id: "e_4",
      parent_id: "e_3",
      run_id: RUN,
      role: "assistant",
      content: [{ type: "text", text: "Final answer." }],
      tool_calls: [],
    },
  ]);
  assert.equal("checkpoint" in recovery, false);

  // Re-running recovery on an already-projected snapshot is idempotent.
  const again = await recoverRunSnapshot({ run, snapshot: out, store });
  assert.deepEqual(again.recovery, out.recovery);
  assertValid(again);
});

test("recovery: intent receipt leaves the tool call pending (no fabricated result, no duplicate injection)", async () => {
  const snapshot = await initialSnapshot();
  const { stepId, batchId } = stepAndBatch(RUN, 0, []);
  const events: RunEvent[] = [
    workerEvent(1, "tool_call", { call_id: "call_1", name: "critique.report.read" }),
    batchEvent(2, batchId, stepId, [{ call_id: "call_1", name: "critique.report.read", args: { review_id: "rev_1" } }]),
  ];
  const receipts = [receiptFixture({ operationKey: OP1, callId: "call_1", status: "intent", result: null })];
  const run = makeRun({ confirmedSeq: 2, latestSeq: 2 });
  const store = makeStore({ events: { [RUN]: events }, receipts: { [RUN]: receipts } }).store;
  const out = await recoverRunSnapshot({ run, snapshot, store });
  assertValid(out);
  const recovery = out.recovery!;
  assert.equal(recovery.leaf_id, "e_2");
  assert.deepEqual(recovery.injected_message_ids, [MESSAGE]);
  assert.equal(recovery.entries.length, 2);
  assert.equal(recovery.entries[1]!.role, "assistant");
  assert.deepEqual(recovery.entries[1]!.tool_calls, [
    { call_id: "call_1", name: "critique.report.read", args: { review_id: "rev_1" }, receipt_id: OP1 },
  ]);
  // Pending call has no tool entry; a later receipt can still settle it.
  const settled = [receiptFixture({
    operationKey: OP1,
    callId: "call_1",
    status: "succeeded",
    result: { call_id: "call_1", status: "ok", content: [{ kind: "text", text: "done" }] },
  })];
  const store2 = makeStore({ events: { [RUN]: events }, receipts: { [RUN]: settled } }).store;
  const out2 = await recoverRunSnapshot({ run, snapshot, store: store2 });
  assert.equal(out2.recovery!.entries.length, 3);
  assert.equal(out2.recovery!.entries[2]!.role, "tool");
});

test("recovery: denied call closes the remaining batch calls with honest not-executed error entries", async () => {
  const snapshot = await initialSnapshot();
  const { stepId, batchId } = stepAndBatch(RUN, 0, []);
  const calls = [
    { call_id: "call_1", name: "critique.review.start", args: { review_id: "rev_1" } },
    { call_id: "call_2", name: "critique.report.read", args: { review_id: "rev_1" } },
  ];
  const events: RunEvent[] = [
    workerEvent(1, "tool_call", { call_id: "call_1", name: "critique.review.start" }),
    workerEvent(2, "tool_call", { call_id: "call_2", name: "critique.report.read" }),
    batchEvent(3, batchId, stepId, calls),
    workerEvent(4, "tool_result", { call_id: "call_1", name: "critique.review.start", status: "denied", text: "no" }),
    workerEvent(5, "status", { status: "denied" }),
  ];
  const receipts = [
    receiptFixture({
      operationKey: OP1,
      callId: "call_1",
      toolName: "critique.review.start",
      status: "failed",
      result: { call_id: "call_1", status: "denied", error: { class: "denied", message: "approval was denied" } },
    }),
  ];
  const run = makeRun({ confirmedSeq: 5, latestSeq: 5 });
  const store = makeStore({ events: { [RUN]: events }, receipts: { [RUN]: receipts } }).store;
  const out = await recoverRunSnapshot({ run, snapshot, store });
  assertValid(out);
  const entries = out.recovery!.entries;
  assert.equal(entries.length, 4);
  assert.equal(entries[1]!.role, "assistant");
  assert.deepEqual(entries[1]!.tool_calls, [
    { call_id: "call_1", name: "critique.review.start", args: { review_id: "rev_1" }, receipt_id: OP1 },
    { call_id: "call_2", name: "critique.report.read", args: { review_id: "rev_1" } },
  ]);
  assert.deepEqual(entries[2], {
    id: "e_3",
    parent_id: "e_2",
    run_id: RUN,
    role: "tool",
    content: [{ type: "text", text: "approval was denied" }],
    tool_call_id: "call_1",
    name: "critique.review.start",
    is_error: true,
    receipt_id: OP1,
  });
  assert.deepEqual(entries[3], {
    id: "e_4",
    parent_id: "e_3",
    run_id: RUN,
    role: "tool",
    content: [{ type: "text", text: DENIED_NOT_EXECUTED_TEXT }],
    tool_call_id: "call_2",
    name: "critique.report.read",
    is_error: true,
  });
  assert.equal(out.recovery!.leaf_id, "e_4");
});

test("recovery: checkpoint index:N maps to the real active-branch entry id; stale/out-of-range checkpoints fail closed", async () => {
  const snapshot = await initialSnapshot();
  const { stepId, batchId } = stepAndBatch(RUN, 0, []);
  const events: RunEvent[] = [
    workerEvent(1, "tool_call", { call_id: "call_1", name: "critique.report.read" }),
    batchEvent(2, batchId, stepId, [{ call_id: "call_1", name: "critique.report.read", args: {} }]),
    workerEvent(3, "tool_result", { call_id: "call_1", name: "critique.report.read", status: "ok", text: "ok" }),
    workerEvent(4, "text_delta", { text: "Final." }),
  ];
  const receipts = [
    receiptFixture({
      operationKey: OP1,
      callId: "call_1",
      status: "succeeded",
      result: { call_id: "call_1", status: "ok", content: [{ kind: "text", text: "ok" }] },
    }),
  ];
  const run = makeRun({ confirmedSeq: 4, latestSeq: 4 });
  const cp: RunCheckpoint = {
    runId: RUN,
    checkpointId: "cmp_1",
    summary: "compacted",
    throughEntryId: "index:2",
    confirmedSeq: 3,
    createdAt: "2026-12-17T00:00:00.000000000Z",
    updatedAt: "2026-12-17T00:00:00.000000000Z",
  };
  const out = await recoverRunSnapshot({
    run,
    snapshot,
    store: makeStore({ events: { [RUN]: events }, receipts: { [RUN]: receipts }, checkpoints: { [RUN]: cp } }).store,
  });
  assertValid(out);
  // Entries: e_1 user, e_2 assistant(tool_call), e_3 tool result, e_4 final assistant.
  assert.deepEqual(out.recovery!.checkpoint, {
    id: "cmp_1",
    summary: "compacted",
    through_entry_id: "e_3",
    confirmed_seq: 3,
  });
  assert.equal(out.recovery!.confirmed_seq, 4);

  // Stale checkpoint (ahead of the run's confirmed position).
  const stale: RunCheckpoint = { ...cp, confirmedSeq: 5 };
  await expectCodeAsync(
    () =>
      recoverRunSnapshot({
        run,
        snapshot,
        store: makeStore({ events: { [RUN]: events }, receipts: { [RUN]: receipts }, checkpoints: { [RUN]: stale } }).store,
      }),
    "recovery_stale_checkpoint",
  );
  // Out-of-range index token.
  const outOfRange: RunCheckpoint = { ...cp, throughEntryId: "index:9" };
  await expectCodeAsync(
    () =>
      recoverRunSnapshot({
        run,
        snapshot,
        store: makeStore({ events: { [RUN]: events }, receipts: { [RUN]: receipts }, checkpoints: { [RUN]: outOfRange } }).store,
      }),
    "recovery_inconsistent",
  );
  // Dangling real entry id.
  const dangling: RunCheckpoint = { ...cp, throughEntryId: "e_missing" };
  await expectCodeAsync(
    () =>
      recoverRunSnapshot({
        run,
        snapshot,
        store: makeStore({ events: { [RUN]: events }, receipts: { [RUN]: receipts }, checkpoints: { [RUN]: dangling } }).store,
      }),
    "recovery_inconsistent",
  );
  // Checkpoint without confirmed worker progress still counts as evidence; here the
  // ledger survives with the input marked injected.
  const emptyStore = makeStore({ checkpoints: { [RUN]: { ...cp, throughEntryId: "index:0", confirmedSeq: 0 } } }).store;
  const onlyCp = await recoverRunSnapshot({ run: makeRun({ confirmedSeq: 0, latestSeq: 0 }), snapshot, store: emptyStore });
  assertValid(onlyCp);
  assert.equal(onlyCp.recovery!.leaf_id, "e_1");
  assert.deepEqual(onlyCp.recovery!.checkpoint, {
    id: "cmp_1",
    summary: "compacted",
    through_entry_id: "e_1",
    confirmed_seq: 0,
  });
});

test("recovery: inconsistent durable state fails closed", async () => {
  const snapshot = await initialSnapshot();
  const { stepId, batchId } = stepAndBatch(RUN, 0, []);

  // Confirmed tool call without a durable tool batch state: args are not recoverable.
  const missingBatch = makeStore({
    events: {
      [RUN]: [
        workerEvent(1, "text_delta", { text: "calling" }),
        workerEvent(2, "tool_call", { call_id: "call_1", name: "critique.report.read" }),
      ],
    },
  }).store;
  await expectCodeAsync(
    () => recoverRunSnapshot({ run: makeRun({ confirmedSeq: 2, latestSeq: 2 }), snapshot, store: missingBatch }),
    "recovery_inconsistent",
  );

  // Completed result after an uncompleted call in the same ordered batch.
  const afterPending = makeStore({
    events: {
      [RUN]: [
        workerEvent(1, "tool_call", { call_id: "call_1", name: "critique.report.read" }),
        workerEvent(2, "tool_call", { call_id: "call_2", name: "critique.review.start" }),
        batchEvent(3, batchId, stepId, [
          { call_id: "call_1", name: "critique.report.read", args: {} },
          { call_id: "call_2", name: "critique.review.start", args: {} },
        ]),
      ],
    },
    receipts: {
      [RUN]: [
        receiptFixture({
          operationKey: OP2,
          callId: "call_2",
          toolName: "critique.review.start",
          status: "succeeded",
          result: { call_id: "call_2", status: "ok", content: [{ kind: "text", text: "ok" }] },
        }),
      ],
    },
  }).store;
  await expectCodeAsync(
    () => recoverRunSnapshot({ run: makeRun({ confirmedSeq: 3, latestSeq: 3 }), snapshot, store: afterPending }),
    "recovery_inconsistent",
  );

  // Non-terminal run with a durable terminal event.
  const terminalEvent = makeStore({
    events: { [RUN]: [rawEvent(1, "terminal", { status: "succeeded", final_text: "done" })] },
  }).store;
  await expectCodeAsync(
    () => recoverRunSnapshot({ run: makeRun({ confirmedSeq: 1, latestSeq: 1 }), snapshot, store: terminalEvent }),
    "recovery_inconsistent",
  );

  // A tool result marked done without a result.
  const doneWithoutResult = makeStore({
    events: {
      [RUN]: [
        workerEvent(1, "tool_call", { call_id: "call_1", name: "critique.report.read" }),
        batchEvent(2, batchId, stepId, [{ call_id: "call_1", name: "critique.report.read", args: {}, done: true }]),
      ],
    },
  }).store;
  await expectCodeAsync(
    () => recoverRunSnapshot({ run: makeRun({ confirmedSeq: 2, latestSeq: 2 }), snapshot, store: doneWithoutResult }),
    "recovery_inconsistent",
  );

  // Stored snapshot belonging to another run.
  await expectCodeAsync(
    () =>
      recoverRunSnapshot({
        run: makeRun({ id: "run_other", confirmedSeq: 2, latestSeq: 2 }),
        snapshot,
        store: makeStore({ events: { run_other: [workerEvent(1, "text_delta", { text: "x" }, "run_other"), workerEvent(2, "text_delta", { text: "y" }, "run_other")] } }).store,
      }),
    "recovery_invalid_stored",
  );
});

test("recovery: batch state with optional done+result is honoured when no receipt exists", async () => {
  const snapshot = await initialSnapshot();
  const { stepId, batchId } = stepAndBatch(RUN, 0, []);
  const events = [
    workerEvent(1, "tool_call", { call_id: "call_1", name: "critique.report.read" }),
    batchEvent(2, batchId, stepId, [
      {
        call_id: "call_1",
        name: "critique.report.read",
        args: { review_id: "r1" },
        done: true,
        result: { call_id: "call_1", status: "ok", content: [{ kind: "text", text: "from batch" }] },
      } as never,
    ]),
  ];
  const run = makeRun({ confirmedSeq: 2, latestSeq: 2 });
  const out = await recoverRunSnapshot({ run, snapshot, store: makeStore({ events: { [RUN]: events } }).store });
  assertValid(out);
  const toolEntry = out.recovery!.entries[2]!;
  assert.equal(toolEntry.role, "tool");
  assert.equal(toolEntry.name, "critique.report.read");
  assert.deepEqual(toolEntry.content, [{ type: "text", text: "from batch" }]);
  assert.equal("receipt_id" in toolEntry, false);
});

test("continuation: prior terminal text run is carried, its checkpoint rebased, current input appended but not injected", async () => {
  const priorRunId = "run_prev";
  const priorMsgId = "msg_prev";
  const priorRun = makeRun({
    id: priorRunId,
    messageId: priorMsgId,
    status: "succeeded",
    confirmedSeq: 2,
    latestSeq: 2,
    completedAt: "2026-12-17T00:00:05.000000000Z",
  });
  const priorMessage = makeMessage({ id: priorMsgId, text: "previous question" });
  const priorEvents: RunEvent[] = [
    workerEvent(1, "text_delta", { text: "Prior answer." }, priorRunId),
    rawEvent(2, "terminal", { status: "succeeded", final_text: "Prior answer." }, priorRunId),
  ];
  const priorCheckpoint: RunCheckpoint = {
    runId: priorRunId,
    checkpointId: "cmp_prev",
    summary: "prior summary",
    throughEntryId: "index:1",
    confirmedSeq: 1,
    createdAt: "2026-12-17T00:00:01.000000000Z",
    updatedAt: "2026-12-17T00:00:01.000000000Z",
  };
  const store = makeStore({
    priorRuns: [priorRun],
    messages: { [priorMsgId]: priorMessage },
    events: { [priorRunId]: priorEvents },
    checkpoints: { [priorRunId]: priorCheckpoint },
  }).store;
  const fake = makePlatform();
  const input: SnapshotBuildRequest = {
    runId: RUN,
    ownerUserId: OWNER,
    sessionId: SESSION,
    messageId: MESSAGE,
    session: makeSession(),
    message: makeMessage(),
    delegation: "delegation.token",
    store,
    platform: fake.platform,
  };
  const built = await buildInitialSnapshot(input);
  assertValid(built.snapshot);
  assert.deepEqual(JSON.parse(built.snapshotJson), built.snapshot);
  const recovery = built.snapshot.recovery!;
  assert.equal(recovery.confirmed_seq, 0);
  assert.deepEqual(recovery.injected_message_ids, [priorMsgId]);
  assert.equal(recovery.leaf_id, "e_3");
  assert.deepEqual(recovery.entries, [
    {
      id: "e_1",
      parent_id: null,
      run_id: priorRunId,
      role: "user",
      message_id: priorMsgId,
      content: [{ type: "text", text: "previous question" }],
    },
    {
      id: "e_2",
      parent_id: "e_1",
      run_id: priorRunId,
      role: "assistant",
      content: [{ type: "text", text: "Prior answer." }],
      tool_calls: [],
    },
    {
      id: "e_3",
      parent_id: "e_2",
      run_id: RUN,
      role: "user",
      message_id: MESSAGE,
      content: [{ type: "text", text: "please review the selected asset" }],
    },
  ]);
  assert.deepEqual(recovery.checkpoint, {
    id: "cmp_prev",
    summary: "prior summary",
    through_entry_id: "e_2",
    confirmed_seq: 0,
  });
});

test("continuation: prior unfinished tools are closed honestly and never become pending", async () => {
  const priorRunId = "run_prev2";
  const priorMsgId = "msg_prev2";
  const priorRun = makeRun({ id: priorRunId, messageId: priorMsgId, status: "failed", confirmedSeq: 3, latestSeq: 3 });
  const priorMessage = makeMessage({ id: priorMsgId, text: "do a tool" });
  const { stepId, batchId } = stepAndBatch(priorRunId, 0, []);
  const priorEvents: RunEvent[] = [
    workerEvent(1, "tool_call", { call_id: "c1", name: "critique.report.read" }, priorRunId),
    workerEvent(2, "tool_call", { call_id: "c2", name: "critique.review.start" }, priorRunId),
    batchEvent(
      3,
      batchId,
      stepId,
      [
        { call_id: "c1", name: "critique.report.read", args: { review_id: "r1" } },
        { call_id: "c2", name: "critique.review.start", args: { review_id: "r1" } },
      ],
      priorRunId,
    ),
  ];
  const receipts = [
    receiptFixture({
      operationKey: OP2,
      callId: "c2",
      toolName: "critique.review.start",
      status: "intent",
      result: null,
      runId: priorRunId,
    }),
  ];
  const store = makeStore({
    priorRuns: [priorRun],
    messages: { [priorMsgId]: priorMessage },
    events: { [priorRunId]: priorEvents },
    receipts: { [priorRunId]: receipts },
  }).store;
  const base = await buildContinuationRecovery({
    runId: RUN,
    ownerUserId: OWNER,
    sessionId: SESSION,
    store,
  });
  assert.ok(base !== null);
  const entries = base!.entries;
  assert.equal(entries.length, 4);
  // e_1 prior user, e_2 assistant(calls c1,c2 with c2 intent receipt), e_3 c1 note, e_4 c2 unknown note.
  assert.equal(entries[2]!.role, "tool");
  assert.deepEqual(entries[2]!.content, [{ type: "text", text: PRIOR_NOT_EXECUTED_TEXT }]);
  assert.equal(entries[2]!.is_error, true);
  assert.equal("receipt_id" in entries[2]!, false);
  assert.equal(entries[3]!.role, "tool");
  assert.deepEqual(entries[3]!.content, [{ type: "text", text: PRIOR_UNKNOWN_OUTCOME_TEXT }]);
  assert.equal(entries[3]!.is_error, true);
  assert.equal(entries[3]!.receipt_id, OP2);
  assert.deepEqual(base!.injectedMessageIds, [priorMsgId]);
});

test("continuation: 200 prior runs are allowed, 201 fail closed without truncation", async () => {
  const makePriors = (count: number) => {
    const runs: Run[] = [];
    const messages: Record<string, ReturnType<typeof makeMessage>> = {};
    for (let index = 0; index < count; index++) {
      const id = `run_p${index}`;
      const msgId = `msg_p${index}`;
      runs.push(makeRun({ id, messageId: msgId, status: "succeeded", confirmedSeq: 1, latestSeq: 1 }));
      messages[msgId] = makeMessage({ id: msgId, text: `question ${index}` });
    }
    // Store returns newest first; generated ascending ids are fine for the count check.
    return makeStore({ priorRuns: runs, messages }).store;
  };
  assert.equal(MAX_RECOVERY_PRIOR_RUNS, 200);
  const allowed = await buildContinuationRecovery({
    runId: RUN,
    ownerUserId: OWNER,
    sessionId: SESSION,
    store: makePriors(200),
  });
  assert.equal(allowed!.entries.length, 200);
  assert.equal(allowed!.injectedMessageIds.length, 200);
  await expectCodeAsync(
    () =>
      buildContinuationRecovery({
        runId: RUN,
        ownerUserId: OWNER,
        sessionId: SESSION,
        store: makePriors(201),
      }),
    "recovery_limit_exceeded",
  );
});

test("continuation: a non-terminal prior run fails closed", async () => {
  const priorRun = makeRun({ id: "run_stuck", messageId: "msg_stuck", status: "running" });
  const store = makeStore({
    priorRuns: [priorRun],
    messages: { msg_stuck: makeMessage({ id: "msg_stuck", text: "hi" }) },
  }).store;
  await expectCodeAsync(
    () =>
      buildContinuationRecovery({
        runId: RUN,
        ownerUserId: OWNER,
        sessionId: SESSION,
        store,
      }),
    "recovery_inconsistent",
  );
});
