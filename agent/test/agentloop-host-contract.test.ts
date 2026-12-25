import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { BridgeError } from "../src/bridge.js";
import type {
  Claim,
  Lease,
  Recovery,
  RecoveryEntry,
  Snapshot,
  ToolCall,
  ToolSpec,
} from "../src/frames.js";
import type { LoopCapabilities, LoopOutcome } from "../src/loop/contract/generated.js";
import type { LoopHost, LoopProvider } from "../src/loop/contract/ports.js";
import { HostLoopSession } from "../src/loop/host/run-session.js";
import type { ModelStepBridge } from "../src/loop/host/model-turn.js";
import { stepIdFor } from "../src/loop/host/model-stream.js";
import { executeClaimedRun, type RunBridge } from "../src/worker/run.js";
import type { RunOutcome } from "../src/worker/run-types.js";

const PROTOCOL = "agentprotocol/v1";
const lease: Lease = { run_id: "run_01", lease_id: "lease_01", fence: 1 };
const capabilities: LoopCapabilities = {
  tool_ordering: "sequential",
  durable_session: "none",
  resume_from_transcript: true,
  compaction: "external",
  parallel_tool_calls: false,
};
const TOOL_A: ToolSpec = {
  name: "tool.a",
  version: 1,
  description: "tool a",
  input_schema: { type: "object" },
  write: false,
  approval: "none",
};

function recoveryOf(entries: RecoveryEntry[] = [], injected: string[] = []): Recovery {
  return {
    format: "agent-recovery/v1",
    entries,
    leaf_id: entries.at(-1)?.id ?? null,
    injected_message_ids: injected,
    confirmed_seq: 0,
  };
}

function entry(overrides: Partial<RecoveryEntry> & Pick<RecoveryEntry, "id" | "role">): RecoveryEntry {
  return { parent_id: null, run_id: "run_01", content: [{ type: "text", text: "hi" }], ...overrides };
}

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
    tools: [],
    budget: { max_steps: 8, max_cost_microcredits: 0 },
    cancel_requested: false,
    recovery: recoveryOf(),
    ...overrides,
  };
}

function textOf(result: { content: Array<{ type: "text" | "asset"; text?: string }> }): string {
  return result.content
    .filter((part) => part.type === "text")
    .map((part) => part.text ?? "")
    .join("");
}

function providerWith(
  run: (input: Parameters<LoopProvider["run"]>[0], host: LoopHost, signal: AbortSignal) => Promise<LoopOutcome>,
): LoopProvider {
  return { id: "fake-loop", capabilities, run };
}

async function withSession(
  snapshot: Snapshot,
  bridge: ModelStepBridge,
  provider: LoopProvider,
  options: { approvalPollMs?: number; signal?: AbortSignal } = {},
): Promise<{ outcome: RunOutcome; session: HostLoopSession }> {
  const base = await mkdtemp(join(tmpdir(), "bashart-loop-host-"));
  const session = new HostLoopSession({
    snapshot,
    bridge,
    lease,
    workRoot: join(base, "work"),
    provider,
    ...(options.approvalPollMs !== undefined ? { approvalPollMs: options.approvalPollMs } : {}),
  });
  try {
    const outcome = await session.execute(options.signal ?? new AbortController().signal);
    return { outcome, session };
  } finally {
    await session.dispose();
    await rm(base, { recursive: true, force: true });
  }
}

test("provider-independent host contract: normal model turn maps neutral input and outcome", async () => {
  const requests: Array<{ stepId: string; stepIndex: number; request: { messages: unknown[] } }> = [];
  const bridge = {
    async modelStep(_lease: Lease, stepId: string, stepIndex: number, request: { messages: unknown[] }) {
      requests.push({ stepId, stepIndex, request });
      return {
        type: "model-step.result" as const,
        protocol: PROTOCOL,
        step_id: stepId,
        status: "completed" as const,
        message: { text: "hello back", tool_calls: [] },
        usage: { input_tokens: 3, output_tokens: 4 },
        stop_reason: "stop" as const,
        cost_microcredits: 0,
      };
    },
  };
  const provider = providerWith(async (_input, host) => {
    const turn = await host.modelTurn({ messages: [{ role: "user", parts: [{ type: "text", text: "hi" }] }], tools: [] });
    assert.equal(turn.text, "hello back");
    assert.equal(turn.stop_reason, "stop");
    assert.deepEqual(turn.usage, { input_tokens: 3, output_tokens: 4 });
    return { status: "succeeded", final_text: turn.text };
  });
  const { outcome, session } = await withSession(snapshotOf(), bridge, provider);
  assert.deepEqual(outcome, { status: "succeeded", finalText: "hello back" });
  assert.equal(requests.length, 1);
  assert.equal(requests[0]?.stepId, stepIdFor("run_01", 0));
  assert.deepEqual(session.usage(), { input_tokens: 3, output_tokens: 4 });
});

