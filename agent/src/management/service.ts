/**
 * Management facades over the Node Agent store (B02 §2/§4, B01 §2).
 *
 * These are the framework-free operations the private HTTP handler mounts,
 * including the Sessions List/Get/History/Rename read and rename surface.
 *
 * Semantics preserved from the retired Go surface:
 *  - send computes the same idempotency fingerprint and answers replays from
 *    the durable receipt before any session/owner gating; first send returns no
 *    run id; continuation pins the session's scope/definition;
 *  - the latest verified delegation for a session is persisted for restart
 *    continuation (opaque; never returned or logged);
 *  - queue edits/withdrawals/promotions use queue revision CAS;
 *  - owner cancel is the management terminal transition (no worker generation
 *    required) so a dead worker cannot make a run uncancellable;
 *  - a new approval decision uses the run's live write generation
 *    (`leases.currentGuard`); pure idempotent replays need no live generation.
 */
import { AgentStoreError, type AgentStore } from '../store/index.js';
import type { DelegationClaims } from '../auth/tokens.js';
import type {
  LeaseGuard,
  Run as StoreRun,
  RunEvent as StoreRunEvent,
  Session as StoreSession,
} from '../store/index.js';
import { sendFingerprint } from './fingerprint.js';
import {
  approvalBindingDTO,
  approvalViewDTO,
  cancelResultDTO,
  deleteResultDTO,
  messageDTO,
  queueDTO,
  runDTO,
  runPageDTO,
  sendResultDTO,
  sessionDTO,
  sessionPageDTO,
  type ApprovalBindingDTO,
  type ApprovalViewDTO,
  type CancelResultDTO,
  type DeleteResultDTO,
  type QueuedMessageDTO,
  type QueueDTO,
  type RunDTO,
  type RunPageDTO,
  type SendResultDTO,
  type SessionContextDTO,
  type SessionDTO,
  type SessionMessagePageDTO,
  type SessionPageDTO,
  type SessionTraceDTO,
} from './dto.js';
import { resolveManagementConfig, type ManagementConfig, type ResolvedManagementConfig } from './config.js';
import type { SessionEventsState, SessionEventsWakeHub } from './sse.js';
import {
  buildSessionContext,
  buildSessionTrace,
  buildSessionTranscript,
  pageTranscript,
} from './session-reads.js';
import { resolveSendWireDefaults } from '../agentcore/profile.js';
import { isAgentCoreError } from '../agentcore/errors.js';
import type { PlatformPort } from '../platform/index.js';

export interface SendManagementInput {
  ownerUserId: string;
  /** Raw verified delegation token; persisted for the session (never returned). */
  delegation: string;
  delegationClaims: Pick<DelegationClaims, 'iat' | 'exp'>;
  scope: { type: string; id: string };
  sessionId: string;
  idempotencyKey: string;
  text: string;
  selections: readonly { id: string; kind: string; ref: string }[];
  modelId: string;
  reasoningLevel?: string;
  skillIds: readonly string[];
  budgetMicrocredits: number;
  queueMode: string;
}

export interface UpdateQueueManagementInput {
  expectedRevision: number;
  paused?: boolean;
  promoteMessageId?: string;
}

export interface DecideApprovalManagementInput {
  ownerUserId: string;
  approvalId: string;
  decision: 'approve' | 'deny';
  idempotencyKey: string;
  /** Opaque Go-signed approval credential from the gateway header (approve only). */
  credential?: string;
}

export class ManagementService {
  readonly store: AgentStore;
  private readonly platform: PlatformPort | undefined;
  private readonly sessionEvents: SessionEventsWakeHub | undefined;
  private readonly defaultDefinitionId: string;
  private readonly defaultDefinitionVersion: number;

