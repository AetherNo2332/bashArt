import { test } from "node:test";
import assert from "node:assert/strict";
import { access, mkdtemp, readdir, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join, sep } from "node:path";
import type { Lease, Recovery, RecoveryEntry, Snapshot, ToolCall } from "../src/frames.js";
import type { ModelStepBridge } from "../src/loop/pi/model-port.js";
import { stepIdFor } from "../src/loop/host/model-stream.js";
import {
  CONTINUATION_PROMPT,
  PiRunSession,
  type AssistantFinalState,
  type OpenPiSessionInput,
  type PiModelStreamFactory,
  type PiSessionHandle,
  type PiSessionHost,
} from "../src/loop/pi/pi-provider.js";
import { toolBatchIdFor } from "../src/loop/host/tools.js";

const lease = { run_id: "run_01", lease_id: "lease_01", fence: 1 };

function entry(overrides: Partial<RecoveryEntry> & Pick<RecoveryEntry, "id" | "role">): RecoveryEntry {
  return { parent_id: null, run_id: "run_01", content: [{ type: "text", text: "hi" }], ...overrides };
}

function recoveryOf(entries: RecoveryEntry[], injected: string[] = []): Recovery {
  return {
    format: "agent-recovery/v1",
    entries,
    leaf_id: entries.at(-1)?.id ?? null,
    injected_message_ids: injected,
    confirmed_seq: 1,
  };
}

function snapshotOf(recovery: Recovery, overrides: Partial<Snapshot> = {}): Snapshot {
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
    ...overrides,
  };
}

const freshRecovery = recoveryOf([]);
const unusedBridge: ModelStepBridge = {
  async modelStep() {
    throw new Error("model bridge must not be called by this session test");
  },
};
const unusedStream: PiModelStreamFactory = () => {
  return {
    streamSimple: (() => {
      throw new Error("streamSimple must not be called by this session test");
    }) as never,
    failure: () => undefined,
  };
};

interface Captured {
  input: OpenPiSessionInput;
  cwdExists: boolean;
  agentDirExists: boolean;
  promptTexts: string[];
  aborts: number;
  disposes: number;
}

function fakeHost(
  captures: Captured[],
  final: AssistantFinalState = { text: "answer", stopReason: "stop" },
): PiSessionHost {
  return async (input: OpenPiSessionInput): Promise<PiSessionHandle> => {
    let cwdExists = true;
    let agentDirExists = true;
    try {
      await access(input.cwd);
    } catch {
      cwdExists = false;
    }
    try {
      await access(input.agentDir);
    } catch {
      agentDirExists = false;
    }
    const captured: Captured = {
      input,
      cwdExists,
      agentDirExists,
      promptTexts: [],
      aborts: 0,
      disposes: 0,
    };
    captures.push(captured);
    let current: AssistantFinalState | undefined;
    return {
      async prompt(text: string): Promise<void> {
        captured.promptTexts.push(text);
        current = final;
      },
      async abort(): Promise<void> {
        captured.aborts += 1;
      },
      dispose(): void {
        captured.disposes += 1;
      },
      finalAssistant(): AssistantFinalState | undefined {
        return current;
      },
    };
  };
}

function sessionWith(
  snapshot: Snapshot,
  host: PiSessionHost,
  workRoot: string,
): PiRunSession {
  return new PiRunSession({
    snapshot,
    bridge: unusedBridge,
    lease,
    workRoot,
    host,
    createModelStream: unusedStream,
  });
}

async function withBaseDir<T>(run: (base: string) => Promise<T>): Promise<T> {
  const base = await mkdtemp(join(tmpdir(), "bashart-pi-session-test-"));
  try {
    return await run(base);
  } finally {
    await rm(base, { recursive: true, force: true });
  }
}

