/**
 * B02 §6 cross-database lease takeover invariants on the Node side.
 *
 * A Task control claim (fence = Task epoch) is registered on the run row only
 * after the Task claim succeeded, and before any snapshot read / execution / Go
 * call. The registration grants a local write generation (`epoch`) whose
 * deadline is `task_lease_expires_at - CLOCK_SKEW_MS`. Every guarded write
 * transaction locks the run row and checks holder + fence + epoch + deadline +
 * non-terminal; a stale/expired writer fails `lease_lost` with zero mutation.
 *
 * Planned handoff: seal the old write generation locally (deadline in the
 * past) BEFORE releasing the Task lease in Go. Crash takeover: wait until the
 * old `write_expires_at` has passed (or was sealed) before registering.
 */
import { AgentStoreError } from './errors.js';
import {
  assertLease,
  guardFromRun,
  isValidLeaseNow,
  lockRun,
  nowOf,
  requireActiveOwner,
  requireNonNegativeInt,
  requirePositiveInt,
  requireText,
  toRegistration,
  type StoreContext,
} from './core.js';
import { RUN_COLUMNS, mapRun } from './mappers.js';
import { addMs, isBefore, normalizeStamp, parseStamp, stamp } from './time.js';
import type {
  ControlReleaseAttemptInput,
  ControlReleaseState,
  LeaseGuard,
  LeaseRegistration,
  PendingControlRelease,
  RegisterControlClaimInput,
  RenewControlClaimInput,
  Run,
  RunControl,
  SealControlClaimInput,
  TerminalRunStatus,
} from './types.js';
import { isTerminalRunStatus } from './types.js';

/** Retry budget for the Go control-Task release (E2); the 8th failure marks abandoned. */
export const MAX_RELEASE_ATTEMPTS = 8;
/** 30s -> 60s -> 120s -> 240s -> 300s (cap 5 minutes). */
export const RELEASE_BACKOFF_MS: readonly number[] = [30_000, 60_000, 120_000, 240_000, 300_000];
export const MAINTENANCE_BASE_BACKOFF_MS = 30_000;
export const MAINTENANCE_MAX_BACKOFF_MS = 300_000;

/** Delay after a failed release attempt (1-based attempt number), 30s..5m. */
export function releaseBackoffMs(attempt: number): number {
  const index = Math.min(Math.max(attempt, 1) - 1, RELEASE_BACKOFF_MS.length - 1);
  return RELEASE_BACKOFF_MS[index]!;
}

/**
 * Maintenance loop failure backoff: base, 2*base, 4*base ... capped. The first
 * maintenance sweep must run immediately at startup (zero delay), matching E2.
 */
export function maintenanceBackoffMs(
  failures: number,
  baseMs = MAINTENANCE_BASE_BACKOFF_MS,
  capMs = MAINTENANCE_MAX_BACKOFF_MS,
): number {
  const base = baseMs > 0 ? baseMs : 1000;
  const cap = Math.max(capMs, base);
  const count = Math.max(failures, 1);
  let delay = base;
  for (let i = 1; i < count; i += 1) {
    if (delay >= cap / 2) return cap;
    delay *= 2;
  }
  return Math.min(delay, cap);
}

function computeWriteDeadline(expiresAt: string | Date, skewMs: number): { lease: string; write: string } {
  const lease = normalizeStamp(expiresAt);
  const parsed = parseStamp(lease);
  if (!parsed) throw new AgentStoreError('invalid', 'expiresAt is invalid');
  return { lease, write: stamp(new Date(parsed.getTime() - skewMs)) };
}

export class LeasesStore {
  constructor(private readonly ctx: StoreContext) {}

