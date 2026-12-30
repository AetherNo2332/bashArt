/**
 * Bounded, idempotent maintenance pass (E2 / E3):
 *
 *   1. expire pending approvals past their TTL (so cleanup is not blocked forever);
 *   2. retry pending control-Task releases through the injected release port
 *      (30s -> 60s -> 120s -> 240s -> 300s backoff, 8th failure -> abandoned);
 *   3. purge soft-deleted sessions whose evidence is fully resolved.
 *
 * Call `runMaintenance` IMMEDIATELY at startup (the old loop starts with a zero
 * `nextMaintenance` and sweeps on the first tick), then at the maintenance
 * interval. On a maintenance error, retry with `maintenanceBackoffMs(failures)`
 * (30s..5m) while dispatch keeps running; a restarted process starts fresh and
 * re-scans durable state.
 */
import { AgentStoreError } from './errors.js';
import { ApprovalsStore } from './approvals.js';
import { CleanupStore } from './cleanup.js';
import { LeasesStore, maintenanceBackoffMs, releaseBackoffMs } from './leases.js';
import { RunsStore } from './runs.js';
import { nowOf, type StoreContext } from './core.js';
import type {
  ControlReleasePort,
  MaintenanceInput,
  MaintenanceReport,
  TerminalRunStatus,
} from './types.js';
import { isTerminalRunStatus } from './types.js';

function releaseErrorCode(error: unknown): string {
  if (error instanceof AgentStoreError) return error.code;
  if (error !== null && typeof error === 'object') {
    const candidate = (error as { code?: unknown; errorCode?: unknown }).code ?? (error as { errorCode?: unknown }).errorCode;
    if (typeof candidate === 'string' && candidate.trim() !== '') return candidate;
  }
  return 'release_failed';
}

export class MaintenanceStore {
  private readonly leases: LeasesStore;
  private readonly approvals: ApprovalsStore;
  private readonly cleanup: CleanupStore;
  private readonly runs: RunsStore;

  constructor(private readonly ctx: StoreContext) {
    this.leases = new LeasesStore(ctx);
    this.approvals = new ApprovalsStore(ctx);
    this.cleanup = new CleanupStore(ctx);
    this.runs = new RunsStore(ctx);
  }

  /**
   * Retry due pending control-Task releases. A failed Go release is recorded as
   * a pending attempt (or abandoned at the 8th failure) and is NOT itself an
   * error; only list/trace-write failures are returned in `errors`.
   */
  async retryPendingControlReleases(
    limit: number,
    releaseControl: ControlReleasePort,
    nowOverride?: Date,
  ): Promise<{ converged: number; failed: number; abandoned: number; errors: string[] }> {
    const errors: string[] = [];
    let converged = 0;
    let failed = 0;
    let abandoned = 0;
    const pending = await this.leases.listPendingControlReleases({ limit, now: nowOverride });
    for (const item of pending) {
      let ok = false;
      let already = false;
      let errorCode = '';
      try {
        const run = await this.runs.getRun(item.ownerUserId, item.runId);
        const result = await releaseControl.release({
          ownerUserId: item.ownerUserId,
          runId: item.runId,
          scope: { type: run.scopeType, id: run.scopeId },
          taskId: item.taskId,
          leaseId: item.leaseId,
          workerId: item.workerId,
          fence: item.fence,
          status: item.status as TerminalRunStatus,
          reason: item.reason,
        });
        ok = result.converged === true;
        already = result.already === true;
        if (!ok) errorCode = 'release_not_converged';
      } catch (error) {
        ok = false;
        errorCode = releaseErrorCode(error);
      }
      try {
        const recorded = await this.leases.recordReleaseAttempt({
          ownerUserId: item.ownerUserId,
          runId: item.runId,
          taskId: item.taskId,
          leaseId: item.leaseId,
          workerId: item.workerId,
          fence: item.fence,
          status: item.status,
          reason: item.reason,
          converged: ok,
          already,
          errorCode,
          now: nowOverride,
        });
        if (recorded.state === 'released') converged += 1;
        else if (recorded.state === 'abandoned') abandoned += 1;
        else failed += 1;
      } catch (error) {
        errors.push(
          error instanceof AgentStoreError
            ? `record release for run ${item.runId}: ${error.code}: ${error.message}`
            : `record release for run ${item.runId}: unexpected error`,
        );
      }
    }
    return { converged, failed, abandoned, errors };
  }

