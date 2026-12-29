import { test } from "node:test";
import assert from "node:assert/strict";
import { BridgeError } from "../src/bridge.js";
import type { Claim, Lease, Snapshot, TerminalResult } from "../src/frames.js";
import { executeClaimedRun, type RunBridge, type RunSessionFactoryInput } from "../src/worker/run.js";
import { RunFailure } from "../src/worker/run-error.js";
import type { RunOutcome, RunSession } from "../src/worker/run-types.js";

const PROTOCOL = "agentprotocol/v1";

function claimOf(runId = "run_01", ttlMs = 5000): Claim {
  return {
    run_id: runId,
    lease_id: `lease_${runId}`,
    fence: 1,
    lease_expires_at: new Date(Date.now() + ttlMs).toISOString(),
  };
}

function snapshotOf(): Snapshot {
  const recovery = {
    format: "agent-recovery/v1" as const,
    entries: [],
    leaf_id: null,
    injected_message_ids: [],
    confirmed_seq: 0,
  };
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
    budget: { max_steps: 4, max_cost_microcredits: 0 },
    cancel_requested: false,
    recovery,
  };
}

function renewResult(expiresInMs: number, cancelRequested: boolean) {
  return {
    type: "renew.result" as const,
    protocol: PROTOCOL,
    lease_expires_at: new Date(Date.now() + expiresInMs).toISOString(),
    cancel_requested: cancelRequested,
  };
}

function bridgeWith(overrides: Partial<RunBridge> = {}): RunBridge {
  const unused = async (): Promise<never> => {
    throw new Error("unexpected bridge call");
  };
  return {
    renew: unused,
    snapshot: unused,
    modelStep: unused,
    toolBatch: unused,
    toolAdvance: unused,
    compaction: unused,
    events: unused,
    terminal: unused,
    cancel: unused,
    ...overrides,
  } as RunBridge;
}

function sessionWith(
  outcome: RunOutcome | ((signal: AbortSignal) => Promise<RunOutcome>),
  onDispose?: () => void,
): (input: RunSessionFactoryInput) => RunSession {
  return () => ({
    async execute(signal: AbortSignal): Promise<RunOutcome> {
      if (typeof outcome === "function") return await outcome(signal);
      return outcome;
    },
    async dispose(): Promise<void> {
      onDispose?.();
    },
  });
}

function awaitAbort(signal: AbortSignal): Promise<RunOutcome> {
  return new Promise<RunOutcome>((resolve) => {
    if (signal.aborted) {
      resolve({ status: "canceled" });
      return;
    }
    signal.addEventListener("abort", () => resolve({ status: "canceled" }), { once: true });
  });
}

async function waitFor(predicate: () => boolean, timeoutMs = 2000): Promise<void> {
  const start = Date.now();
  while (!predicate()) {
    if (Date.now() - start > timeoutMs) throw new Error("waitFor timed out");
    await new Promise((resolve) => setTimeout(resolve, 5));
  }
}

test("an already expired claim does no snapshot fetch and creates no session", async () => {
  let snapshotCalls = 0;
  const bridge = bridgeWith({
    async snapshot() {
      snapshotCalls += 1;
      return snapshotOf();
    },
  });
  let sessionCalls = 0;
  await executeClaimedRun({
    bridge,
    claim: claimOf("run_01", -1000),
    workRoot: "unused",
    createSession: () => {
      sessionCalls += 1;
      throw new Error("must not create a session");
    },
  });
  assert.equal(snapshotCalls, 0);
  assert.equal(sessionCalls, 0);
});

test("a succeeded session reports terminal success once and disposes its resources", async () => {
  const lease: Lease = { run_id: "run_01", lease_id: "lease_run_01", fence: 1 };
  let snapshotLease: Lease | undefined;
  let terminalInput: unknown;
  let terminalCalls = 0;
  let disposed = 0;
  let created = 0;
  const bridge = bridgeWith({
    async snapshot(got) {
      snapshotLease = got;
      return snapshotOf();
    },
    async renew() {
      return renewResult(5000, false);
    },
    async terminal(_lease, input) {
      terminalCalls += 1;
      terminalInput = input;
      return { type: "terminal.result", protocol: PROTOCOL, status: input.status, duplicate: false } as TerminalResult;
    },
  });
  await executeClaimedRun({
    bridge,
    claim: claimOf(),
    workRoot: "unused",
    renewEveryMs: 50,
    createSession: (input) => {
      created += 1;
      assert.equal(input.lease.run_id, "run_01");
      return sessionWith({ status: "succeeded", finalText: "done" }, () => {
        disposed += 1;
      })(input);
    },
  });
  assert.equal(created, 1);
  assert.deepEqual(snapshotLease, lease);
  assert.equal(terminalCalls, 1);
  assert.deepEqual(terminalInput, { status: "succeeded", final_text: "done" });
  assert.equal(disposed, 1);
});

