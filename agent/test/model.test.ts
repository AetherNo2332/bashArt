import { test } from "node:test";
import assert from "node:assert/strict";
import type { AssistantMessage, Message, ToolResultMessage, UserMessage } from "@earendil-works/pi-ai";
import { BridgeError } from "../src/bridge.js";
import type { BridgeEvent, Lease, ModelRequest, ModelStepResult, Snapshot } from "../src/frames.js";
import { CANONICAL_CONTENT_PREFIX, decodeCanonicalContent, serializeContentParts } from "../src/loop/host/content.js";
import { EventOutbox } from "../src/loop/host/events.js";
import { createModelStream, toWireMessages } from "../src/loop/pi/model-adapter.js";
import { requestFingerprint } from "../src/loop/host/model-turn.js";
import type { ModelStepBridge, RunModelContext } from "../src/loop/pi/model-port.js";
import { stepIdFor } from "../src/loop/host/model-stream.js";

const PROTOCOL = "agentprotocol/v1";
const lease: Lease = { run_id: "run_01", lease_id: "lease_01", fence: 1 };

function snapshotOf(overrides: Partial<Snapshot> = {}): Snapshot {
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
    ...overrides,
  };
}

function userMessage(content: UserMessage["content"]): UserMessage {
  return { role: "user", content, timestamp: 1 };
}

function assistantMessage(content: AssistantMessage["content"]): AssistantMessage {
  return {
    role: "assistant",
    content,
    api: "test" as never,
    provider: "test" as never,
    model: "model_a",
    usage: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, totalTokens: 0, cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 } },
    stopReason: "stop",
    timestamp: 2,
  };
}

function resultOf(stepId: string, overrides: Partial<ModelStepResult> = {}): ModelStepResult {
  return {
    type: "model-step.result",
    protocol: PROTOCOL,
    step_id: stepId,
    status: "completed",
    message: { text: "hello back", tool_calls: [] },
    usage: { input_tokens: 3, output_tokens: 4, cached_tokens: 1, cache_write_tokens: 2 },
    stop_reason: "stop",
    cost_microcredits: 9,
    ...overrides,
  };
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

async function collect(streamOrPromise: unknown): Promise<Array<{ type: string; [key: string]: unknown }>> {
  const events: Array<{ type: string; [key: string]: unknown }> = [];
  for await (const event of streamOrPromise as AsyncIterable<{ type: string }>) {
    events.push(event as { type: string; [key: string]: unknown });
  }
  return events;
}

function run(stream: ReturnType<typeof createModelStream>, transcript: unknown, options: unknown = {}) {
  return collect(stream.streamSimple({ api: "x", provider: "test", id: "model_a", name: "model_a" } as never, transcript as never, options as never));
}

test("plain text and tool result messages map to the frozen plain message shape", () => {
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
    assistantMessage([{ type: "text", text: "world" }]),
    toolResult,
  ] as unknown as Message[];
  assert.deepEqual(toWireMessages(messages), [
    { role: "user", content: "hello" },
    { role: "assistant", content: "world" },
    { role: "tool", content: "ok", tool_call_id: "c1", name: "tool.a" },
  ]);
});

test("asset references and assistant tool calls keep order inside a canonical content envelope", () => {
  const restoredUserContent = serializeContentParts([
    { type: "text", text: "look" },
    { type: "asset", ref: "asset_01", version: "v3", kind: "image", mime_type: "image/png", alt: "pic" },
    { type: "text", text: "then" },
  ]);
  const assetMessage = userMessage([
    { type: "text", text: restoredUserContent },
  ]);
  const toolCall = { type: "toolCall", id: "c1", name: "tool.a", arguments: { x: 1 } } as const;
  const callMessage = assistantMessage([{ type: "text", text: "calling" }, toolCall as never]);
  const [wireUser, wireAssistant] = toWireMessages([assetMessage, callMessage] as unknown as Message[]);
  assert.ok(wireUser?.content.startsWith(CANONICAL_CONTENT_PREFIX));
  assert.deepEqual(decodeCanonicalContent(wireUser?.content ?? ""), [
    { type: "text", text: "look" },
    { type: "asset", ref: "asset_01", version: "v3", kind: "image", mime_type: "image/png", alt: "pic" },
    { type: "text", text: "then" },
  ]);
  assert.ok(wireAssistant?.content.startsWith(CANONICAL_CONTENT_PREFIX));
  assert.deepEqual(decodeCanonicalContent(wireAssistant?.content ?? ""), [
    { type: "text", text: "calling" },
    { type: "tool_call", call_id: "c1", name: "tool.a", args: { x: 1 } },
  ]);
});