  /**
   * One bounded maintenance pass: expire approvals, retry pending releases
   * (when a release port is supplied), then clean resolved deleted sessions.
   * A failure in one step does not skip the others.
   */
  async runMaintenance(input: MaintenanceInput = {}): Promise<MaintenanceReport> {
    let limit = input.limit ?? 50;
    if (limit <= 0) limit = 50;
    if (limit > 500) limit = 500;
    const now = nowOf(this.ctx, input.now);
    const errors: string[] = [];
    let expiredApprovals = 0;
    try {
      expiredApprovals = await this.approvals.expirePendingApprovals(limit, now);
    } catch (error) {
      errors.push(
        error instanceof AgentStoreError
          ? `expire approvals: ${error.code}: ${error.message}`
          : 'expire approvals: unexpected error',
      );
    }
    let pendingReleasesConverged = 0;
    let pendingReleasesFailed = 0;
    let pendingReleasesAbandoned = 0;
    if (input.releaseControl) {
      try {
        const release = await this.retryPendingControlReleases(limit, input.releaseControl, now);
        pendingReleasesConverged = release.converged;
        pendingReleasesFailed = release.failed;
        pendingReleasesAbandoned = release.abandoned;
        errors.push(...release.errors);
      } catch (error) {
        errors.push(
          error instanceof AgentStoreError
            ? `retry releases: ${error.code}: ${error.message}`
            : 'retry releases: unexpected error',
        );
      }
    }
    let cleanedSessions = 0;
    try {
      const cleanup = await this.cleanup.cleanupDeletedSessions(limit);
      cleanedSessions = cleanup.cleaned;
      errors.push(...cleanup.errors);
    } catch (error) {
      errors.push(
        error instanceof AgentStoreError
          ? `cleanup sessions: ${error.code}: ${error.message}`
          : 'cleanup sessions: unexpected error',
      );
    }
    return {
      cleanedSessions,
      pendingReleasesConverged,
      pendingReleasesFailed,
      pendingReleasesAbandoned,
      expiredApprovals,
      errors,
    };
  }
}

export interface MaintenanceLoopOptions {
  /** Normal sweep interval in ms; default 30000. */
  intervalMs?: number;
  limit?: number;
  releaseControl?: ControlReleasePort;
  /** Called after every sweep (report.errors lists bounded failures). */
  onReport?: (report: MaintenanceReport) => void;
  /** Called when a sweep unexpectedly throws (a failed Go release is recorded, not thrown). */
  onError?: (error: unknown) => void;
  now?: () => Date;
}

export interface MaintenanceLoop {
  /** Promise of the immediate startup sweep. */
  firstSweep: Promise<MaintenanceReport>;
  /** Run one sweep now (serialized with an in-flight sweep). */
  tick(): Promise<MaintenanceReport>;
  stop(): void;
}

/**
 * B08 convenience loop for E2: runs one sweep IMMEDIATELY at startup (matching
 * the old loop's zero next-maintenance time), then every `intervalMs`. A sweep
 * with errors backs off exponentially (30s..5m); a clean sweep resets the
 * schedule. `stop()` only cancels future timers; the in-flight sweep finishes.
 * Dispatch stays independent: a maintenance error never blocks claiming.
 */
export function startMaintenanceLoop(
  maintenance: MaintenanceStore,
  options: MaintenanceLoopOptions = {},
): MaintenanceLoop {
  let interval = options.intervalMs ?? 30_000;
  if (!Number.isFinite(interval) || interval <= 0) interval = 30_000;
  let stopped = false;
  let failures = 0;
  let timer: ReturnType<typeof setTimeout> | null = null;
  let inFlight: Promise<MaintenanceReport> | null = null;

  const schedule = (delayMs: number): void => {
    if (stopped) return;
    if (timer) clearTimeout(timer);
    timer = setTimeout(() => {
      timer = null;
      void tick();
    }, delayMs);
    // Do not keep the process alive only for maintenance; the HTTP server or
    // scheduler owns the process lifetime.
    if (typeof timer === 'object' && timer !== null && 'unref' in timer) timer.unref();
  };

  const tick = (): Promise<MaintenanceReport> => {
    if (inFlight) return inFlight;
    const run = (async (): Promise<MaintenanceReport> => {
      try {
        const report = await maintenance.runMaintenance({
          limit: options.limit,
          releaseControl: options.releaseControl,
          now: options.now ? options.now() : undefined,
        });
        if (report.errors.length > 0) {
          failures += 1;
          schedule(maintenanceBackoffMs(failures, interval, Math.max(interval, 300_000)));
        } else {
          failures = 0;
          schedule(interval);
        }
        try {
          options.onReport?.(report);
        } catch {
          // A reporting callback must not break the sweep loop.
        }
        return report;
      } catch (error) {
        failures += 1;
        try {
          options.onError?.(error);
        } catch {
          // Ignore observer failures.
        }
        schedule(maintenanceBackoffMs(failures, interval, Math.max(interval, 300_000)));
        throw error;
      } finally {
        inFlight = null;
      }
    })();
    inFlight = run;
    return run;
  };

  const firstSweep = tick();
  // The caller may not await firstSweep; avoid an unhandled rejection if the
  // sweep throws before anyone attaches a handler (tick() still reports it).
  firstSweep.catch(() => undefined);

  return {
    firstSweep,
    tick,
    stop(): void {
      stopped = true;
      if (timer) {
        clearTimeout(timer);
        timer = null;
      }
    },
  };
}

export { maintenanceBackoffMs, releaseBackoffMs };
export { isTerminalRunStatus };
