// T16–T21 runner contracts (types only). The production Pi session runner is
// intentionally NOT wired yet: A (Task lease/billing) is missing, so this file
// freezes the surfaces the eventual runner.ts, worker/model.ts and
// worker/tools.ts implement and lets the independent test skeletons compile.

import type {
  BridgeEvent,
  CompactionResult,
  EventsResult,
  Lease,
  ModelRequest,
  ModelStepResult,
  RenewResult,
  Snapshot,
  TerminalResult,
  ToolAdvanceResult,
  ToolBatchResult,
  ToolCall,
  Usage,
} from "../frames.js";

/** The narrow bridge surface the runner relies on (AgentBridge satisfies it). */
export interface RunnerBridge {
  renew(lease: Lease, signal?: AbortSignal): Promise<RenewResult>;
  snapshot(lease: Lease, signal?: AbortSignal): Promise<Snapshot>;
  modelStep(
    lease: Lease,
    stepId: string,
    stepIndex: number,
    request: ModelRequest,
    signal?: AbortSignal,
  ): Promise<ModelStepResult>;
  toolBatch(
    lease: Lease,
    batchId: string,
    stepId: string,
    calls: ToolCall[],
    signal?: AbortSignal,
  ): Promise<ToolBatchResult>;
  toolAdvance(lease: Lease, batchId: string, afterIndex: number, signal?: AbortSignal): Promise<ToolAdvanceResult>;
  compaction(
    lease: Lease,
    compactionId: string,
    reason: "budget" | "overflow" | "manual",
    checkpoint: { summary: string; replaces_through_index: number; tokens_before: number; tokens_after: number },
    signal?: AbortSignal,
  ): Promise<CompactionResult>;
  events(lease: Lease, events: BridgeEvent[], signal?: AbortSignal): Promise<EventsResult>;
  terminal(
    lease: Lease,
    input: {
      status: "succeeded" | "failed" | "canceled";
      final_text?: string;
      error?: { code: string; message: string; retryable?: boolean };
      usage?: Usage;
    },
    signal?: AbortSignal,
  ): Promise<TerminalResult>;
}

/**
 * T16 session recovery contract. `snapshot.history` from the wire currently
 * carries only role/content; a future protocol revision must add the tool
 * pairing fields before real Pi session entries can be rebuilt losslessly.
 */
export interface RecoveryInput {
  snapshot: Snapshot;
  /** Definition binding the session was created with; never silently rebound. */
  frozenDefinitionId: string;
  frozenDefinitionVersion: number;
}

export interface EffectiveBranchEntry {
  runId: string;
  entry: Record<string, unknown>;
}

/** T17 execution surface: one leased run -> at most one Pi session loop. */
export interface PiSessionExecutor {
  /** Runs the leased session to a terminal outcome; never opens a second loop. */
  execute(snapshot: Snapshot, signal: AbortSignal): Promise<RunOutcome>;
  /** Stops local work; the lease layer owns the abort reason/classification. */
  stop(): Promise<void>;
}

export type RunOutcome =
  | { status: "succeeded"; finalText: string }
  | { status: "failed"; error: { code: string; message: string } }
  | { status: "canceled" };

/** T18: one model step is submitted exactly once per step_id. */
export interface ModelStepGate {
  readonly stepId: string;
  readonly stepIndex: number;
}

/** T20: checkpoint proposed for server confirmation; never applied locally first. */
export interface CheckpointCandidate {
  compactionId: string;
  reason: "budget" | "overflow" | "manual";
  summary: string;
  replacesThroughIndex: number;
  tokensBefore: number;
  tokensAfter: number;
}

/** T21 entry call graph (to be wired after T15/T19 are real):
 *
 *   server.main
 *     -> readWorkerConfig(env)                  [worker/config.ts]
 *     -> AgentBridge per slot                    [bridge.ts]
 *     -> runLeaseSessions                        [worker/session.ts]
 *          -> claim -> lease (Claim)
 *          -> runLease(bridge, claim, signal)    [runner entry, NOT YET WRITTEN]
 *               -> LeaseKeeper.start()           [worker/lease.ts]
 *               -> bridge.snapshot(lease)        [snapshot.result]
 *               -> PiSessionExecutor.execute     [T16/T17, NOT YET WRITTEN]
 *                    -> createAgentSession(...)  [Pi SDK, T17]
 *                    -> session.prompt(...)      [Pi SDK loop]
 *                    -> model-step.request       [T18, worker/model.ts]
 *                    -> tool-batch/advance       [T19, blocked on T11]
 *                    -> compaction.request       [T20]
 *                    -> events.request
 *               -> bridge.terminal(status)       [terminal.report]
 *
 * Server claiming stays disabled until T15 (real lease) and T19 (approval +
 * receipt) are real; no production entry point exists in this skeleton.
 */
export const ENTRY_GRAPH_PENDING = "T21-not-wired";
