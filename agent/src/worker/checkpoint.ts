// Server-confirmed checkpoint gate. A local Pi compaction is only a candidate:
// it becomes the restored checkpoint after compaction.result(status=accepted)
// returns its checkpoint_id. Rejected or stale results keep the previously
// confirmed checkpoint (never move backwards); callers fail closed because the
// local Pi context has already been compacted and must not be treated as
// authoritative.

import { createHash } from "node:crypto";
import type { CompactionResult, Lease, RecoveryCheckpoint } from "../frames.js";
import { RunFailure } from "./run-error.js";

export interface CompactionBridge {
  compaction(
    lease: Lease,
    compactionId: string,
    reason: "budget" | "overflow" | "manual",
    checkpoint: { summary: string; replaces_through_index: number; tokens_before: number; tokens_after: number },
    signal?: AbortSignal,
  ): Promise<CompactionResult>;
}

export interface ConfirmedCheckpointState {
  id: string;
  summary: string;
  throughEntryId: string;
  confirmedSeq: number;
}

export interface CheckpointCandidate {
  compactionId: string;
  reason: "budget" | "overflow" | "manual";
  summary: string;
  replacesThroughIndex: number;
  tokensBefore: number;
  tokensAfter: number;
  /** Pi branch entry id that is the last replaced entry (0-based inclusive). */
  throughEntryId: string;
}

export function compactionIdFor(runId: string, discriminator: string): string {
  const digest = createHash("sha256")
    .update(`${runId}\u0000${discriminator}`)
    .digest("hex")
    .slice(0, 32);
  return `cmp_${digest}`;
}

/**
 * Builds a candidate from Pi's native compaction result. `replacesThroughIndex`
 * is a 0-based inclusive index into the Pi branch that existed before
 * compaction; protocol-level Go must agree on this index basis.
 */
export function candidateFromPiCompaction(input: {
  runId: string;
  summary: string;
  firstKeptEntryId: string;
  tokensBefore: number;
  tokensAfter?: number;
  branchEntryIds: readonly string[];
  reason?: "budget" | "overflow" | "manual";
}): CheckpointCandidate {
  if (input.summary.trim() === "") throw new RunFailure("invalid_value", "Pi compaction returned an empty summary");
  if (!Number.isSafeInteger(input.tokensBefore) || input.tokensBefore < 0) {
    throw new RunFailure("invalid_frame", "Pi compaction returned invalid tokensBefore");
  }
  const tokensAfter = input.tokensAfter ?? input.tokensBefore;
  if (!Number.isSafeInteger(tokensAfter) || tokensAfter < 0) {
    throw new RunFailure("invalid_frame", "Pi compaction returned invalid tokensAfter");
  }
  if (input.branchEntryIds.length === 0) {
    throw new RunFailure("invalid_frame", "Pi compaction has no branch entries to replace");
  }
  const firstKeptIndex = input.branchEntryIds.indexOf(input.firstKeptEntryId);
  if (firstKeptIndex < 0) {
    throw new RunFailure("invalid_frame", "Pi compaction firstKeptEntryId is not on the active branch");
  }
  const lastReplacedIndex = firstKeptIndex > 0 ? firstKeptIndex - 1 : 0;
  const throughEntryId = input.branchEntryIds[lastReplacedIndex];
  if (!throughEntryId) throw new RunFailure("invalid_frame", "Pi compaction has no replaced entry");
  return {
    compactionId: compactionIdFor(input.runId, `${input.firstKeptEntryId}\u0000${input.tokensBefore}`),
    reason: input.reason ?? "budget",
    summary: input.summary,
    replacesThroughIndex: lastReplacedIndex,
    tokensBefore: input.tokensBefore,
    tokensAfter,
    throughEntryId,
  };
}

export class CheckpointGate {
  private confirmed: ConfirmedCheckpointState | null;

  constructor(initial?: RecoveryCheckpoint | null) {
    this.confirmed = initial
      ? {
          id: initial.id,
          summary: initial.summary,
          throughEntryId: initial.through_entry_id,
          confirmedSeq: initial.confirmed_seq,
        }
      : null;
  }

  get current(): ConfirmedCheckpointState | null {
    return this.confirmed ? { ...this.confirmed } : null;
  }

  /**
   * Submits one candidate. Only an accepted result with a checkpoint id
   * advances the confirmed checkpoint; a lower confirmed sequence or a
   * rejected/stale answer never replaces the previous checkpoint.
   */
  async submit(
    bridge: CompactionBridge,
    lease: Lease,
    candidate: CheckpointCandidate,
    confirmedSeq: number,
    signal?: AbortSignal,
  ): Promise<CompactionResult> {
    if (candidate.summary.trim() === "") throw new RunFailure("invalid_value", "checkpoint summary must not be empty");
    if (!Number.isSafeInteger(candidate.replacesThroughIndex) || candidate.replacesThroughIndex < 0) {
      throw new RunFailure("invalid_value", "checkpoint replacesThroughIndex is invalid");
    }
    if (!Number.isSafeInteger(candidate.tokensBefore) || candidate.tokensBefore < 0) {
      throw new RunFailure("invalid_value", "checkpoint tokensBefore is invalid");
    }
    if (!Number.isSafeInteger(candidate.tokensAfter) || candidate.tokensAfter < 0) {
      throw new RunFailure("invalid_value", "checkpoint tokensAfter is invalid");
    }
    if (!Number.isSafeInteger(confirmedSeq) || confirmedSeq < 0) {
      throw new RunFailure("invalid_value", "checkpoint confirmed sequence is invalid");
    }
    if (this.confirmed && confirmedSeq < this.confirmed.confirmedSeq) {
      throw new RunFailure("stale_checkpoint", "checkpoint confirmed sequence would move backwards");
    }

    const result = await bridge.compaction(
      lease,
      candidate.compactionId,
      candidate.reason,
      {
        summary: candidate.summary,
        replaces_through_index: candidate.replacesThroughIndex,
        tokens_before: candidate.tokensBefore,
        tokens_after: candidate.tokensAfter,
      },
      signal,
    );
    if (result.compaction_id !== candidate.compactionId) {
      throw new RunFailure("invalid_frame", "compaction.result does not match the requested compaction_id");
    }
    if (result.status === "accepted") {
      if (!result.checkpoint_id || result.checkpoint_id.trim() === "") {
        throw new RunFailure("invalid_frame", "accepted compaction has no checkpoint_id");
      }
      this.confirmed = {
        id: result.checkpoint_id,
        summary: candidate.summary,
        throughEntryId: candidate.throughEntryId,
        confirmedSeq,
      };
      return result;
    }
    if (result.status === "stale") {
      throw new RunFailure("stale_checkpoint", "server declared the checkpoint stale; the previous checkpoint is retained");
    }
    if (result.status === "rejected") {
      throw new RunFailure("invalid_value", "server rejected the checkpoint; the previous checkpoint is retained");
    }
    throw new RunFailure("invalid_frame", "compaction.result has an unknown status");
  }
}
