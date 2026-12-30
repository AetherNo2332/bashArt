/**
 * Public value types of the Node Agent store. All timestamps are fixed-width
 * UTC RFC3339 strings (`YYYY-MM-DDTHH:mm:ss.SSS000000Z`) so lexicographic and
 * chronological order agree across rows written by the old Go store and by
 * this store. Records are plain JSON-serialisable values.
 */

export type Dialect = 'sqlite' | 'postgres';

export type RunStatus = 'queued' | 'running' | 'succeeded' | 'failed' | 'canceled';
export type TerminalRunStatus = 'succeeded' | 'failed' | 'canceled';
export const TERMINAL_RUN_STATUSES: readonly TerminalRunStatus[] = ['succeeded', 'failed', 'canceled'];
export function isTerminalRunStatus(status: string): status is TerminalRunStatus {
  return status === 'succeeded' || status === 'failed' || status === 'canceled';
}

/** Node-local control-lease lifecycle stored on the run row. */
export type ControlState = 'none' | 'active' | 'sealed' | 'released' | 'abandoned';
/** Durable outcome of the Go control-Task release (E2). */
export type ControlReleaseState = '' | 'pending' | 'released' | 'abandoned';

export type ApprovalStatus = 'pending' | 'approved' | 'denied' | 'expired';
export type ReceiptStatus = 'intent' | 'succeeded' | 'failed';

/**
 * Trusted active-owner gate. Any false return or thrown error refuses a
 * work-creating / work-claiming operation (`owner_inactive`), with nothing
 * written. Cleanup deliberately never consults this gate.
 */
export type OwnerGate = (ownerUserId: string) => Promise<boolean> | boolean;

/**
 * Task-domain occupancy gate used by session cleanup (E3). Reports whether a
 * non-terminal Task (control lease or model-step) is still bound to the run.
 * Any thrown error means "unknown": cleanup keeps the durable evidence.
 */
export type RunOccupancy = (ownerUserId: string, runId: string) => Promise<boolean> | boolean;

// ---------------------------------------------------------------------------
// Sessions, queues, messages, first-send idempotency
// ---------------------------------------------------------------------------

export interface Session {
  id: string;
  ownerUserId: string;
  scopeType: string;
  scopeId: string;
  definitionId: string;
  definitionVersion: number;
  title: string;
  status: string;
  createdAt: string;
  updatedAt: string;
  archivedAt: string | null;
  deletedAt: string | null;
}

export interface Queue {
  sessionId: string;
  ownerUserId: string;
  paused: boolean;
  revision: number;
  activeRunId: string;
  updatedAt: string;
}

export interface Message {
  id: string;
  sessionId: string;
  ownerUserId: string;
  text: string;
  selectionsJson: string;
  modelId: string;
  reasoningLevel: string;
  skillIdsJson: string;
  /** Send-time frozen skill version pins (`skillId -> versionId` JSON object). */
  skillVersionsJson: string;
  budgetMicrocredits: number;
  status: string;
  mode: string;
  revision: number;
  promoted: boolean;
  createdAt: string;
  updatedAt: string;
  claimedAt: string | null;
  completedAt: string | null;
  withdrawnAt: string | null;
}

export interface SendInput {
  ownerUserId: string;
  idempotencyKey: string;
  /** Digest of the immutable request body; same key + different digest is rejected. */
  fingerprint: string;
  text: string;
  /** Empty/omitted: atomic first send creates the session + queue. */
  sessionId?: string;
  scopeType?: string;
  scopeId?: string;
  definitionId?: string;
  definitionVersion?: number;
  title?: string;
  selectionsJson?: string;
  modelId?: string;
  reasoningLevel?: string;
  skillIdsJson?: string;
  skillVersionsJson?: string;
  budgetMicrocredits?: number;
  mode?: string;
  /** Optional per-session queued+claimed message cap enforced inside the send transaction. */
  maxQueuePerSession?: number;
  /** Optional per-user queued+claimed message cap across sessions enforced inside the send transaction. */
  maxQueuePerUser?: number;
  /**
   * Per-call trusted owner answer. When omitted the injected `OwnerGate` is
   * consulted. `false` refuses new sends but a committed replay still returns
   * the original result.
   */
  ownerActive?: boolean;
}