test("invalid assets, inline image bytes, malformed envelopes and empty text are rejected", () => {
  const badRef = CANONICAL_CONTENT_PREFIX + JSON.stringify({ parts: [{ type: "asset", ref: "bad id", version: "v1", kind: "image" }] });
  const badVersion = CANONICAL_CONTENT_PREFIX + JSON.stringify({ parts: [{ type: "asset", ref: "asset_01", version: " ", kind: "image" }] });
  assert.throws(
    () => toWireMessages([userMessage(badRef)] as unknown as Message[]),
    /not a valid id/,
  );
  assert.throws(
    () => toWireMessages([userMessage(badVersion)] as unknown as Message[]),
    /version/,
  );
  assert.throws(
    () => toWireMessages([{ role: "user", content: [{ type: "image", data: "aa", mimeType: "image/png" }], timestamp: 0 }] as unknown as Message[]),
    /inline image/,
  );
  assert.throws(() => toWireMessages([userMessage("   ")] as unknown as Message[]), /no content/);
  assert.throws(() => toWireMessages([userMessage("")] as unknown as Message[]), /no content/);
  assert.throws(() => toWireMessages([userMessage(`${CANONICAL_CONTENT_PREFIX}{bad`)] as unknown as Message[]), /not valid json/);
});

test("a canonical-looking plain message is escaped and round-trips as literal text", () => {
  const literal = `${CANONICAL_CONTENT_PREFIX}not an envelope`;
  const serialized = serializeContentParts([{ type: "text", text: literal }]);
  assert.notEqual(serialized, literal);
  assert.deepEqual(decodeCanonicalContent(serialized), [{ type: "text", text: literal }]);
  // A raw message that starts with the marker but is not a valid envelope is
  // rejected instead of being silently reinterpreted as literal text.
  assert.throws(() => toWireMessages([userMessage(literal)] as unknown as Message[]), /not valid json/);
});

test("stream sends stable step ids, no system prompt, caps tokens, maps usage and emits text", async () => {
  const calls: Array<{ stepId: string; stepIndex: number; request: ModelRequest }> = [];
  const bridge: ModelStepBridge = {
    async modelStep(_lease, stepId, stepIndex, request) {
      calls.push({ stepId, stepIndex, request });
      return resultOf(stepId);
    },
  };
  const stream = createModelStream(contextWith(bridge, { firstStepIndex: 2 }));
  const events = await run(stream, {
    messages: [{ role: "system", content: "must not be sent", timestamp: 0 }, userMessage("hello")],
  });
  assert.equal(calls.length, 1);
  assert.equal(calls[0]?.stepIndex, 2);
  assert.equal(calls[0]?.stepId, stepIdFor("run_01", 2));
  assert.deepEqual(calls[0]?.request.messages, [{ role: "user", content: "hello" }]);
  assert.equal(calls[0]?.request.system, undefined);
  assert.equal(calls[0]?.request.tools, undefined);
  assert.equal(calls[0]?.request.max_output_tokens, 123);
  assert.equal(events[0]?.type, "start");
  assert.equal(events.find((event) => event.type === "text_delta")?.delta, "hello back");
  const done = events.find((event) => event.type === "done");
  const message = done?.message as AssistantMessage;
  // Wire input_tokens is inclusive of cache-read/cache-write (billing contract);
  // Pi's Usage.input is exclusive, so the cache tokens are not double-counted.
  assert.equal(message.usage.input, 0);
  assert.equal(message.usage.output, 4);
  assert.equal(message.usage.cacheRead, 1);
  assert.equal(message.usage.cacheWrite, 2);
  assert.equal(message.usage.totalTokens, 7);
  assert.equal(message.usage.cost.total, 0);
  assert.equal(message.stopReason, "stop");
  assert.equal(stream.failure(), undefined);
  // The raw wire usage stays owned by Go and is summed unchanged.
  assert.deepEqual(stream.usage?.(), {
    input_tokens: 3,
    output_tokens: 4,
    cached_tokens: 1,
    cache_write_tokens: 2,
  });

  await run(stream, { messages: [userMessage("again")] });
  assert.equal(calls[1]?.stepIndex, 3);
  assert.equal(calls[1]?.stepId, stepIdFor("run_01", 3));
  assert.deepEqual(stream.usage?.(), {
    input_tokens: 6,
    output_tokens: 8,
    cached_tokens: 2,
    cache_write_tokens: 4,
  });
});