test("a failed outcome is reported with its code and retryable classification", async () => {
  let terminalInput: unknown;
  const bridge = bridgeWith({
    async snapshot() {
      return snapshotOf();
    },
    async terminal(_lease, input) {
      terminalInput = input;
      return { type: "terminal.result", protocol: PROTOCOL, status: input.status, duplicate: false } as TerminalResult;
    },
  });
  await executeClaimedRun({
    bridge,
    claim: claimOf(),
    workRoot: "unused",
    createSession: sessionWith({ status: "failed", error: { code: "unavailable", message: "bridge down" } }),
  });
  assert.deepEqual(terminalInput, {
    status: "failed",
    error: { code: "unavailable", message: "bridge down", retryable: true },
  });
});

test("aggregate model usage from the session is included in the terminal request", async () => {
  let terminalInput: unknown;
  const bridge = bridgeWith({
    async snapshot() {
      return snapshotOf();
    },
    async terminal(_lease, input) {
      terminalInput = input;
      return { type: "terminal.result", protocol: PROTOCOL, status: input.status, duplicate: false } as TerminalResult;
    },
  });
  await executeClaimedRun({
    bridge,
    claim: claimOf(),
    workRoot: "unused",
    createSession: () => ({
      async execute(): Promise<RunOutcome> {
        return { status: "succeeded", finalText: "done" };
      },
      async dispose(): Promise<void> {},
      usage: () => ({ input_tokens: 5, output_tokens: 6, cached_tokens: 2 }),
    }),
  });
  assert.deepEqual(terminalInput, {
    status: "succeeded",
    final_text: "done",
    usage: { input_tokens: 5, output_tokens: 6, cached_tokens: 2 },
  });
});

test("terminal reporting carries purpose-split usage, countable input and the last chat reading", async () => {
  let terminalInput: unknown;
  const bridge = bridgeWith({
    async snapshot() {
      return snapshotOf();
    },
    async terminal(_lease, input) {
      terminalInput = input;
      return { type: "terminal.result", protocol: PROTOCOL, status: input.status, duplicate: false } as TerminalResult;
    },
  });
  const usageBreakdown = {
    chat: {
      steps: 2,
      input_tokens: 115698,
      output_tokens: 500,
      cached_tokens: 0,
      cache_countable_input_tokens: 57348,
    },
    compaction: {
      steps: 2,
      input_tokens: 54569,
      output_tokens: 400,
      cache_countable_input_tokens: 0,
    },
  };
  await executeClaimedRun({
    bridge,
    claim: claimOf(),
    workRoot: "unused",
    createSession: () => ({
      async execute(): Promise<RunOutcome> {
        return { status: "succeeded", finalText: "done" };
      },
      async dispose(): Promise<void> {},
      usage: () => ({ input_tokens: 170267, output_tokens: 900, cached_tokens: 0 }),
      lastUsage: () => ({ input_tokens: 34810, output_tokens: 300 }),
      lastChatUsage: () => ({ input_tokens: 57348, output_tokens: 500, cached_tokens: 0 }),
      usageBreakdown: () => usageBreakdown,
    }),
  });
  assert.deepEqual(terminalInput, {
    status: "succeeded",
    final_text: "done",
    usage: { input_tokens: 170267, output_tokens: 900, cached_tokens: 0 },
    last_usage: { input_tokens: 34810, output_tokens: 300 },
    last_chat_usage: { input_tokens: 57348, output_tokens: 500, cached_tokens: 0 },
    usage_breakdown: usageBreakdown,
  });
});