  constructor(
    store: AgentStore,
    config: ManagementConfig | ResolvedManagementConfig,
    platform?: PlatformPort,
    sessionEvents?: SessionEventsWakeHub,
  ) {
    if (!store || typeof store !== 'object') throw new Error('management service: store is required');
    this.store = store;
    this.platform = platform;
    this.sessionEvents = sessionEvents;
    // Resolve validation/defaults but retain only what the facades need: the
    // delegation key stays in the handler closure that verifies inbound tokens.
    const resolved = resolveManagementConfig(config as ManagementConfig);
    this.defaultDefinitionId = resolved.defaultDefinitionId;
    this.defaultDefinitionVersion = resolved.defaultDefinitionVersion;
  }

  /** Wake-hint for Session SSE readers; hints never fail a committed write. */
  private wakeSession(sessionId: string): void {
    if (sessionId.trim() === '' || !this.sessionEvents) return;
    try {
      this.sessionEvents.wake(sessionId);
    } catch {
      // Notifications are hints; readers always re-read the durable store.
    }
  }

  /** Resolve a run's session after a committed run/approval write and wake its stream. */
  private async wakeSessionForRun(ownerUserId: string, runId: string): Promise<void> {
    try {
      const run = await this.store.runs.getRun(ownerUserId, runId);
      this.wakeSession(run.sessionId);
    } catch {
      // A missing run has no live session stream left to wake.
    }
  }

  // ---------------------------------------------------------------------
  // Messages: send
  // ---------------------------------------------------------------------

