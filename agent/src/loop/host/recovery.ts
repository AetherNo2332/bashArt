// T16/T17 recovery projection over the server-confirmed snapshot.recovery.
// snapshot.history is a display projection only and must NEVER be used to
// rebuild a session: a missing recovery ledger stops an executable run.

import type { Recovery, RecoveryContentPart, RecoveryEntry, RecoveryToolCall, Snapshot } from "../../frames.js";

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