test("a fresh run gets one private workspace, one session and prompts the input once", async () => {
  await withBaseDir(async (base) => {
    const workRoot = join(base, "work");
    const captures: Captured[] = [];
    const session = sessionWith(snapshotOf(freshRecovery), fakeHost(captures), workRoot);
    const outcome = await session.execute(new AbortController().signal);
    assert.deepEqual(outcome, { status: "succeeded", finalText: "answer" });
    assert.equal(captures.length, 1);
    const captured = captures[0]!;
    assert.equal(captured.cwdExists, true);
    assert.equal(captured.agentDirExists, true);
    assert.ok(captured.input.cwd.startsWith(workRoot + sep));
    assert.ok(captured.input.agentDir.startsWith(workRoot + sep));
    assert.notEqual(captured.input.cwd, captured.input.agentDir);
    assert.deepEqual(captured.promptTexts, ["hi"]);
    assert.equal(captured.input.restoreEntries.length, 0);

    await assert.rejects(() => session.execute(new AbortController().signal), /only once/);
    assert.equal(captures.length, 1);

    await session.dispose();
    assert.equal(captured.disposes, 1);
    await assert.rejects(() => access(captured.input.cwd));
    assert.deepEqual(await readdir(workRoot), []);
  });
});

test("an already injected run whose branch ends in a final assistant answer does not prompt again", async () => {
  await withBaseDir(async (base) => {
    const e1 = entry({ id: "e1", role: "user", message_id: "msg_01", content: [{ type: "text", text: "hi" }] });
    const e2 = entry({ id: "e2", parent_id: "e1", role: "assistant", content: [{ type: "text", text: "final" }], tool_calls: [] });
    const recovery = recoveryOf([e1, e2], ["msg_01"]);
    const captures: Captured[] = [];
    const session = sessionWith(snapshotOf(recovery), fakeHost(captures), join(base, "work"));
    const outcome = await session.execute(new AbortController().signal);
    assert.deepEqual(outcome, { status: "succeeded", finalText: "final" });
    assert.equal(captures[0]?.promptTexts.length, 0);
    assert.equal(captures[0]?.input.restoreEntries.length, 2);
    await session.dispose();
  });
});

test("an injected branch ending in a tool result continues once with the continuation prompt, not the input", async () => {
  await withBaseDir(async (base) => {
    const e1 = entry({ id: "e1", role: "user", message_id: "msg_01", content: [{ type: "text", text: "hi" }] });
    const e2 = entry({ id: "e2", parent_id: "e1", role: "assistant", content: [], tool_calls: [{ call_id: "c1", name: "tool.a", args: {} }] });
    const e3 = entry({ id: "e3", parent_id: "e2", role: "tool", content: [{ type: "text", text: "ok" }], tool_call_id: "c1", name: "tool.a", is_error: false });
    const recovery = recoveryOf([e1, e2, e3], ["msg_01"]);
    const captures: Captured[] = [];
    const session = sessionWith(snapshotOf(recovery), fakeHost(captures), join(base, "work"));
    const outcome = await session.execute(new AbortController().signal);
    assert.equal(outcome.status, "succeeded");
    assert.deepEqual(captures[0]?.promptTexts, [CONTINUATION_PROMPT]);
    assert.equal(captures[0]?.input.restoreEntries.length, 3);
    await session.dispose();
  });
});

test("declared tools and pending tool calls fail closed before creating a session", async () => {
  await withBaseDir(async (base) => {
    const captures: Captured[] = [];
    const withTools = snapshotOf(freshRecovery, {
      tools: [{ name: "tool.a", version: 1, input_schema: {}, write: false, approval: "none" }],
    });
    const toolsOutcome = await sessionWith(withTools, fakeHost(captures), join(base, "work-tools")).execute(
      new AbortController().signal,
    );
    assert.equal(toolsOutcome.status, "failed");
    if (toolsOutcome.status === "failed") assert.equal(toolsOutcome.error.code, "internal");
    assert.equal(captures.length, 0);

    const e1 = entry({ id: "e1", role: "assistant", content: [], tool_calls: [{ call_id: "c1", name: "tool.a", args: {} }] });
    const pending = snapshotOf(recoveryOf([e1]));
    const pendingOutcome = await sessionWith(pending, fakeHost(captures), join(base, "work-pending")).execute(
      new AbortController().signal,
    );
    assert.equal(pendingOutcome.status, "failed");
    if (pendingOutcome.status === "failed") assert.equal(pendingOutcome.error.code, "tool_call_mismatch");
    assert.equal(captures.length, 0);
  });
});

test("missing recovery fails with a classified error and never opens a session", async () => {
  await withBaseDir(async (base) => {
    const snapshot = snapshotOf(freshRecovery);
    delete (snapshot as { recovery?: Recovery }).recovery;
    const captures: Captured[] = [];
    const outcome = await sessionWith(snapshot, fakeHost(captures), join(base, "work")).execute(
      new AbortController().signal,
    );
    assert.equal(outcome.status, "failed");
    if (outcome.status === "failed") assert.equal(outcome.error.code, "missing_field");
    assert.equal(captures.length, 0);
  });
});

