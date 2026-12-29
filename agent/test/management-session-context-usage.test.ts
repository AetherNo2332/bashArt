import { test } from "node:test";
import assert from "node:assert/strict";
import type { Run, RunEvent } from "../src/store/index.js";
import {
  buildSessionContext,
  buildSessionTrace,
  type SnapshotRow,
} from "../src/management/session-reads.js";

const WINDOW = 100000;

function run(id: string, createdAt: string, model = "model-x"): Run {
  return {
    id,
    sessionId: "s1",
    ownerUserId: "alice",
    scopeType: "home",
    scopeId: "self",
    messageId: `m-${id}`,
    status: "succeeded",
    model,
    skillIdsJson: "[]",
    skillVersionsJson: "{}",
    budgetMicrocredits: 0,
    definitionId: "platform.agent",
    definitionVersion: 1,
    latestSeq: 0,
    eventCount: 0,
    confirmedSeq: 0,
    cleanupPending: false,
    errorCode: "",
    errorMessage: "",
    errorRetryable: false,
    createdAt,
    updatedAt: createdAt,
    startedAt: createdAt,
    completedAt: createdAt,
    control: {} as Run["control"],
  } as Run;
}

function event(runId: string, seq: number, kind: string, payload: unknown): RunEvent {
  return {
    seq,
    runId,
    kind,
    payloadJson: JSON.stringify(payload),
    eventId: null,
    createdAt: `2026-12-27T10:00:${String(seq).padStart(2, "0")}Z`,
  };
}

function snapshot(runId: string, window = WINDOW): SnapshotRow {
  return {
    runId,
    snapshotJson: JSON.stringify({
      model: { id: "model-x", context_window: window, max_output_tokens: 4000 },
    }),
  };
}

function bucket(overrides: Record<string, unknown>) {
  return {
    steps: 0,
    input_tokens: 0,
    output_tokens: 0,
    cache_countable_input_tokens: 0,
    ...overrides,
  };
}

test("confirmed compaction estimate wins over the no-tool run total", () => {
  const r = run("r1", "2026-12-27T10:00:00Z");
  const events = [
    event("r1", 1, "text_delta", { text: "answer" }),
    event("r1", 2, "checkpoint", { tokens_before: 170267, tokens_after: 23185 }),
    event("r1", 3, "terminal", {
      status: "succeeded",
      usage: { input_tokens: 170267, output_tokens: 900 },
      last_usage: { input_tokens: 34810, output_tokens: 300 },
      last_chat_usage: { input_tokens: 57348, output_tokens: 500, cached_tokens: 0 },
      usage_breakdown: {
        chat: bucket({
          steps: 2,
          input_tokens: 115698,
          output_tokens: 500,
          cached_tokens: 0,
          cache_countable_input_tokens: 57348,
        }),
        compaction: bucket({
          steps: 2,
          input_tokens: 54569,
          output_tokens: 400,
          cache_write_tokens: 12,
        }),
      },
    }),
  ];
  const context = buildSessionContext("s1", [r], events, [snapshot("r1")]);
  assert.equal(context.measured, true);
  assert.equal(context.source, "estimate");
  assert.equal(context.used, 23185);
  assert.equal(context.budget, WINDOW);
  assert.equal(context.remaining, WINDOW - 23185);
  // Cache ratio comes from the latest normal call, not the compaction call.
  assert.equal(context.cache_hit_ratio, 0);
  assert.deepEqual(context.usage, { input_tokens: 170267, output_tokens: 900 });
  assert.deepEqual(context.checkpoint, {
    tokens_before: 170267,
    tokens_after: 23185,
    created_at: "2026-12-27T10:00:02Z",
  });

  const trace = buildSessionTrace("s1", [r], events, [snapshot("r1")]);
  assert.equal(trace.rows.length, 1);
  assert.equal(trace.rows[0]?.used, 170267, "trace keeps the full accumulated input");
  assert.equal(trace.rows[0]?.usage_breakdown?.compaction.steps, 2);
  assert.equal(trace.rows[0]?.usage_breakdown?.compaction.input_tokens, 54569);
  assert.equal(trace.rows[0]?.usage_breakdown?.chat.cache_countable_input_tokens, 57348);
  // Only the chat bucket reported cached tokens (explicit 0); the compaction
  // steps stay out of the denominator instead of diluting the ratio.
  assert.equal(trace.rows[0]?.cache_hit_ratio, 0);
  assert.equal(trace.stats.cache_hit_ratio, 0);
  assert.equal(trace.stats.usage_breakdown?.compaction.output_tokens, 400);
});

