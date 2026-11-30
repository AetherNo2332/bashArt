import assert from "node:assert/strict";
import test from "node:test";

import {
  createRunContextExtension,
  isProtectedRunContextSource,
  projectCanonicalRunContext,
  RUN_CONTEXT_SOURCE,
  runContextSourceOf,
  withRunContextSource,
} from "../src/user-instructions.js";

const context = [
  { source: "agent_user_instructions", content: "USER_INSTRUCTIONS", index: 0 },
  { source: "canvas_catalog", content: "CANVAS_CATALOG", index: 1 },
  { source: "execution_snapshot", content: "EXECUTION_SNAPSHOT", index: 2 },
];

test("projection inserts one instruction and moves facts before the current task", () => {
  const messages = [
    { role: "user", content: "old" },
    { role: "assistant", content: "answer" },
    { role: "user", content: "current task" },
  ];
  const projected = projectCanonicalRunContext(messages, context)!;
  assert.equal(projected.length, 6);
  assert.equal((projected[0] as { content: string }).content, "USER_INSTRUCTIONS");
  assert.equal((projected[1] as { content: string }).content, "old");
  assert.equal((projected[2] as { content: string }).content, "answer");
  assert.equal((projected[3] as { content: string }).content, "CANVAS_CATALOG");
  assert.equal((projected[4] as { content: string }).content, "EXECUTION_SNAPSHOT");
  assert.equal((projected[5] as { content: string }).content, "current task");
});

test("projection is idempotent and keeps one copy of each protected source", () => {
  const once = projectCanonicalRunContext([{ role: "user", content: "task" }], context)!;
  const twice = projectCanonicalRunContext(once, context)!;
  assert.deepEqual(twice, once);
  assert.equal(twice.filter((message) => runContextSourceOf(message) === "agent_user_instructions").length, 1);
});

test("image hook restored canvasContent stays at the head", () => {
  const restored = { role: "user", content: "", canvasContent: [{ type: "text", text: "image" }] };
  const projected = projectCanonicalRunContext([restored, { role: "user", content: "task" }], context)!;
  assert.equal(projected[0], restored);
  assert.equal((projected[1] as { content: string }).content, "USER_INSTRUCTIONS");
});

test("facts append after tool results instead of splitting a tool batch", () => {
  const toolResult = { role: "toolResult", toolCallId: "call-1", toolName: "canvas_read" };
  const assistant = { role: "assistant", content: [] };
  const projected = projectCanonicalRunContext([assistant, toolResult], context)!;
  const resultIndex = projected.indexOf(toolResult);
  assert.ok(resultIndex >= 1);
  assert.equal(projected[resultIndex - 1], assistant);
  assert.equal((projected[projected.length - 1] as unknown as { content: string }).content, "EXECUTION_SNAPSHOT");
});

test("source symbol survives shallow copy and never serializes", () => {
  const message = withRunContextSource({ role: "user", content: "task" }, "agent_user_instructions");
  const copied = { ...message };
  assert.equal(runContextSourceOf(copied), "agent_user_instructions");
  assert.equal(JSON.stringify(copied).includes("agentContextSource"), false);
  assert.equal(JSON.stringify(copied).includes("USER_INSTRUCTIONS"), false);
  assert.equal(isProtectedRunContextSource(runContextSourceOf(copied)), true);
});

test("extension projects through the Pi context hook without persisting", () => {
  const hooks: Array<(event: { messages: Array<{ role: string }> }) => unknown> = [];
  const extension = createRunContextExtension(() => context) as unknown as {
    factory: (pi: { on: (name: string, handler: (event: { messages: Array<{ role: string }> }) => unknown) => void }) => void;
  };
  extension.factory({ on: (name, handler) => {
    if (name === "context") hooks.push(handler);
  } });
  const result = hooks[0]!({ messages: [{ role: "user", content: "task" }] } as unknown as { messages: Array<{ role: string }> }) as { messages: unknown[] };
  assert.equal(result.messages.length, 4);
});
