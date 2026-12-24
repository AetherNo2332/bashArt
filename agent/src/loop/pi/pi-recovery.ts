// Pi session-entry reconstruction and Pi tool-result entries. This module is
// the only place that converts neutral recovery/tool results into Pi SDK
// SessionEntry / ToolResultMessage shapes. Neutral recovery planning and
// validation remain in loop/host/recovery.ts.

import { createHash } from "node:crypto";
import type {
  AssistantMessage,
  JsonObject,
  ToolResultMessage,
  UserMessage,
} from "@earendil-works/pi-ai";
import type {
  CompactionEntry,
  CustomMessageEntry,
  SessionEntry,
  SessionMessageEntry,
} from "@earendil-works/pi-coding-agent";
import type { RecoveryCheckpoint, RecoveryEntry, Snapshot, ToolCall, ToolResult } from "../../frames.js";
import type { ContentPart, LoopRunInput, TranscriptMessage, TranscriptPart } from "../contract/generated.js";
import { serializeContentParts, type CanonicalPart } from "../host/content.js";
import { notExecutedText, toolResultText, type BatchDisposition } from "../host/tools.js";
import { recoveryContent, RecoveryError, type RecoveryPlan } from "../host/recovery.js";
import { zeroPiUsage } from "./model-adapter.js";

/** Provider identity Pi sees for the Go-owned model-step bridge. */
export const PI_PROVIDER_ID = "bashart-agent";
export const PI_API_ID = "bashart-agent-bridge";
export const PI_BRIDGE_BASE_URL = "http://bashart-agent-bridge.invalid/v1";
export const PI_INJECTED_CUSTOM_TYPE = "bashart.injected";

const BASE_TIMESTAMP_MS = Date.UTC(2026, 0, 1);

function messageTimestamp(index: number): number {
  return BASE_TIMESTAMP_MS + index * 1000;
}

function canonicalContent(parts: readonly (ContentPart | TranscriptPart)[]): string {
  const onlyContent = parts.filter((part): part is ContentPart => part.type !== "tool_call");
  const canonical: CanonicalPart[] = onlyContent.map((part) =>
    part.type === "text"
      ? { type: "text", text: part.text }
      : {
          type: "asset",
          ref: part.ref,
          version: part.version,
          kind: part.kind,
          ...(part.mime_type !== undefined ? { mime_type: part.mime_type } : {}),
          ...(part.alt !== undefined ? { alt: part.alt } : {}),
        },
  );
  return serializeContentParts(canonical);
}

/**
 * Rebuilds Pi session entries from the neutral LoopRunInput transcript. The
 * host has already applied any checkpoint and recovered tool results; this
 * adapter only preserves ordered messages and assistant tool-call blocks.
 */