  /**
   * Register a Task control claim on a non-terminal run. Succeeds only when:
   *  - the run is non-terminal;
   *  - there is no unexpired previous write permission, or it was explicitly
   *    sealed / already released; or the exact same claim is being replayed
   *    (idempotent registration retry).
   * The new local write generation (`epoch`) is monotonic per run.
   */
  async registerControlClaim(input: RegisterControlClaimInput): Promise<LeaseRegistration> {
    requireText(input.ownerUserId, 'ownerUserId');
    requireText(input.runId, 'runId');
    requireText(input.taskId, 'taskId');
    requireText(input.leaseId, 'leaseId');
    requireText(input.workerId, 'workerId');
    requirePositiveInt(input.fence, 'fence');
    const now = nowOf(this.ctx, input.now);
    const { lease, write } = computeWriteDeadline(input.expiresAt, this.ctx.leaseSkewMs);
    if (!isBefore(now, write)) {
      throw new AgentStoreError(
        'lease_lost',
        'control lease expires within the clock-skew window; refusing to register a write generation',
        { retryable: true },
      );
    }
    // A suspended owner may not acquire a new execution claim (E1). The gate
    // runs before the transaction so no external call happens under a row lock.
    await requireActiveOwner(this.ctx, input.ownerUserId, input.ownerActive);

    const ctx = this.ctx;
    return ctx.db.transaction(async (tx) => {
      const run = await lockRun(tx, ctx, input.ownerUserId, input.runId);
      if (isTerminalRunStatus(run.status)) {
        throw new AgentStoreError('terminal_conflict', 'run is already terminal; release the control claim');
      }
      const sameClaim =
        run.control.state === 'active' &&
        run.control.taskId === input.taskId &&
        run.control.leaseId === input.leaseId &&
        run.control.fence === input.fence &&
        run.control.workerId === input.workerId;

      if (run.control.state === 'active' && isBefore(now, run.control.writeExpiresAt)) {
        if (sameClaim) {
          // Idempotent registration retry: keep the generation, optionally extend
          // the deadline (never shorten it) when the caller has a newer lease.
          const oldWrite = run.control.writeExpiresAt ?? '';
          if (isBefore(parseStamp(oldWrite) ?? now, write)) {
            await tx.run(
              `UPDATE agent_runs SET control_lease_expires_at=?, write_expires_at=?
               WHERE id=? AND user_id=? AND control_epoch=? AND control_state='active'`,
              [lease, write, input.runId, input.ownerUserId, run.control.epoch],
            );
            return {
              ownerUserId: input.ownerUserId,
              runId: input.runId,
              taskId: input.taskId,
              leaseId: input.leaseId,
              workerId: input.workerId,
              fence: input.fence,
              epoch: run.control.epoch,
              leaseExpiresAt: lease,
              writeExpiresAt: write,
            };
          }
          return toRegistration(run);
        }
        throw new AgentStoreError(
          'lease_held',
          'a previous write permission is still active; wait for it to expire or seal it before takeover',
          { retryable: true },
        );
      }

      // A Task generation that already held a local write permission cannot be
      // resurrected after it expired, was sealed, released or abandoned. Renew
      // is only allowed before the old deadline; a fresh generation requires a
      // new Task claim (new fence). This blocks an old worker from re-registering
      // its stale claim after a planned handoff or after its deadline passed.
      if (run.control.fence !== 0 && run.control.fence === input.fence) {
        throw new AgentStoreError(
          'lease_lost',
          'this control generation already held a write permission; a new Task claim (new fence) is required',
        );
      }

      // Expired, sealed, released, abandoned or never claimed: a new generation
      // may register. `epoch` is monotonic per run even if a Task fence were reused.
      const epoch = run.control.epoch + 1;
      const updated = await tx.run(
        `UPDATE agent_runs SET
           control_task_id=?, control_lease_id=?, control_worker_id=?, control_fence=?, control_epoch=?,
           control_lease_expires_at=?, write_expires_at=?, control_state='active',
           control_sealed_at=NULL, control_renewed_at=NULL, updated_at=?
         WHERE id=? AND user_id=? AND control_epoch=?`,
        [
          input.taskId,
          input.leaseId,
          input.workerId,
          input.fence,
          epoch,
          lease,
          write,
          stamp(now),
          input.runId,
          input.ownerUserId,
          run.control.epoch,
        ],
      );
      if (updated.changes !== 1) {
        throw new AgentStoreError('lease_held', 'run control row changed concurrently', { retryable: true });
      }
      return {
        ownerUserId: input.ownerUserId,
        runId: input.runId,
        taskId: input.taskId,
        leaseId: input.leaseId,
        workerId: input.workerId,
        fence: input.fence,
        epoch,
        leaseExpiresAt: lease,
        writeExpiresAt: write,
      };
    });
  }

