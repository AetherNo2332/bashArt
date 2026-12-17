// Recovery projection into the Pi SDK transcript for one leased Run.
//
// snapshot.history stays display-only. A recoverable session is rebuilt from
// the server-confirmed snapshot.recovery ledger only, following the active
// leaf chain, pairing every tool call with its result, and honouring the
// injected_message_ids markers and the usable server-confirmed checkpoint.
// Nothing on disk is discovered or trusted.

import { createHash } from "node:crypto";
import type {
  AssistantMessage,
  JsonObject,
  ToolResultMessage,
  Usage,
  UserMessage,
} from "@earendil-works/pi-ai";
import type {
  CompactionEntry,
  CustomMessageEntry,
  SessionEntry,
  SessionMessageEntry,
} from "@earendil-works/pi-coding-agent";
import type { RecoveryCheckpoint, RecoveryEntry, RecoveryToolCall, Snapshot } from "../frames.js";
import { serializeRecoveryContent } from "./content.js";
import {
  RecoveryError,
  activeRecoveryBranch,
  checkpointUsable,
  injectedMessageIds,
  requireRecovery,
} from "./recovery.js";

/** Provider identity Pi sees for the Go-owned model-step bridge. */
export const PI_PROVIDER_ID = "bashart-agent";
export const PI_API_ID = "bashart-agent-bridge";
export const PI_BRIDGE_BASE_URL = "http://bashart-agent-bridge.invalid/v1";
export const PI_INJECTED_CUSTOM_TYPE = "bashart.injected";

const BASE_TIMESTAMP_MS = Date.UTC(2026, 0, 1);

export interface RecoveryPlan {
  /** Every entry on the leaf -> root chain, root first (siblings excluded). */
  branch: RecoveryEntry[];
  /** Entries that may enter Pi context: tool pairs plus messages marked injected. */
  restored: RecoveryEntry[];
  /** Calls on the active branch without a matching tool result, in branch order. */
  pendingToolCalls: RecoveryToolCall[];
  /** Whether snapshot.input was already confirmed as injected for this run. */
  alreadyInjectedInput: boolean;
  /** Server-confirmed usable checkpoint; context before it is replaced by its summary. */
  checkpoint: RecoveryCheckpoint | null;
}

export function zeroPiUsage(): Usage {
  return {
    input: 0,
    output: 0,
    cacheRead: 0,
    cacheWrite: 0,
    totalTokens: 0,
    cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 },
  };
}

/**
 * Plain-text projection (text parts only, joined in order). Used for
 * snapshot.input comparison and final assistant text. Asset references are
 * carried separately by recoveryContent() so they are never dropped or
 * converted into guessed URLs.
 */
export function recoveryText(content: readonly RecoveryEntry["content"][number][]): string {
  const parts: string[] = [];
  for (const part of content) {
    if (part.type === "text" && part.text !== "") parts.push(part.text);
  }
  return parts.join("\n");
}

/** Ordered canonical content for Pi context / model-step serialization. */
export function recoveryContent(content: readonly RecoveryEntry["content"][number][]): string {
  return serializeRecoveryContent(content);
}

function validateInjectedMarkers(recovery: NonNullable<Snapshot["recovery"]>, branch: readonly RecoveryEntry[]): Set<string> {
  const messages = new Set<string>();
  for (const entry of branch) {
    if ((entry.role === "user" || entry.role === "injected") && entry.message_id) messages.add(entry.message_id);
  }
  const injected = injectedMessageIds(recovery);
  if (injected.size !== recovery.injected_message_ids.length) {
    throw new RecoveryError("invalid_value", "injected_message_ids contains duplicates");
  }
  for (const id of injected) {
    if (!messages.has(id)) {
      throw new RecoveryError("invalid_value", `injected message id ${id} is not on the active branch`);
    }
  }
  return injected;
}

/**
 * Validates call/result pairing on the active branch and returns calls that
 * are still unresolved. Pairing is checked here as well as in the wire
 * validator so recovery does not depend on where the snapshot came from.
 */
export function pendingCallsOnBranch(branch: readonly RecoveryEntry[]): RecoveryToolCall[] {
  const calls: RecoveryToolCall[] = [];
  const byId = new Map<string, RecoveryToolCall>();
  const resolved = new Set<string>();
  for (const entry of branch) {
    if (entry.role === "assistant") {
      for (const call of entry.tool_calls ?? []) {
        if (byId.has(call.call_id)) {
          throw new RecoveryError("tool_call_mismatch", `duplicate tool call id ${call.call_id} on the active branch`);
        }
        byId.set(call.call_id, call);
        calls.push(call);
      }
    } else if (entry.role === "tool") {
      const callId = entry.tool_call_id;
      const call = callId ? byId.get(callId) : undefined;
      if (!call) {
        throw new RecoveryError("tool_call_mismatch", `tool result ${entry.tool_call_id ?? ""} has no matching call`);
      }
      if (call.name !== entry.name) {
        throw new RecoveryError(
          "tool_call_mismatch",
          `tool result ${call.call_id} name ${entry.name ?? ""} does not match call name ${call.name}`,
        );
      }
      if (resolved.has(call.call_id)) {
        throw new RecoveryError("tool_call_mismatch", `duplicate tool result for call ${call.call_id}`);
      }
      resolved.add(call.call_id);
    }
  }
  return calls.filter((call) => !resolved.has(call.call_id));
}

/**
 * Derives the executable recovery plan. Missing recovery is not replaceable by
 * snapshot.history; unknown leaves, broken parent links and cyclic branches are
 * rejected by activeRecoveryBranch. Only the active branch participates. A
 * checkpoint that is not usable is rejected (old checkpoints never get
 * re-applied or rolled forward speculatively).
 */
export function planRecovery(snapshot: Snapshot): RecoveryPlan {
  const recovery = requireRecovery(snapshot);
  const branch = activeRecoveryBranch(recovery);
  const injected = validateInjectedMarkers(recovery, branch);
  const pendingToolCalls = pendingCallsOnBranch(branch);
  let checkpoint: RecoveryCheckpoint | null = null;
  if (recovery.checkpoint) {
    if (!checkpointUsable(recovery)) {
      throw new RecoveryError("stale_checkpoint", "recovery.checkpoint is not usable for the active branch");
    }
    checkpoint = recovery.checkpoint;
  }

  const restored = branch.filter((entry) => {
    if (entry.role !== "user" && entry.role !== "injected") return true;
    return entry.message_id === undefined || injected.has(entry.message_id);
  });

  const currentRunInputs = restored.filter((entry) => entry.role === "user" && entry.run_id === snapshot.run_id);
  let alreadyInjectedInput = false;
  for (const entry of currentRunInputs) {
    const text = recoveryText(entry.content);
    if (text !== snapshot.input.text) {
      throw new RecoveryError(
        "input_conflict",
        `recovery entry ${entry.id} for this run does not match snapshot.input.text`,
      );
    }
    alreadyInjectedInput = true;
  }

  return { branch, restored, pendingToolCalls, alreadyInjectedInput, checkpoint };
}

function messageTimestamp(index: number): number {
  return BASE_TIMESTAMP_MS + index * 1000;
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

/** Number of assistant turns already on the active branch (next model step index). */
export function assistantTurnsOnBranch(plan: RecoveryPlan): number {
  return plan.restored.reduce((count, entry) => count + (entry.role === "assistant" ? 1 : 0), 0);
}