test("a thrown RunFailure is reported failed without retryability for a stop class", async () => {
  let terminalInput: unknown;
  let disposed = 0;
  const bridge = bridgeWith({
    async snapshot() {
      return snapshotOf();
    },
    async terminal(_lease, input) {
      terminalInput = input;
      return { type: "terminal.result", protocol: PROTOCOL, status: input.status, duplicate: false } as TerminalResult;
    },
  });
  await executeClaimedRun({
    bridge,
    claim: claimOf(),
    workRoot: "unused",
    createSession: () => ({
      async execute(): Promise<RunOutcome> {
        throw new RunFailure("invalid_value", "bad recovery input");
      },
      async dispose(): Promise<void> {
        disposed += 1;
      },
    }),
  });
  assert.deepEqual(terminalInput, {
    status: "failed",
    error: { code: "invalid_value", message: "bad recovery input", retryable: false },
  });
  assert.equal(disposed, 1);
});

test("a snapshot for another run is reported failed and no session is created", async () => {
  let terminalInput: unknown;
  let created = 0;
  const bridge = bridgeWith({
    async snapshot() {
      return { ...snapshotOf(), run_id: "run_other" };
    },
    async terminal(_lease, input) {
      terminalInput = input;
      return { type: "terminal.result", protocol: PROTOCOL, status: input.status, duplicate: false } as TerminalResult;
    },
  });
  await executeClaimedRun({
    bridge,
    claim: claimOf(),
    workRoot: "unused",
    createSession: () => {
      created += 1;
      throw new Error("must not create a session");
    },
  });
  assert.equal(created, 0);
  assert.equal((terminalInput as { status: string }).status, "failed");
  assert.equal((terminalInput as { error: { code: string } }).error.code, "invalid_frame");
});

test("lease loss aborts the running session immediately and writes no terminal or cancel", async () => {
  let renewCalls = 0;
  let terminalCalls = 0;
  let cancelCalls = 0;
  let disposed = 0;
  let runSignal: AbortSignal | undefined;
  let aborted = false;
  const bridge = bridgeWith({
    async snapshot() {
      return snapshotOf();
    },
    async renew() {
      renewCalls += 1;
      throw new BridgeError("lease_lost", "fence rejected", false);
    },
    async terminal() {
      terminalCalls += 1;
      throw new Error("must not report terminal after lease loss");
    },
    async cancel() {
      cancelCalls += 1;
      throw new Error("must not report cancel after lease loss");
    },
  });
  const pending = executeClaimedRun({
    bridge,
    claim: claimOf(),
    workRoot: "unused",
    renewEveryMs: 10,
    createSession: () =>
      sessionWith(
        async (signal) => {
          runSignal = signal;
          return await new Promise<RunOutcome>((resolve) => {
            signal.addEventListener(
              "abort",
              () => {
                aborted = true;
                resolve({ status: "canceled" });
              },
              { once: true },
            );
          });
        },
        () => {
          disposed += 1;
        },
      )({} as RunSessionFactoryInput),
  });
  await waitFor(() => renewCalls >= 1 && aborted);
  await pending;
  assert.equal(runSignal?.aborted, true);
  assert.equal(terminalCalls, 0);
  assert.equal(cancelCalls, 0);
  assert.equal(disposed, 1);
});

test("a server cancel request aborts the session and reports the stop intent through cancel", async () => {
  let terminalCalls = 0;
  const cancels: Array<{ lease: Lease; reason: string }> = [];
  let disposed = 0;
  let runSignal: AbortSignal | undefined;
  const bridge = bridgeWith({
    async snapshot() {
      return snapshotOf();
    },
    async renew() {
      return renewResult(5000, true);
    },
    async terminal() {
      terminalCalls += 1;
      throw new Error("must not report terminal after cancel request");
    },
    async cancel(lease, reason) {
      cancels.push({ lease, reason });
      return { type: "cancel.result", protocol: PROTOCOL, status: "canceled" };
    },
  });
  const pending = executeClaimedRun({
    bridge,
    claim: claimOf(),
    workRoot: "unused",
    renewEveryMs: 10,
    createSession: (input) =>
      sessionWith(async (signal) => {
        runSignal = signal;
        return await awaitAbort(signal);
      }, () => {
        disposed += 1;
      })(input),
  });
  await waitFor(() => cancels.length >= 1);
  await pending;
  assert.equal(runSignal?.aborted, true);
  assert.equal(terminalCalls, 0);
  assert.equal(cancels.length, 1);
  assert.deepEqual(cancels[0]?.lease, { run_id: "run_01", lease_id: "lease_run_01", fence: 1 });
  assert.equal(cancels[0]?.reason, "canceled");
  assert.equal(disposed, 1);
});