  /**
   * First send / continuation. The fingerprint matches Go's `sendFingerprint`
   * byte-for-byte; a committed key replays its original receipt before owner
   * or session gating. The verified delegation is saved for the session after
   * the receipt commits (a deleted session's replay still succeeds).
   */
  async send(input: SendManagementInput): Promise<SendResultDTO> {
    const owner = input.ownerUserId;
    if (typeof owner !== 'string' || owner.trim() === '') {
      throw new AgentStoreError('invalid', 'ownerUserId is required');
    }
    if (input.idempotencyKey.trim() === '' || input.text.trim() === '') {
      throw new AgentStoreError('invalid', 'idempotency key and text are required');
    }
    for (const selection of input.selections) {
      if (selection.id.trim() === '' || selection.kind.trim() === '' || selection.ref.trim() === '') {
        throw new AgentStoreError('invalid', 'every selection needs id, kind and ref');
      }
    }
    if (
      typeof input.budgetMicrocredits !== 'number' ||
      !Number.isSafeInteger(input.budgetMicrocredits) ||
      input.budgetMicrocredits < 0
    ) {
      throw new AgentStoreError('invalid', 'budget must not be negative');
    }
    const fingerprint = sendFingerprint({
      scope: { type: input.scope.type, id: input.scope.id },
      sessionId: input.sessionId,
      text: input.text,
      selections: input.selections,
      modelId: input.modelId,
      reasoningLevel: input.reasoningLevel,
      skillIds: input.skillIds,
      budgetMicrocredits: input.budgetMicrocredits,
      queueMode: input.queueMode,
    });

    // Answer a committed retry from its durable receipt before gating or
    // resolving anything else (old LookupSendReplay ordering).
    const replay = await this.store.sessions.lookupSendReplay(owner, input.idempotencyKey, fingerprint);
    if (replay) {
      await this.saveDelegationBestEffort(owner, replay.sessionId, input.delegation, input.delegationClaims);
      return sendResultDTO(replay);
    }

    let scope = input.scope;
    let definitionId: string | undefined;
    let definitionVersion: number | undefined;
    if (input.sessionId !== '') {
      const session = await this.store.sessions.getSession(owner, input.sessionId);
      if (session.deletedAt !== null || session.status !== 'active') {
        throw new AgentStoreError('conflict', 'session is not active');
      }
      if (input.scope.type.trim() !== '' && (input.scope.type !== session.scopeType || input.scope.id !== session.scopeId)) {
        throw new AgentStoreError('conflict', 'scope does not match the session');
      }
      scope = { type: session.scopeType, id: session.scopeId };
    } else {
      if (input.scope.type.trim() === '' || input.scope.id.trim() === '') {
        throw new AgentStoreError('invalid', 'first send requires a scope');
      }
      definitionId = this.defaultDefinitionId;
      definitionVersion = this.defaultDefinitionVersion;
    }

    // Resolve the live Go profile before committing new work: the client may
    // narrow the model/budget/skills but can never raise the platform ceiling.
    // The idempotency fingerprint above stays over the raw wire request, while
    // the committed message/session carry the effective frozen defaults.
    let modelId = input.modelId;
    let reasoningLevel = input.reasoningLevel ?? "";
    let skillIds = input.skillIds;
    let skillVersions: Record<string, string> = {};
    let budgetMicrocredits = input.budgetMicrocredits;
    let maxQueuePerSession: number | undefined;
    let maxQueuePerUser: number | undefined;
    if (this.platform) {
      let profile;
      try {
        profile = await this.platform.profile({ ownerUserId: owner, scope, delegation: input.delegation });
      } catch {
        throw new AgentStoreError('unavailable', 'agent profile is unavailable', { retryable: true });
      }
      if (!profile.owner_active) throw new AgentStoreError('owner_inactive', 'owner is not active');
      if (!profile.scope_enabled) throw new AgentStoreError('invalid', 'scope is not enabled for the agent');
      maxQueuePerSession = profile.limits.max_queue_per_session;
      maxQueuePerUser = profile.limits.max_queue_per_user;
      try {
        const resolved = resolveSendWireDefaults(profile, {
          model_id: input.modelId,
          reasoning_level: input.reasoningLevel,
          budget_microcredits: input.budgetMicrocredits,
          skill_ids: input.skillIds,
        });
        modelId = resolved.model_id;
        reasoningLevel = resolved.reasoning_level;
        skillIds = resolved.skill_ids;
        skillVersions = resolved.skill_versions;
        budgetMicrocredits = resolved.budget_microcredits;
      } catch (error) {
        if (isAgentCoreError(error)) {
          throw new AgentStoreError(error.code === 'model_not_allowed' || error.code === 'budget_exceeded' || error.code === 'skill_not_allowed' ? 'conflict' : 'invalid', error.message);
        }
        throw new AgentStoreError('invalid', 'agent send defaults are invalid');
      }
    }

    const stored = await this.store.sessions.sendFirst({
      ownerUserId: owner,
      idempotencyKey: input.idempotencyKey,
      fingerprint,
      text: input.text,
      sessionId: input.sessionId !== '' ? input.sessionId : undefined,
      scopeType: scope.type,
      scopeId: scope.id,
      definitionId,
      definitionVersion,
      selectionsJson: JSON.stringify(
        input.selections.map((selection) => ({ id: selection.id, kind: selection.kind, ref: selection.ref })),
      ),
      modelId,
      reasoningLevel,
      skillIdsJson: JSON.stringify(skillIds),
      skillVersionsJson: JSON.stringify(skillVersions),
      budgetMicrocredits,
      mode: input.queueMode === '' ? 'queue' : input.queueMode,
      ...(maxQueuePerSession !== undefined ? { maxQueuePerSession } : {}),
      ...(maxQueuePerUser !== undefined ? { maxQueuePerUser } : {}),
    });
    this.wakeSession(stored.sessionId);
    await this.saveDelegationBestEffort(owner, stored.sessionId, input.delegation, input.delegationClaims);
    return sendResultDTO(stored);
  }

  private async saveDelegationBestEffort(
    ownerUserId: string,
    sessionId: string,
    delegation: string,
    claims: Pick<DelegationClaims, 'iat' | 'exp'>,
  ): Promise<void> {
    if (delegation === '') return;
    try {
      await this.store.delegations.saveSessionDelegation({
        sessionId,
        ownerUserId,
        delegation,
        issuedAt: new Date(claims.iat * 1000),
        expiresAt: new Date(claims.exp * 1000),
      });
    } catch (error) {
      // A send replay after the session was deleted still returns its receipt;
      // only a live session can hold a delegation.
      if (error instanceof AgentStoreError && error.code === 'not_found') return;
      throw error;
    }
  }