export interface SendOutput {
  sessionId: string;
  messageId: string;
  revision: number;
  replayed: boolean;
}

export interface DispatchableMessage {
  ownerUserId: string;
  sessionId: string;
  messageId: string;
  queueRevision: number;
  messageRevision: number;
  promoted: boolean;
}

export interface CreateSessionInput {
  id?: string;
  ownerUserId: string;
  scopeType: string;
  scopeId: string;
  definitionId: string;
  definitionVersion: number;
  title?: string;
  status?: string;
  createdAt?: string;
  updatedAt?: string;
  ownerActive?: boolean;
}

export interface UpdateQueueInput {
  ownerUserId: string;
  sessionId: string;
  expectedRevision: number;
  paused?: boolean;
  promoteMessageId?: string;
  ownerActive?: boolean;
}

export interface EditQueuedMessageInput {
  ownerUserId: string;
  sessionId: string;
  messageId: string;
  expectedRevision: number;
  /** Editable fields of a queued message; at least one must be supplied. */
  text?: string;
  selectionsJson?: string;
  modelId?: string;
  skillIdsJson?: string;
  budgetMicrocredits?: number;
  mode?: string;
}

// ---------------------------------------------------------------------------
// Runs, control leases, events, snapshots, checkpoints
// ---------------------------------------------------------------------------

export interface RunControl {
  taskId: string;
  leaseId: string;
  workerId: string;
  /** Task epoch (fence), non-reusable per control claim. */
  fence: number;
  /** Node-local monotonic write generation for this run (starts at 1). */
  epoch: number;
  leaseExpiresAt: string | null;
  /** `leaseExpiresAt - leaseSkewMs`; the only deadline local writes are checked against. */
  writeExpiresAt: string | null;
  state: ControlState;
  sealedAt: string | null;
  renewedAt: string | null;
  releaseState: ControlReleaseState;
  releaseAttempt: number;
  releaseError: string;
  releaseStatus: string;
  releaseReason: string;
  releaseLastAttemptAt: string | null;
  releaseNextAttemptAt: string | null;
  releaseAt: string | null;
  cancelRequested: boolean;
  cancelReason: string;
  cancelRequestedAt: string | null;
}

export interface Run {
  id: string;
  sessionId: string;
  ownerUserId: string;
  scopeType: string;
  scopeId: string;
  messageId: string;
  status: RunStatus;
  model: string;
  skillIdsJson: string;
  /** Send-time frozen skill version pins copied from the message; never re-resolved. */
  skillVersionsJson: string;
  budgetMicrocredits: number;
  definitionId: string;
  definitionVersion: number;
  latestSeq: number;
  eventCount: number;
  confirmedSeq: number;
  cleanupPending: boolean;
  errorCode: string;
  errorMessage: string;
  errorRetryable: boolean;
  createdAt: string;
  updatedAt: string;
  startedAt: string | null;
  completedAt: string | null;
  control: RunControl;
}

export interface CreateRunInput {
  id?: string;
  ownerUserId: string;
  sessionId: string;
  scopeType: string;
  scopeId: string;
  messageId?: string;
  status?: RunStatus;
  model?: string;
  skillIdsJson?: string;
  skillVersionsJson?: string;
  budgetMicrocredits?: number;
  definitionId: string;
  definitionVersion: number;
  createdAt?: string;
  updatedAt?: string;
  /** Optional initial frozen snapshot, inserted atomically with the run. */
  snapshotJson?: string;
  ownerActive?: boolean;
}