test("snapshot.cancel_requested skips the session and reports cancel exactly once", async () => {
  let sessionCalls = 0;
  const cancels: string[] = [];
  const bridge = bridgeWith({
    async snapshot() {
      return { ...snapshotOf(), cancel_requested: true };
    },
    async cancel(_lease, reason) {
      cancels.push(reason);
      return { type: "cancel.result", protocol: PROTOCOL, status: "canceled" };
    },
  });
  await executeClaimedRun({
    bridge,
    claim: claimOf(),
    workRoot: "unused",
    createSession: () => {
      sessionCalls += 1;
      throw new Error("must not create a session for a canceled run");
    },
  });
  assert.equal(sessionCalls, 0);
  assert.deepEqual(cancels, ["canceled"]);
});

test("the drain hard-stop aborts local work and reports no terminal or cancel", async () => {
  let terminalCalls = 0;
  let cancelCalls = 0;
  let disposed = 0;
  let runSignal: AbortSignal | undefined;
  const stop = new AbortController();
  const bridge = bridgeWith({
    async snapshot() {
      return snapshotOf();
    },
    async renew() {
      return renewResult(5000, false);
    },
    async terminal() {
      terminalCalls += 1;
      throw new Error("must not report terminal on shutdown");
    },
    async cancel() {
      cancelCalls += 1;
      throw new Error("must not report cancel on shutdown");
    },
  });
  const pending = executeClaimedRun({
    bridge,
    claim: claimOf(),
    workRoot: "unused",
    stopSignal: stop.signal,
    createSession: (input) =>
      sessionWith(async (signal) => {
        runSignal = signal;
        return await awaitAbort(signal);
      }, () => {
        disposed += 1;
      })(input),
  });
  await waitFor(() => runSignal !== undefined);
  stop.abort(new Error("drain grace elapsed"));
  await pending;
  assert.equal(runSignal?.aborted, true);
  assert.equal(terminalCalls, 0);
  assert.equal(cancelCalls, 0);
  assert.equal(disposed, 1);
});

test("a failed terminal report is logged, does not throw and still disposes the session", async () => {
  const logs: string[] = [];
  let disposed = 0;
  const bridge = bridgeWith({
    async snapshot() {
      return snapshotOf();
    },
    async terminal() {
      throw new BridgeError("lease_lost", "gone", false);
    },
  });
  await executeClaimedRun({
    bridge,
    claim: claimOf(),
    workRoot: "unused",
    createSession: sessionWith({ status: "succeeded", finalText: "done" }, () => {
      disposed += 1;
    }),
    log: (event) => logs.push(event),
  });
  assert.equal(disposed, 1);
  assert.ok(logs.includes("terminal report failed"), `unexpected logs: ${logs.join(",")}`);
});

test("a retryable terminal write failure is retried with the identical terminal request", async () => {
  let terminalCalls = 0;
  let disposed = 0;
  const inputs: unknown[] = [];
  const bridge = bridgeWith({
    async snapshot() {
      return snapshotOf();
    },
    async terminal(_lease, input) {
      terminalCalls += 1;
      inputs.push(input);
      if (terminalCalls < 3) throw new BridgeError("unavailable", "temporary outage", true);
      return { type: "terminal.result", protocol: PROTOCOL, status: input.status, duplicate: true } as TerminalResult;
    },
  });
  await executeClaimedRun({
    bridge,
    claim: claimOf(),
    workRoot: "unused",
    terminalRetryDelayMs: 0,
    terminalMaxAttempts: 3,
    createSession: sessionWith({ status: "succeeded", finalText: "done" }, () => {
      disposed += 1;
    }),
  });
  assert.equal(terminalCalls, 3);
  assert.deepEqual(inputs[1], inputs[0]);
  assert.deepEqual(inputs[2], inputs[0]);
  assert.equal(disposed, 1);
});

