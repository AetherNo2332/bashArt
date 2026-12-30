import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import type { Lease, Recovery, Snapshot, ToolSpec } from "../src/frames.js";
import type { LoopCapabilities, LoopOutcome } from "../src/loop/contract/generated.js";
import type { LoopHost, LoopProvider } from "../src/loop/contract/ports.js";
import { compactionIdFor, CheckpointGate } from "../src/loop/host/checkpoint.js";
import { EventOutbox } from "../src/loop/host/events.js";
import { HostLoopSession } from "../src/loop/host/run-session.js";
import { createPiLoopProvider, type PiSessionHost } from "../src/loop/pi/pi-provider.js";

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
  description: "A tool",
  input_schema: { type: "object" },
  write: false,
  approval: "none",
};

function recoveryOf(confirmedSeq = 0): Recovery {
  return {
    format: "agent-recovery/v1",
    entries: [],
    leaf_id: null,
    injected_message_ids: [],
    confirmed_seq: confirmedSeq,
  };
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

function providerWith(
  run: (input: Parameters<LoopProvider["run"]>[0], host: LoopHost, signal: AbortSignal) => Promise<LoopOutcome>,
): LoopProvider {
  return { id: "fake-loop", capabilities, run };
}

test("host compaction preserves provider identity, throughEntryId and confirmed_seq after outbox confirmation", async () => {
  const base = await mkdtemp(join(tmpdir(), "bashart-loop-compact-"));
  const compactions: Array<{ id: string; reason: string; checkpoint: Record<string, unknown> }> = [];
  const eventsSent: number[] = [];
  const bridge = {
    async modelStep(_lease: Lease, stepId: string) {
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
    async events(_lease: Lease, events: Array<{ event_id: string }>) {
      eventsSent.push(events.length);
      return {
        type: "events.result" as const,
        protocol: PROTOCOL,
        accepted: events.length,
        latest_seq: 7,
      };
    },
    async compaction(
      _lease: Lease,
      id: string,
      reason: string,
      checkpoint: Record<string, unknown>,
    ) {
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
  const provider = providerWith(async (_input, host) => {
    const turn = await host.modelTurn({
      messages: [{ role: "user", parts: [{ type: "text", text: "hi" }] }],
      tools: [],
    });
    await host.compact?.({
      candidate: {
        reason: "budget",
        summary: "sum",
        replaces_through_index: 1,
        tokens_before: 900,
        tokens_after: 100,
      },
      ref: { compaction_id: "cmp_exact_identity", continuity_ref: "e2" },
    });
    return { status: "succeeded", final_text: turn.text };
  });
  const session = new HostLoopSession({
    snapshot: snapshotOf({ recovery: recoveryOf() }),
    bridge,
    lease,
    workRoot: join(base, "work"),
    provider,
  });
  try {
    const outcome = await session.execute(new AbortController().signal);
    assert.deepEqual(outcome, { status: "succeeded", finalText: "ok" });
    assert.equal(compactions.length, 1);
    assert.deepEqual(compactions[0], {
      id: "cmp_exact_identity",
      reason: "budget",
      checkpoint: {
        summary: "sum",
        replaces_through_index: 1,
        tokens_before: 900,
        tokens_after: 100,
      },
    });
    assert.ok(eventsSent.length >= 1);
    const gate = (session as unknown as { checkpointGate?: CheckpointGate }).checkpointGate;
    assert.deepEqual(gate?.current, {
      id: "ck_new",
      summary: "sum",
      throughEntryId: "e2",
      confirmedSeq: 7,
    });
  } finally {
    await session.dispose();
    await rm(base, { recursive: true, force: true });
  }
});

test("Pi provider compaction keeps legacy deterministic compaction_id and throughEntryId", async () => {
  const base = await mkdtemp(join(tmpdir(), "bashart-loop-pi-compact-"));
  const compactions: Array<{ id: string; reason: string; checkpoint: Record<string, unknown> }> = [];
  const bridge = {
    async events(_lease: Lease, events: Array<{ event_id: string }>) {
      return {
        type: "events.result" as const,
        protocol: PROTOCOL,
        accepted: events.length,
        latest_seq: 4 + events.length,
      };
    },
    async compaction(
      _lease: Lease,
      id: string,
      reason: string,
      checkpoint: Record<string, unknown>,
    ) {
      compactions.push({ id, reason, checkpoint });
      return {
        type: "compaction.result" as const,
        protocol: PROTOCOL,
        compaction_id: id,
        status: "accepted" as const,
        checkpoint_id: "ck_pi",
      };
    },
  };
  const host: PiSessionHost = async () => ({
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
      return {
        summary: "native summary",
        firstKeptEntryId: "e3",
        tokensBefore: 900,
        estimatedTokensAfter: 100,
      };
    },
    branchEntryIds() {
      return ["e1", "e2", "e3"];
    },
  });
  const session = new HostLoopSession({
    snapshot: snapshotOf({ recovery: recoveryOf(4) }),
    bridge: bridge as never,
    lease,
    workRoot: join(base, "work"),
    provider: createPiLoopProvider({ host }),
  });
  try {
    const outcome = await session.execute(new AbortController().signal);
    assert.deepEqual(outcome, { status: "succeeded", finalText: "done" });
    const expectedId = compactionIdFor("run_01", "e3\u0000900");
    assert.equal(compactions.length, 1);
    assert.equal(compactions[0]?.id, expectedId);
    assert.equal(compactions[0]?.reason, "budget");
    assert.deepEqual(compactions[0]?.checkpoint, {
      summary: "native summary",
      replaces_through_index: 1,
      tokens_before: 900,
      tokens_after: 100,
    });
    const gate = (session as unknown as { checkpointGate?: CheckpointGate }).checkpointGate;
    assert.deepEqual(gate?.current, {
      id: "ck_pi",
      summary: "native summary",
      throughEntryId: "e2",
      confirmedSeq: 4,
    });
  } finally {
    await session.dispose();
    await rm(base, { recursive: true, force: true });
  }
});

test("tool coordinator failure blocks compaction before the bridge is called", async () => {
  const base = await mkdtemp(join(tmpdir(), "bashart-loop-compact-toolfail-"));
  let compactionCalls = 0;
  const bridge = {
    async compaction() {
      compactionCalls += 1;
      throw new Error("compaction must not be submitted after a tool failure");
    },
    async toolBatch() {
      throw new Error("unexpected toolBatch");
    },
    async toolAdvance() {
      throw new Error("unexpected toolAdvance");
    },
  };
  let rejectReason = "";
  const provider = providerWith(async (_input, host) => {
    const execution = await host.executeTool({ call_id: "missing", name: "tool.a", args: {} });
    assert.equal(execution.is_error, true);
    try {
      await host.compact?.({
        candidate: {
          reason: "budget",
          summary: "must not send",
          replaces_through_index: 0,
          tokens_before: 100,
          tokens_after: 10,
        },
        ref: { compaction_id: "cmp_should_not_send", continuity_ref: "e1" },
      });
    } catch (error) {
      rejectReason = error instanceof Error ? error.message : String(error);
    }
    return { status: "failed", code: "invalid_value", message: "tool failed" };
  });
  const session = new HostLoopSession({
    snapshot: snapshotOf({ tools: [TOOL_A] }),
    bridge: bridge as never,
    lease,
    workRoot: join(base, "work"),
    provider,
  });
  try {
    const outcome = await session.execute(new AbortController().signal);
    assert.equal(outcome.status, "failed");
    if (outcome.status === "failed") assert.equal(outcome.error.code, "invalid_value");
    assert.equal(compactionCalls, 0);
    assert.match(rejectReason, /tool call|failed|invalid/i);
  } finally {
    await session.dispose();
    await rm(base, { recursive: true, force: true });
  }
});

test("unconfirmed outbox event blocks compaction submission", async () => {
  const base = await mkdtemp(join(tmpdir(), "bashart-loop-compact-outbox-"));
  let compactionCalls = 0;
  const bridge = {
    async events(_lease: Lease, events: Array<{ event_id: string }>) {
      return {
        type: "events.result" as const,
        protocol: PROTOCOL,
        accepted: 0,
        latest_seq: 0,
      };
    },
    async compaction() {
      compactionCalls += 1;
      throw new Error("compaction must not be submitted while outbox is pending");
    },
  };
  let sessionRef: HostLoopSession | undefined;
  let rejected = false;
  const provider = providerWith(async (_input, host) => {
    const outbox = (sessionRef as unknown as { outbox?: EventOutbox }).outbox;
    outbox?.add("review:outbox", 0, { kind: "status", status: "started" });
    try {
      await host.compact?.({
        candidate: {
          reason: "budget",
          summary: "must not send",
          replaces_through_index: 0,
          tokens_before: 100,
          tokens_after: 10,
        },
        ref: { compaction_id: "cmp_should_not_send", continuity_ref: "e1" },
      });
    } catch (error) {
      rejected = error instanceof Error && /not confirmed/i.test(error.message);
    }
    return { status: "failed", code: "unavailable", message: "events not confirmed" };
  });
  const session = new HostLoopSession({
    snapshot: snapshotOf(),
    bridge: bridge as never,
    lease,
    workRoot: join(base, "work"),
    provider,
  });
  sessionRef = session;
  try {
    const outcome = await session.execute(new AbortController().signal);
    assert.equal(compactionCalls, 0);
    assert.equal(rejected, true);
    assert.equal(outcome.status, "failed");
  } finally {
    await session.dispose();
    await rm(base, { recursive: true, force: true });
  }
});

test("host compaction requires provider identity and never invents a fallback compaction id", async () => {
  const base = await mkdtemp(join(tmpdir(), "bashart-loop-compact-noref-"));
  let compactionCalls = 0;
  const bridge = {
    async compaction() {
      compactionCalls += 1;
      throw new Error("compaction must not reach the bridge without provider identity");
    },
  };
  let rejectedMessage = "";
  const provider = providerWith(async (_input, host) => {
    try {
      await host.compact?.({
        candidate: {
          reason: "budget",
          summary: "no identity",
          replaces_through_index: 0,
          tokens_before: 100,
          tokens_after: 10,
        },
      } as never);
    } catch (error) {
      rejectedMessage = error instanceof Error ? error.message : String(error);
    }
    return { status: "failed", code: "invalid_value", message: "missing provider identity" };
  });
  const session = new HostLoopSession({
    snapshot: snapshotOf(),
    bridge: bridge as never,
    lease,
    workRoot: join(base, "work"),
    provider,
  });
  try {
    const outcome = await session.execute(new AbortController().signal);
    assert.equal(compactionCalls, 0);
    assert.match(rejectedMessage, /\$\.ref: is required/);
    assert.equal(outcome.status, "failed");
    if (outcome.status === "failed") assert.equal(outcome.error.code, "invalid_value");
  } finally {
    await session.dispose();
    await rm(base, { recursive: true, force: true });
  }
});
