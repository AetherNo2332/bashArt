import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import type { ModelRequest } from "../src/frames.js";
import { validateLoopContract } from "../src/loop/contract/validate.js";
import type { LoopProvider } from "../src/loop/contract/ports.js";
import { HostLoopSession } from "../src/loop/host/run-session.js";
import type { LoopRunInput } from "../src/loop/contract/generated.js";
import { createPiLoopProvider, type OpenPiSessionInput, type PiSessionHost } from "../src/loop/pi/pi-provider.js";
import { toWireMessages } from "../src/loop/pi/model-adapter.js";

const PROTOCOL = "agentprotocol/v1";
const lease = { run_id: "run_01", lease_id: "lease_01", fence: 1 };

function snapshotOf(reasoningLevel?: string) {
  return {
    run_id: "run_01",
    session_id: "sess_01",
    definition_id: "def_01",
    definition_version: 1,
    scope: { type: "canvas", id: "canvas_01" },
    owner_user_id: "user_01",
    status: "running" as const,
    model: { id: "model_a", context_window: 1000, max_output_tokens: 100 },
    input: { text: "hi" },
    history: [],
    tools: [],
    budget: { max_steps: 4, max_cost_microcredits: 0 },
    cancel_requested: false,
    recovery: {
      format: "agent-recovery/v1" as const,
      entries: [],
      leaf_id: null,
      injected_message_ids: [],
      confirmed_seq: 0,
    },
    ...(reasoningLevel !== undefined ? { reasoning_level: reasoningLevel } : {}),
  };
}

function fakePiHost(
  onOpen: (input: OpenPiSessionInput) => void,
  callOptions: Record<string, unknown> = {},
): PiSessionHost {
  return async (input) => {
    onOpen(input);
    return {
      async prompt(text: string): Promise<void> {
        const stream = input.stream.streamSimple(
          { api: "x", provider: "test", id: "model_a", name: "model_a" } as never,
          { messages: [{ role: "user", content: text, timestamp: 1 }] } as never,
          callOptions as never,
        );
        for await (const _event of stream as AsyncIterable<unknown>) {
          // Drain the completion stream so host.modelTurn runs.
        }
      },
      async abort(): Promise<void> {},
      dispose(): void {},
      finalAssistant() {
        return { text: "ok", stopReason: "stop" };
      },
    };
  };
}

async function runWithPi(
  reasoningLevel: string | undefined,
  callOptions: Record<string, unknown> = {},
  systemPrompt?: string,
): Promise<{
  input?: LoopRunInput;
  hostInput?: OpenPiSessionInput;
  requests: ModelRequest[];
  outcome: Awaited<ReturnType<HostLoopSession["execute"]>>;
  stopCalls: number;
}> {
  const base = await mkdtemp(join(tmpdir(), "bashart-loop-reasoning-"));
  const requests: ModelRequest[] = [];
  let capturedInput: LoopRunInput | undefined;
  let capturedHost: OpenPiSessionInput | undefined;
  const real = createPiLoopProvider({
    host: fakePiHost((input) => {
      capturedHost = input;
    }, callOptions),
  });
  const provider: LoopProvider = {
    id: real.id,
    capabilities: real.capabilities,
    async run(input, host, signal) {
      capturedInput = input;
      return await real.run(input, host, signal);
    },
  };
  const session = new HostLoopSession({
    snapshot: snapshotOf(reasoningLevel) as never,
    bridge: {
      async modelStep(_lease, stepId, _stepIndex, request) {
        requests.push(request);
        return {
          type: "model-step.result",
          protocol: PROTOCOL,
          step_id: stepId,
          status: "completed",
          message: { text: "ok", tool_calls: [] },
          usage: { input_tokens: 1, output_tokens: 1 },
          stop_reason: "stop",
          cost_microcredits: 0,
        };
      },
    },
    lease,
    workRoot: join(base, "work"),
    provider,
    ...(systemPrompt !== undefined ? { systemPrompt } : {}),
  });
  let stopCalls = 0;
  try {
    const outcome = await session.execute(new AbortController().signal);
    return {
      ...(capturedInput ? { input: capturedInput } : {}),
      ...(capturedHost ? { hostInput: capturedHost } : {}),
      requests,
      outcome,
      stopCalls,
    };
  } finally {
    await session.dispose();
    await rm(base, { recursive: true, force: true });
  }
}