  /**
   * Extend the local write deadline after a successful Go Task renew. Only
   * allowed while the old write deadline is still in the future; never changes
   * holder, fence or epoch, and never extends beyond `new_expires_at - skew`.
   */
  async renewControlClaim(input: RenewControlClaimInput): Promise<LeaseRegistration> {
    requireText(input.ownerUserId, 'ownerUserId');
    requireText(input.runId, 'runId');
    requireText(input.workerId, 'workerId');
    requirePositiveInt(input.fence, 'fence');
    requirePositiveInt(input.epoch, 'epoch');
    const now = nowOf(this.ctx, input.now);
    const { lease, write } = computeWriteDeadline(input.expiresAt, this.ctx.leaseSkewMs);
    if (!isBefore(now, write)) {
      throw new AgentStoreError('lease_lost', 'renewed lease expires within the clock-skew window');
    }
    await requireActiveOwner(this.ctx, input.ownerUserId, input.ownerActive);

    const ctx = this.ctx;
    return ctx.db.transaction(async (tx) => {
      const run = await lockRun(tx, ctx, input.ownerUserId, input.runId);
      if (isTerminalRunStatus(run.status)) {
        throw new AgentStoreError('lease_lost', 'lease is not valid: run is terminal');
      }
      if (
        run.control.state !== 'active' ||
        run.control.workerId !== input.workerId ||
        run.control.fence !== input.fence ||
        run.control.epoch !== input.epoch ||
        (input.taskId !== undefined && run.control.taskId !== input.taskId) ||
        (input.leaseId !== undefined && run.control.leaseId !== input.leaseId)
      ) {
        throw new AgentStoreError('lease_lost', 'lease is not valid: holder or write generation does not match');
      }
      if (!isBefore(now, run.control.writeExpiresAt)) {
        throw new AgentStoreError('lease_lost', 'lease is not valid: write permission has expired');
      }
      const nowStr = stamp(now);
      const updated = await tx.run(
        `UPDATE agent_runs SET control_lease_expires_at=?, write_expires_at=?, control_renewed_at=?
         WHERE id=? AND user_id=? AND control_epoch=? AND control_state='active' AND write_expires_at=?`,
        [lease, write, nowStr, input.runId, input.ownerUserId, input.epoch, run.control.writeExpiresAt],
      );
      if (updated.changes !== 1) {
        throw new AgentStoreError('lease_lost', 'lease is not valid: write generation changed concurrently');
      }
      return {
        ownerUserId: input.ownerUserId,
        runId: input.runId,
        taskId: run.control.taskId,
        leaseId: run.control.leaseId,
        workerId: run.control.workerId,
        fence: run.control.fence,
        epoch: run.control.epoch,
        leaseExpiresAt: lease,
        writeExpiresAt: write,
      };
    });
  }

  /**
   * Planned handoff / explicit stop: seal the current write generation in the
   * Agent database (deadline moved to now, state `sealed`) so the old worker can
   * no longer write, BEFORE releasing the old Task lease in Go. Idempotent for
   * the same holder; a superseded holder gets `lease_lost`.
   */
  async sealControlClaim(input: SealControlClaimInput): Promise<Run> {
    requireText(input.ownerUserId, 'ownerUserId');
    requireText(input.runId, 'runId');
    requireText(input.workerId, 'workerId');
    requirePositiveInt(input.fence, 'fence');
    requirePositiveInt(input.epoch, 'epoch');
    const now = nowOf(this.ctx, input.now);
    const ctx = this.ctx;
    return ctx.db.transaction(async (tx) => {
      const run = await lockRun(tx, ctx, input.ownerUserId, input.runId);
      const holderMatches =
        run.control.workerId === input.workerId &&
        run.control.fence === input.fence &&
        run.control.epoch === input.epoch &&
        (input.taskId === undefined || run.control.taskId === input.taskId) &&
        (input.leaseId === undefined || run.control.leaseId === input.leaseId);
      if (!holderMatches) {
        throw new AgentStoreError('lease_lost', 'lease is not valid: only the current holder can seal');
      }
      if (run.control.state === 'sealed' || run.control.state === 'released' || run.control.state === 'abandoned') {
        return run;
      }
      if (isTerminalRunStatus(run.status)) return run;
      const nowStr = stamp(now);
      const updated = await tx.run(
        `UPDATE agent_runs SET control_state='sealed', write_expires_at=?, control_sealed_at=?, updated_at=?
         WHERE id=? AND user_id=? AND control_epoch=? AND control_state='active'`,
        [nowStr, nowStr, nowStr, input.runId, input.ownerUserId, input.epoch],
      );
      if (updated.changes !== 1) {
        throw new AgentStoreError('lease_lost', 'lease is not valid: write generation changed concurrently');
      }
      return mapRun(
        (await tx.query<Record<string, unknown>>(`SELECT ${RUN_COLUMNS} FROM agent_runs WHERE id=? AND user_id=?`, [
          input.runId,
          input.ownerUserId,
        ]))[0]!,
      );
    });
  }

