import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import type { Lease, Recovery, Snapshot, ToolSpec } from "../src/frames.js";
import { createModelStream } from "../src/loop/pi/model-adapter.js";
import type { ModelStepBridge } from "../src/loop/host/model-turn.js";
import { PiRunSession, type PiSessionHost } from "../src/loop/pi/pi-provider.js";

const PROTOCOL = "agentprotocol/v1";
const lease: Lease = { run_id: "run_01", lease_id: "lease_01", fence: 1 };
const TOOL_A: ToolSpec = {
  name: "tool.a",
  version: 1,
  description: "A tool",
  input_schema: { type: "object" },
  write: false,
  approval: "none",
};

function recoveryOf(): Recovery {
  return {
    format: "agent-recovery/v1",
    entries: [],
    leaf_id: null,
    injected_message_ids: [],
    confirmed_seq: 0,
  };
}

function snapshotOf(tools: ToolSpec[] = []): Snapshot {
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
    tools,
    budget: { max_steps: 8, max_cost_microcredits: 0 },
    cancel_requested: false,
    recovery: recoveryOf(),
  };
}

const SUMMARY_SYSTEM = "SUMMARIZATION_SYSTEM_PROMPT: write a compact structured summary.";
const SUMMARY_TEXT = "SUMMARY_SECRET_TEXT that must never become a public text_delta";
const NORMAL_TEXT = "final answer";