export interface StartRunForMessageInput {
  ownerUserId: string;
  sessionId: string;
  messageId: string;
  runId?: string;
  model?: string;
  skillIdsJson?: string;
  skillVersionsJson?: string;
  budgetMicrocredits?: number;
  snapshotJson?: string;
  ownerActive?: boolean;
}

export interface RunEvent {
  seq: number;
  runId: string;
  kind: string;
  payloadJson: string;
  /** Non-null only for worker events that carry an idempotency key. */
  eventId: string | null;
  createdAt: string;
}

/**
 * One validated worker event from the events batch. `eventId` is the
 * idempotency key: an already-seen id with identical content is confirmed
 * again without a new row; reusing it with different content is
 * `duplicate_event`.
 */
export interface WorkerEvent {
  eventId: string;
  kind: string;
  text?: string;
  callId?: string;
  name?: string;
  status?: string;
}

export interface AppendWorkerEventsResult {
  accepted: number;
  latestSeq: number;
}

export interface TerminalUsage {
  inputTokens: number;
  outputTokens: number;
  cachedTokens?: number;
  cacheWriteTokens?: number;
}

export interface TerminalUsageBucket {
  steps: number;
  inputTokens: number;
  outputTokens: number;
  cachedTokens?: number;
  cacheWriteTokens?: number;
  /** Input of steps that reported `cached_tokens`; zero means no valid cache denominator. */
  cacheCountableInputTokens: number;
}

export interface TerminalUsageBreakdown {
  chat: TerminalUsageBucket;
  compaction: TerminalUsageBucket;
}

export interface TerminalInput {
  /** Apply only while the original automatic title is still present. */
  suggestedTitle?: { title: string; firstText: string };
  status: TerminalRunStatus;
  finalText?: string;
  errorCode?: string;
  errorMessage?: string;
  errorRetryable?: boolean;
  usage?: TerminalUsage;
  /** Last completed model step's provider usage (not a run sum); drives context occupancy. */
  lastUsage?: TerminalUsage;
  /** Last completed conversation (non-compaction) model call's usage. */
  lastChatUsage?: TerminalUsage;
  /** Completed model calls and usage split by purpose (chat / compaction). */
  usageBreakdown?: TerminalUsageBreakdown;
  /** Optional reason recorded for the control-Task release (defaults to errorMessage/status). */
  reason?: string;
}

export interface TerminalResult {
  /** True when the same terminal status was already recorded (idempotent replay, no mutation). */
  duplicate: boolean;
  run: Run;
  /** True when a control-Task release is now pending for maintenance. */
  releasePending: boolean;
}

export interface CancelResult {
  status: RunStatus;
  duplicate: boolean;
  run: Run;
}

export interface CheckpointInput {
  compactionId: string;
  summary: string;
  replacesThroughIndex: number;
  tokensBefore: number;
  tokensAfter: number;
}

export interface RunCheckpoint {
  runId: string;
  checkpointId: string;
  summary: string;
  throughEntryId: string;
  confirmedSeq: number;
  createdAt: string;
  updatedAt: string;
}

export interface SaveCheckpointResult {
  status: 'accepted' | 'stale';
  checkpointId: string;
}

// ---------------------------------------------------------------------------
// Control-lease registration / guards / release maintenance (B02 §6)
// ---------------------------------------------------------------------------

/**
 * Proof of a live Node write generation. Every worker-generation write checks
 * `run.control.state === 'active'`, holder identity (`workerId`, `fence`,
 * `epoch` and, when supplied, `taskId`/`leaseId`) and `now < writeExpiresAt`
 * inside the same transaction that locks the run row. A stale/expired guard
 * fails with `lease_lost` and zero mutation.
 */
export interface LeaseGuard {
  workerId: string;
  fence: number;
  epoch: number;
  taskId?: string;
  leaseId?: string;
}

