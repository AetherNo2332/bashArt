// Pi-native compaction result → internal Pi candidate → neutral agentloop
// CompactionCandidate. Pi entry ids stay in this module; the neutral shape
// carries only replaces_through_index and reason/summary/token counts.

import type { CompactionCandidate } from "../contract/generated.js";
import { compactionIdFor, type CheckpointCandidate } from "../host/checkpoint.js";
import { RunFailure } from "../../worker/run-error.js";

export function candidateFromPiCompaction(input: {
  runId: string;
  summary: string;
  firstKeptEntryId: string;
  tokensBefore: number;
  tokensAfter?: number;
  branchEntryIds: readonly string[];
  /**
   * Raw Pi branch entries with type metadata. Non-message entries (such as
   * `model_change`, `thinking_level_change`, or `compaction`) are not part of
   * the host recovery ledger and must not shift `replacesThroughIndex`.
   */
  branchEntries?: ReadonlyArray<{ id: string; type: string }>;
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
  const rawEntries = input.branchEntries ?? input.branchEntryIds.map((id) => ({ id, type: "message" }));
  if (rawEntries.length === 0) {
    throw new RunFailure("invalid_frame", "Pi compaction has no branch entries to replace");
  }
  const firstKeptIndex = rawEntries.findIndex((entry) => entry.id === input.firstKeptEntryId);
  if (firstKeptIndex < 0) {
    throw new RunFailure("invalid_frame", "Pi compaction firstKeptEntryId is not on the active branch");
  }
  const replacedMessages = input.branchEntries
    ? rawEntries.slice(0, firstKeptIndex).filter((entry) => entry.type === "message")
    : rawEntries.slice(0, firstKeptIndex > 0 ? firstKeptIndex : 1);
  if (replacedMessages.length === 0) {
    throw new RunFailure("invalid_frame", "Pi compaction replaced no message entries");
  }
  const lastReplacedIndex = replacedMessages.length - 1;
  const throughEntryId = replacedMessages[lastReplacedIndex]?.id;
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

/** Drops Pi-only ids before crossing the host/provider contract boundary. */
export function neutralCompactionCandidate(candidate: CheckpointCandidate): CompactionCandidate {
  return {
    reason: candidate.reason,
    summary: candidate.summary,
    replaces_through_index: candidate.replacesThroughIndex,
    tokens_before: candidate.tokensBefore,
    tokens_after: candidate.tokensAfter,
  };
}
