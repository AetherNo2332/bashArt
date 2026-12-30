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
import { createPiLoopProvider } from "../src/loop/pi/pi-provider.js";
import { ProcessLoopProvider } from "../src/loop/process/process-provider.js";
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
  options: { approvalPollMs?: number; signal?: AbortSignal; maxToolCallsPerStep?: number } = {},
): Promise<{ outcome: RunOutcome; session: HostLoopSession }> {
  const base = await mkdtemp(join(tmpdir(), "bashart-loop-host-"));
  const session = new HostLoopSession({
    snapshot,
    bridge,
    lease,
    workRoot: join(base, "work"),
    provider,
    ...(options.approvalPollMs !== undefined ? { approvalPollMs: options.approvalPollMs } : {}),
    ...(options.maxToolCallsPerStep !== undefined ? { maxToolCallsPerStep: options.maxToolCallsPerStep } : {}),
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

test("provider-independent host contract: maxToolCallsPerStep rejects an over-limit step before any tool batch", async () => {
  const calls: ToolCall[] = [
    { call_id: "c1", name: "tool.a", args: {} },
    { call_id: "c2", name: "tool.a", args: {} },
  ];
  let modelSteps = 0;
  let batchCalls = 0;
  const bridge = {
    async modelStep(_lease: Lease, stepId: string) {
      modelSteps += 1;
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
    async toolBatch() {
      batchCalls += 1;
      throw new Error("an over-limit model step must not start a tool batch");
    },
    async toolAdvance() {
      throw new Error("an over-limit model step must not advance tools");
    },
  };
  const provider = providerWith(async (_input, host) => {
    await host.modelTurn({
      messages: [{ role: "user", parts: [{ type: "text", text: "hi" }] }],
      tools: ["tool.a"],
    });
    return { status: "succeeded", final_text: "turn accepted" };
  });

  const rejected = await withSession(snapshotOf({ tools: [TOOL_A] }), bridge as never, provider, {
    maxToolCallsPerStep: 1,
  });
  assert.equal(modelSteps, 1);
  assert.equal(batchCalls, 0, "over-limit step is rejected before any tool batch");
  assert.equal(rejected.outcome.status, "failed");
  if (rejected.outcome.status === "failed") {
    assert.equal(rejected.outcome.error.code, "invalid_value");
    assert.match(rejected.outcome.error.message, /emitted 2 tool calls \(limit 1\)/);
  }

  // The boundary is inclusive: exactly the configured limit is accepted.
  const accepted = await withSession(snapshotOf({ tools: [TOOL_A] }), bridge as never, provider, {
    maxToolCallsPerStep: 2,
  });
  assert.equal(accepted.outcome.status, "succeeded");
  assert.equal(batchCalls, 0, "the provider did not execute the accepted tool calls");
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

function dualModes(): Array<{ name: string; create: () => LoopProvider }> {
  return [
    { name: "in-process Pi", create: () => createPiLoopProvider() },
    {
      name: "process Pi",
      create: () =>
        new ProcessLoopProvider({
          abortGraceMs: 150,
          closeTimeoutMs: 2000,
          helloTimeoutMs: 30_000,
        }),
    },
  ];
}

const DUAL_CAPABILITIES = capabilities;

test("dual-mode Pi contract: reasoning_level reaches ModelRequest in both in-process and process modes", async () => {
  const observations: Array<Record<string, unknown>> = [];
  for (const mode of dualModes()) {
    const requests: Array<{ reasoning?: string; stepIndex: number; messageCount: number }> = [];
    const bridge = {
      async modelStep(_lease: Lease, stepId: string, stepIndex: number, request: { reasoning?: string; messages: unknown[] }) {
        requests.push({ ...(request.reasoning !== undefined ? { reasoning: request.reasoning } : {}), stepIndex, messageCount: request.messages.length });
        return {
          type: "model-step.result" as const,
          protocol: PROTOCOL,
          step_id: stepId,
          status: "completed" as const,
          message: { text: "dual ok", tool_calls: [] },
          usage: { input_tokens: 1, output_tokens: 1 },
          stop_reason: "stop" as const,
          cost_microcredits: 0,
        };
      },
    };
    const { outcome } = await withSession(
      snapshotOf({ reasoning_level: "xhigh" }),
      bridge,
      mode.create(),
    );
    assert.deepEqual(outcome, { status: "succeeded", finalText: "dual ok" }, mode.name);
    assert.equal(requests.length, 1, mode.name);
    observations.push({ mode: mode.name, outcome, reasoning: requests[0]?.reasoning, stepIndex: requests[0]?.stepIndex });
  }
  assert.deepEqual(
    observations.map(({ mode: _mode, ...rest }) => rest),
    [
      { outcome: { status: "succeeded", finalText: "dual ok" }, reasoning: "xhigh", stepIndex: 0 },
      { outcome: { status: "succeeded", finalText: "dual ok" }, reasoning: "xhigh", stepIndex: 0 },
    ],
  );
});

test("dual-mode Pi contract: ordered tool call matches in-process and process modes", async () => {
  const observations: Array<Record<string, unknown>> = [];
  for (const mode of dualModes()) {
    let modelCalls = 0;
    const advances: number[] = [];
    const secondMessages: Array<{ role: string; content: string }> = [];
    const bridge = {
      async modelStep(_lease: Lease, stepId: string, _stepIndex: number, request: { messages: Array<{ role: string; content: string }> }) {
        modelCalls += 1;
        if (modelCalls === 2) secondMessages.push(...request.messages);
        const message =
          modelCalls === 1
            ? { text: "", tool_calls: [{ call_id: "c1", name: "tool.a", args: { x: 1 } }] }
            : { text: "tool done", tool_calls: [] };
        return {
          type: "model-step.result" as const,
          protocol: PROTOCOL,
          step_id: stepId,
          status: "completed" as const,
          message,
          usage: { input_tokens: 1, output_tokens: 1 },
          stop_reason: modelCalls === 1 ? ("tool_use" as const) : ("stop" as const),
          cost_microcredits: 0,
        };
      },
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
    const { outcome } = await withSession(snapshotOf({ tools: [TOOL_A] }), bridge, mode.create());
    assert.deepEqual(outcome, { status: "succeeded", finalText: "tool done" }, mode.name);
    observations.push({
      outcome,
      modelCalls,
      advances,
      secondRoles: secondMessages.map((message) => message.role),
      secondTool: secondMessages.find((message) => message.role === "tool")?.content,
    });
  }
  assert.deepEqual(observations.map(({ mode: _mode, ...rest }) => rest), [
    { outcome: { status: "succeeded", finalText: "tool done" }, modelCalls: 2, advances: [0], secondRoles: ["user", "assistant", "tool"], secondTool: "first" },
    { outcome: { status: "succeeded", finalText: "tool done" }, modelCalls: 2, advances: [0], secondRoles: ["user", "assistant", "tool"], secondTool: "first" },
  ]);
});

test("dual-mode Pi contract: approval pause and resume matches in-process and process modes", async () => {
  const observations: Array<Record<string, unknown>> = [];
  for (const mode of dualModes()) {
    let modelCalls = 0;
    const advances: number[] = [];
    const bridge = {
      async modelStep(_lease: Lease, stepId: string) {
        modelCalls += 1;
        return {
          type: "model-step.result" as const,
          protocol: PROTOCOL,
          step_id: stepId,
          status: "completed" as const,
          message:
            modelCalls === 1
              ? { text: "", tool_calls: [{ call_id: "c1", name: "tool.a", args: {} }] }
              : { text: "approved done", tool_calls: [] },
          usage: { input_tokens: 1, output_tokens: 1 },
          stop_reason: modelCalls === 1 ? ("tool_use" as const) : ("stop" as const),
          cost_microcredits: 0,
        };
      },
      async toolBatch(_lease: Lease, batchId: string) {
        return {
          type: "tool-batch.result" as const,
          protocol: PROTOCOL,
          batch_id: batchId,
          decisions: [{ call_id: "c1", status: "pending_approval" as const, approval_id: "ap1" }],
          next_index: 0,
        };
      },
      async toolAdvance(_lease: Lease, batchId: string, afterIndex: number) {
        advances.push(afterIndex);
        if (advances.length === 1) {
          return {
            type: "tool-advance.result" as const,
            protocol: PROTOCOL,
            batch_id: batchId,
            status: "pending_approval" as const,
            results: [],
            next_index: 0,
            approval: { approval_id: "ap1", status: "pending" as const },
          };
        }
        return {
          type: "tool-advance.result" as const,
          protocol: PROTOCOL,
          batch_id: batchId,
          status: "complete" as const,
          results: [{ call_id: "c1", status: "ok" as const, content: [{ kind: "text", text: "approved result" }] }],
          next_index: 1,
        };
      },
    };
    const { outcome } = await withSession(snapshotOf({ tools: [TOOL_A] }), bridge, mode.create(), { approvalPollMs: 5 });
    assert.deepEqual(outcome, { status: "succeeded", finalText: "approved done" }, mode.name);
    observations.push({ outcome, modelCalls, advances });
  }
  for (const observed of observations) {
    assert.deepEqual(observed, {
      outcome: { status: "succeeded", finalText: "approved done" },
      modelCalls: 2,
      advances: [0, 0],
    });
  }
});

test("dual-mode Pi contract: checkpoint + injected + pending tool recovery matches in-process and process modes", async () => {
  const observations: Array<Record<string, unknown>> = [];
  for (const mode of dualModes()) {
    const e0 = entry({ id: "e0", role: "user", message_id: "msg_01", content: [{ type: "text", text: "hi" }] });
    const e1 = entry({
      id: "e1",
      parent_id: "e0",
      role: "injected",
      message_id: "msg_ctx",
      content: [{ type: "text", text: "injected context" }],
    });
    const e2 = entry({
      id: "e2",
      parent_id: "e1",
      role: "assistant",
      content: [],
      tool_calls: [{ call_id: "c1", name: "tool.a", args: { x: 1 } }],
    });
    const recovery: Recovery = {
      format: "agent-recovery/v1",
      entries: [e0, e1, e2],
      leaf_id: "e2",
      injected_message_ids: ["msg_01", "msg_ctx"],
      confirmed_seq: 2,
      checkpoint: { id: "ck_1", summary: "checkpoint summary", through_entry_id: "e0", confirmed_seq: 1 },
    };
    const advances: number[] = [];
    let request: { stepIndex: number; messages: Array<{ role: string; content: string }> } | undefined;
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
      async modelStep(_lease: Lease, stepId: string, stepIndex: number, got: { messages: Array<{ role: string; content: string }> }) {
        request = { stepIndex, messages: got.messages };
        return {
          type: "model-step.result" as const,
          protocol: PROTOCOL,
          step_id: stepId,
          status: "completed" as const,
          message: { text: "recovered done", tool_calls: [] },
          usage: { input_tokens: 1, output_tokens: 1 },
          stop_reason: "stop" as const,
          cost_microcredits: 0,
        };
      },
    };
    const { outcome } = await withSession(
      snapshotOf({ tools: [TOOL_A], recovery }),
      bridge,
      mode.create(),
    );
    assert.deepEqual(outcome, { status: "succeeded", finalText: "recovered done" }, mode.name);
    observations.push({
      outcome,
      advances,
      stepIndex: request?.stepIndex,
      roles: request?.messages.map((message) => message.role),
      hasSummary: request?.messages.some((message) => message.content.includes("checkpoint summary")),
      hasInjected: request?.messages.some((message) => message.content.includes("injected context")),
      hasToolResult: request?.messages.some((message) => message.content.includes("first")),
    });
  }
  for (const observed of observations) {
    assert.deepEqual(observed, {
      outcome: { status: "succeeded", finalText: "recovered done" },
      advances: [0],
      stepIndex: 1,
      roles: ["user", "user", "assistant", "tool", "user"],
      hasSummary: true,
      hasInjected: true,
      hasToolResult: true,
    });
  }
});

test("dual-mode Pi contract: threshold compaction is host-confirmed in both modes", async () => {
  // The recovery ledger counts only the four messages, excluding Pi's
  // model_change and thinking_level_change metadata. Indices are zero-based.
  const lastReplacedMessageIndex = 3;
  const observations: Array<Record<string, unknown>> = [];
  for (const mode of dualModes()) {
    let modelCalls = 0;
    const compactions: Array<{ id: string; reason: string; checkpoint: Record<string, unknown> }> = [];
    const bridge = {
      async modelStep(_lease: Lease, stepId: string) {
        modelCalls += 1;
        if (modelCalls === 1) {
          return {
            type: "model-step.result" as const,
            protocol: PROTOCOL,
            step_id: stepId,
            status: "completed" as const,
            message: { text: "a".repeat(90_000), tool_calls: [{ call_id: "c1", name: "tool.a", args: {} }] },
            usage: { input_tokens: 22000, output_tokens: 500 },
            stop_reason: "tool_use" as const,
            cost_microcredits: 0,
          };
        }
        if (modelCalls === 2) {
          return {
            type: "model-step.result" as const,
            protocol: PROTOCOL,
            step_id: stepId,
            status: "completed" as const,
            message: { text: "done", tool_calls: [] },
            usage: { input_tokens: 22000, output_tokens: 500 },
            stop_reason: "stop" as const,
            cost_microcredits: 0,
          };
        }
        return {
          type: "model-step.result" as const,
          protocol: PROTOCOL,
          step_id: stepId,
          status: "completed" as const,
          message: { text: "compaction summary from model", tool_calls: [] },
          usage: { input_tokens: 500, output_tokens: 100 },
          stop_reason: "stop" as const,
          cost_microcredits: 0,
        };
      },
      async toolBatch(_lease: Lease, batchId: string) {
        return {
          type: "tool-batch.result" as const,
          protocol: PROTOCOL,
          batch_id: batchId,
          decisions: [{ call_id: "c1", status: "execute" as const }],
          next_index: 0,
        };
      },
      async toolAdvance(_lease: Lease, batchId: string) {
        return {
          type: "tool-advance.result" as const,
          protocol: PROTOCOL,
          batch_id: batchId,
          status: "complete" as const,
          results: [{ call_id: "c1", status: "ok" as const, content: [{ kind: "text", text: "r".repeat(90_000) }] }],
          next_index: 1,
        };
      },
      async compaction(_lease: Lease, id: string, reason: string, checkpoint: Record<string, unknown>) {
        compactions.push({ id, reason, checkpoint });
        return {
          type: "compaction.result" as const,
          protocol: PROTOCOL,
          compaction_id: id,
          status: "accepted" as const,
          checkpoint_id: "ck_new",
        };
      },
    };
    const { outcome, session } = await withSession(
      snapshotOf({ tools: [TOOL_A], model: { id: "model_a", context_window: 24000, max_output_tokens: 100 } }),
      bridge,
      mode.create(),
    );
    assert.deepEqual(outcome, { status: "succeeded", finalText: "done" }, mode.name);
    const gate = (session as unknown as { checkpointGate?: { current: Record<string, unknown> | null } }).checkpointGate;
    assert.equal(compactions.length, 1, mode.name);
    assert.match(compactions[0]!.id, /^cmp_[0-9a-f]{32}$/);
    assert.equal(compactions[0]!.reason, "budget");
    const checkpoint = compactions[0]!.checkpoint as {
      summary: string;
      tokens_before: number;
      tokens_after: number;
      replaces_through_index: number;
    };
    assert.equal(checkpoint.tokens_before, 22500);
    assert.equal(checkpoint.replaces_through_index, lastReplacedMessageIndex);
    assert.ok(checkpoint.tokens_after > 0 && checkpoint.tokens_after < checkpoint.tokens_before);
    assert.ok(checkpoint.summary.length > 0);
    assert.equal(gate?.current?.id, "ck_new");
    assert.equal(gate?.current?.confirmedSeq ?? gate?.current?.confirmed_seq, 0);
    observations.push({
      outcome,
      modelCalls,
      compaction: {
        idShape: /^cmp_[0-9a-f]{32}$/.test(compactions[0]!.id),
        reason: compactions[0]!.reason,
        tokensBefore: checkpoint.tokens_before,
        replacesThroughIndex: checkpoint.replaces_through_index,
        tokensShrunk: checkpoint.tokens_after > 0 && checkpoint.tokens_after < checkpoint.tokens_before,
        summaryPresent: checkpoint.summary.length > 0,
      },
      gate: {
        id: gate?.current?.id,
        summaryNonEmpty: typeof gate?.current?.summary === "string" && gate.current.summary.length > 0,
        confirmedSeq: gate?.current?.confirmedSeq,
        throughEntryPresent: typeof gate?.current?.throughEntryId === "string" && gate.current.throughEntryId !== "",
      },
    });
  }
  const expected = {
    outcome: { status: "succeeded", finalText: "done" },
    modelCalls: 3,
    compaction: {
      idShape: true,
      reason: "budget",
      tokensBefore: 22500,
      replacesThroughIndex: lastReplacedMessageIndex,
      tokensShrunk: true,
      summaryPresent: true,
    },
    gate: {
      id: "ck_new",
      summaryNonEmpty: true,
      confirmedSeq: 0,
      throughEntryPresent: true,
    },
  };
  assert.deepEqual(observations, [expected, expected]);
});

test("dual-mode Pi contract: external cancellation resolves canceled and stops both providers", async () => {
  const observations: Array<Record<string, unknown>> = [];
  for (const mode of dualModes()) {
    const controller = new AbortController();
    let started: (() => void) | undefined;
    const startedPromise = new Promise<void>((resolve) => {
      started = resolve;
    });
    let modelCalls = 0;
    const bridge = {
      async modelStep(_lease: Lease, _stepId: string, _stepIndex: number, _request: unknown, signal?: AbortSignal) {
        modelCalls += 1;
        started?.();
        return await new Promise<never>((_resolve, reject) => {
          const stop = (): void => reject(new BridgeError("canceled", "run stopped", false));
          if (signal?.aborted) stop();
          else signal?.addEventListener("abort", stop, { once: true });
        });
      },
    };
    const pending = withSession(snapshotOf(), bridge, mode.create(), { signal: controller.signal });
    await Promise.race([
      startedPromise,
      new Promise<never>((_resolve, reject) => setTimeout(() => reject(new Error(`${mode.name} did not start`)), 30_000)),
    ]);
    controller.abort(new BridgeError("canceled", "run stopped", false));
    const { outcome } = await pending;
    assert.deepEqual(outcome, { status: "canceled" }, mode.name);
    observations.push({ outcome, modelCalls });
  }
  assert.deepEqual(observations, [
    { outcome: { status: "canceled" }, modelCalls: 1 },
    { outcome: { status: "canceled" }, modelCalls: 1 },
  ]);
});

test("provider-independent host contract: usage() sums all steps while lastUsage() tracks the final completed step", async () => {
  let step = 0;
  const bridge = {
    async modelStep(_lease: Lease, stepId: string) {
      step += 1;
      return {
        type: "model-step.result" as const,
        protocol: PROTOCOL,
        step_id: stepId,
        status: "completed" as const,
        message: { text: `step-${step}`, tool_calls: [] },
        usage:
          step === 1
            ? { input_tokens: 500, output_tokens: 100, cached_tokens: 0 }
            : { input_tokens: 640, output_tokens: 80, cached_tokens: 512 },
        stop_reason: "stop" as const,
        cost_microcredits: 0,
      };
    },
  };
  const provider = providerWith(async (_input, host) => {
    await host.modelTurn({ messages: [{ role: "user", parts: [{ type: "text", text: "hi" }] }], tools: [] });
    await host.modelTurn({
      messages: [
        { role: "user", parts: [{ type: "text", text: "hi" }] },
        { role: "assistant", parts: [{ type: "text", text: "step-1" }] },
        { role: "user", parts: [{ type: "text", text: "again" }] },
      ],
      tools: [],
    });
    return { status: "succeeded", final_text: "done" };
  });
  const { outcome, session } = await withSession(snapshotOf(), bridge, provider);
  assert.deepEqual(outcome, { status: "succeeded", finalText: "done" });
  assert.deepEqual(session.usage(), { input_tokens: 1140, output_tokens: 180, cached_tokens: 512 });
  assert.deepEqual(session.lastUsage(), { input_tokens: 640, output_tokens: 80, cached_tokens: 512 });
});