test("cache-inclusive wire usage maps to Pi-exclusive input without double counting", async () => {
  const cases: Array<{
    wire: ModelStepResult["usage"];
    pi: { input: number; output: number; cacheRead: number; cacheWrite: number; totalTokens: number };
  }> = [
    {
      wire: { input_tokens: 100, output_tokens: 20, cached_tokens: 60, cache_write_tokens: 10 },
      pi: { input: 30, output: 20, cacheRead: 60, cacheWrite: 10, totalTokens: 120 },
    },
    {
      wire: { input_tokens: 50, output_tokens: 5 },
      pi: { input: 50, output: 5, cacheRead: 0, cacheWrite: 0, totalTokens: 55 },
    },
    {
      // Defensive clamp: a provider reporting cache tokens above input must not
      // yield a negative Pi input bucket or an inflated total.
      wire: { input_tokens: 3, output_tokens: 4, cached_tokens: 10 },
      pi: { input: 0, output: 4, cacheRead: 10, cacheWrite: 0, totalTokens: 14 },
    },
  ];
  for (const tc of cases) {
    const bridge: ModelStepBridge = {
      async modelStep(_lease, stepId) {
        return resultOf(stepId, { usage: tc.wire });
      },
    };
    const stream = createModelStream(contextWith(bridge));
    const events = await run(stream, { messages: [userMessage("hi")] });
    const done = events.find((event) => event.type === "done");
    const message = done?.message as AssistantMessage;
    assert.equal(message.usage.input, tc.pi.input);
    assert.equal(message.usage.output, tc.pi.output);
    assert.equal(message.usage.cacheRead, tc.pi.cacheRead);
    assert.equal(message.usage.cacheWrite, tc.pi.cacheWrite);
    assert.equal(message.usage.totalTokens, tc.pi.totalTokens);
    assert.equal(message.usage.cost.total, 0);
    assert.deepEqual(stream.usage?.(), tc.wire);
  }
});

test("an unknown provider outcome (internal stop error) is not retried", async () => {
  let calls = 0;
  const bridge: ModelStepBridge = {
    async modelStep() {
      calls += 1;
      throw new BridgeError("internal", "model-step provider outcome is unknown; the step was failed without retry", false);
    },
  };
  const stream = createModelStream(contextWith(bridge), { maxAttempts: 4, retryBaseDelayMs: 1, sleep: async () => {} });
  const events = await run(stream, { messages: [userMessage("hi")] });
  assert.equal(calls, 1);
  assert.ok(events.some((event) => event.type === "error"));
  assert.equal(stream.failure()?.code, "internal");
  assert.equal(stream.failure()?.retryable, false);
  assert.equal(stream.usage?.(), undefined);
});

