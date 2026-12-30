import { test } from "node:test";
import assert from "node:assert/strict";
import { createTestEnv, seedRunningRun, unique } from "./store-helpers.js";
import { buildSessionTrace } from "../src/management/session-reads.js";

test("terminal usage breakdown round-trips through the real SQLite store and the trace projection", async () => {
  const env = await createTestEnv();
  try {
    const seeded = await seedRunningRun(env, "alice", { runId: unique("run-usage") });
    const usageBreakdown = {
      chat: {
        steps: 2,
        inputTokens: 115698,
        outputTokens: 500,
        cachedTokens: 0,
        cacheCountableInputTokens: 57348,
      },
      compaction: {
        steps: 2,
        inputTokens: 54569,
        outputTokens: 400,
        cacheWriteTokens: 12,
        cacheCountableInputTokens: 0,
      },
    };
    await env.store.runs.finishRunTerminal(seeded.guard, "alice", seeded.runId, {
      status: "succeeded",
      finalText: "done",
      usage: { inputTokens: 170267, outputTokens: 900, cachedTokens: 0 },
      lastUsage: { inputTokens: 34810, outputTokens: 300 },
      lastChatUsage: { inputTokens: 57348, outputTokens: 500, cachedTokens: 0 },
      usageBreakdown,
    });
    const events = await env.store.runs.listRunEventsAfter("alice", seeded.runId, 0);
    const terminal = events.find((event) => event.kind === "terminal");
    assert.ok(terminal);
    const payload = JSON.parse(terminal.payloadJson) as Record<string, any>;
    assert.deepEqual(payload.usage, { input_tokens: 170267, output_tokens: 900, cached_tokens: 0 });
    assert.deepEqual(payload.last_usage, { input_tokens: 34810, output_tokens: 300 });
    assert.deepEqual(payload.last_chat_usage, { input_tokens: 57348, output_tokens: 500, cached_tokens: 0 });
    assert.deepEqual(payload.usage_breakdown, {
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
        cache_write_tokens: 12,
        cache_countable_input_tokens: 0,
      },
    });

    const run = await env.store.runs.getRun("alice", seeded.runId);
    const trace = buildSessionTrace(seeded.sessionId, [run], events, []);
    assert.equal(trace.rows.length, 1);
    assert.equal(trace.rows[0]?.used, 170267);
    assert.equal(trace.rows[0]?.cache_hit_ratio, 0, "explicit zero cached quotes are a real zero, not unknown");
    assert.equal(trace.rows[0]?.usage_breakdown?.compaction.steps, 2);
    assert.equal(trace.rows[0]?.usage_breakdown?.compaction.cached_tokens, undefined);
    assert.equal(trace.stats.usage_breakdown?.compaction.cache_write_tokens, 12);
    assert.equal(trace.stats.usage_breakdown?.chat.cache_countable_input_tokens, 57348);
  } finally {
    await env.close();
  }
});

test("a terminal payload without cache counters stays unknown through the store", async () => {
  const env = await createTestEnv();
  try {
    const seeded = await seedRunningRun(env, "alice", { runId: unique("run-usage-unknown") });
    await env.store.runs.finishRunTerminal(seeded.guard, "alice", seeded.runId, {
      status: "succeeded",
      finalText: "done",
      usage: { inputTokens: 900, outputTokens: 50 },
      lastChatUsage: { inputTokens: 900, outputTokens: 50 },
      usageBreakdown: {
        chat: {
          steps: 1,
          inputTokens: 900,
          outputTokens: 50,
          cacheCountableInputTokens: 0,
        },
        compaction: { steps: 1, inputTokens: 300, outputTokens: 20, cacheCountableInputTokens: 0 },
      },
    });
    const events = await env.store.runs.listRunEventsAfter("alice", seeded.runId, 0);
    const payload = JSON.parse(events.find((event) => event.kind === "terminal")!.payloadJson) as Record<string, any>;
    assert.equal("cached_tokens" in payload.usage, false, "missing cache stays missing, never fabricated zero");
    assert.equal("cached_tokens" in payload.usage_breakdown.compaction, false);
    const run = await env.store.runs.getRun("alice", seeded.runId);
    const trace = buildSessionTrace(seeded.sessionId, [run], events, []);
    assert.equal(trace.rows[0]?.cache_hit_ratio, null);
    assert.equal(trace.stats.cache_hit_ratio, null);
  } finally {
    await env.close();
  }
});