test("a non-retryable terminal failure is attempted only once", async () => {
  let terminalCalls = 0;
  const logs: string[] = [];
  const bridge = bridgeWith({
    async snapshot() {
      return snapshotOf();
    },
    async terminal() {
      terminalCalls += 1;
      throw new BridgeError("invalid_value", "server rejected terminal", false);
    },
  });
  await executeClaimedRun({
    bridge,
    claim: claimOf(),
    workRoot: "unused",
    terminalRetryDelayMs: 0,
    createSession: sessionWith({ status: "succeeded", finalText: "done" }),
    log: (event) => logs.push(event),
  });
  assert.equal(terminalCalls, 1);
  assert.ok(logs.includes("terminal report failed"));
});

test("terminal retry stops at the configured attempt cap and logs failure", async () => {
  let terminalCalls = 0;
  const logs: string[] = [];
  const bridge = bridgeWith({
    async snapshot() {
      return snapshotOf();
    },
    async terminal() {
      terminalCalls += 1;
      throw new BridgeError("unavailable", "still down", true);
    },
  });
  await executeClaimedRun({
    bridge,
    claim: claimOf(),
    workRoot: "unused",
    terminalRetryDelayMs: 0,
    terminalMaxAttempts: 2,
    createSession: sessionWith({ status: "succeeded", finalText: "done" }),
    log: (event) => logs.push(event),
  });
  assert.equal(terminalCalls, 2);
  assert.ok(logs.includes("terminal report retry scheduled"));
  assert.ok(logs.includes("terminal report failed"));
});

test("runtime systemPrompt is forwarded to RunSessionFactoryInput and omitted when absent", async () => {
  const bridge = bridgeWith({
    async snapshot() {
      return snapshotOf();
    },
    async terminal(_lease, input) {
      return { type: "terminal.result", protocol: PROTOCOL, status: input.status, duplicate: false } as TerminalResult;
    },
  });
  const captured: Array<{ present: boolean; value: string | undefined }> = [];
  const prompt = "Runtime system prompt";
  await executeClaimedRun({
    bridge,
    claim: claimOf(),
    workRoot: "unused",
    systemPrompt: prompt,
    createSession: (input) => {
      captured.push({ present: "systemPrompt" in input, value: input.systemPrompt });
      return sessionWith({ status: "succeeded", finalText: "done" })(input);
    },
  });
  await executeClaimedRun({
    bridge,
    claim: claimOf(),
    workRoot: "unused",
    createSession: (input) => {
      captured.push({ present: "systemPrompt" in input, value: input.systemPrompt });
      return sessionWith({ status: "succeeded", finalText: "done" })(input);
    },
  });
  assert.deepEqual(captured, [
    { present: true, value: prompt },
    { present: false, value: undefined },
  ]);
});

test("runtime maxToolCallsPerStep is forwarded to RunSessionFactoryInput and omitted when absent", async () => {
  const bridge = bridgeWith({
    async snapshot() {
      return snapshotOf();
    },
    async terminal(_lease, input) {
      return { type: "terminal.result", protocol: PROTOCOL, status: input.status, duplicate: false } as TerminalResult;
    },
  });
  const captured: Array<{ present: boolean; value: number | undefined }> = [];
  await executeClaimedRun({
    bridge,
    claim: claimOf(),
    workRoot: "unused",
    maxToolCallsPerStep: 4,
    createSession: (input) => {
      captured.push({ present: "maxToolCallsPerStep" in input, value: input.maxToolCallsPerStep });
      return sessionWith({ status: "succeeded", finalText: "done" })(input);
    },
  });
  await executeClaimedRun({
    bridge,
    claim: claimOf(),
    workRoot: "unused",
    createSession: (input) => {
      captured.push({ present: "maxToolCallsPerStep" in input, value: input.maxToolCallsPerStep });
      return sessionWith({ status: "succeeded", finalText: "done" })(input);
    },
  });
  assert.deepEqual(captured, [
    { present: true, value: 4 },
    { present: false, value: undefined },
  ]);
});

