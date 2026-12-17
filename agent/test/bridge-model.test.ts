import { test } from "node:test";
import assert from "node:assert/strict";
import type { AssistantMessage, Message, ToolResultMessage, UserMessage } from "@earendil-works/pi-ai";
import type { Lease, ModelRequest, ModelStepResult, Snapshot } from "../src/frames.js";
import { createBridgeTextModelStream, toWireMessages } from "../src/worker/bridge-model.js";
import type { ModelStepBridge, RunModelContext } from "../src/worker/model-port.js";
import { stepIdFor } from "../src/worker/model-stream.js";

const lease: Lease = { run_id: "run_01", lease_id: "lease_01", fence: 1 };

function snapshotOf(): Snapshot {
  return {
    run_id: "run_01",
    session_id: "sess_01",
    definition_id: "def_01",
    definition_version: 1,
    scope: { type: "canvas", id: "canvas_01" },
    owner_user_id: "user_01",
    status: "running",
    model: { id: "model_a", context_window: 1000, max_output_tokens: 123 },
    input: { text: "hi" },
    history: [],
    tools: [],
    budget: { max_steps: 4, max_cost_microcredits: 0 },
    cancel_requested: false,
  };
}

function userMessage(text: string): UserMessage {
  return { role: "user", content: [{ type: "text", text }], timestamp: 1 } as UserMessage;
}

function assistantMessage(text: string): AssistantMessage {
  return {
    role: "assistant",
    content: [{ type: "text", text }],
    api: "test" as never,
    provider: "test" as never,
    model: "model_a",
    usage: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, totalTokens: 0, cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 } },
    stopReason: "stop",
    timestamp: 2,
  };
}

function resultOf(stepId: string, text: string, overrides: Partial<ModelStepResult> = {}): ModelStepResult {
  return {
    type: "model-step.result",
    protocol: "agentprotocol/v1",
    step_id: stepId,
    status: "completed",
    message: { text, tool_calls: [] },
    usage: { input_tokens: 3, output_tokens: 4, cached_tokens: 1, cache_write_tokens: 2 },
    stop_reason: "stop",
    cost_microcredits: 9,
    ...overrides,
  };
}

async function collect(streamOrPromise: unknown): Promise<Array<{ type: string; [key: string]: unknown }>> {
  const events: Array<{ type: string; [key: string]: unknown }> = [];
  for await (const event of streamOrPromise as AsyncIterable<{ type: string }>) {
    events.push(event as { type: string; [key: string]: unknown });
  }
  return events;
}

function contextWith(bridge: ModelStepBridge, overrides: Partial<RunModelContext> = {}): RunModelContext {
  return {
    bridge,
    lease,
    snapshot: snapshotOf(),
    signal: new AbortController().signal,
    firstStepIndex: 0,
    ...overrides,
  };
}

test("toWireMessages maps plain text and tool results to the frozen message shape", () => {
  const toolResult = {
    role: "toolResult",
    toolCallId: "c1",
    toolName: "tool.a",
    content: [{ type: "text", text: "ok" }],
    isError: false,
    timestamp: 3,
  } as unknown as ToolResultMessage;
  const messages = [
    { role: "system", content: "sys", timestamp: 0 },
    userMessage("hello"),
    assistantMessage("world"),
    toolResult,
  ] as unknown as Message[];
  const wire = toWireMessages(messages);
  assert.deepEqual(wire, [
    { role: "user", content: "hello" },
    { role: "assistant", content: "world" },
    { role: "tool", content: "ok", tool_call_id: "c1", name: "tool.a" },
  ]);
});

test("toWireMessages rejects multimodal parts, tool calls and empty text explicitly", () => {
  assert.throws(
    () => toWireMessages([{ role: "user", content: [{ type: "image", data: "aa", mimeType: "image/png" }], timestamp: 0 }] as unknown as Message[]),
    /multimodal image/,
  );
  const toolCallAssistant = {
    ...assistantMessage(""),
    content: [{ type: "toolCall", id: "c1", name: "tool.a", arguments: {} }],
  } as unknown as Message;
  assert.throws(() => toWireMessages([toolCallAssistant]), /tool call/);
  assert.throws(() => toWireMessages([{ role: "user", content: "   ", timestamp: 0 }] as unknown as Message[]), /no text content/);
  assert.throws(() => toWireMessages([{ role: "user", content: "", timestamp: 0 }] as unknown as Message[]), /no text content/);
});