export interface RegisterControlClaimInput {
  ownerUserId: string;
  runId: string;
  taskId: string;
  leaseId: string;
  fence: number;
  workerId: string;
  /** Task lease expiry returned by Go control/claim or control/renew (RFC3339 or Date). */
  expiresAt: string | Date;
  ownerActive?: boolean;
  now?: Date;
}

export interface LeaseRegistration {
  ownerUserId: string;
  runId: string;
  taskId: string;
  leaseId: string;
  workerId: string;
  fence: number;
  epoch: number;
  leaseExpiresAt: string;
  writeExpiresAt: string;
}

export interface RenewControlClaimInput {
  ownerUserId: string;
  runId: string;
  workerId: string;
  fence: number;
  epoch: number;
  taskId?: string;
  leaseId?: string;
  /** New Task lease expiry returned by Go control/renew. */
  expiresAt: string | Date;
  ownerActive?: boolean;
  now?: Date;
}

export interface SealControlClaimInput {
  ownerUserId: string;
  runId: string;
  workerId: string;
  fence: number;
  epoch: number;
  taskId?: string;
  leaseId?: string;
  now?: Date;
}

export interface ControlReleaseAttemptInput {
  ownerUserId: string;
  runId: string;
  taskId: string;
  leaseId?: string;
  workerId: string;
  fence: number;
  status: TerminalRunStatus;
  reason: string;
  /** True when Go control/release returned converged (including already). */
  converged: boolean;
  already?: boolean;
  /** Classified failure cause when `converged` is false. */
  errorCode?: string;
  now?: Date;
}

export interface PendingControlRelease {
  ownerUserId: string;
  runId: string;
  taskId: string;
  leaseId: string;
  workerId: string;
  fence: number;
  epoch: number;
  status: TerminalRunStatus;
  reason: string;
  attempt: number;
  nextAttemptAt: string | null;
  lastError: string;
}

/** The release port B08 supplies to `maintenance.runMaintenance`. */
export interface ControlReleasePort {
  release(input: {
    ownerUserId: string;
    runId: string;
    scope: { type: string; id: string };
    taskId: string;
    leaseId: string;
    workerId: string;
    fence: number;
    status: TerminalRunStatus;
    reason: string;
  }): Promise<{ converged: boolean; already?: boolean }>;
}

// ---------------------------------------------------------------------------
// Approvals
// ---------------------------------------------------------------------------

export interface Approval {
  id: string;
  ownerUserId: string;
  runId: string;
  operationId: string;
  targetKind: string;
  targetId: string;
  definitionId: string;
  definitionVersion: number;
  toolName: string;
  toolVersion: number;
  callDigest: string;
  bindingDigest: string;
  summary: string;
  status: ApprovalStatus;
  requestedAt: string;
  expiresAt: string;
  decidedAt: string | null;
  decidedBy: string;
  updatedAt: string;
  /**
   * Opaque Go approval credential. INTERNAL ONLY: never serialize this record
   * to a client. Use `toApprovalView` / `getApprovalView` for API projections.
   */
  credential: string;
  credentialExpiresAt: string | null;
  credentialUpdatedAt: string | null;
  consumedAt: string | null;
}

/** Safe panel projection: no credential material. */
export interface ApprovalView {
  id: string;
  ownerUserId: string;
  runId: string;
  operationId: string;
  targetKind: string;
  targetId: string;
  definitionId: string;
  definitionVersion: number;
  toolName: string;
  toolVersion: number;
  callDigest: string;
  bindingDigest: string;
  summary: string;
  status: ApprovalStatus;
  requestedAt: string;
  expiresAt: string;
  decidedAt: string | null;
  decidedBy: string;
  updatedAt: string;
  hasCredential: boolean;
  consumedAt: string | null;
}

export interface CreateApprovalInput {
  id: string;
  ownerUserId: string;
  runId: string;
  operationId: string;
  targetKind: string;
  targetId: string;
  definitionId: string;
  definitionVersion: number;
  toolName: string;
  toolVersion: number;
  callDigest: string;
  bindingDigest: string;
  summary?: string;
  expiresAt: string | Date;
  requestedAt?: string | Date;
}

