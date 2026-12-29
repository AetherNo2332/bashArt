// Shared scheduler/runtime ports. B08 owns the Node-side control-plane
// lifecycle; B09/B10 inject the snapshot assembly (profile/context/recovery),
// optional Pi session factory and (optionally) a custom tool runtime.

import type { IncomingMessage, ServerResponse } from "node:http";
import type { ModelRequest, Snapshot } from "../frames.js";
import type { PlatformPort } from "../platform/index.js";
import type {
  AgentStore,
  LeaseGuard,
  Message,
  OwnerGate,
  Run,
  RunOccupancy,
  Session,
} from "../store/index.js";
import type { ExecuteClaimedRunOptions, RunSessionFactory } from "../worker/run.js";

/**
 * Input to the injected frozen-snapshot builder (B09/B10). The scheduler builds
 * the candidate run id and reads the session/message/delegation before claiming
 * anything; a builder failure leaves the message queued (never claimed) and a
 * missing builder fails startup closed.
 */
export interface SnapshotBuildRequest {
  runId: string;
  ownerUserId: string;
  sessionId: string;
  messageId: string;
  session: Session;
  message: Message;
  /** Current valid opaque per-session delegation (never log). */
  delegation: string;
  store: AgentStore;
  platform: PlatformPort;
}

export interface BuiltSnapshot {
  /** Parsed initial frozen snapshot; must match runId/sessionId/owner. */
  snapshot: Snapshot;
  /** Exact JSON persisted with `startRunForMessage`. */
  snapshotJson: string;
  /** Optional runtime-only system prompt; never included in `snapshot`/`snapshotJson`. */
  systemPrompt?: string;
}

export type BuildSnapshot = (input: SnapshotBuildRequest) => Promise<BuiltSnapshot>;

/**
 * Optional recovery enrichment (B10): given the frozen snapshot and the live
 * run, return a Snapshot whose `recovery` reflects the durable event log,
 * checkpoint and tool batches. Without it the stored snapshot is used as-is.
 */
export interface RecoverySnapshotRequest {
  run: Run;
  snapshot: Snapshot;
  guard: LeaseGuard;
  store: AgentStore;
  platform: PlatformPort;
}

export type RecoverySnapshotProvider = (input: RecoverySnapshotRequest) => Promise<Snapshot>;

/** One model step's context enrichment (B09/B10): static system prompt + Go context providers. */
export interface ModelStepEnrichmentInput {
  snapshot: Snapshot;
  stepId: string;
  stepIndex: number;
  request: ModelRequest;
  delegation: string;
  signal?: AbortSignal;
}

export type ModelStepEnricher = (input: ModelStepEnrichmentInput) => Promise<ModelRequest>;

/** Node private management handler (B07): gateway forwards `/agent/*` and internal approval reads unchanged. */
export type ManagementHandler = (req: IncomingMessage, res: ServerResponse) => void | Promise<void>;

/** B07's `createManagementHandler` returns `{ handle(req, res) }`; both shapes are accepted by the runtime. */
export type ManagementHandlerLike = ManagementHandler | { handle(req: IncomingMessage, res: ServerResponse): void | Promise<void> };

export type ExecuteRun = (options: ExecuteClaimedRunOptions) => Promise<void>;

export { type RunSessionFactory };