test("declared tools are passed by name; tool_use results become Pi tool calls and confirmed events", async () => {
  const toolResult = resultOf("ignored", {
    message: { text: "", tool_calls: [{ call_id: "call_01", name: "tool.a", args: { x: 1 } }] },
    stop_reason: "tool_use",
  });
  let callRequest: ModelRequest | undefined;
  const bridge: ModelStepBridge = {
    async modelStep(_lease, stepId, _stepIndex, request) {
      callRequest = request;
      return { ...toolResult, step_id: stepId };
    },
  };
  const sent: BridgeEvent[][] = [];
  const outbox = new EventOutbox({
    bridge: {
      async events(_lease, events) {
        sent.push(events);
        return { type: "events.result", protocol: PROTOCOL, accepted: events.length, latest_seq: 4 };
      },
    },
    lease,
    runId: "run_01",
  });
  const registered: Array<{ stepId: string; stepIndex: number; calls: Array<{ call_id: string }> }> = [];
  const context = contextWith(bridge, {
    snapshot: snapshotOf({ tools: [{ name: "tool.a", version: 1, input_schema: {}, write: false, approval: "none" }] }),
    events: outbox,
    onToolCalls: (stepId, stepIndex, calls) => registered.push({ stepId, stepIndex, calls }),
  });
  const stream = createModelStream(context);
  const events = await run(stream, { messages: [userMessage("hi")] });
  assert.deepEqual(callRequest?.tools, ["tool.a"]);
  const started = events.find((event) => event.type === "toolcall_start");
  assert.ok(started);
  assert.equal(events.find((event) => event.type === "toolcall_delta")?.delta, JSON.stringify({ x: 1 }));
  assert.equal(events.find((event) => event.type === "toolcall_end")?.toolCall instanceof Object, true);
  const done = events.find((event) => event.type === "done");
  const message = done?.message as AssistantMessage;
  assert.equal(message.stopReason, "toolUse");
  assert.equal(message.content[0]?.type, "toolCall");
  assert.equal(stream.failure(), undefined);
  assert.equal(sent.length, 1);
  assert.equal(sent[0]?.[0]?.kind, "tool_call");
  assert.equal(sent[0]?.[0]?.call_id, "call_01");
  assert.equal(outbox.confirmedSeq, 4);
  assert.equal(outbox.pendingCount, 0);
  assert.equal(registered.length, 1);
  assert.equal(registered[0]?.stepId, stepIdFor("run_01", 0));
  assert.equal(registered[0]?.stepIndex, 0);
  assert.equal(registered[0]?.calls[0]?.call_id, "call_01");
});

test("retryable step errors retry the exact same step id and request, and stream_interrupted names the step", async () => {
  const seen: Array<{ stepId: string; stepIndex: number; request: ModelRequest }> = [];
  let attempt = 0;
  const bridge: ModelStepBridge = {
    async modelStep(_lease, stepId, stepIndex, request) {
      seen.push({ stepId, stepIndex, request });
      attempt += 1;
      if (attempt === 1) throw new BridgeError("stream_interrupted", "interrupted", true, 0, stepId);
      if (attempt === 2) throw new BridgeError("unavailable", "temporary", true);
      return resultOf(stepId);
    },
  };
  const delays: number[] = [];
  const stream = createModelStream(contextWith(bridge), {
    maxAttempts: 3,
    retryBaseDelayMs: 25,
    sleep: async (ms) => {
      delays.push(ms);
    },
  });
  const events = await run(stream, { messages: [userMessage("hi")] });
  assert.ok(events.some((event) => event.type === "done"));
  assert.equal(seen.length, 3);
  assert.equal(seen[0]?.stepId, stepIdFor("run_01", 0));
  assert.deepEqual(seen[1], seen[0]);
  assert.deepEqual(seen[2], seen[0]);
  assert.deepEqual(delays, [0, 50]);
  assert.equal(stream.failure(), undefined);
});

test("a stream_interrupted error naming another step is a fail-closed invalid_frame", async () => {
  let calls = 0;
  const bridge: ModelStepBridge = {
    async modelStep(_lease, stepId) {
      calls += 1;
      throw new BridgeError("stream_interrupted", "interrupted", true, 0, stepIdFor("run_01", 7));
    },
  };
  const stream = createModelStream(contextWith(bridge));
  const events = await run(stream, { messages: [userMessage("hi")] });
  assert.equal(calls, 1);
  assert.ok(events.some((event) => event.type === "error"));
  assert.equal(stream.failure()?.code, "invalid_frame");
});