  // ---------------------------------------------------------------------
  // Messages: queue / edit / withdraw
  // ---------------------------------------------------------------------

  async getQueue(ownerUserId: string, sessionId: string): Promise<QueueDTO> {
    const { queue, messages } = await this.store.sessions.getQueue(ownerUserId, sessionId);
    let activeRunMessageId: string | undefined;
    if (queue.activeRunId !== '') {
      try {
        const activeRun = await this.store.runs.getRun(ownerUserId, queue.activeRunId);
        if (activeRun.messageId !== '') activeRunMessageId = activeRun.messageId;
      } catch (error) {
        if (!(error instanceof AgentStoreError && error.code === 'not_found')) throw error;
      }
    }
    return queueDTO(queue, messages, activeRunMessageId);
  }

  /**
   * Pause/resume/promote under queue revision CAS. A revision-only request
   * (neither `paused` nor a promote target) keeps the legacy behaviour of
   * bumping the queue revision without changing paused state; it is not a
   * work-enabling operation, so it neither needs nor bypasses a new owner
   * decision beyond recording the unchanged value.
   */
  async updateQueue(ownerUserId: string, sessionId: string, input: UpdateQueueManagementInput): Promise<void> {
    const promote = (input.promoteMessageId ?? '').trim();
    if (input.paused === undefined && promote === '') {
      const { queue } = await this.store.sessions.getQueue(ownerUserId, sessionId);
      await this.store.sessions.updateQueue({
        ownerUserId,
        sessionId,
        expectedRevision: input.expectedRevision,
        paused: queue.paused,
        // No state transition is requested; skip the active-owner gate exactly
        // like the legacy no-op UpdateQueue did (paused value is unchanged and
        // nothing becomes dispatchable). CAS still rejects a concurrent change.
        ownerActive: true,
      });
      this.wakeSession(sessionId);
      return;
    }
    await this.store.sessions.updateQueue({
      ownerUserId,
      sessionId,
      expectedRevision: input.expectedRevision,
      paused: input.paused,
      promoteMessageId: promote !== '' ? promote : undefined,
    });
    this.wakeSession(sessionId);
  }

  async editMessage(
    ownerUserId: string,
    sessionId: string,
    messageId: string,
    text: string,
    expectedRevision: number,
  ): Promise<QueuedMessageDTO> {
    const message = await this.store.sessions.editQueuedMessage({
      ownerUserId,
      sessionId,
      messageId,
      expectedRevision,
      text,
    });
    this.wakeSession(sessionId);
    return messageDTO(message);
  }

  /** Withdraw one queued message; the caller re-reads the queue for the response. */
  async withdrawMessage(
    ownerUserId: string,
    sessionId: string,
    messageId: string,
    expectedRevision: number,
  ): Promise<void> {
    await this.store.sessions.withdrawMessage(ownerUserId, sessionId, messageId, expectedRevision);
    this.wakeSession(sessionId);
  }

  // ---------------------------------------------------------------------
  // Sessions: lifecycle, reads and rename
  // ---------------------------------------------------------------------

  /** Owner-scoped `Sessions.List` page (newest-updated first, deleted excluded). */
  async listSessions(
    ownerUserId: string,
    options: { scopeType?: string; scopeId?: string; cursor?: string; limit?: number } = {},
  ): Promise<SessionPageDTO> {
    const page = await this.store.sessions.listSessionsPage(ownerUserId, options);
    return sessionPageDTO(page.sessions, page.nextCursor);
  }

  /**
   * `Sessions.Get` (also used internally as the owner existence check before
   * listing runs). Returns the owner-scoped row including soft deletion
   * markers, like the legacy store's GetSession.
   */
  async getSession(ownerUserId: string, sessionId: string): Promise<SessionDTO> {
    return sessionDTO(await this.store.sessions.getSession(ownerUserId, sessionId));
  }