test("aborting the run signal aborts the open Pi session and returns canceled", async () => {
  await withBaseDir(async (base) => {
    const controller = new AbortController();
    let releasePrompt: (() => void) | undefined;
    let promptText = "";
    let aborts = 0;
    let disposed = 0;
    const host: PiSessionHost = async () => ({
      prompt(text: string): Promise<void> {
        promptText = text;
        return new Promise<void>((resolve) => {
          releasePrompt = resolve;
        });
      },
      async abort(): Promise<void> {
        aborts += 1;
        releasePrompt?.();
      },
      dispose(): void {
        disposed += 1;
      },
      finalAssistant(): AssistantFinalState | undefined {
        return { text: "partial", stopReason: "aborted" };
      },
    });
    const session = sessionWith(snapshotOf(freshRecovery), host, join(base, "work"));
    const pending = session.execute(controller.signal);
    const started = Date.now();
    while (promptText === "") {
      if (Date.now() - started > 1000) throw new Error("prompt did not start");
      await new Promise((resolve) => setTimeout(resolve, 5));
    }
    controller.abort(new Error("lease lost"));
    const outcome = await pending;
    assert.deepEqual(outcome, { status: "canceled" });
    assert.equal(aborts, 1);
    assert.equal(promptText, "hi");
    await session.dispose();
    assert.equal(disposed, 1);
  });
});

test("a host failure becomes a failed outcome and its workspace is still cleaned up", async () => {
  await withBaseDir(async (base) => {
    const workRoot = join(base, "work");
    let openedCwd = "";
    const host: PiSessionHost = async (input) => {
      openedCwd = input.cwd;
      throw new Error("session bootstrap boom");
    };
    const session = sessionWith(snapshotOf(freshRecovery), host, workRoot);
    const outcome = await session.execute(new AbortController().signal);
    assert.equal(outcome.status, "failed");
    if (outcome.status === "failed") assert.equal(outcome.error.code, "internal");
    await session.dispose();
    await assert.rejects(() => access(openedCwd));
    assert.deepEqual(await readdir(workRoot), []);
  });
});

test("high context usage triggers one native compaction confirmed through compaction.request", async () => {
  await withBaseDir(async (base) => {
    const compactions: Array<{ id: string; reason: string; checkpoint: Record<string, number | string> }> = [];
    const bridge = {
      modelStep: unusedBridge.modelStep,
      async compaction(
        _lease: unknown,
        compactionId: string,
        reason: "budget" | "overflow" | "manual",
        checkpoint: { summary: string; replaces_through_index: number; tokens_before: number; tokens_after: number },
      ) {
        compactions.push({ id: compactionId, reason, checkpoint: { ...checkpoint } });
        return {
          type: "compaction.result" as const,
          protocol: "agentprotocol/v1",
          compaction_id: compactionId,
          status: "accepted" as const,
          checkpoint_id: "ck_new",
        };
      },
    };
    let promptTexts: string[] = [];
    let compactCalls = 0;
    const host: PiSessionHost = async () => ({
      async prompt(text: string): Promise<void> {
        promptTexts = [text];
      },
      async abort(): Promise<void> {},
      dispose(): void {},
      finalAssistant(): AssistantFinalState | undefined {
        return { text: "done", stopReason: "stop" };
      },
      contextUsage() {
        return { tokens: 900, contextWindow: 1000, percent: 90 };
      },
      async compact() {
        compactCalls += 1;
        return { summary: "native summary", firstKeptEntryId: "e2", tokensBefore: 900, estimatedTokensAfter: 100 };
      },
      branchEntryIds(): string[] {
        return ["e1", "e2"];
      },
    });
    const session = new PiRunSession({
      snapshot: snapshotOf(freshRecovery),
      bridge,
      lease,
      workRoot: join(base, "work"),
      host,
      createModelStream: unusedStream,
    });
    const outcome = await session.execute(new AbortController().signal);
    assert.deepEqual(outcome, { status: "succeeded", finalText: "done" });
    assert.deepEqual(promptTexts, ["hi"]);
    assert.equal(compactCalls, 1);
    assert.equal(compactions.length, 1);
    assert.equal(compactions[0]?.reason, "budget");
    assert.equal(compactions[0]?.checkpoint.summary, "native summary");
    assert.equal(compactions[0]?.checkpoint.replaces_through_index, 0);
    assert.equal(compactions[0]?.checkpoint.tokens_before, 900);
    assert.equal(compactions[0]?.checkpoint.tokens_after, 100);
    assert.match(compactions[0]?.id ?? "", /^cmp_[0-9a-f]{32}$/);
    await session.dispose();
  });
});