test("stream uses stable step ids, caps max tokens and emits text deltas plus usage", async () => {
  const calls: Array<{ stepId: string; stepIndex: number; request: ModelRequest }> = [];
  const bridge: ModelStepBridge = {
    async modelStep(_lease, stepId, stepIndex, request) {
      calls.push({ stepId, stepIndex, request });
      return resultOf(stepId, "hello back");
    },
  };
  const stream = createBridgeTextModelStream(contextWith(bridge, { firstStepIndex: 2 }));
  const transcript = {
    messages: [
      { role: "system", content: "be brief", timestamp: 0 },
      userMessage("hello"),
    ],
  };
  const events = await collect(
    stream.streamSimple({ api: "x", provider: "test", id: "model_a", name: "model_a" } as never, transcript as never, {} as never),
  );
  assert.equal(calls.length, 1);
  assert.equal(calls[0]?.stepIndex, 2);
  assert.equal(calls[0]?.stepId, stepIdFor("run_01", 2));
  assert.deepEqual(calls[0]?.request.messages, [{ role: "user", content: "hello" }]);
  assert.equal(calls[0]?.request.max_output_tokens, 123);
  assert.equal(calls[0]?.request.system, undefined);
  assert.equal(events[0]?.type, "start");
  const delta = events.find((event) => event.type === "text_delta");
  assert.equal(delta?.delta, "hello back");
  const done = events.find((event) => event.type === "done");
  const message = done?.message as AssistantMessage;
  assert.equal(message.usage.input, 3);
  assert.equal(message.usage.output, 4);
  assert.equal(message.usage.cacheRead, 1);
  assert.equal(message.usage.cacheWrite, 2);
  assert.equal(message.usage.cost.total, 0);
  assert.equal(message.stopReason, "stop");
  assert.equal(stream.failure(), undefined);

  // The next stream call advances the step index and gets a distinct id.
  const events2 = await collect(
    stream.streamSimple({ api: "x", provider: "test", id: "model_a", name: "model_a" } as never, { messages: [userMessage("again")] } as never, {} as never),
  );
  assert.equal(calls[1]?.stepIndex, 3);
  assert.equal(calls[1]?.stepId, stepIdFor("run_01", 3));
  assert.ok(events2.some((event) => event.type === "done"));
});

test("tool_use result and mismatched step ids end the stream as classified errors", async () => {
  const toolBridge: ModelStepBridge = {
    async modelStep(_lease, stepId) {
      return resultOf(stepId, "", { stop_reason: "tool_use", message: { text: "", tool_calls: [{ call_id: "c1", name: "tool.a", args: {} }] } });
    },
  };
  const toolStream = createBridgeTextModelStream(contextWith(toolBridge));
  const events = await collect(toolStream.streamSimple({ api: "x", provider: "p", id: "m" } as never, { messages: [userMessage("hi")] } as never, {} as never));
  assert.ok(events.some((event) => event.type === "error"));
  assert.equal(toolStream.failure()?.code, "invalid_value");
  assert.match(toolStream.failure()?.message ?? "", /tool/);

  const mismatchBridge: ModelStepBridge = {
    async modelStep() {
      return resultOf("ms_someone_else", "nope");
    },
  };
  const mismatchStream = createBridgeTextModelStream(contextWith(mismatchBridge));
  const mismatchEvents = await collect(mismatchStream.streamSimple({ api: "x", provider: "p", id: "m" } as never, { messages: [userMessage("hi")] } as never, {} as never));
  assert.ok(mismatchEvents.some((event) => event.type === "error"));
  assert.equal(mismatchStream.failure()?.code, "invalid_frame");
});

test("an aborted run signal ends the stream as canceled without calling the bridge", async () => {
  let called = 0;
  const bridge: ModelStepBridge = {
    async modelStep(_lease, stepId) {
      called++;
      return resultOf(stepId, "x");
    },
  };
  const controller = new AbortController();
  const stream = createBridgeTextModelStream(contextWith(bridge, { signal: controller.signal }));
  controller.abort(new Error("stop"));
  const events = await collect(stream.streamSimple({ api: "x", provider: "p", id: "m" } as never, { messages: [userMessage("hi")] } as never, {} as never));
  assert.equal(called, 0);
  assert.ok(events.some((event) => event.type === "error" && event.reason === "aborted"));
  assert.equal(stream.failure()?.code, "canceled");
});
