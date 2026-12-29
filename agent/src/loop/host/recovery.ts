// T16/T17 recovery projection over the server-confirmed snapshot.recovery.
// snapshot.history is a display projection only and must NEVER be used to
// rebuild a session: a missing recovery ledger stops an executable run.

import type {
  Recovery,
  RecoveryCheckpoint,
  RecoveryContentPart,
  RecoveryEntry,
  RecoveryToolCall,
  Snapshot,
} from "../../frames.js";
import { serializeRecoveryContent } from "./content.js";

export class RecoveryError extends Error {
  readonly code: string;
  constructor(code: string, message: string) {
    super(message);
    this.name = "RecoveryError";
    this.code = code;
  }
}

/**
 * Plain-text projection (text parts only, joined in order). Shared by the
 * agentcore snapshot builder and the loop recovery planner so both compare
 * frozen input text through the same rule.
 */
export function recoveryText(content: readonly RecoveryContentPart[]): string {
  const texts: string[] = [];
  for (const part of content) {
    if (part.type === "text" && part.text !== "") texts.push(part.text);
  }
  return texts.join("\n");
}

/** Ordered canonical content for neutral transcript projection / serialization. */
export function recoveryContent(content: readonly RecoveryEntry["content"][number][]): string {
  return serializeRecoveryContent(content);
}

/**
 * Returns the single recovery source of an executable snapshot, or throws.
 * No recovery ledger (or an unsupported format) is a stop, not a fallback to
 * snapshot.history.
 */
export function requireRecovery(snapshot: Snapshot): Recovery {
  const recovery = snapshot.recovery;
  if (!recovery) {
    throw new RecoveryError("missing_recovery", "executable snapshot requires the recovery ledger; history is display-only");
  }
  if (recovery.format !== "agent-recovery/v1") {
    throw new RecoveryError("unsupported_recovery_format", `unsupported recovery format ${String((recovery as { format: unknown }).format)}`);
  }
  return recovery;
}

/**
 * Active branch = leaf -> parent -> ... -> root, returned root-first. Sibling
 * branches stay persisted in entries but never participate in recovery. A
 * null leaf is the explicit empty branch; a missing parent/leaf or a cycle is
 * a broken link and stops the run.
 */
export function activeRecoveryBranch(recovery: Recovery): RecoveryEntry[] {
  if (recovery.leaf_id === null) return [];
  const byId = new Map<string, RecoveryEntry>();
  for (const entry of recovery.entries) byId.set(entry.id, entry);
  if (!byId.has(recovery.leaf_id)) {
    throw new RecoveryError("broken_link", `leaf_id ${recovery.leaf_id} is not an entry`);
  }
  const seen = new Set<string>();
  const reversed: RecoveryEntry[] = [];
  let current: RecoveryEntry | undefined = byId.get(recovery.leaf_id);
  while (current) {
    if (seen.has(current.id)) throw new RecoveryError("broken_link", `recovery parent cycle at ${current.id}`);
    seen.add(current.id);
    reversed.push(current);
    if (current.parent_id === null) break;
    const parent = byId.get(current.parent_id);
    if (!parent) throw new RecoveryError("broken_link", `parent_id ${current.parent_id} does not exist`);
    current = parent;
  }
  return reversed.reverse();
}

/**
 * Assistant tool calls on the active branch that have no matching tool result
 * yet. Calls that already produced a tool result (and receipt) are never
 * returned, so recovery never re-executes a completed call. Order is the
 * branch/declaration order.
 */
export function pendingToolCalls(recovery: Recovery): RecoveryToolCall[] {
  const branch = activeRecoveryBranch(recovery);
  const completed = new Set<string>();
  const calls: RecoveryToolCall[] = [];
  for (const entry of branch) {
    if (entry.role === "assistant" && entry.tool_calls) {
      for (const call of entry.tool_calls) calls.push(call);
    }
    if (entry.role === "tool" && entry.tool_call_id) completed.add(entry.tool_call_id);
  }
  return calls.filter((call) => !completed.has(call.call_id));
}

/**
 * A checkpoint is usable only when its through entry is on the active branch
 * and its confirmed_seq is not ahead of the server-confirmed position. Stale
 * checkpoints are rejected (the caller must stop); they are never silently
 * ignored and replayed.
 */
export function checkpointUsable(recovery: Recovery): boolean {
  const checkpoint = recovery.checkpoint;
  if (!checkpoint) return false;
  if (checkpoint.confirmed_seq > recovery.confirmed_seq) return false;
  return activeRecoveryBranch(recovery).some((entry) => entry.id === checkpoint.through_entry_id);
}

/** Message ids already injected into the model context. */
export function injectedMessageIds(recovery: Recovery): Set<string> {
  return new Set(recovery.injected_message_ids);
}

export interface RecoveryPlan {
  /** Every entry on the leaf -> root chain, root first (siblings excluded). */
  branch: RecoveryEntry[];
  /** Entries that may enter context: tool pairs plus messages marked injected. */
  restored: RecoveryEntry[];
  /** Calls on the active branch without a matching tool result, in branch order. */
  pendingToolCalls: RecoveryToolCall[];
  /** Whether snapshot.input was already confirmed as injected for this run. */
  alreadyInjectedInput: boolean;
  /** Server-confirmed usable checkpoint; context before it is replaced by its summary. */
  checkpoint: RecoveryCheckpoint | null;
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
 * checkpoint that is not usable is rejected.
 */
export function planRecovery(snapshot: Snapshot): RecoveryPlan {
  const recovery = requireRecovery(snapshot);
  const branch = activeRecoveryBranch(recovery);
  const injected = validateInjectedMarkers(recovery, branch);
  const pending = pendingCallsOnBranch(branch);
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

  return { branch, restored, pendingToolCalls: pending, alreadyInjectedInput, checkpoint };
}

/** Number of assistant turns already on the active branch (next model step index). */
export function assistantTurnsOnBranch(plan: RecoveryPlan): number {
  return plan.restored.reduce((count, entry) => count + (entry.role === "assistant" ? 1 : 0), 0);
}