test("a rejected compaction fails the run instead of continuing on an unconfirmed checkpoint", async () => {
  await withBaseDir(async (base) => {
    let compactions = 0;
    const bridge = {
      modelStep: unusedBridge.modelStep,
      async compaction(_lease: unknown, compactionId: string) {
        compactions += 1;
        return {
          type: "compaction.result" as const,
          protocol: "agentprotocol/v1",
          compaction_id: compactionId,
          status: "rejected" as const,
        };
      },
    };
    const host: PiSessionHost = async () => ({
      async prompt(): Promise<void> {},
      async abort(): Promise<void> {},
      dispose(): void {},
      finalAssistant(): AssistantFinalState | undefined {
        return { text: "done", stopReason: "stop" };
      },
      contextUsage() {
        return { tokens: 950, contextWindow: 1000, percent: 95 };
      },
      async compact() {
        return { summary: "native summary", firstKeptEntryId: "e2", tokensBefore: 950, estimatedTokensAfter: 100 };
      },
      branchEntryIds(): string[] {
        return ["e1", "e2"];
      },
    });
    const session = new PiRunSession({
      snapshot: snapshotOf(freshRecovery),
      bridge,
      lease,
      workRoot: join(base, "work"),
      host,
      createModelStream: unusedStream,
    });
    const outcome = await session.execute(new AbortController().signal);
    assert.equal(outcome.status, "failed");
    if (outcome.status === "failed") assert.equal(outcome.error.code, "invalid_value");
    assert.equal(compactions, 1);
    await session.dispose();
  });
});

test("an events-capable bridge receives the run's outbox and pending events are flushed after prompt", async () => {
  await withBaseDir(async (base) => {
    const sent: Array<Array<{ event_id: string; kind: string; text?: string }>> = [];
    const bridge = {
      async modelStep(_lease: Lease, stepId: string) {
        return {
          type: "model-step.result" as const,
          protocol: "agentprotocol/v1",
          step_id: stepId,
          status: "completed" as const,
          message: { text: "hello event", tool_calls: [] },
          usage: { input_tokens: 1, output_tokens: 1 },
          stop_reason: "stop" as const,
          cost_microcredits: 0,
        };
      },
      async events(_lease: unknown, events: Array<{ event_id: string; kind: string }>) {
        sent.push(events);
        return { type: "events.result" as const, protocol: "agentprotocol/v1", accepted: events.length, latest_seq: 2 };
      },
    };
    const host: PiSessionHost = async (input) => ({
      async prompt(): Promise<void> {
        const stream = input.stream.streamSimple(
          { api: "x", provider: "test", id: "model_a", name: "model_a" } as never,
          { messages: [{ role: "user", content: "hi", timestamp: 1 }] } as never,
          {} as never,
        );
        for await (const _event of stream as AsyncIterable<unknown>) {
          // Drain completion stream so host.modelTurn emits the text event.
        }
      },
      async abort(): Promise<void> {},
      dispose(): void {},
      finalAssistant(): AssistantFinalState | undefined {
        return { text: "hello event", stopReason: "stop" };
      },
    });
    const session = new PiRunSession({
      snapshot: snapshotOf(freshRecovery),
      bridge,
      lease,
      workRoot: join(base, "work"),
      host,
    });
    const outcome = await session.execute(new AbortController().signal);
    assert.equal(outcome.status, "succeeded");
    assert.equal(sent.length, 1);
    assert.equal(sent[0]?.length, 1);
    assert.equal(sent[0]?.[0]?.kind, "text_delta");
    assert.equal(sent[0]?.[0]?.text, "hello event");
    await session.dispose();
  });
});

const TOOL_A = { name: "tool.a", version: 1, description: "A tool", input_schema: { type: "object" }, write: false, approval: "none" as const };