test("Pi compaction summary is isolated at the source through the host model stream", async () => {
    const base = await mkdtemp(join(tmpdir(), "bashart-compaction-isolation-"));
    const modelCalls: Array<{
      stepId: string;
      stepIndex: number;
      purpose: string | undefined;
      request: { tools?: string[]; system?: string };
    }> = [];
    const events: Array<{ seq: number; kind: string; status?: string; text?: string }> = [];
    const toolBatches: unknown[] = [];
    const toolAdvances: unknown[] = [];
    let checkpointCalls = 0;
    let compactionResult = 0;
    let seq = 0;

    const bridge = {
      async modelStep(
        _lease: Lease,
        stepId: string,
        stepIndex: number,
        request: { tools?: string[]; system?: string },
        _signal?: AbortSignal,
        purpose?: string,
      ) {
        modelCalls.push({ stepId, stepIndex, purpose, request: { ...(request.tools ? { tools: [...request.tools] } : {}), ...(request.system ? { system: request.system } : {}) } });
        if (purpose === "compaction") {
          compactionResult += 1;
          return {
            type: "model-step.result" as const,
            protocol: PROTOCOL,
            step_id: stepId,
            status: "completed" as const,
            message: { text: SUMMARY_TEXT, tool_calls: [] },
            usage: { input_tokens: 50, output_tokens: 5 },
            stop_reason: "stop" as const,
            cost_microcredits: 1,
          };
        }
        return {
          type: "model-step.result" as const,
          protocol: PROTOCOL,
          step_id: stepId,
          status: "completed" as const,
          message: { text: NORMAL_TEXT, tool_calls: [] },
          usage: { input_tokens: 100, output_tokens: 10, cached_tokens: 0 },
          stop_reason: "stop" as const,
          cost_microcredits: 1,
        };
      },
      async events(_lease: Lease, batch: Array<{ kind: string; status?: string; text?: string }>) {
        for (const event of batch) {
          seq += 1;
          events.push({ seq, ...event });
        }
        return { type: "events.result" as const, protocol: PROTOCOL, accepted: batch.length, latest_seq: seq };
      },
      async compaction(_lease: Lease, id: string) {
        checkpointCalls += 1;
        return {
          type: "compaction.result" as const,
          protocol: PROTOCOL,
          compaction_id: id,
          status: "accepted" as const,
          checkpoint_id: "ck_isolated",
        };
      },
      async toolBatch() {
        toolBatches.push(true);
        throw new Error("compaction must not dispatch a tool batch");
      },
      async toolAdvance() {
        toolAdvances.push(true);
        throw new Error("compaction must not advance a tool batch");
      },
    };

    let streamInput: Parameters<PiSessionHost>[0] | undefined;
    const piHost: PiSessionHost = async (input) => {
      streamInput = input;
      return {
        async prompt(): Promise<void> {
          // The normal conversation step goes through the model stream and
          // produces the one public text answer.
          const stream = input.stream.streamSimple(
            { api: "x", provider: "test", id: "model_a", name: "model_a" } as never,
            { messages: [{ role: "user", content: "hi", timestamp: 1 }] } as never,
            {} as never,
          );
          for await (const _event of stream as AsyncIterable<unknown>) {
            // Drain the normal answer stream.
          }
        },
        async abort(): Promise<void> {},
        dispose(): void {},
        finalAssistant() {
          return { text: NORMAL_TEXT, stopReason: "stop" };
        },
        contextUsage() {
          return { tokens: 900, contextWindow: 1000, percent: 90 };
        },
        async compact() {
          // Pi calls the same stream function for its summary request, with a
          // system message carrying the provider's summarization instruction.
          const stream = input.stream.streamSimple(
            { api: "x", provider: "test", id: "model_a", name: "model_a" } as never,
            {
              messages: [
                { role: "system", content: SUMMARY_SYSTEM, timestamp: 0 },
                { role: "user", content: "conversation to summarize", timestamp: 1 },
              ],
            } as never,
            {} as never,
          );
          for await (const _event of stream as AsyncIterable<unknown>) {
            // Drain the summary stream: it is consumed by Pi compaction only.
          }
          return { summary: "internal native summary", firstKeptEntryId: "e3", tokensBefore: 900, estimatedTokensAfter: 200 };
        },
        branchEntryIds() {
          return ["e1", "e2", "e3"];
        },
      };
    };

    const session = new PiRunSession({
      snapshot: snapshotOf([TOOL_A]),
      bridge: bridge as never,
      lease,
      workRoot: join(base, "work"),
      host: piHost,
      systemPrompt: "RUN_SYSTEM_PROMPT for the conversation",
    });
    try {
      const outcome = await session.execute(new AbortController().signal);
      assert.deepEqual(outcome, { status: "succeeded", finalText: NORMAL_TEXT });

      assert.equal(modelCalls.length, 2, "one normal call and one real summary model call");
      assert.equal(modelCalls[0]?.purpose ?? "chat", "chat");
      assert.equal(modelCalls[0]?.stepIndex, 0);
      assert.deepEqual(modelCalls[0]?.request.tools, ["tool.a"]);
      assert.equal(modelCalls[0]?.request.system, "RUN_SYSTEM_PROMPT for the conversation");

      assert.equal(modelCalls[1]?.purpose, "compaction");
      assert.equal(modelCalls[1]?.stepIndex, 1);
      assert.equal(compactionResult, 1, "the summary really went through one model-step call");
      assert.deepEqual(modelCalls[1]?.request.tools ?? [], [], "compaction carries no business tools");
      assert.equal(modelCalls[1]?.request.system, SUMMARY_SYSTEM, "Pi summary instructions arrive intact");
      assert.equal(checkpointCalls, 1);
      assert.equal(toolBatches.length, 0, "compaction returned calls were not registered as a tool batch");
      assert.equal(toolAdvances.length, 0);

      // Public events: real answer text + status-only compaction progress. The
      // summary body must never be published as text_delta.
      assert.ok(events.some((event) => event.kind === "text_delta" && event.text === NORMAL_TEXT));
      assert.equal(events.some((event) => event.text === SUMMARY_TEXT), false);
      assert.equal(events.some((event) => event.kind === "text_delta" && event.text?.includes("SUMMARY_SECRET")), false);
      assert.equal(events.some((event) => event.kind === "tool_call"), false);
      assert.deepEqual(
        events.filter((event) => event.kind === "status").map((event) => event.status),
        ["compacting", "compacted"],
      );
      assert.equal(events.filter((event) => event.kind === "status" && event.status === "compacted").length, 1);

      // Host accounting keeps the run total and splits chat/compaction usage.
      assert.deepEqual(session.usage(), { input_tokens: 150, output_tokens: 15, cached_tokens: 0 });
      assert.deepEqual(session.lastUsage(), { input_tokens: 50, output_tokens: 5 });
      assert.deepEqual(session.lastChatUsage(), { input_tokens: 100, output_tokens: 10, cached_tokens: 0 });
      assert.deepEqual(session.usageBreakdown(), {
        chat: { steps: 1, input_tokens: 100, output_tokens: 10, cached_tokens: 0, cache_countable_input_tokens: 100 },
        compaction: { steps: 1, input_tokens: 50, output_tokens: 5, cache_countable_input_tokens: 0 },
      });

      // The purpose is restored after compaction: the same stream function is
      // back to normal conversation calls (tools + runtime system prompt).
      const after = streamInput!.stream.streamSimple(
        { api: "x", provider: "test", id: "model_a", name: "model_a" } as never,
        { messages: [{ role: "user", content: "follow-up", timestamp: 2 }] } as never,
        {} as never,
      );
      for await (const _event of after as AsyncIterable<unknown>) {
        // Drain the restored normal call.
      }
      assert.equal(modelCalls.length, 3);
      assert.notEqual(modelCalls[2]?.purpose, "compaction");
      assert.deepEqual(modelCalls[2]?.request.tools, ["tool.a"]);
    } finally {
      await session.dispose();
      await rm(base, { recursive: true, force: true });
    }
});

