import { test } from "node:test";
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import type { Recovery, RecoveryCheckpoint, RecoveryEntry, Snapshot } from "../src/frames.js";
import { HostLoopSession } from "../src/loop/host/run-session.js";
import { stepIdFor } from "../src/loop/host/model-stream.js";
import { PI_INJECTED_CUSTOM_TYPE } from "../src/loop/pi/pi-recovery.js";
import { createPiLoopProvider, type PiSessionHost } from "../src/loop/pi/pi-provider.js";
import { toolBatchIdFor } from "../src/loop/host/tools.js";

const PROTOCOL = "agentprotocol/v1";
const lease = { run_id: "run_01", lease_id: "lease_01", fence: 1 };
const TOOL_A = {
  name: "tool.a",
  version: 1,
  description: "A tool",
  input_schema: { type: "object" },
  write: false,
  approval: "none" as const,
};

function entry(overrides: Partial<RecoveryEntry> & Pick<RecoveryEntry, "id" | "role">): RecoveryEntry {
  return {
    parent_id: null,
    run_id: "run_01",
    content: [{ type: "text", text: "hi" }],
    ...overrides,
  };
}

function snapshotOf(recovery: Recovery): Snapshot {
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
    tools: [TOOL_A],
    budget: { max_steps: 8, max_cost_microcredits: 0 },
    cancel_requested: false,
    recovery,
  };
}

function idOf(prefix: string, text: string): string {
  return `${prefix}_${createHash("sha256").update(text).digest("hex").slice(0, 32)}`;
}

test("production recovery keeps CompactionEntry, injected custom_message, original ids/parents and stable tool-result entry", async () => {
  const e0 = entry({ id: "e0", role: "user", message_id: "msg_01", content: [{ type: "text", text: "hi" }] });
  const e1 = entry({
    id: "e1",
    parent_id: "e0",
    role: "injected",
    message_id: "msg_ctx",
    content: [{ type: "text", text: "injected context" }],
  });
  const e2 = entry({
    id: "e2",
    parent_id: "e1",
    role: "assistant",
    content: [],
    tool_calls: [{ call_id: "c1", name: "tool.a", args: { x: 1 } }],
  });
  const checkpoint: RecoveryCheckpoint = {
    id: "ck_1",
    summary: "checkpoint summary",
    through_entry_id: "e0",
    confirmed_seq: 1,
  };
  const recovery: Recovery = {
    format: "agent-recovery/v1",
    entries: [e0, e1, e2],
    leaf_id: "e2",
    injected_message_ids: ["msg_01", "msg_ctx"],
    confirmed_seq: 2,
    checkpoint,
  };
  let batchId = "";
  const bridge = {
    async toolBatch(_lease: unknown, id: string) {
      batchId = id;
      return {
        type: "tool-batch.result" as const,
        protocol: PROTOCOL,
        batch_id: id,
        decisions: [{ call_id: "c1", status: "execute" as const }],
        next_index: 0,
      };
    },
    async toolAdvance(_lease: unknown, id: string, afterIndex: number) {
      assert.equal(afterIndex, 0);
      return {
        type: "tool-advance.result" as const,
        protocol: PROTOCOL,
        batch_id: id,
        status: "complete" as const,
        results: [{ call_id: "c1", status: "ok" as const, content: [{ kind: "text", text: "first" }] }],
        next_index: 1,
      };
    },
  };
  let capturedRestore: import("@earendil-works/pi-coding-agent").SessionEntry[] = [];
  const prompts: string[] = [];
  const host: PiSessionHost = async (input) => {
    capturedRestore = input.restoreEntries;
    return {
      async prompt(text: string): Promise<void> {
        prompts.push(text);
      },
      async abort(): Promise<void> {},
      dispose(): void {},
      finalAssistant() {
        return { text: "continued", stopReason: "stop" };
      },
    };
  };
  const base = await mkdtemp(join(tmpdir(), "bashart-loop-recovery-"));
  const session = new HostLoopSession({
    snapshot: snapshotOf(recovery),
    bridge: bridge as never,
    lease,
    workRoot: join(base, "work"),
    provider: createPiLoopProvider({ host, compactionThresholdPercent: 100 }),
  });
  try {
    const outcome = await session.execute(new AbortController().signal);
    assert.deepEqual(outcome, { status: "succeeded", finalText: "continued" });
    assert.deepEqual(prompts, ["请继续（恢复上次中断的步骤）。"]);
    assert.equal(capturedRestore.length, 4);

    const checkpointId = idOf("ck", "checkpoint\u0000ck_1");
    const compaction = capturedRestore[0];
    assert.equal(compaction?.type, "compaction");
    assert.equal(compaction?.id, checkpointId);
    assert.equal(compaction?.parentId, null);
    if (compaction?.type === "compaction") {
      assert.equal(compaction.summary, "checkpoint summary");
      assert.equal(compaction.firstKeptEntryId, "e1");
      assert.equal(compaction.fromHook, true);
      assert.deepEqual(compaction.details, { checkpoint_id: "ck_1", confirmed_seq: 1 });
    }

    const injected = capturedRestore[1];
    assert.equal(injected?.type, "custom_message");
    assert.equal(injected?.id, "e1");
    assert.equal(injected?.parentId, checkpointId);
    if (injected?.type === "custom_message") {
      assert.equal(injected.customType, PI_INJECTED_CUSTOM_TYPE);
      assert.equal(injected.content, "injected context");
      assert.equal(injected.display, false);
      assert.deepEqual(injected.details, { message_id: "msg_ctx" });
    }

    const assistant = capturedRestore[2];
    assert.equal(assistant?.type, "message");
    assert.equal(assistant?.id, "e2");
    assert.equal(assistant?.parentId, "e1");
    if (assistant?.type === "message" && assistant.message.role === "assistant") {
      assert.equal(assistant.message.content[0]?.type, "toolCall");
      assert.equal(assistant.message.stopReason, "toolUse");
    } else {
      assert.fail("restored assistant entry missing");
    }

    const expectedToolEntryId = idOf("tr", `tool-result\u0000${batchId}\u0000c1`);
    assert.equal(batchId, toolBatchIdFor("run_01", stepIdFor("run_01", 0)));
    const toolResult = capturedRestore[3];
    assert.equal(toolResult?.type, "message");
    assert.equal(toolResult?.id, expectedToolEntryId);
    assert.equal(toolResult?.parentId, "e2");
    if (toolResult?.type === "message" && toolResult.message.role === "toolResult") {
      assert.equal(toolResult.message.toolCallId, "c1");
      assert.equal(toolResult.message.toolName, "tool.a");
      assert.equal(toolResult.message.isError, false);
      assert.equal(
        toolResult.message.content[0]?.type === "text" ? toolResult.message.content[0].text : "",
        "first",
      );
    } else {
      assert.fail("restored recovered tool-result entry missing");
    }
  } finally {
    await session.dispose();
    await rm(base, { recursive: true, force: true });
  }
});
