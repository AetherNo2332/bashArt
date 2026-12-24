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
import type {
  RecoveryCheckpoint,
  RecoveryContentPart,
  RecoveryEntry,
  Snapshot,
  ToolCall,
  ToolResult,
} from "../../frames.js";
import type {
  ContentPart,
  LoopRunInput,
  ToolResult as ContractToolResult,
  TranscriptMessage,
  TranscriptPart,
} from "../contract/generated.js";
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

function neutralPartToRecovery(part: ContentPart | TranscriptPart): RecoveryContentPart {
  if (part.type === "text") return { type: "text", text: part.text };
  if (part.type === "asset") {
    return {
      type: "asset",
      ref: part.ref,
      version: part.version,
      kind: part.kind,
      ...(part.mime_type !== undefined ? { mime_type: part.mime_type } : {}),
      ...(part.alt !== undefined ? { alt: part.alt } : {}),
    };
  }
  throw new RecoveryError("invalid_value", "tool_call part is not allowed in recovery content");
}

function neutralMessageToRecoveryEntry(
  message: TranscriptMessage,
  index: number,
  callNames: Map<string, string>,
): RecoveryEntry {
  const id = message.entry_id ?? `m_${index + 1}`;
  if (message.role === "user") {
    return {
      id,
      parent_id: null,
      run_id: "",
      role: "user",
      content: message.parts.map(neutralPartToRecovery),
    };
  }
  if (message.role === "injected") {
    return {
      id,
      parent_id: null,
      run_id: "",
      role: "injected",
      content: message.parts.map(neutralPartToRecovery),
      ...(message.message_id !== undefined ? { message_id: message.message_id } : {}),
    };
  }
  if (message.role === "assistant") {
    const content: RecoveryContentPart[] = [];
    const calls: RecoveryEntry["tool_calls"] = [];
    for (const part of message.parts) {
      if (part.type === "tool_call") {
        callNames.set(part.call_id, part.name);
        calls.push({ call_id: part.call_id, name: part.name, args: part.args });
      } else {
        content.push(neutralPartToRecovery(part));
      }
    }
    return {
      id,
      parent_id: null,
      run_id: "",
      role: "assistant",
      content,
      tool_calls: calls,
    };
  }
  return {
    id,
    parent_id: null,
    run_id: "",
    role: "tool",
    content: message.parts.map(neutralPartToRecovery),
    tool_call_id: message.call_id,
    name: callNames.get(message.call_id) ?? "",
    is_error: message.is_error,
  };
}

function neutralToolResultToWire(call: ToolCall, contractResult: ContractToolResult): ToolResult {
  return {
    call_id: call.call_id,
    status: contractResult.is_error ? "error" : "ok",
    content: contractResult.content.map((part) =>
      part.type === "text"
        ? { kind: "text", text: part.text }
        : { kind: "asset", ref: part.ref },
    ),
  };
}

/**
 * Rebuilds production Pi session entries from the neutral recovery projection.
 * The old recovery helpers remain the single authority for Pi entry shapes:
 * checkpoint -> CompactionEntry, injected -> custom_message, restored ids and
 * parent chain preserved, resumed tools appended with stable tr_ ids.
 */
export function buildPiSessionEntriesFromLoopInput(input: LoopRunInput): SessionEntry[] {
  const callNames = new Map<string, string>();
  const restored: RecoveryEntry[] = input.transcript.map((message, index) =>
    neutralMessageToRecoveryEntry(message, index, callNames),
  );
  const checkpoint: RecoveryCheckpoint | null = input.recovery_checkpoint
    ? {
        id: input.recovery_checkpoint.id,
        summary: input.recovery_checkpoint.summary,
        through_entry_id: input.recovery_checkpoint.through_entry_id,
        confirmed_seq: input.recovery_checkpoint.confirmed_seq,
      }
    : null;
  const branch = checkpoint
    ? [
        {
          id: checkpoint.through_entry_id,
          parent_id: null,
          run_id: "",
          role: "user" as const,
          content: [],
        },
        ...restored,
      ]
    : restored;
  const plan: RecoveryPlan = {
    branch,
    restored,
    pendingToolCalls: [],
    alreadyInjectedInput: input.continue,
    checkpoint,
  };
  const snapshotOnlyModel = { model: { id: input.model.id } } as unknown as Snapshot;
  const entries = buildPiRestoreEntries(snapshotOnlyModel, plan);
  const batch = input.recovered_tool_batch;
  if (batch) {
    const calls: ToolCall[] = batch.calls;
    const results: Array<ToolResult | undefined> = new Array(calls.length).fill(undefined);
    for (const slot of batch.results) {
      if (!Number.isSafeInteger(slot.index) || slot.index < 0 || slot.index >= calls.length) {
        throw new RecoveryError("invalid_value", "recovered tool batch result index is out of range");
      }
      const call = calls[slot.index];
      if (!call) throw new RecoveryError("invalid_value", "recovered tool batch result has no call");
      results[slot.index] = neutralToolResultToWire(call, slot.result);
    }
    appendRecoveredToolResultEntries(
      entries,
      batch.batch_id,
      calls,
      results,
      batch.from_index,
      batch.disposition,
    );
  }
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