test("the next run's normal provider measurement replaces the estimate", () => {
  const r1 = run("r1", "2026-12-27T10:00:00Z");
  const r2 = run("r2", "2026-12-27T10:01:00Z");
  const events = [
    event("r1", 1, "checkpoint", { tokens_before: 170267, tokens_after: 23185 }),
    event("r1", 2, "terminal", {
      status: "succeeded",
      usage: { input_tokens: 170267, output_tokens: 900 },
      last_usage: { input_tokens: 34810, output_tokens: 300 },
      last_chat_usage: { input_tokens: 57348, output_tokens: 500, cached_tokens: 0 },
      usage_breakdown: {
        chat: bucket({ steps: 2, input_tokens: 115698, output_tokens: 500, cached_tokens: 0, cache_countable_input_tokens: 57348 }),
        compaction: bucket({ steps: 2, input_tokens: 54569, output_tokens: 400 }),
      },
    }),
    event("r2", 1, "terminal", {
      status: "succeeded",
      usage: { input_tokens: 57348, output_tokens: 420 },
      last_usage: { input_tokens: 57348, output_tokens: 420, cached_tokens: 57348 },
      last_chat_usage: { input_tokens: 57348, output_tokens: 420, cached_tokens: 57348 },
      usage_breakdown: {
        chat: bucket({ steps: 1, input_tokens: 57348, output_tokens: 420, cached_tokens: 57348, cache_countable_input_tokens: 57348 }),
        compaction: bucket({}),
      },
    }),
  ];
  const context = buildSessionContext("s1", [r1, r2], events, [snapshot("r1"), snapshot("r2")]);
  assert.equal(context.source, "provider");
  assert.equal(context.used, 57348);
  assert.equal(context.run_id, "r2");
  assert.equal(context.cache_hit_ratio, 1);
  assert.equal(context.checkpoint, undefined);
  assert.equal(context.remaining, WINDOW - 57348);
});

test("missing cache reports stay unknown; explicit zero is a real zero-hits reading", () => {
  const missing = run("r1", "2026-12-27T10:00:00Z");
  const missingEvents = [
    event("r1", 1, "terminal", {
      status: "succeeded",
      usage: { input_tokens: 900, output_tokens: 50 },
      last_chat_usage: { input_tokens: 900, output_tokens: 50 },
      usage_breakdown: {
        chat: bucket({ steps: 1, input_tokens: 900, output_tokens: 50 }),
        compaction: bucket({ steps: 1, input_tokens: 300, output_tokens: 20 }),
      },
    }),
  ];
  const missingTrace = buildSessionTrace("s1", [missing], missingEvents, [snapshot("r1")]);
  assert.equal(missingTrace.rows[0]?.cache_hit_ratio, null);
  assert.equal(missingTrace.stats.cache_hit_ratio, null);
  // No valid denominator is never rendered as a numeric zero.
  assert.notEqual(missingTrace.rows[0]?.cache_hit_ratio, 0);

  const zero = run("r2", "2026-12-27T10:02:00Z");
  const zeroEvents = [
    event("r2", 1, "terminal", {
      status: "succeeded",
      usage: { input_tokens: 900, output_tokens: 50, cached_tokens: 0 },
      last_chat_usage: { input_tokens: 900, output_tokens: 50, cached_tokens: 0 },
      usage_breakdown: {
        chat: bucket({ steps: 1, input_tokens: 900, output_tokens: 50, cached_tokens: 0, cache_countable_input_tokens: 900 }),
        compaction: bucket({}),
      },
    }),
  ];
  const zeroTrace = buildSessionTrace("s1", [zero], zeroEvents, [snapshot("r2")]);
  assert.equal(zeroTrace.rows[0]?.cache_hit_ratio, 0);
  assert.equal(zeroTrace.stats.cache_hit_ratio, 0);
  assert.equal(zeroTrace.rows[0]?.cached_tokens, 0);
});