test("provider-independent host contract: proposed max_output_tokens is clamped to the host ceiling", async () => {
  for (const [proposed, expected] of [
    [undefined, 100],
    [40, 40],
    [200, 100],
  ] as const) {
    const seen: number[] = [];
    const bridge = {
      async modelStep(_lease: Lease, stepId: string, _stepIndex: number, request: { max_output_tokens?: number }) {
        seen.push(request.max_output_tokens ?? 0);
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
    };
    const provider = providerWith(async (_input, host) => {
      const turn = await host.modelTurn({
        messages: [{ role: "user", parts: [{ type: "text", text: "hi" }] }],
        tools: [],
        ...(proposed !== undefined ? { max_output_tokens: proposed } : {}),
      });
      return { status: "succeeded", final_text: turn.text };
    });
    const { outcome } = await withSession(snapshotOf(), bridge, provider);
    assert.equal(outcome.status, "succeeded");
    assert.deepEqual(seen, [expected]);
  }
});

test("provider-independent host contract: ordered tool call goes through host batches", async () => {
  const calls: ToolCall[] = [{ call_id: "c1", name: "tool.a", args: { x: 1 } }];
  const batchCalls: string[] = [];
  const advances: number[] = [];
  const bridge = {
    async modelStep(_lease: Lease, stepId: string) {
      return {
        type: "model-step.result" as const,
        protocol: PROTOCOL,
        step_id: stepId,
        status: "completed" as const,
        message: { text: "", tool_calls: calls },
        usage: { input_tokens: 1, output_tokens: 2 },
        stop_reason: "tool_use" as const,
        cost_microcredits: 0,
      };
    },
    async toolBatch(_lease: Lease, batchId: string, _stepId: string, gotCalls: ToolCall[]) {
      batchCalls.push(`${batchId}|${gotCalls.length}`);
      return {
        type: "tool-batch.result" as const,
        protocol: PROTOCOL,
        batch_id: batchId,
        decisions: [{ call_id: "c1", status: "execute" as const }],
        next_index: 0,
      };
    },
    async toolAdvance(_lease: Lease, batchId: string, afterIndex: number) {
      advances.push(afterIndex);
      return {
        type: "tool-advance.result" as const,
        protocol: PROTOCOL,
        batch_id: batchId,
        status: "complete" as const,
        results: [{ call_id: "c1", status: "ok" as const, content: [{ kind: "text", text: "first" }] }],
        next_index: 1,
      };
    },
  };
  const provider = providerWith(async (_input, host) => {
    const turn = await host.modelTurn({
      messages: [{ role: "user", parts: [{ type: "text", text: "hi" }] }],
      tools: ["tool.a"],
    });
    assert.equal(turn.stop_reason, "tool_use");
    const result = await host.executeTool({ call_id: "c1", name: "tool.a", args: { x: 1 } });
    assert.equal(result.is_error, false);
    assert.equal(textOf(result), "first");
    return { status: "succeeded", final_text: "done" };
  });
  const { outcome } = await withSession(
    snapshotOf({ tools: [TOOL_A] }),
    bridge,
    provider,
  );
  assert.deepEqual(outcome, { status: "succeeded", finalText: "done" });
  assert.equal(batchCalls.length, 1);
  assert.equal(advances.length, 1);
  assert.equal(advances[0], 0);
});

test("provider-independent host contract: approval pauses and host-level cancellation wins without terminal state", async () => {
  const snapshot = snapshotOf({ tools: [TOOL_A] });
  const calls: ToolCall[] = [{ call_id: "c1", name: "tool.a", args: {} }];
  const advances: number[] = [];
  let resolveToolStarted: (() => void) | undefined;
  const toolStarted = new Promise<void>((resolve) => {
    resolveToolStarted = resolve;
  });
  const bridge = {
    async modelStep(_lease: Lease, stepId: string) {
      return {
        type: "model-step.result" as const,
        protocol: PROTOCOL,
        step_id: stepId,
        status: "completed" as const,
        message: { text: "", tool_calls: calls },
        usage: { input_tokens: 1, output_tokens: 1 },
        stop_reason: "tool_use" as const,
        cost_microcredits: 0,
      };
    },
    async toolBatch(_lease: Lease, batchId: string) {
      return {
        type: "tool-batch.result" as const,
        protocol: PROTOCOL,
        batch_id: batchId,
        decisions: [{ call_id: "c1", status: "pending_approval" as const, approval_id: "ap_1" }],
        next_index: 0,
      };
    },
    async toolAdvance(_lease: Lease, batchId: string, afterIndex: number, signal?: AbortSignal) {
      advances.push(afterIndex);
      resolveToolStarted?.();
      return await new Promise<never>((_resolve, reject) => {
        if (signal?.aborted) {
          reject(new BridgeError("canceled", "run stopped", false));
          return;
        }
        signal?.addEventListener(
          "abort",
          () => reject(new BridgeError("canceled", "run stopped", false)),
          { once: true },
        );
      });
      void batchId;
    },
  };
  const provider = providerWith(async (_input, host, signal) => {
    await host.modelTurn({
      messages: [{ role: "user", parts: [{ type: "text", text: "hi" }] }],
      tools: ["tool.a"],
    });
    await host.executeTool({ call_id: "c1", name: "tool.a", args: {} }, signal);
    return signal.aborted ? { status: "canceled" } : { status: "succeeded", final_text: "done" };
  });
  const controller = new AbortController();
  const base = await mkdtemp(join(tmpdir(), "bashart-loop-cancel-"));
  const session = new HostLoopSession({
    snapshot,
    bridge: bridge as never,
    lease,
    workRoot: join(base, "work"),
    provider,
    approvalPollMs: 0,
  });
  try {
    const pending = session.execute(controller.signal);
    await toolStarted;
    controller.abort(new BridgeError("canceled", "run stopped", false));
    const outcome = await pending;
    assert.deepEqual(outcome, { status: "canceled" });
    assert.deepEqual(advances, [0]);
  } finally {
    await session.dispose();
    await rm(base, { recursive: true, force: true });
  }
});

test("executeClaimedRun: approval hang + concurrent cancel writes no terminal", async () => {
  let cancelRequested = false;
  let toolStarted = false;
  const terminalCalls: unknown[] = [];
  const cancelCalls: unknown[] = [];
  const claim: Claim = {
    run_id: "run_01",
    lease_id: "lease_01",
    fence: 1,
    lease_expires_at: new Date(Date.now() + 60_000).toISOString(),
  };
  const bridge: RunBridge = {
    async renew() {
      return {
        type: "renew.result",
        protocol: PROTOCOL,
        lease_expires_at: new Date(Date.now() + 60_000).toISOString(),
        cancel_requested: cancelRequested,
      };
    },
    async snapshot() {
      return snapshotOf({ tools: [TOOL_A] });
    },
    async modelStep(_lease, stepId) {
      return {
        type: "model-step.result",
        protocol: PROTOCOL,
        step_id: stepId,
        status: "completed",
        message: { text: "", tool_calls: [{ call_id: "c1", name: "tool.a", args: {} }] },
        usage: { input_tokens: 1, output_tokens: 1 },
        stop_reason: "tool_use",
        cost_microcredits: 0,
      };
    },
    async toolBatch(_lease, batchId) {
      return {
        type: "tool-batch.result",
        protocol: PROTOCOL,
        batch_id: batchId,
        decisions: [{ call_id: "c1", status: "pending_approval", approval_id: "ap_1" }],
        next_index: 0,
      };
    },
    async toolAdvance(_lease, _batchId, _afterIndex, signal) {
      toolStarted = true;
      return await new Promise<never>((_resolve, reject) => {
        const stop = (): void => reject(new BridgeError("canceled", "run stopped", false));
        if (signal?.aborted) stop();
        else signal?.addEventListener("abort", stop, { once: true });
      });
    },
    async compaction() {
      throw new Error("unexpected compaction");
    },
    async events(_lease, events) {
      return {
        type: "events.result",
        protocol: PROTOCOL,
        accepted: events.length,
        latest_seq: events.length,
      };
    },
    async terminal(_lease, input) {
      terminalCalls.push(input);
      return { type: "terminal.result", protocol: PROTOCOL, status: input.status, duplicate: false };
    },
    async cancel(_lease, reason) {
      cancelCalls.push(reason);
      return { type: "cancel.result", protocol: PROTOCOL, status: "canceled" };
    },
  };
  const provider = providerWith(async (_input, host, signal) => {
    await host.modelTurn({
      messages: [{ role: "user", parts: [{ type: "text", text: "hi" }] }],
      tools: ["tool.a"],
    });
    await host.executeTool({ call_id: "c1", name: "tool.a", args: {} }, signal);
    return signal.aborted ? { status: "canceled" } : { status: "succeeded", final_text: "done" };
  });
  const base = await mkdtemp(join(tmpdir(), "bashart-loop-terminal-"));
  const session = new HostLoopSession({
    snapshot: snapshotOf({ tools: [TOOL_A] }),
    bridge: bridge as never,
    lease,
    workRoot: join(base, "work"),
    provider,
    approvalPollMs: 0,
  });
  try {
    const logs: string[] = [];
    const pending = executeClaimedRun({
      bridge,
      claim,
      workRoot: join(base, "unused"),
      renewEveryMs: 5,
      createSession: () => session,
      log: (event, detail) => logs.push(`${event} ${JSON.stringify(detail)}`),
    });
    for (let i = 0; i < 200 && !toolStarted; i++) await new Promise((resolve) => setTimeout(resolve, 5));
    assert.equal(toolStarted, true, logs.join("\n"));
    cancelRequested = true;
    await pending;
    assert.equal(terminalCalls.length, 0);
    assert.deepEqual(cancelCalls, ["canceled"]);
  } finally {
    await session.dispose();
    await rm(base, { recursive: true, force: true });
  }
});

test("provider-independent host contract: retryable model errors reuse step id and stop-class errors do not retry", async () => {
  let calls = 0;
  const stepIds: string[] = [];
  const retryBridge = {
    async modelStep(_lease: Lease, stepId: string) {
      calls += 1;
      stepIds.push(stepId);
      if (calls === 1) throw new BridgeError("unavailable", "temporary", true, 0);
      return {
        type: "model-step.result" as const,
        protocol: PROTOCOL,
        step_id: stepId,
        status: "completed" as const,
        message: { text: "recovered", tool_calls: [] },
        usage: { input_tokens: 1, output_tokens: 1 },
        stop_reason: "stop" as const,
        cost_microcredits: 0,
      };
    },
  };
  const okProvider = providerWith(async (_input, host) => {
    const turn = await host.modelTurn({ messages: [{ role: "user", parts: [{ type: "text", text: "hi" }] }], tools: [] });
    return { status: "succeeded", final_text: turn.text };
  });
  const retried = await withSession(snapshotOf(), retryBridge as never, okProvider);
  assert.equal(calls, 2);
  assert.equal(stepIds[0], stepIds[1]);
  assert.deepEqual(retried.outcome, { status: "succeeded", finalText: "recovered" });

  let stopCalls = 0;
  const stopBridge = {
    async modelStep() {
      stopCalls += 1;
      throw new BridgeError("budget_exhausted", "budget exhausted", false);
    },
  };
  const stopped = await withSession(snapshotOf(), stopBridge as never, okProvider);
  assert.equal(stopCalls, 1);
  assert.equal(stopped.outcome.status, "failed");
  if (stopped.outcome.status === "failed") assert.equal(stopped.outcome.error.code, "budget_exhausted");
});

test("provider-independent host contract: recovery resumes pending tool calls before provider run", async () => {
  const e0 = entry({ id: "e0", role: "user", message_id: "msg_01", content: [{ type: "text", text: "hi" }] });
  const e1 = entry({
    id: "e1",
    parent_id: "e0",
    role: "assistant",
    content: [],
    tool_calls: [{ call_id: "c1", name: "tool.a", args: {} }],
  });
  const snapshot = snapshotOf({
    tools: [TOOL_A],
    recovery: recoveryOf([e0, e1], ["msg_01"]),
  });
  const advances: number[] = [];
  const bridge = {
    async toolBatch(_lease: Lease, batchId: string) {
      return {
        type: "tool-batch.result" as const,
        protocol: PROTOCOL,
        batch_id: batchId,
        decisions: [{ call_id: "c1", status: "execute" as const }],
        next_index: 0,
      };
    },
    async toolAdvance(_lease: Lease, batchId: string, afterIndex: number) {
      advances.push(afterIndex);
      return {
        type: "tool-advance.result" as const,
        protocol: PROTOCOL,
        batch_id: batchId,
        status: "complete" as const,
        results: [{ call_id: "c1", status: "ok" as const, content: [{ kind: "text", text: "first" }] }],
        next_index: 1,
      };
    },
  };
  let seenInput: Parameters<LoopProvider["run"]>[0] | undefined;
  const provider = providerWith(async (input) => {
    seenInput = input;
    assert.equal(input.continue, true);
    const last = input.transcript.at(-1);
    assert.equal(last?.role, "assistant");
    assert.equal(last?.entry_id, "e1");
    assert.deepEqual(input.recovered_tool_batch, {
      batch_id: input.recovered_tool_batch?.batch_id,
      calls: [{ call_id: "c1", name: "tool.a", args: {} }],
      results: [
        {
          index: 0,
          result: { content: [{ type: "text", text: "first" }], is_error: false },
        },
      ],
      from_index: 0,
      disposition: "complete",
    });
    assert.match(input.recovered_tool_batch?.batch_id ?? "", /^tb_[0-9a-f]{32}$/);
    return { status: "succeeded", final_text: "continued" };
  });
  const { outcome } = await withSession(snapshot, bridge as never, provider);
  assert.deepEqual(outcome, { status: "succeeded", finalText: "continued" });
  assert.deepEqual(advances, [0]);
  assert.equal(seenInput?.transcript.length, 2);
});

test("provider-independent host contract: checkpoint accept, reject and stale map to closed outcomes", async () => {
  for (const status of ["accepted", "rejected", "stale"] as const) {
    const seen: Array<{ reason: string; checkpoint: Record<string, unknown> }> = [];
    const bridge = {
      async modelStep() {
        throw new Error("model should not be called in checkpoint conformance");
      },
      async compaction(
        _lease: Lease,
        _id: string,
        reason: string,
        checkpoint: Record<string, unknown>,
      ) {
        seen.push({ reason, checkpoint });
        return {
          type: "compaction.result" as const,
          protocol: PROTOCOL,
          compaction_id: _id,
          status,
          ...(status === "accepted" ? { checkpoint_id: "ck_new" } : {}),
        };
      },
    };
    const provider = providerWith(async (_input, host) => {
      await host.compact?.({
        candidate: {
          reason: "budget",
          summary: "sum",
          replaces_through_index: 1,
          tokens_before: 100,
          tokens_after: 30,
        },
        ref: { compaction_id: "cmp_conformance", continuity_ref: "e2" },
      });
      return { status: "succeeded", final_text: "done" };
    });
    const { outcome } = await withSession(snapshotOf(), bridge as never, provider);
    assert.equal(seen.length, 1);
    assert.equal(seen[0]?.reason, "budget");
    assert.deepEqual(seen[0]?.checkpoint, {
      summary: "sum",
      replaces_through_index: 1,
      tokens_before: 100,
      tokens_after: 30,
    });
    if (status === "accepted") {
      assert.deepEqual(outcome, { status: "succeeded", finalText: "done" });
    } else {
      assert.equal(outcome.status, "failed");
      if (outcome.status === "failed") {
        assert.equal(outcome.error.code, status === "stale" ? "stale_checkpoint" : "invalid_value");
      }
    }
  }
});

test("provider-independent host contract: cancellation resolves canceled", async () => {
  const controller = new AbortController();
  let started: (() => void) | undefined;
  const startedPromise = new Promise<void>((resolve) => {
    started = resolve;
  });
  const provider = providerWith(async (_input, _host, signal) => {
    started?.();
    return await new Promise<LoopOutcome>((resolve) => {
      if (signal.aborted) resolve({ status: "canceled" });
      else signal.addEventListener("abort", () => resolve({ status: "canceled" }), { once: true });
    });
  });
  const pending = withSession(snapshotOf(), { async modelStep() { throw new Error("unused"); } } as never, provider, {
    signal: controller.signal,
  });
  await startedPromise;
  controller.abort(new BridgeError("canceled", "run stopped", false));
  const { outcome } = await pending;
  assert.deepEqual(outcome, { status: "canceled" });
});