export function buildPiSessionEntriesFromLoopInput(input: LoopRunInput): SessionEntry[] {
  const entries: SessionEntry[] = [];
  let previousId: string | null = null;
  const callNames = new Map<string, string>();
  input.transcript.forEach((message: TranscriptMessage, index: number) => {
    const timestampMs = messageTimestamp(index);
    const id = `m_${index + 1}`;
    const base = { id, parentId: previousId, timestamp: new Date(timestampMs).toISOString() };
    if (message.role === "user") {
      const content = canonicalContent(message.parts);
      if (content === "") throw new RecoveryError("invalid_value", `user transcript message ${id} has no content`);
      const sessionEntry: SessionMessageEntry = {
        ...base,
        type: "message",
        message: { role: "user", content: [{ type: "text", text: content }], timestamp: timestampMs } as UserMessage,
      };
      entries.push(sessionEntry);
    } else if (message.role === "assistant") {
      const content = canonicalContent(message.parts);
      const calls = message.parts.filter((part) => part.type === "tool_call");
      const blocks: AssistantMessage["content"] = [];
      if (content !== "") blocks.push({ type: "text", text: content });
      for (const call of calls) {
        if (call.type !== "tool_call") continue;
        callNames.set(call.call_id, call.name);
        blocks.push({
          type: "toolCall",
          id: call.call_id,
          name: call.name,
          arguments: call.args as unknown as JsonObject,
        });
      }
      const sessionEntry: SessionMessageEntry = {
        ...base,
        type: "message",
        message: {
          role: "assistant",
          content: blocks,
          api: PI_API_ID,
          provider: PI_PROVIDER_ID,
          model: input.model.id,
          usage: zeroPiUsage(),
          stopReason: calls.length > 0 ? "toolUse" : "stop",
          timestamp: timestampMs,
        } as unknown as AssistantMessage,
      };
      entries.push(sessionEntry);
    } else {
      const content = canonicalContent(message.parts);
      const toolName = callNames.get(message.call_id) ?? "";
      const sessionEntry: SessionMessageEntry = {
        ...base,
        type: "message",
        message: {
          role: "toolResult",
          toolCallId: message.call_id,
          toolName,
          content: content === "" ? [] : [{ type: "text", text: content }],
          isError: message.is_error,
          timestamp: timestampMs,
        } as unknown as ToolResultMessage,
      };
      entries.push(sessionEntry);
    }
    previousId = id;
  });
  return entries;
}

function checkpointEntryId(checkpoint: RecoveryCheckpoint): string {
  const digest = createHash("sha256").update(`checkpoint\u0000${checkpoint.id}`).digest("hex").slice(0, 32);
  return `ck_${digest}`;
}

/**
 * Builds append-only Pi session entries for the restored active branch. Parent
 * links are re-chained to the preceding restored entry so filtering a message
 * never leaves a dangling parent in the in-memory Pi tree. A usable checkpoint
 * prepends a Pi compaction entry (summary first) and drops entries it replaces.
 */
export function buildPiRestoreEntries(snapshot: Snapshot, plan: RecoveryPlan): SessionEntry[] {
  const entries: SessionEntry[] = [];
  let previousId: string | null = null;
  let timestampIndex = 0;

  let restored: RecoveryEntry[] = plan.restored;
  if (plan.checkpoint) {
    const throughIndex = plan.branch.findIndex((entry) => entry.id === plan.checkpoint?.through_entry_id);
    if (throughIndex < 0) throw new RecoveryError("stale_checkpoint", "checkpoint through_entry_id is not on the active branch");
    const afterCheckpoint = new Set(plan.branch.slice(throughIndex + 1).map((entry) => entry.id));
    restored = plan.restored.filter((entry) => afterCheckpoint.has(entry.id));

    const id = checkpointEntryId(plan.checkpoint);
    const firstKeptEntryId = restored[0]?.id ?? id;
    const compaction: CompactionEntry = {
      type: "compaction",
      id,
      parentId: null,
      timestamp: new Date(messageTimestamp(timestampIndex)).toISOString(),
      summary: plan.checkpoint.summary,
      firstKeptEntryId,
      tokensBefore: 0,
      fromHook: true,
      details: { checkpoint_id: plan.checkpoint.id, confirmed_seq: plan.checkpoint.confirmed_seq },
    };
    entries.push(compaction);
    previousId = id;
    timestampIndex += 1;
  }

  for (const entry of restored) {
    const timestamp = new Date(messageTimestamp(timestampIndex)).toISOString();
    const numericTimestamp = messageTimestamp(timestampIndex);
    timestampIndex += 1;
    const base = { id: entry.id, parentId: previousId, timestamp };

    if (entry.role === "user") {
      const content = recoveryContent(entry.content);
      if (content === "") throw new RecoveryError("invalid_value", `user recovery entry ${entry.id} has no content`);
      const message: UserMessage = {
        role: "user",
        content: [{ type: "text", text: content }],
        timestamp: numericTimestamp,
      };
      const sessionEntry: SessionMessageEntry = { ...base, type: "message", message };
      entries.push(sessionEntry);
    } else if (entry.role === "injected") {
      const message: CustomMessageEntry = {
        ...base,
        type: "custom_message",
        customType: PI_INJECTED_CUSTOM_TYPE,
        content: recoveryContent(entry.content),
        display: false,
        details: { message_id: entry.message_id ?? null },
      };
      entries.push(message);
    } else if (entry.role === "assistant") {
      const content = recoveryContent(entry.content);
      const calls = entry.tool_calls ?? [];
      const blocks: AssistantMessage["content"] = [];
      if (content !== "") blocks.push({ type: "text", text: content });
      for (const call of calls) {
        blocks.push({
          type: "toolCall",
          id: call.call_id,
          name: call.name,
          arguments: call.args as unknown as JsonObject,
        });
      }
      const message = {
        role: "assistant",
        content: blocks,
        api: PI_API_ID,
        provider: PI_PROVIDER_ID,
        model: snapshot.model.id,
        usage: zeroPiUsage(),
        stopReason: calls.length > 0 ? "toolUse" : "stop",
        timestamp: numericTimestamp,
      } as unknown as AssistantMessage;
      const sessionEntry: SessionMessageEntry = { ...base, type: "message", message };
      entries.push(sessionEntry);
    } else {
      const content = recoveryContent(entry.content);
      const message = {
        role: "toolResult",
        toolCallId: entry.tool_call_id ?? "",
        toolName: entry.name ?? "",
        content: content === "" ? [] : [{ type: "text", text: content }],
        isError: entry.is_error === true,
        timestamp: numericTimestamp,
      } as unknown as ToolResultMessage;
      const sessionEntry: SessionMessageEntry = { ...base, type: "message", message };
      entries.push(sessionEntry);
    }
    previousId = entry.id;
  }
  return entries;
}