  /** Raw owner-scoped session read for internal callers. */
  async getSessionRecord(ownerUserId: string, sessionId: string): Promise<StoreSession> {
    return this.store.sessions.getSession(ownerUserId, sessionId);
  }

  /** `Sessions.History`: owner-scoped, keyset-paged runs of one session. */
  async sessionHistory(
    ownerUserId: string,
    sessionId: string,
    options: { cursor?: string; limit?: number } = {},
  ): Promise<RunPageDTO> {
    await this.store.sessions.getSession(ownerUserId, sessionId);
    const page = await this.store.runs.listSessionRunsPage(ownerUserId, sessionId, options);
    return runPageDTO(page.runs, page.nextCursor);
  }

  /**
   * Conversation transcript of one session: owner-scoped user message rows
   * plus assistant turns rebuilt from public run events, merged in creation
   * order and keyset-paged. Withdrawn user messages and internal run events
   * are never part of the result.
   */
  async sessionMessages(
    ownerUserId: string,
    sessionId: string,
    options: { cursor?: string; limit?: number } = {},
  ): Promise<SessionMessagePageDTO> {
    await this.store.sessions.getSession(ownerUserId, sessionId);
    const [messages, runs, events] = await Promise.all([
      this.store.sessions.listSessionMessages(ownerUserId, sessionId),
      this.store.runs.listSessionRunsAscending(ownerUserId, sessionId),
      this.store.runs.listSessionRunEvents(ownerUserId, sessionId),
    ]);
    return pageTranscript(buildSessionTranscript(messages, runs, events), options);
  }

  /** Context usage projection over the session's latest provider-usage reading. */
  async sessionContext(ownerUserId: string, sessionId: string): Promise<SessionContextDTO> {
    await this.store.sessions.getSession(ownerUserId, sessionId);
    const [runs, events, snapshots] = await Promise.all([
      this.store.runs.listSessionRunsAscending(ownerUserId, sessionId),
      this.store.runs.listSessionRunEvents(ownerUserId, sessionId),
      this.store.runs.listSessionRunSnapshots(ownerUserId, sessionId),
    ]);
    return buildSessionContext(sessionId, runs, events, snapshots);
  }

  /** Run-aggregate trace projection over the session's terminal provider usage. */
  async sessionTrace(ownerUserId: string, sessionId: string): Promise<SessionTraceDTO> {
    await this.store.sessions.getSession(ownerUserId, sessionId);
    const [runs, events, snapshots] = await Promise.all([
      this.store.runs.listSessionRunsAscending(ownerUserId, sessionId),
      this.store.runs.listSessionRunEvents(ownerUserId, sessionId),
      this.store.runs.listSessionRunSnapshots(ownerUserId, sessionId),
    ]);
    return buildSessionTrace(sessionId, runs, events, snapshots);
  }

  /** `Sessions.Rename`: changes only the owner's non-deleted session title. */
  async renameSession(ownerUserId: string, sessionId: string, title: string): Promise<SessionDTO> {
    return sessionDTO(await this.store.sessions.renameSession(ownerUserId, sessionId, title));
  }

  async archiveSession(ownerUserId: string, sessionId: string): Promise<SessionDTO> {
    return sessionDTO(await this.store.sessions.archiveSession(ownerUserId, sessionId));
  }

  /** Soft-delete marker only (idempotent re-entrant); cleanup is a separate step. */
  async softDeleteSession(ownerUserId: string, sessionId: string): Promise<void> {
    try {
      await this.store.sessions.softDeleteSession(ownerUserId, sessionId);
    } finally {
      // Subscribers close on the deleted marker (or on a failed delete attempt)
      // by re-reading the owner-scoped session; waking is always safe.
      this.wakeSession(sessionId);
    }
  }

