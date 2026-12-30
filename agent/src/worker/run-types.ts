// One leased run -> at most one session loop. The outcome type stays the one
// already frozen by runner-contract.ts; this interface is what the lease-bound
// coordinator drives and disposes.

import type { RunOutcome } from "./runner-contract.js";
import type { Usage, UsageBreakdown } from "../frames.js";

export type { RunOutcome };

export interface RunSession {
  /** Runs the leased session to a terminal outcome; may be called only once. */
  execute(signal: AbortSignal): Promise<RunOutcome>;
  /** Stops local work and releases the temporary workspace/session resources. */
  dispose(): Promise<void>;
  /** Optional aggregate of model-step usage for terminal reporting. */
  usage?(): Usage | undefined;
  /** Optional usage of the last completed model step (context occupancy reading). */
  lastUsage?(): Usage | undefined;
  /** Optional usage of the most recent completed conversation (non-compaction) model call. */
  lastChatUsage?(): Usage | undefined;
  /** Optional completed model-call usage split by purpose (chat / compaction). */
  usageBreakdown?(): UsageBreakdown | undefined;
}