function placeholderResult(call: ToolCall, message: string, status: "denied" | "error" = "error"): ToolResult {
  return {
    call_id: call.call_id,
    status,
    error: { class: status === "denied" ? "denied" : "internal", message },
  };
}

function toolResultEntryId(batchId: string, callId: string): string {
  const digest = createHash("sha256").update(`tool-result\u0000${batchId}\u0000${callId}`).digest("hex").slice(0, 32);
  return `tr_${digest}`;
}

/**
 * Appends Pi toolResult session entries for a resumed batch, starting at
 * fromIndex. Already-completed prefix results are left untouched. Calls Go did
 * not execute (denied/unknown stop) receive an honest error result, not fake
 * success.
 */
export function appendRecoveredToolResultEntries(
  entries: SessionEntry[],
  batchId: string,
  calls: readonly ToolCall[],
  results: ReadonlyArray<ToolResult | undefined>,
  fromIndex: number,
  disposition: BatchDisposition | undefined,
): void {
  let previousId: string | null = entries.at(-1)?.id ?? null;
  const lastTimestamp = entries.at(-1)?.timestamp;
  const parsedLast = lastTimestamp ? Date.parse(lastTimestamp) : Number.NaN;
  let timestampMs = Number.isFinite(parsedLast) ? parsedLast + 1000 : Date.UTC(2026, 0, 1);
  for (let index = fromIndex; index < calls.length; index++) {
    const call = calls[index];
    if (!call) continue;
    const result =
      results[index] ??
      placeholderResult(call, notExecutedText(disposition), disposition === "denied" ? "denied" : "error");
    const text = toolResultText(result);
    const id = toolResultEntryId(batchId, call.call_id);
    const message = {
      role: "toolResult",
      toolCallId: call.call_id,
      toolName: call.name,
      content: [{ type: "text", text }],
      isError: result.status !== "ok",
      timestamp: timestampMs,
    } as unknown as ToolResultMessage;
    const entry: SessionMessageEntry = {
      type: "message",
      id,
      parentId: previousId,
      timestamp: new Date(timestampMs).toISOString(),
      message,
    };
    entries.push(entry);
    previousId = id;
    timestampMs += 1000;
  }
}