  /** Attempt the deferred cleanup; `true` when purged (or already gone), `false` when evidence remains. */
  async cleanupSession(ownerUserId: string, sessionId: string): Promise<boolean> {
    try {
      return await this.store.cleanup.cleanupSession(ownerUserId, sessionId);
    } finally {
      // A purge removes the session row; open streams close honestly on the wake.
      this.wakeSession(sessionId);
    }
  }

  /** Soft delete + one cleanup attempt, exposed as the legacy Delete result. */
  async deleteSession(ownerUserId: string, sessionId: string): Promise<DeleteResultDTO> {
    await this.softDeleteSession(ownerUserId, sessionId);
    const cleaned = await this.cleanupSession(ownerUserId, sessionId);
    return deleteResultDTO(sessionId, !cleaned);
  }

  // ---------------------------------------------------------------------
  // Runs: read / list / cancel
  // ---------------------------------------------------------------------

  async listSessionRuns(ownerUserId: string, sessionId: string): Promise<RunDTO[]> {
    const runs = await this.store.runs.listSessionRuns(ownerUserId, sessionId, 50);
    return runs.map(runDTO);
  }

  async getRun(ownerUserId: string, runId: string): Promise<RunDTO> {
    return runDTO(await this.store.runs.getRun(ownerUserId, runId));
  }

  /** Raw owner-scoped run record for the SSE loop (never serialized directly). */
  async getRunRecord(ownerUserId: string, runId: string): Promise<StoreRun> {
    return this.store.runs.getRun(ownerUserId, runId);
  }

  async listRunApprovals(ownerUserId: string, runId: string): Promise<ApprovalViewDTO[]> {
    const approvals = await this.store.approvals.listRunApprovals(ownerUserId, runId);
    return approvals.map(approvalViewDTO);
  }

  /** Raw owner-scoped events strictly after `afterSeq`; the SSE layer filters public kinds. */
  async listRunEventsAfter(
    ownerUserId: string,
    runId: string,
    afterSeq: number,
    limit: number,
  ): Promise<StoreRunEvent[]> {
    return this.store.runs.listRunEventsAfter(ownerUserId, runId, afterSeq, limit);
  }

  /**
   * Owner cancel: a management terminal transition without a worker guard, so
   * a dead worker cannot make a run uncancellable. Already terminal runs return
   * their existing status (idempotent, no second terminal event).
   */
  async cancelRun(ownerUserId: string, runId: string, reason: string): Promise<CancelResultDTO> {
    const result = await this.store.runs.cancelRun(ownerUserId, runId, reason);
    this.wakeSession(result.run.sessionId);
    return cancelResultDTO(runId, result.status);
  }

  /**
   * Truth state for Session SSE (`GET /agent/sessions/{sid}/events`): the
   * owner-scoped queue plus the active Run view, if any. A soft-deleted (or
   * purged / foreign) session is `not_found` so the stream closes cleanly.
   *
   * Presentation projection only: when the active run's stored status is
   * `running` and its approvals include a `pending` row, the returned
   * `activeRun.status` is `pending_approval`; once no pending approval remains
   * it reverts to the stored `running` (or the stored terminal status). All
   * other RunDTO fields (including `message_id`) stay exactly `runDTO(run)`.
   */
  async sessionEventsState(ownerUserId: string, sessionId: string): Promise<SessionEventsState> {
    const session = await this.store.sessions.getSession(ownerUserId, sessionId);
    if (session.deletedAt !== null) throw new AgentStoreError('not_found', 'session not found');
    const { queue, messages } = await this.store.sessions.getQueue(ownerUserId, sessionId);
    let activeRun: RunDTO | null = null;
    let activeRunMessageId: string | undefined;
    if (queue.activeRunId !== '') {
      try {
        const run = await this.store.runs.getRun(ownerUserId, queue.activeRunId);
        if (run.messageId !== '') activeRunMessageId = run.messageId;
        activeRun = runDTO(run);
        if (run.status === 'running' && (await this.hasPendingApproval(ownerUserId, run.id))) {
          activeRun = { ...activeRun, status: 'pending_approval' };
        }
      } catch (error) {
        // A queue pointing at a vanished run stays observable (`active_run_id`
        // is still in the QueueDTO) instead of failing the whole stream.
        if (!(error instanceof AgentStoreError && error.code === 'not_found')) throw error;
      }
    }
    return { queue: queueDTO(queue, messages, activeRunMessageId), activeRun };
  }