test("frozen tools are registered with Pi and a model tool call completes through toolBatch/toolAdvance", async () => {
  await withBaseDir(async (base) => {
    const snapshot = snapshotOf(freshRecovery, { tools: [TOOL_A] });
    const calls: ToolCall[] = [{ call_id: "c1", name: "tool.a", args: { x: 1 } }];
    const batchIds: string[] = [];
    const advances: number[] = [];
    const bridge: ModelStepBridge = {
      async modelStep(_lease: Lease, stepId: string) {
        assert.equal(stepId, stepIdFor("run_01", 0));
        return {
          type: "model-step.result" as const,
          protocol: "agentprotocol/v1",
          step_id: stepId,
          status: "completed" as const,
          message: { text: "", tool_calls: calls },
          usage: { input_tokens: 1, output_tokens: 1 },
          stop_reason: "tool_use" as const,
          cost_microcredits: 0,
        };
      },
      async toolBatch(_lease: Lease, batchId: string, stepId: string, gotCalls: ToolCall[]) {
        batchIds.push(batchId);
        assert.equal(stepId, stepIdFor("run_01", 0));
        assert.deepEqual(gotCalls, calls);
        return { type: "tool-batch.result", protocol: "agentprotocol/v1", batch_id: batchId, decisions: [{ call_id: "c1", status: "execute" }], next_index: 0 };
      },
      async toolAdvance(_lease: Lease, batchId: string, afterIndex: number) {
        advances.push(afterIndex);
        return {
          type: "tool-advance.result",
          protocol: "agentprotocol/v1",
          batch_id: batchId,
          status: "complete",
          results: [{ call_id: "c1", status: "ok", content: [{ kind: "text", text: "first" }] }],
          next_index: 1,
        };
      },
    };
    let captured: OpenPiSessionInput | undefined;
    let toolText = "";
    let finished: AssistantFinalState | undefined;
    const host: PiSessionHost = async (input) => {
      captured = input;
      return {
        async prompt(): Promise<void> {
          const stream = input.stream.streamSimple(
            { api: "x", provider: "test", id: "model_a", name: "model_a" } as never,
            { messages: [{ role: "user", content: "hi", timestamp: 1 }] } as never,
            {} as never,
          );
          for await (const _event of stream as AsyncIterable<unknown>) {
            // Register the model step's ordered tool batch on the host.
          }
          const definition = input.customTools?.[0];
          assert.ok(definition);
          const result = (await definition.execute("c1", { x: 1 }, undefined, undefined, {} as never)) as {
            content: Array<{ type: string; text?: string }>;
          };
          toolText = result.content.map((part) => part.text ?? "").join("");
          finished = { text: "answer", stopReason: "stop" };
        },
        async abort(): Promise<void> {},
        dispose(): void {},
        finalAssistant(): AssistantFinalState | undefined {
          return finished;
        },
      };
    };
    const session = new PiRunSession({
      snapshot,
      bridge,
      lease,
      workRoot: join(base, "work"),
      host,
    });
    const outcome = await session.execute(new AbortController().signal);
    assert.deepEqual(outcome, { status: "succeeded", finalText: "answer" });
    assert.ok(captured);
    assert.deepEqual(captured?.toolNames, ["tool.a"]);
    assert.equal(captured?.customTools?.length, 1);
    assert.equal(captured?.customTools?.[0]?.executionMode, "sequential");
    assert.equal(toolText, "first");
    assert.equal(batchIds.length, 1);
    assert.deepEqual(advances, [0]);
    await session.dispose();
  });
});