test("budget_exhausted and duplicate_step_mismatch do not retry and keep clear error codes", async () => {
  let calls = 0;
  const budgetBridge: ModelStepBridge = {
    async modelStep() {
      calls += 1;
      throw new BridgeError("budget_exhausted", "not enough credits", false);
    },
  };
  const budgetStream = createModelStream(contextWith(budgetBridge), { sleep: async () => {} });
  await run(budgetStream, { messages: [userMessage("hi")] });
  assert.equal(calls, 1);
  assert.equal(budgetStream.failure()?.code, "budget_exhausted");
  assert.match(budgetStream.failure()?.message ?? "", /budget exhausted/);

  calls = 0;
  const duplicateBridge: ModelStepBridge = {
    async modelStep() {
      calls += 1;
      throw new BridgeError("duplicate_step_mismatch", "step body differs", false);
    },
  };
  const duplicateStream = createModelStream(contextWith(duplicateBridge), { sleep: async () => {} });
  await run(duplicateStream, { messages: [userMessage("hi")] });
  assert.equal(calls, 1);
  assert.equal(duplicateStream.failure()?.code, "duplicate_step_mismatch");
  assert.match(duplicateStream.failure()?.message ?? "", /different input/);
});

test("request fingerprints are deterministic per input and differ when the request changes", () => {
  const a: ModelRequest = { messages: [{ role: "user", content: "hi" }], max_output_tokens: 10 };
  const b: ModelRequest = { messages: [{ role: "user", content: "hello" }], max_output_tokens: 10 };
  const stepId = stepIdFor("run_01", 0);
  assert.equal(requestFingerprint("run_01", stepId, 0, a), requestFingerprint("run_01", stepId, 0, a));
  assert.notEqual(requestFingerprint("run_01", stepId, 0, a), requestFingerprint("run_01", stepId, 0, b));
  assert.notEqual(requestFingerprint("run_01", stepId, 0, a), requestFingerprint("run_02", stepId, 0, a));
});

test("unconfirmed events fail as retryable unavailable instead of being dropped silently", async () => {
  let modelCalls = 0;
  let eventCalls = 0;
  const bridge: ModelStepBridge = {
    async modelStep(_lease, stepId) {
      modelCalls += 1;
      return resultOf(stepId);
    },
  };
  const outbox = new EventOutbox({
    bridge: {
      async events() {
        eventCalls += 1;
        return { type: "events.result", protocol: PROTOCOL, accepted: 0, latest_seq: 0 };
      },
    },
    lease,
    runId: "run_01",
  });
  const stream = createModelStream(contextWith(bridge, { events: outbox }), {
    maxAttempts: 2,
    sleep: async () => {},
  });
  const events = await run(stream, { messages: [userMessage("hi")] });
  assert.equal(modelCalls, 1);
  assert.equal(eventCalls, 2);
  assert.equal(outbox.pendingCount, 1);
  assert.ok(events.some((event) => event.type === "error"));
  assert.equal(stream.failure()?.code, "unavailable");
  assert.equal(stream.failure()?.retryable, true);
});

test("event acceptance is taken only from the server response and latest_seq never decreases", async () => {
  const outbox = new EventOutbox({
    bridge: {
      async events(_lease, events) {
        return { type: "events.result", protocol: PROTOCOL, accepted: Math.max(0, events.length - 1), latest_seq: 1 };
      },
    },
    lease,
    runId: "run_01",
  });
  const id = outbox.add("step:s1", 0, { kind: "text_delta", text: "a" });
  assert.equal(id, outbox.add("step:s1", 0, { kind: "text_delta", text: "a" }));
  assert.throws(() => outbox.add("step:s1", 0, { kind: "text_delta", text: "b" }), /different content/);
  outbox.add("step:s1", 1, { kind: "text_delta", text: "b" });
  const first = await outbox.flush();
  assert.deepEqual(first, { accepted: 1, latestSeq: 1 });
  assert.equal(outbox.confirmedSeq, 1);
  assert.equal(outbox.pendingCount, 1);
});