test("compaction failure reports failed exit, publishes no summary and restores normal calls", async () => {
  const base = await mkdtemp(join(tmpdir(), "bashart-compaction-failure-"));
  const events: Array<{ kind: string; status?: string; text?: string }> = [];
  const modelPurposes: Array<string | undefined> = [];
  let seq = 0;
  const bridge = {
    async modelStep(_lease: Lease, stepId: string, _stepIndex: number, _request: unknown, _signal?: AbortSignal, purpose?: string) {
      modelPurposes.push(purpose);
      return {
        type: "model-step.result" as const,
        protocol: PROTOCOL,
        step_id: stepId,
        status: "completed" as const,
        message: { text: "SUMMARY_MUST_NOT_LEAK", tool_calls: [] },
        usage: { input_tokens: 50, output_tokens: 5 },
        stop_reason: "stop" as const,
        cost_microcredits: 1,
      };
    },
    async events(_lease: Lease, batch: Array<{ kind: string; status?: string; text?: string }>) {
      for (const event of batch) {
        seq += 1;
        events.push({ ...event });
      }
      return { type: "events.result" as const, protocol: PROTOCOL, accepted: batch.length, latest_seq: seq };
    },
    async compaction() {
      throw new Error("a failed summarization must not submit a checkpoint candidate");
    },
  };
  let streamInput: Parameters<PiSessionHost>[0] | undefined;
  const piHost: PiSessionHost = async (input) => {
    streamInput = input;
    return {
      async prompt(): Promise<void> {},
      async abort(): Promise<void> {},
      dispose(): void {},
      finalAssistant() {
        return { text: "done", stopReason: "stop" };
      },
      contextUsage() {
        return { tokens: 900, contextWindow: 1000, percent: 90 };
      },
      async compact() {
        const stream = input.stream.streamSimple(
          { api: "x", provider: "test", id: "model_a", name: "model_a" } as never,
          {
            messages: [
              { role: "system", content: SUMMARY_SYSTEM, timestamp: 0 },
              { role: "user", content: "conversation to summarize", timestamp: 1 },
            ],
          } as never,
          {} as never,
        );
        for await (const _event of stream as AsyncIterable<unknown>) {
          // Drain.
        }
        throw new Error("Summarization failed: provider returned an error");
      },
      branchEntryIds() {
        return ["e1", "e2", "e3"];
      },
    };
  };
  const session = new PiRunSession({
    snapshot: snapshotOf([]),
    bridge: bridge as never,
    lease,
    workRoot: join(base, "work"),
    host: piHost,
  });
  try {
    const outcome = await session.execute(new AbortController().signal);
    assert.equal(outcome.status, "failed", "a failed compaction must not report success");
    assert.equal(modelPurposes[0], "compaction");
    assert.deepEqual(
      events.filter((event) => event.kind === "status").map((event) => event.status),
      ["compacting", "compaction_failed"],
    );
    assert.equal(events.some((event) => event.kind === "status" && event.status === "compacted"), false);
    assert.equal(events.some((event) => event.text?.includes("SUMMARY_MUST_NOT_LEAK")), false);

    // Failure restored the model stream to normal calls (tools are attached again).
    const after = streamInput!.stream.streamSimple(
      { api: "x", provider: "test", id: "model_a", name: "model_a" } as never,
      { messages: [{ role: "user", content: "again", timestamp: 2 }] } as never,
      {} as never,
    );
    for await (const _event of after as AsyncIterable<unknown>) {
      // Drain.
    }
    assert.notEqual(modelPurposes[modelPurposes.length - 1], "compaction");
  } finally {
    await session.dispose();
    await rm(base, { recursive: true, force: true });
  }
});

test("the legacy in-process model stream also forwards explicit purpose and restores it", async () => {
  const captured: Array<{ purpose?: string; tools: string[]; system?: string }> = [];
  const bridge: ModelStepBridge = {
    async modelStep(_lease, stepId, _stepIndex, request, _signal, purpose) {
      captured.push({
        ...(purpose !== undefined ? { purpose } : {}),
        tools: [...(request.tools ?? [])],
        ...(request.system !== undefined ? { system: request.system } : {}),
      });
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
  const stream = createModelStream({
    bridge,
    lease,
    snapshot: snapshotOf([TOOL_A]),
    signal: new AbortController().signal,
    firstStepIndex: 0,
    systemPrompt: "RUN_SYSTEM_PROMPT",
  });
  const drain = async (context: Record<string, unknown>) => {
    const result = stream.streamSimple(
      { api: "x", provider: "test", id: "model_a", name: "model_a" } as never,
      context as never,
      {} as never,
    );
    for await (const _event of result as AsyncIterable<unknown>) {
      // Drain.
    }
  };
  await drain({
    messages: [
      { role: "system", content: SUMMARY_SYSTEM, timestamp: 0 },
      { role: "user", content: "summary input", timestamp: 1 },
    ],
  });
  assert.notEqual(captured[0]?.purpose, "compaction", "normal calls keep the existing chat default");
  assert.deepEqual(captured[0]?.tools, ["tool.a"]);
  assert.equal(captured[0]?.system, "RUN_SYSTEM_PROMPT");

  const restore = stream.beginCompaction?.();
  await drain({
    messages: [
      { role: "system", content: SUMMARY_SYSTEM, timestamp: 0 },
      { role: "user", content: "summary input", timestamp: 1 },
    ],
  });
  assert.equal(captured[1]?.purpose, "compaction");
  assert.deepEqual(captured[1]?.tools, []);
  assert.equal(captured[1]?.system, SUMMARY_SYSTEM);

  restore?.();
  await drain({ messages: [{ role: "user", content: "hi", timestamp: 2 }] });
  assert.notEqual(captured[2]?.purpose, "compaction");
  assert.deepEqual(captured[2]?.tools, ["tool.a"]);
  assert.equal(captured[2]?.system, "RUN_SYSTEM_PROMPT");
});