  /** Current live guard for the run, or null when no unexpired generation exists. */
  async currentGuard(ownerUserId: string, runId: string, nowOverride?: Date): Promise<LeaseGuard | null> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(runId, 'runId');
    const rows = await this.ctx.db.query<Record<string, unknown>>(
      `SELECT ${RUN_COLUMNS} FROM agent_runs WHERE id=? AND user_id=?`,
      [runId, ownerUserId],
    );
    const row = rows[0];
    if (!row) return null;
    return guardFromRun(mapRun(row), nowOf(this.ctx, nowOverride));
  }

  async getRunControl(ownerUserId: string, runId: string): Promise<RunControl> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(runId, 'runId');
    const rows = await this.ctx.db.query<Record<string, unknown>>(
      `SELECT ${RUN_COLUMNS} FROM agent_runs WHERE id=? AND user_id=?`,
      [runId, ownerUserId],
    );
    const row = rows[0];
    if (!row) throw new AgentStoreError('not_found', 'run not found');
    return mapRun(row).control;
  }

  /**
   * Record the outcome of one Go `control/release` attempt for a terminal run.
   * Called after the terminal transaction (and by maintenance retries); it is
   * not a worker-generation write, so it is fenced by task id + Task fence
   * instead of a live write guard. Attempts use 30s..5m backoff; the 8th
   * failure marks the row `abandoned` and keeps it for manual reconciliation.
   */
  async recordReleaseAttempt(input: ControlReleaseAttemptInput): Promise<{
    state: ControlReleaseState;
    attempt: number;
    nextAttemptAt: string | null;
    run: Run;
  }> {
    requireText(input.ownerUserId, 'ownerUserId');
    requireText(input.runId, 'runId');
    requireText(input.taskId, 'taskId');
    requireText(input.workerId, 'workerId');
    // Legacy runs may have a bound control task but no recorded Task fence
    // (old `control_task` events only carried task_id); allow 0 so maintenance
    // can record bounded attempts and reach `abandoned` for manual review.
    requireNonNegativeInt(input.fence, 'fence');
    if (!isTerminalRunStatus(input.status)) {
      throw new AgentStoreError('invalid', 'release status must be a terminal run status');
    }
    const now = nowOf(this.ctx, input.now);
    const nowStr = stamp(now);
    const ctx = this.ctx;
    return ctx.db.transaction(async (tx) => {
      const run = await lockRun(tx, ctx, input.ownerUserId, input.runId);
      if (!isTerminalRunStatus(run.status)) {
        throw new AgentStoreError('conflict', 'control lease release requires a terminal run');
      }
      // A terminal run may have a Task claim that was never registered locally
      // (e.g. a queued Task claimed after the run was already canceled). Adopt
      // the first observed claim so its release is traced and retried by E2.
      let controlEpoch = run.control.epoch;
      let baseControlState = run.control.state;
      if (run.control.taskId === '' && run.control.fence === 0) {
        controlEpoch = run.control.epoch === 0 ? 1 : run.control.epoch;
        baseControlState = 'active';
        await tx.run(
          `UPDATE agent_runs SET control_task_id=?, control_lease_id=?, control_worker_id=?,
             control_fence=?, control_epoch=?, control_state='active'
           WHERE id=? AND user_id=? AND control_task_id='' AND control_fence=0`,
          [
            input.taskId,
            input.leaseId !== undefined && input.leaseId !== '' ? input.leaseId : input.taskId,
            input.workerId,
            input.fence,
            controlEpoch,
            input.runId,
            input.ownerUserId,
          ],
        );
      } else if (run.control.taskId !== input.taskId || run.control.fence !== input.fence) {
        throw new AgentStoreError('conflict', 'release does not match the run control task/fence');
      }
      if (run.control.releaseState === 'released') {
        return { state: 'released' as const, attempt: run.control.releaseAttempt, nextAttemptAt: null, run };
      }
      if (run.control.releaseState === 'abandoned' && !input.converged) {
        // The retry budget is spent: keep the row and its evidence for manual review.
        return { state: 'abandoned' as const, attempt: run.control.releaseAttempt, nextAttemptAt: null, run };
      }
      const attempt = run.control.releaseAttempt + 1;
      let state: ControlReleaseState;
      let nextAttemptAt: string | null = null;
      let errorCode = '';
      if (input.converged) {
        state = 'released';
      } else {
        errorCode = input.errorCode && input.errorCode.trim() !== '' ? input.errorCode : 'release_failed';
        if (attempt >= MAX_RELEASE_ATTEMPTS) {
          state = 'abandoned';
        } else {
          state = 'pending';
          nextAttemptAt = stamp(addMs(now, releaseBackoffMs(attempt)));
        }
      }
      const controlState = state === 'released' ? 'released' : state === 'abandoned' ? 'abandoned' : baseControlState;
      const updated = await tx.run(
        `UPDATE agent_runs SET
           control_release_state=?, control_release_attempt=?, control_release_error=?,
           control_release_status=?, control_release_reason=?,
           control_release_last_attempt_at=?, control_release_next_attempt_at=?, control_release_at=?,
           control_state=?, updated_at=?
         WHERE id=? AND user_id=? AND control_epoch=?`,
        [
          state,
          attempt,
          errorCode,
          input.status,
          input.reason,
          nowStr,
          nextAttemptAt,
          state === 'pending' ? null : nowStr,
          controlState,
          nowStr,
          input.runId,
          input.ownerUserId,
          controlEpoch,
        ],
      );
      if (updated.changes !== 1) {
        throw new AgentStoreError('conflict', 'run control row changed concurrently');
      }
      const row = (
        await tx.query<Record<string, unknown>>(`SELECT ${RUN_COLUMNS} FROM agent_runs WHERE id=? AND user_id=?`, [
          input.runId,
          input.ownerUserId,
        ])
      )[0]!;
      return { state, attempt, nextAttemptAt, run: mapRun(row) };
    });
  }

  /**
   * Terminal runs whose control-Task release is still pending and due now.
   * `dueBefore` defaults to now; pass a future time to include backed-off rows.
   */
  async listPendingControlReleases(
    options: { limit?: number; dueBefore?: Date; now?: Date } = {},
  ): Promise<PendingControlRelease[]> {
    let limit = options.limit ?? 20;
    if (limit <= 0) limit = 20;
    if (limit > 100) limit = 100;
    const now = nowOf(this.ctx, options.now);
    const due = stamp(options.dueBefore ?? now);
    const rows = await this.ctx.db.query<Record<string, unknown>>(
      `SELECT ${RUN_COLUMNS} FROM agent_runs
       WHERE status IN ('succeeded','failed','canceled')
         AND control_task_id <> ''
         AND (control_release_state='pending' OR control_release_state='')
         AND (control_release_next_attempt_at IS NULL OR control_release_next_attempt_at=''
              OR control_release_next_attempt_at <= ?)
       ORDER BY COALESCE(control_release_next_attempt_at, '') ASC, updated_at ASC, id ASC
       LIMIT ?`,
      [due, limit],
    );
    return rows.map((row) => {
      const run = mapRun(row);
      const status = isTerminalRunStatus(run.status) ? (run.status as TerminalRunStatus) : 'failed';
      return {
        ownerUserId: run.ownerUserId,
        runId: run.id,
        taskId: run.control.taskId,
        // Old Go control tasks used task_id == lease_id; a legacy row backfilled
        // from events may have no separate lease id.
        leaseId: run.control.leaseId !== '' ? run.control.leaseId : run.control.taskId,
        workerId: run.control.workerId,
        fence: run.control.fence,
        epoch: run.control.epoch,
        status,
        reason: run.control.releaseReason || run.errorMessage || status,
        attempt: run.control.releaseAttempt,
        nextAttemptAt: run.control.releaseNextAttemptAt,
        lastError: run.control.releaseError,
      };
    });
  }

  /**
   * Non-terminal runs whose registered write permission has expired (crash
   * takeover candidates). B08 still has to claim the Task control lease from Go
   * and register the new generation; this is only a scan helper.
   */
  async listExpiredControlClaims(options: { limit?: number; now?: Date } = {}): Promise<Run[]> {
    let limit = options.limit ?? 50;
    if (limit <= 0) limit = 50;
    if (limit > 200) limit = 200;
    const nowStr = stamp(nowOf(this.ctx, options.now));
    const rows = await this.ctx.db.query<Record<string, unknown>>(
      `SELECT ${RUN_COLUMNS} FROM agent_runs
       WHERE status NOT IN ('succeeded','failed','canceled')
         AND control_state='active'
         AND (write_expires_at IS NULL OR write_expires_at='' OR write_expires_at <= ?)
       ORDER BY write_expires_at ASC, id ASC LIMIT ?`,
      [nowStr, limit],
    );
    return rows.map(mapRun);
  }

  /**
   * Assert the guard against the run row read in a transaction. Exposed for
   * modules that need to validate a guard after locking; normally called
   * internally by every guarded write.
   */
  assertGuard(run: Run, guard: LeaseGuard, now: Date): void {
    assertLease(run, guard, now);
  }

  isLive(run: Run, now: Date): boolean {
    return isValidLeaseNow(run, now);
  }
}