  private async hasPendingApproval(ownerUserId: string, runId: string): Promise<boolean> {
    try {
      const approvals = await this.store.approvals.listRunApprovals(ownerUserId, runId);
      return approvals.some((approval) => approval.status === 'pending');
    } catch (error) {
      if (error instanceof AgentStoreError && error.code === 'not_found') return false;
      throw error;
    }
  }

  // ---------------------------------------------------------------------
  // Approvals: decide + internal introspection
  // ---------------------------------------------------------------------

  /**
   * Record an owner approve/deny decision.
   *
   * A new decision requires the run's current live write generation; when no
   * worker holds a live generation the store refuses it with `lease_lost`
   * (mapped to 409 `approval_decision_failed`) until a worker claims or
   * re-registers. Pure idempotent replays of an already-recorded decision
   * succeed without a live generation (the store checks the decision records
   * before enforcing the guard).
   *
   * The credential header is opaque: persisted only in the internal credential
   * column for `approve` (never returned). `credentialExpiresAt` records the
   * contract's upper bound (`exp <= approval.expires_at`); Go's tools/invoke
   * still verifies the credential signature and its own exp as the final gate.
   */
  async decideApproval(input: DecideApprovalManagementInput): Promise<ApprovalViewDTO> {
    if (input.decision !== 'approve' && input.decision !== 'deny') {
      throw new AgentStoreError('invalid', 'decision must be approve or deny');
    }
    if (typeof input.idempotencyKey !== 'string' || input.idempotencyKey.trim() === '') {
      throw new AgentStoreError('invalid', 'idempotencyKey is required');
    }
    // Internal full record (with credential column): gives run_id for the live
    // guard and approval expiry. It is never serialized or logged.
    const approval = await this.store.approvals.getApprovalWithCredential(input.ownerUserId, input.approvalId);
    const liveGuard = await this.store.leases.currentGuard(input.ownerUserId, approval.runId);
    const guard: LeaseGuard = liveGuard ?? { workerId: '', fence: 0, epoch: 0 };
    const credential =
      input.decision === 'approve' && typeof input.credential === 'string' && input.credential !== ''
        ? input.credential
        : undefined;
    const result = await this.store.approvals.decideApproval({
      ownerUserId: input.ownerUserId,
      approvalId: input.approvalId,
      decision: input.decision,
      idempotencyKey: input.idempotencyKey,
      credential,
      credentialExpiresAt: input.decision === 'approve' ? approval.expiresAt : undefined,
      guard,
    });
    await this.wakeSessionForRun(input.ownerUserId, approval.runId);
    return approvalViewDTO(result.approval);
  }

  /** Gateway-only direct approval binding (credential-free; never includes token material). */
  async getApprovalBinding(ownerUserId: string, approvalId: string): Promise<ApprovalBindingDTO> {
    const approval = await this.store.approvals.getApprovalWithCredential(ownerUserId, approvalId);
    return approvalBindingDTO(approval);
  }
}

export function createManagementService(
  options:
    | { store: AgentStore; config: ManagementConfig; platform?: PlatformPort; sessionEvents?: SessionEventsWakeHub }
    | { store: AgentStore; config: ResolvedManagementConfig; platform?: PlatformPort; sessionEvents?: SessionEventsWakeHub },
): ManagementService {
  if (!options || typeof options !== 'object' || !options.store) {
    throw new Error('management service: store is required');
  }
  return new ManagementService(options.store, options.config, options.platform, options.sessionEvents);
}