test("an aborted run signal ends the stream as canceled without calling the bridge", async () => {
  let called = 0;
  const bridge: ModelStepBridge = {
    async modelStep(_lease, stepId) {
      called += 1;
      return resultOf(stepId);
    },
  };
  const controller = new AbortController();
  const stream = createModelStream(contextWith(bridge, { signal: controller.signal }));
  controller.abort(new Error("stop"));
  const events = await run(stream, { messages: [userMessage("hi")] });
  assert.equal(called, 0);
  assert.ok(events.some((event) => event.type === "error" && event.reason === "aborted"));
  assert.equal(stream.failure()?.code, "canceled");
});

test("a mismatched step_id result is invalid_frame", async () => {
  const bridge: ModelStepBridge = {
    async modelStep() {
      return resultOf("ms_someone_else");
    },
  };
  const stream = createModelStream(contextWith(bridge));
  await run(stream, { messages: [userMessage("hi")] });
  assert.equal(stream.failure()?.code, "invalid_frame");
});

test("runtime systemPrompt is sent as request.system while transcript system messages remain ignored", async () => {
  const seen: ModelRequest[] = [];
  const bridge: ModelStepBridge = {
    async modelStep(_lease, stepId, _stepIndex, request) {
      seen.push(request);
      return resultOf(stepId);
    },
  };
  const prompt = "You are bashArt.\n\n[bashart-skills]\nUse crisp dialogue.\n[/bashart-skills]";
  const stream = createModelStream(contextWith(bridge, { systemPrompt: prompt }));
  const events = await run(stream, {
    messages: [{ role: "system", content: "pi local default must not leak", timestamp: 0 }, userMessage("hello")],
  });
  assert.ok(events.some((event) => event.type === "done"));
  assert.equal(seen.length, 1);
  assert.equal(seen[0]?.system, prompt);
  assert.deepEqual(seen[0]?.messages, [{ role: "user", content: "hello" }]);

  // Blank or whitespace-only runtime systemPrompt stays omitted so wire validation never sees an empty string.
  const blankSeen: ModelRequest[] = [];
  const blankBridge: ModelStepBridge = {
    async modelStep(_lease, stepId, _stepIndex, request) {
      blankSeen.push(request);
      return resultOf(stepId);
    },
  };
  await run(createModelStream(contextWith(blankBridge, { systemPrompt: "   " })), { messages: [userMessage("hi")] });
  assert.equal("system" in (blankSeen[0] ?? {}), false);
  assert.equal(blankSeen[0]?.system, undefined);

  const stepId = stepIdFor("run_01", 0);
  const withoutSys: ModelRequest = { messages: [{ role: "user", content: "hi" }], max_output_tokens: 10 };
  const withSys: ModelRequest = { ...withoutSys, system: prompt };
  assert.notEqual(requestFingerprint("run_01", stepId, 0, withoutSys), requestFingerprint("run_01", stepId, 0, withSys));
});

test("stream forwards callOptions.reasoning into the frozen ModelRequest only when set", async () => {
  const requests: ModelRequest[] = [];
  const bridge: ModelStepBridge = {
    async modelStep(_lease, stepId, _stepIndex, request) {
      requests.push(request);
      return resultOf(stepId);
    },
  };
  const stream = createModelStream(contextWith(bridge));
  await run(stream, { messages: [userMessage("hello")] }, { reasoning: "high" });
  assert.equal(requests[0]?.reasoning, "high");

  const plainStream = createModelStream(contextWith(bridge));
  await run(plainStream, { messages: [userMessage("hello")] }, {});
  assert.equal(requests[1]?.reasoning, undefined);
  assert.equal("reasoning" in (requests[1] as unknown as Record<string, unknown>), false);
});