test("a pending approval pauses in the tool call, keeps polling from the first unfinished index and continues after approval", async () => {
  await withBaseDir(async (base) => {
    const snapshot = snapshotOf(freshRecovery, { tools: [TOOL_A] });
    const calls: ToolCall[] = [{ call_id: "c1", name: "tool.a", args: {} }];
    let polls = 0;
    const advances: number[] = [];
    const bridge: ModelStepBridge = {
      async modelStep(_lease: Lease, stepId: string) {
        return {
          type: "model-step.result" as const,
          protocol: "agentprotocol/v1",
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
          type: "tool-batch.result",
          protocol: "agentprotocol/v1",
          batch_id: batchId,
          decisions: [{ call_id: "c1", status: "pending_approval", approval_id: "ap_1" }],
          next_index: 0,
        };
      },
      async toolAdvance(_lease: Lease, batchId: string, afterIndex: number) {
        advances.push(afterIndex);
        polls += 1;
        if (polls > 1) {
          return {
            type: "tool-advance.result",
            protocol: "agentprotocol/v1",
            batch_id: batchId,
            status: "complete",
            results: [{ call_id: "c1", status: "ok", content: [{ kind: "text", text: "approved result" }] }],
            next_index: 1,
            approval: { approval_id: "ap_1", status: "approved" },
          };
        }
        return {
          type: "tool-advance.result",
          protocol: "agentprotocol/v1",
          batch_id: batchId,
          status: "pending_approval",
          results: [{ call_id: "c1", status: "pending_approval" }],
          next_index: 0,
          approval: { approval_id: "ap_1", status: "pending" },
        };
      },
    };
    let toolResult: { terminate?: boolean; content?: Array<{ text?: string }> } | undefined;
    let promptCalls = 0;
    let finished: AssistantFinalState | undefined;
    const host: PiSessionHost = async (input) => ({
      async prompt(): Promise<void> {
        promptCalls += 1;
        const stream = input.stream.streamSimple(
          { api: "x", provider: "test", id: "model_a", name: "model_a" } as never,
          { messages: [{ role: "user", content: "hi", timestamp: 1 }] } as never,
          {} as never,
        );
        for await (const _event of stream as AsyncIterable<unknown>) {
          // Register the model step's ordered tool batch on the host.
        }
        toolResult = (await input.customTools?.[0]?.execute("c1", {}, undefined, undefined, {} as never)) as {
          terminate?: boolean;
          content?: Array<{ text?: string }>;
        };
        finished = { text: "answer", stopReason: "stop" };
      },
      async abort(): Promise<void> {},
      dispose(): void {},
      finalAssistant(): AssistantFinalState | undefined {
        return finished;
      },
    });
    const session = new PiRunSession({
      snapshot,
      bridge,
      lease,
      workRoot: join(base, "work"),
      host,
      approvalPollMs: 0,
    });
    const outcome = await session.execute(new AbortController().signal);
    assert.deepEqual(outcome, { status: "succeeded", finalText: "answer" });
    assert.equal(toolResult?.terminate, undefined);
    assert.equal(toolResult?.content?.[0]?.text, "approved result");
    assert.equal(promptCalls, 1);
    assert.equal(polls, 2);
    assert.deepEqual(advances, [0, 0]);
    await session.dispose();
  });
});

test("a recovered pending tool batch resumes via toolAdvance and injects the toolResult before continuation", async () => {
  await withBaseDir(async (base) => {
    const e0 = entry({ id: "e0", role: "user", message_id: "msg_01", content: [{ type: "text", text: "hi" }] });
    const e1 = entry({
      id: "e1",
      parent_id: "e0",
      role: "assistant",
      content: [],
      tool_calls: [{ call_id: "c1", name: "tool.a", args: { x: 1 } }],
    });
    const snapshot = snapshotOf(recoveryOf([e0, e1], ["msg_01"]), { tools: [TOOL_A] });
    const batchCalls: string[] = [];
    const advanceCalls: number[] = [];
    const bridge: ModelStepBridge = {
      modelStep: unusedBridge.modelStep,
      async toolBatch(_lease: Lease, batchId: string, stepId: string, calls: ToolCall[]) {
        batchCalls.push(`${batchId}|${stepId}|${calls.length}`);
        return {
          type: "tool-batch.result",
          protocol: "agentprotocol/v1",
          batch_id: batchId,
          decisions: [{ call_id: "c1", status: "execute" }],
          next_index: 0,
        };
      },
      async toolAdvance(_lease: Lease, batchId: string, afterIndex: number) {
        advanceCalls.push(afterIndex);
        return {
          type: "tool-advance.result",
          protocol: "agentprotocol/v1",
          batch_id: batchId,
          status: "complete",
          results: [{ call_id: "c1", status: "ok", content: [{ kind: "text", text: "first" }] }],
          next_index: 1,
        };
      },
    };
    let captured: OpenPiSessionInput | undefined;
    let promptTexts: string[] = [];
    let finished: AssistantFinalState | undefined;
    const host: PiSessionHost = async (input) => {
      captured = input;
      return {
        async prompt(text: string): Promise<void> {
          promptTexts.push(text);
          finished = { text: "answer", stopReason: "stop" };
        },
        async abort(): Promise<void> {},
        dispose(): void {},
        finalAssistant(): AssistantFinalState | undefined {
          return finished;
        },
      };
    };
    const session = new PiRunSession({
      snapshot,
      bridge,
      lease,
      workRoot: join(base, "work"),
      host,
      createModelStream: unusedStream,
    });
    const outcome = await session.execute(new AbortController().signal);
    assert.deepEqual(outcome, { status: "succeeded", finalText: "answer" });
    assert.deepEqual(promptTexts, [CONTINUATION_PROMPT]);
    assert.equal(batchCalls.length, 1);
    const stableStep = stepIdFor("run_01", 0);
    assert.equal(batchCalls[0], `${toolBatchIdFor("run_01", stableStep)}|${stableStep}|1`);
    assert.deepEqual(advanceCalls, [0]);
    const entries = captured?.restoreEntries ?? [];
    assert.equal(entries.length, 3);
    const last = entries[2];
    assert.equal(last?.type, "message");
    if (last?.type === "message" && last.message.role === "toolResult") {
      assert.equal(last.message.toolCallId, "c1");
      assert.equal(last.message.toolName, "tool.a");
      assert.equal(last.message.content[0]?.type === "text" ? last.message.content[0].text : "", "first");
    } else {
      assert.fail("missing recovered toolResult entry");
    }
    await session.dispose();
  });
});