test("resolveRuntimePolicy supplies the system prompt and max tool-call ceiling for recovery", async () => {
  const bridge = bridgeWith({
    async snapshot() {
      return snapshotOf();
    },
    async terminal(_lease, input) {
      return { type: "terminal.result", protocol: PROTOCOL, status: input.status, duplicate: false } as TerminalResult;
    },
  });
  const captured: Array<RunSessionFactoryInput> = [];
  let resolverCalls = 0;
  await executeClaimedRun({
    bridge,
    claim: claimOf(),
    workRoot: "unused",
    resolveRuntimePolicy: async () => {
      resolverCalls += 1;
      return { systemPrompt: "resolved runtime prompt", maxToolCallsPerStep: 2 };
    },
    createSession: (input) => {
      captured.push(input);
      return sessionWith({ status: "succeeded", finalText: "done" })(input);
    },
  });
  assert.equal(resolverCalls, 1);
  assert.equal(captured[0]?.systemPrompt, "resolved runtime prompt");
  assert.equal(captured[0]?.maxToolCallsPerStep, 2);
  assert.deepEqual(captured[0]?.snapshot.model, { id: "model_a", context_window: 1000, max_output_tokens: 100 });
});

test("pre-resolved runtime policy is forwarded to RunSessionFactoryInput without a resolver", async () => {
  const bridge = bridgeWith({
    async snapshot() {
      return snapshotOf();
    },
    async terminal(_lease, input) {
      return { type: "terminal.result", protocol: PROTOCOL, status: input.status, duplicate: false } as TerminalResult;
    },
  });
  const captured: Array<RunSessionFactoryInput> = [];
  await executeClaimedRun({
    bridge,
    claim: claimOf(),
    workRoot: "unused",
    systemPrompt: "cached prompt",
    maxToolCallsPerStep: 5,
    createSession: (input) => {
      captured.push(input);
      return sessionWith({ status: "succeeded", finalText: "done" })(input);
    },
  });
  assert.equal(captured[0]?.systemPrompt, "cached prompt");
  assert.equal(captured[0]?.maxToolCallsPerStep, 5);
});

test("runtime read budget and frozen skill versions flow to the session factory and the bridge policy sink", async () => {
  const policies: Array<Record<string, unknown>> = [];
  const bridge = bridgeWith({
    async snapshot() {
      return snapshotOf();
    },
    async terminal(_lease, input) {
      return { type: "terminal.result", protocol: PROTOCOL, status: input.status, duplicate: false } as TerminalResult;
    },
    setRuntimePolicy(policy) {
      policies.push({ ...policy });
    },
  });
  const captured: Array<RunSessionFactoryInput> = [];
  await executeClaimedRun({
    bridge,
    claim: claimOf(),
    workRoot: "unused",
    maxReadCallsPerRun: 5,
    skillVersions: { "skill-a": "ver-a-1" },
    createSession: (input) => {
      captured.push(input);
      return sessionWith({ status: "succeeded", finalText: "done" })(input);
    },
  });
  assert.equal(captured[0]?.maxReadCallsPerRun, 5);
  assert.deepEqual(captured[0]?.skillVersions, { "skill-a": "ver-a-1" });
  assert.equal(policies.length, 1);
  assert.equal(policies[0]?.["maxReadCallsPerRun"], 5);
  assert.deepEqual(policies[0]?.["skillVersions"], { "skill-a": "ver-a-1" });

  // Resolver fields take precedence and are handed to the bridge as runtime-only policy.
  policies.length = 0;
  captured.length = 0;
  await executeClaimedRun({
    bridge,
    claim: claimOf(),
    workRoot: "unused",
    createSession: (input) => {
      captured.push(input);
      return sessionWith({ status: "succeeded", finalText: "done" })(input);
    },
    resolveRuntimePolicy: async () => ({
      maxReadCallsPerRun: 2,
      skillVersions: { "skill-b": "ver-b-2" },
    }),
  });
  assert.equal(captured[0]?.maxReadCallsPerRun, 2);
  assert.deepEqual(captured[0]?.skillVersions, { "skill-b": "ver-b-2" });
  assert.equal(policies[0]?.["maxReadCallsPerRun"], 2);
  assert.deepEqual(policies[0]?.["skillVersions"], { "skill-b": "ver-b-2" });
});