test("partial cache reporting uses only countable step input in the denominator", () => {
  const r = run("r1", "2026-12-27T10:00:00Z");
  const events = [
    event("r1", 1, "terminal", {
      status: "succeeded",
      usage: { input_tokens: 5000, output_tokens: 100, cached_tokens: 100 },
      last_chat_usage: { input_tokens: 1200, output_tokens: 60, cached_tokens: 100 },
      usage_breakdown: {
        chat: bucket({ steps: 2, input_tokens: 4000, output_tokens: 70, cached_tokens: 100, cache_countable_input_tokens: 2000 }),
        compaction: bucket({ steps: 1, input_tokens: 1000, output_tokens: 30 }),
      },
    }),
  ];
  const trace = buildSessionTrace("s1", [r], events, [snapshot("r1")]);
  // 100 cached / 2000 countable input, not 100 / 5000 total input.
  assert.equal(trace.rows[0]?.cache_hit_ratio, 0.05);
  assert.equal(trace.stats.cache_hit_ratio, 0.05);
  assert.equal(trace.rows[0]?.usage_breakdown?.chat.input_tokens, 4000);
  assert.equal(trace.stats.usage_breakdown?.chat.steps, 2);
});

test("failed newer runs and malformed breakdowns never fabricate a reading", () => {
  const older = run("r1", "2026-12-27T10:00:00Z");
  const failed = run("r2", "2026-12-27T10:01:00Z");
  failed.status = "failed";
  const events = [
    event("r1", 1, "terminal", {
      status: "succeeded",
      usage: { input_tokens: 800, output_tokens: 40 },
      last_chat_usage: { input_tokens: 800, output_tokens: 40 },
      usage_breakdown: {
        chat: bucket({ steps: 1, input_tokens: 800, output_tokens: 40, cached_tokens: 80, cache_countable_input_tokens: 800 }),
        compaction: bucket({ steps: 1, input_tokens: 300, output_tokens: 20 }),
      },
    }),
    event("r2", 1, "terminal", { status: "failed", error: { code: "internal", message: "boom" } }),
  ];
  const context = buildSessionContext("s1", [older, failed], events, [snapshot("r1"), snapshot("r2")]);
  assert.equal(context.measured, true);
  assert.equal(context.source, "provider");
  assert.equal(context.run_id, "r1");
  assert.equal(context.used, 800);
  const trace = buildSessionTrace("s1", [older, failed], events, [snapshot("r1"), snapshot("r2")]);
  assert.equal(trace.rows.length, 1);
  assert.equal(trace.rows[0]?.run_id, "r1");
  assert.equal(trace.rows[0]?.cache_hit_ratio, 0.1);

  const malformed = run("r3", "2026-12-27T10:02:00Z");
  const malformedEvents = [
    event("r3", 1, "terminal", {
      status: "succeeded",
      usage: { input_tokens: 400, output_tokens: 10 },
      usage_breakdown: { chat: { steps: 1 } },
    }),
  ];
  const malformedTrace = buildSessionTrace("s1", [malformed], malformedEvents, [snapshot("r3")]);
  assert.equal(malformedTrace.rows[0]?.usage_breakdown, undefined);
  assert.equal(malformedTrace.rows[0]?.cache_hit_ratio, null);
});
