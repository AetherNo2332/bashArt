// Frozen runner contracts (types only). The lease-bound lifecycle and the Pi
// session entry now live in worker/run.ts, worker/pi-session.ts and
// worker/pi-recovery.ts. The R07 model port, R09 tool port and post-turn
// confirmed compaction are wired; overflow-triggered automatic compaction and
// richer provider features remain separate pending work.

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

/**
 * Entry call graph now wired by server.ts:
 *
 *   server.main
 *     -> readWorkerConfig(env)                  [worker/config.ts]
 *     -> AgentBridge per scheduling slot        [bridge.ts]
 *     -> runLeaseSessions                       [worker/session.ts]
 *          -> claim -> Claim
 *          -> executeClaimedRun                 [worker/run.ts]
 *               -> LeaseKeeper.start()          [worker/lease.ts]
 *               -> bridge.snapshot(lease)       [snapshot.result]
 *               -> PiRunSession.execute         [worker/pi-session.ts]
 *                    -> planRecovery            [worker/pi-recovery.ts]
 *                    -> createAgentSession(...) [Pi SDK, once per run]
 *                    -> session.prompt(...)     [Pi SDK loop]
 *                    -> model-step.request      [worker/model.ts: canonical content, events/retries]
 *                    -> events.request          [worker/events.ts: confirmed outbox]
 *                    -> compaction.request      [worker/checkpoint.ts: confirmed checkpoint]
 *                    -> tool-batch.request      [worker/tools.ts: frozen tools, ordered calls]
 *                    -> tool-advance.request    [worker/tools.ts: approvals/results/receipts]
 *               -> bridge.terminal(...) / bridge.cancel(...)
 *               -> session.dispose() + workspace cleanup
 *
 * Tool batches are driven by Pi's sequential tool definitions and pause
 * without a terminal write while approval is pending. Native compaction is
 * driven post-turn with Go confirmation; overflow-triggered automatic
 * compaction is not enabled.
 */