test("runtime systemPrompt flows to OpenPiSessionInput and RunModelContext, while omitted or blank stays undefined", async () => {
  await withBaseDir(async (base) => {
    const prompt = "You are bashArt.\n\n[bashart-skills]\nBe concise.\n[/bashart-skills]";
    const streamPrompts: Array<string | undefined> = [];
    const captures: Captured[] = [];
    const withPrompt = new PiRunSession({
      snapshot: snapshotOf(freshRecovery),
      bridge: unusedBridge,
      lease,
      workRoot: join(base, "work-with"),
      systemPrompt: prompt,
      host: fakeHost(captures),
      createModelStream: (context) => {
        streamPrompts.push(context.input.system_prompt);
        return unusedStream(context);
      },
    });
    const out1 = await withPrompt.execute(new AbortController().signal);
    assert.deepEqual(out1, { status: "succeeded", finalText: "answer" });
    assert.equal(captures[0]?.input.systemPrompt, prompt);
    assert.deepEqual(streamPrompts, [prompt]);
    await withPrompt.dispose();

    const omittedCaptures: Captured[] = [];
    const omittedStreamPrompts: Array<{ present: boolean; value: string | undefined }> = [];
    const omitted = new PiRunSession({
      snapshot: snapshotOf(freshRecovery),
      bridge: unusedBridge,
      lease,
      workRoot: join(base, "work-omitted"),
      host: fakeHost(omittedCaptures),
      createModelStream: (context) => {
        omittedStreamPrompts.push({
          present: "system_prompt" in context.input,
          value: context.input.system_prompt,
        });
        return unusedStream(context);
      },
    });
    const out2 = await omitted.execute(new AbortController().signal);
    assert.deepEqual(out2, { status: "succeeded", finalText: "answer" });
    assert.equal("systemPrompt" in (omittedCaptures[0]?.input ?? {}), false);
    assert.equal(omittedCaptures[0]?.input.systemPrompt, undefined);
    assert.deepEqual(omittedStreamPrompts, [{ present: false, value: undefined }]);
    await omitted.dispose();

    const blankCaptures: Captured[] = [];
    const blankStreamPrompts: Array<string | undefined> = [];
    const blank = new PiRunSession({
      snapshot: snapshotOf(freshRecovery),
      bridge: unusedBridge,
      lease,
      workRoot: join(base, "work-blank"),
      systemPrompt: "   \n  ",
      host: fakeHost(blankCaptures),
      createModelStream: (context) => {
        blankStreamPrompts.push(context.input.system_prompt);
        return unusedStream(context);
      },
    });
    const out3 = await blank.execute(new AbortController().signal);
    assert.deepEqual(out3, { status: "succeeded", finalText: "answer" });
    assert.equal("systemPrompt" in (blankCaptures[0]?.input ?? {}), false);
    assert.equal(blankCaptures[0]?.input.systemPrompt, undefined);
    assert.deepEqual(blankStreamPrompts, [undefined]);
    await blank.dispose();
  });
});