export interface DecideApprovalInput {
  ownerUserId: string;
  approvalId: string;
  decision: 'approve' | 'deny';
  idempotencyKey: string;
  /**
   * Go-signed approval credential attached by the gateway for `approve`.
   * Opaque; stored only in the internal column. On `deny` the old credential
   * is cleared.
   */
  credential?: string;
  credentialExpiresAt?: string | Date | null;
  /** Live write generation of the run. Obtain via `leases.currentGuard`. */
  guard: LeaseGuard;
  now?: Date;
}

export interface DecideApprovalResult {
  approval: ApprovalView;
  replayed: boolean;
}

export interface CheckApprovalResult {
  approval: ApprovalView;
  /** Opaque credential to forward to Go tools/invoke. Never log or return to a client. */
  credential: string;
  alreadyConsumed: boolean;
}

// ---------------------------------------------------------------------------
// Receipts
// ---------------------------------------------------------------------------

export interface Receipt {
  operationKey: string;
  ownerUserId: string;
  runId: string;
  callId: string;
  toolName: string;
  toolVersion: number;
  requestDigest: string;
  status: ReceiptStatus;
  intentJson: string;
  resultJson: string;
  createdAt: string;
  updatedAt: string;
}

export interface BeginReceiptInput {
  operationKey: string;
  ownerUserId: string;
  runId: string;
  callId: string;
  toolName: string;
  toolVersion: number;
  requestDigest: string;
  intentJson?: string;
}

export interface BeginReceiptResult {
  receipt: Receipt;
  created: boolean;
}

// ---------------------------------------------------------------------------
// Memory
// ---------------------------------------------------------------------------

export interface Memory {
  ownerUserId: string;
  scopeType: string;
  scopeId: string;
  namespace: string;
  key: string;
  content: string;
  version: number;
  expiresAt: string | null;
  createdAt: string;
  updatedAt: string;
}

export interface PutMemoryInput {
  ownerUserId: string;
  scopeType: string;
  scopeId: string;
  namespace?: string;
  key: string;
  content: string;
  expiresAt?: string | Date | null;
  /** Optimistic CAS: 0/undefined = create only when absent; >0 = must equal current version. */
  expectedVersion?: number;
}

export interface ListMemoriesInput {
  ownerUserId: string;
  scopeType: string;
  scopeId: string;
  namespace?: string;
  /** Include rows whose `expires_at` is at or before now. Default false. */
  includeExpired?: boolean;
  /** Optional exact key prefix filter. */
  keyPrefix?: string;
  limit?: number;
  /** Opaque cursor from the previous page. */
  cursor?: string;
  now?: Date;
}

export interface MemoryPage {
  items: Memory[];
  nextCursor: string;
}

// ---------------------------------------------------------------------------
// Per-session delegation (opaque; internal only)
// ---------------------------------------------------------------------------

export interface SessionDelegation {
  sessionId: string;
  ownerUserId: string;
  /** Opaque signed delegation token. Never log, never return to a client. */
  delegation: string;
  issuedAt: string;
  expiresAt: string;
  updatedAt: string;
}

export interface SaveSessionDelegationInput {
  sessionId: string;
  ownerUserId: string;
  delegation: string;
  issuedAt?: string | Date;
  expiresAt: string | Date;
  now?: Date;
}

// ---------------------------------------------------------------------------
// Maintenance
// ---------------------------------------------------------------------------

export interface MaintenanceReport {
  cleanedSessions: number;
  pendingReleasesConverged: number;
  pendingReleasesFailed: number;
  pendingReleasesAbandoned: number;
  expiredApprovals: number;
  errors: string[];
}

export interface MaintenanceInput {
  limit?: number;
  /** Optional release port; without it pending release rows are left untouched for B08 to retry. */
  releaseControl?: ControlReleasePort;
  now?: Date;
}
