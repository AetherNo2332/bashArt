import { test } from "node:test";
import assert from "node:assert/strict";
import type { Message, Run, RunEvent } from "../src/store/index.js";
import { buildSessionTranscript } from "../src/management/session-reads.js";

function message(id = "m1"): Message {
  return {
    id,
    sessionId: "s1",
    ownerUserId: "alice",
    text: "hi",
    selectionsJson: "[]",
    modelId: "",
    reasoningLevel: "",
    skillIdsJson: "[]",
    skillVersionsJson: "{}",
    budgetMicrocredits: 0,
    status: "completed",
    mode: "queue",
    revision: 1,
    promoted: false,
    createdAt: "2026-12-27T10:00:00Z",
    updatedAt: "2026-12-27T10:00:00Z",
    claimedAt: null,
    completedAt: null,
    withdrawnAt: null,
  } as Message;
}

function run(id: string, status: Run["status"] = "succeeded", messageId = "m1"): Run {
  return {
    id,
    sessionId: "s1",
    ownerUserId: "alice",
    scopeType: "home",
    scopeId: "self",
    messageId,
    status,
    model: "model-x",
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
    createdAt: "2026-12-27T10:00:01Z",
    updatedAt: "2026-12-27T10:00:01Z",
    startedAt: "2026-12-27T10:00:01Z",
    completedAt: "2026-12-27T10:00:05Z",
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

test("transcript restores only public compaction progress metadata, never a summary", () => {
  const events = [
    event("r1", 1, "status", { status: "compacting" }),
    event("r1", 2, "text_delta", { text: "the real answer" }),
    event("r1", 3, "status", { status: "compacted" }),
    event("r1", 4, "checkpoint", { summary: "INTERNAL_SUMMARY_MUST_NOT_LEAK", tokens_before: 900, tokens_after: 200 }),
    event("r1", 5, "terminal", { status: "succeeded", final_text: "the real answer" }),
  ];
  const entries = buildSessionTranscript([message()], [run("r1")], events);
  const assistant = entries.find((entry) => entry.message.kind === "assistant")?.message;
  assert.ok(assistant);
  assert.equal(assistant.text, "the real answer");
  assert.deepEqual(assistant.compaction, { status: "done" });
  assert.equal(JSON.stringify(entries).includes("INTERNAL_SUMMARY_MUST_NOT_LEAK"), false);
  const raw = JSON.stringify(assistant);
  assert.equal(raw.includes("compacting"), false);
  assert.equal(Object.keys(assistant.compaction ?? {}).join(","), "status");
});

for (const tc of [
  { terminal: "failed" as const, status: "running", want: "failed" },
  { terminal: "canceled" as const, status: "running", want: "cancelled" },
  { terminal: "succeeded" as const, status: "running", want: "done" },
  { terminal: "failed" as const, status: "failed", want: "failed" },
]) {
  test(`a terminal ${tc.terminal} run never restores a spinning compaction notice (last=${tc.status})`, () => {
    const events = [
      event("r1", 1, "text_delta", { text: "partial answer" }),
      event("r1", 2, "status", { status: "compacting" }),
      ...(tc.status === "failed" ? [event("r1", 3, "status", { status: "compaction_failed" })] : []),
      event("r1", tc.status === "failed" ? 4 : 3, "terminal", {
        status: tc.terminal,
        ...(tc.terminal === "failed" ? { error: { code: "internal", message: "boom" } } : {}),
      }),
    ];
    const entries = buildSessionTranscript([message()], [run("r1", tc.terminal)], events);
    const assistant = entries.find((entry) => entry.message.kind === "assistant")?.message;
    assert.equal(assistant?.compaction?.status, tc.want);
  });
}

test("legacy runs without compaction status have no compaction metadata", () => {
  const events = [
    event("r1", 1, "text_delta", { text: "answer" }),
    event("r1", 2, "terminal", { status: "succeeded" }),
  ];
  const entries = buildSessionTranscript([message()], [run("r1")], events);
  const assistant = entries.find((entry) => entry.message.kind === "assistant")?.message;
  assert.equal(assistant?.compaction, undefined);
});

test("only one notice is restored for repeated status events of the same compaction attempt", () => {
  const events = [
    event("r1", 1, "status", { status: "compacting" }),
    event("r1", 2, "status", { status: "compacting" }),
    event("r1", 3, "text_delta", { text: "answer" }),
    event("r1", 4, "status", { status: "compacted" }),
    event("r1", 5, "status", { status: "compacted" }),
    event("r1", 6, "terminal", { status: "succeeded" }),
  ];
  const entries = buildSessionTranscript([message()], [run("r1")], events);
  const assistants = entries.filter((entry) => entry.message.kind === "assistant");
  assert.equal(assistants.length, 1);
  assert.deepEqual(assistants[0]?.message.compaction, { status: "done" });
});

test("a compaction-only run without answer text still restores its notice metadata", () => {
  const events = [
    event("r1", 1, "status", { status: "compacting" }),
    event("r1", 2, "status", { status: "compacted" }),
    event("r1", 3, "terminal", { status: "succeeded" }),
  ];
  const entries = buildSessionTranscript([message()], [run("r1")], events);
  const assistant = entries.find((entry) => entry.message.kind === "assistant")?.message;
  assert.ok(assistant);
  assert.equal(assistant.text, "");
  assert.deepEqual(assistant.compaction, { status: "done" });
});