test("agentloop reasoning: frozen level flows run input → Pi provider → host modelTurn → ModelRequest", async () => {
  const prompt = "runtime-only system prompt";
  const observed = await runWithPi("xhigh", { reasoning: "low" }, prompt);
  assert.equal(observed.outcome.status, "succeeded");
  assert.equal(observed.input?.reasoning_level, "xhigh");
  assert.deepEqual(observed.input?.model, { id: "model_a" });
  assert.equal(observed.input?.system_prompt, prompt);
  assert.equal(observed.hostInput?.reasoningLevel, "xhigh");
  assert.equal(observed.hostInput?.systemPrompt, prompt);
  assert.equal(observed.requests.length, 1);
  assert.equal(observed.requests[0]?.reasoning, "xhigh");
  assert.equal(observed.requests[0]?.system, prompt);
});

test("agentloop reasoning: off/omitted carries no field and ignores Pi callOptions override", async () => {
  const observed = await runWithPi(undefined, { reasoning: "high" });
  assert.equal(observed.outcome.status, "succeeded");
  assert.equal(observed.input?.reasoning_level, undefined);
  assert.equal("reasoning_level" in (observed.input ?? {}), false);
  assert.equal("system_prompt" in (observed.input ?? {}), false);
  assert.equal(observed.hostInput?.reasoningLevel, undefined);
  assert.equal(observed.requests.length, 1);
  assert.equal("reasoning" in (observed.requests[0] ?? {}), false);
});

test("agentloop reasoning: model identity is independent of selected/off reasoning level", async () => {
  const off = await runWithPi(undefined);
  const high = await runWithPi("high");
  assert.deepEqual(off.input?.model, { id: "model_a" });
  assert.deepEqual(high.input?.model, off.input?.model);
  assert.equal("capabilities" in (off.input?.model ?? {}), false);
  assert.equal("reasoning_level" in (off.input ?? {}), false);
  assert.equal(high.input?.reasoning_level, "high");
});

test("agentloop reasoning: illegal levels are rejected without clamping or provider invocation", async () => {
  for (const invalid of ["ultra", "off"]) {
    const base = await mkdtemp(join(tmpdir(), "bashart-loop-reasoning-bad-"));
    let providerCalls = 0;
    let modelCalls = 0;
    const provider: LoopProvider = {
      id: "spy",
      capabilities: createPiLoopProvider().capabilities,
      async run() {
        providerCalls += 1;
        return { status: "succeeded", final_text: "must not run" };
      },
    };
    const session = new HostLoopSession({
      snapshot: snapshotOf(invalid) as never,
      bridge: {
        async modelStep() {
          modelCalls += 1;
          throw new Error("must not call modelStep");
        },
      },
      lease,
      workRoot: join(base, "work"),
      provider,
    });
    try {
      const outcome = await session.execute(new AbortController().signal);
      assert.equal(outcome.status, "failed");
      if (outcome.status === "failed") assert.equal(outcome.error.code, "invalid_value");
      assert.equal(providerCalls, 0);
      assert.equal(modelCalls, 0);
      assert.equal(validateLoopContract("ReasoningLevel", invalid).valid, false);
    } finally {
      await session.dispose();
      await rm(base, { recursive: true, force: true });
    }
  }
});

test("agentloop reasoning: Pi provider parser drops thinking blocks from neutral transcript", () => {
  const messages = [
    {
      role: "assistant",
      api: "test",
      provider: "test",
      model: "model_a",
      usage: {
        input: 0,
        output: 0,
        cacheRead: 0,
        cacheWrite: 0,
        totalTokens: 0,
        cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 },
      },
      stopReason: "stop",
      timestamp: 1,
      content: [
        { type: "thinking", thinking: "never cross the boundary", signature: "sig" },
        { type: "text", text: "visible answer" },
      ],
    },
  ];
  assert.deepEqual(toWireMessages(messages as never), [
    { role: "assistant", content: "visible answer" },
  ]);
});

test("agentloop model limit: Pi callOptions.maxTokens is proposed neutrally and capped by host", async () => {
  const smaller = await runWithPi(undefined, { maxTokens: 40 });
  assert.equal(smaller.requests[0]?.max_output_tokens, 40);
  const larger = await runWithPi(undefined, { maxTokens: 1000 });
  assert.equal(larger.requests[0]?.max_output_tokens, 100);
});
