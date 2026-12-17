/**
 * Soft-delete cleanup (E1-E3). A deleted session is purged only when no durable
 * evidence remains:
 *  - no live run (non-terminal);
 *  - no unresolved receipt (status not succeeded/failed; `intent`/unknown block);
 *  - no unresolved approval (pending/unknown; expired, denied, approved do not block);
 *  - no bound control Task whose release has not converged (`pending`,
 *    `abandoned`, or a missing release state block; only `released` unblocks);
 *  - the injected `RunOccupancy` gate says no non-terminal Task is bound to any
 *    run (busy or error keeps the evidence).
 *
 * Task/billing rows and provider_succeeded/result-persistence evidence live in
 * their owning domains and are never read or deleted here. The pass is
 * idempotent and keyset-paged; a session is counted cleaned only by the
 * transaction that actually deletes its delete-marked row, so concurrent passes
 * cannot double count.
 */
import { AgentStoreError } from './errors.js';
import { requireText, type StoreContext } from './core.js';
import { toInt, toText, type SqlDb, type SqlTx } from './sql.js';
import type { RunOccupancy } from './types.js';

export const CLEANUP_PAGE_SIZE = 50;
export const CLEANUP_MAX_SCAN = 2000;

interface DeletedTarget {
  id: string;
  ownerUserId: string;
  updatedAt: string;
}

interface BlockedRunRow {
  id: string;
  status: string;
  controlTaskId: string;
  controlReleaseState: string;
}

export interface CleanupReport {
  cleaned: number;
  errors: string[];
}

function safeError(error: unknown): string {
  if (error instanceof AgentStoreError) return `${error.code}: ${error.message}`;
  return 'unexpected cleanup error';
}

export class CleanupStore {
  constructor(private readonly ctx: StoreContext) {}

  private async listDeletedTargets(cursorUpdated: string, cursorId: string, limit: number): Promise<DeletedTarget[]> {
    const rows = await this.ctx.db.query<Record<string, unknown>>(
      `SELECT id, user_id, updated_at FROM agent_sessions
       WHERE deleted_at IS NOT NULL AND (updated_at > ? OR (updated_at = ? AND id > ?))
       ORDER BY updated_at ASC, id ASC LIMIT ?`,
      [cursorUpdated, cursorUpdated, cursorId, limit],
    );
    return rows.map((row) => ({
      id: toText(row['id']),
      ownerUserId: toText(row['user_id']),
      updatedAt: toText(row['updated_at']),
    }));
  }

  /**
   * Bounded, idempotent pass over soft-deleted sessions. Retained rows keep
   * their delete marker and are retried on the next pass. Errors are collected
   * per target (a failing target never blocks other owners' sessions).
   */
  async cleanupDeletedSessions(limit = 50): Promise<CleanupReport> {
    let bounded = limit;
    if (bounded <= 0) bounded = 50;
    if (bounded > 500) bounded = 500;
    let cleaned = 0;
    let scanned = 0;
    const errors: string[] = [];
    let cursorUpdated = '';
    let cursorId = '';
    while (cleaned < bounded && scanned < CLEANUP_MAX_SCAN) {
      let page: DeletedTarget[];
      try {
        page = await this.listDeletedTargets(cursorUpdated, cursorId, CLEANUP_PAGE_SIZE);
      } catch (error) {
        errors.push(safeError(error));
        break;
      }
      if (page.length === 0) break;
      for (const target of page) {
        if (cleaned >= bounded || scanned >= CLEANUP_MAX_SCAN) break;
        scanned += 1;
        cursorUpdated = target.updatedAt;
        cursorId = target.id;
        try {
          const done = await this.cleanupDeletedTarget(target.ownerUserId, target.id);
          if (done) cleaned += 1;
        } catch (error) {
          errors.push(safeError(error));
        }
      }
    }
    return { cleaned, errors };
  }

  /**
   * Attempt the purge for one already soft-deleted session of the owner.
   * Returns false when the session is not deleted or still has unresolved
   * evidence; true when it was purged (or is already gone).
   */
  async cleanupSession(ownerUserId: string, sessionId: string): Promise<boolean> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(sessionId, 'sessionId');
    const rows = await this.ctx.db.query<{ deleted_at: string | null }>(
      `SELECT deleted_at FROM agent_sessions WHERE id=? AND user_id=?`,
      [sessionId, ownerUserId],
    );
    const row = rows[0];
    if (!row) return true;
    if (row.deleted_at === null || row.deleted_at === undefined || row.deleted_at === '') return false;
    return this.cleanupDeletedTarget(ownerUserId, sessionId);
  }

  private async cleanupDeletedTarget(ownerUserId: string, sessionId: string): Promise<boolean> {
    // Phase 1: read Agent-side evidence and ask the Task occupancy gate OUTSIDE
    // any write transaction (the gate may use a different pool and must never
    // wait on this transaction's connection).
    const first = await this.blockedRuns(this.ctx.db, ownerUserId, sessionId);
    if (first.blocked) return false;
    for (const runId of first.runIds) {
      let busy: boolean;
      try {
        busy = await this.ctx.runOccupancy(ownerUserId, runId);
      } catch (error) {
        throw new AgentStoreError('unavailable', 'run task occupancy is unknown; retaining evidence', {
          cause: error,
        });
      }
      if (busy) return false;
    }

    // Phase 2: re-check Agent evidence and purge atomically. A terminal run
    // cannot create new Tasks, so the occupancy answer stays valid for this
    // short window. Deleting the delete-marked session row is the claim: only
    // the transaction that removes it reports done.
    const ctx = this.ctx;
    return ctx.db.transaction(async (tx) => {
      const again = await this.blockedRuns(tx, ownerUserId, sessionId);
      if (again.blocked) return false;
      const deleted = await tx.run(
        `DELETE FROM agent_sessions WHERE user_id=? AND id=? AND deleted_at IS NOT NULL`,
        [ownerUserId, sessionId],
      );
      if (deleted.changes === 0) return false;
      for (const runId of again.runIds) {
        await this.purgeRunTx(tx, ownerUserId, runId);
      }
      for (const statement of [
        `DELETE FROM agent_messages WHERE user_id=? AND session_id=?`,
        `DELETE FROM agent_session_queues WHERE user_id=? AND session_id=?`,
        `DELETE FROM agent_send_requests WHERE user_id=? AND session_id=?`,
        `DELETE FROM agent_session_delegations WHERE user_id=? AND session_id=?`,
      ]) {
        await tx.run(statement, [ownerUserId, sessionId]);
      }
      return true;
    });
  }

  private async blockedRuns(
    db: SqlDb | SqlTx,
    ownerUserId: string,
    sessionId: string,
  ): Promise<{ runIds: string[]; blocked: boolean }> {
    const rows = await db.query<Record<string, unknown>>(
      `SELECT id, status, control_task_id, control_release_state FROM agent_runs
       WHERE session_id=? AND user_id=?`,
      [sessionId, ownerUserId],
    );
    const runs: BlockedRunRow[] = rows.map((row) => ({
      id: toText(row['id']),
      status: toText(row['status']),
      controlTaskId: toText(row['control_task_id']),
      controlReleaseState: toText(row['control_release_state']),
    }));
    const runIds: string[] = [];
    for (const run of runs) {
      if (run.status !== 'succeeded' && run.status !== 'failed' && run.status !== 'canceled') {
        // Still executing: keep the marker for a later pass.
        return { runIds: [], blocked: true };
      }
      runIds.push(run.id);
    }
    for (const runId of runIds) {
      if (await this.receiptUnresolvedExists(db, ownerUserId, runId)) return { runIds: [], blocked: true };
      if (await this.approvalUnresolvedExists(db, ownerUserId, runId)) return { runIds: [], blocked: true };
      if (await this.controlTaskUnreleased(db, ownerUserId, runId)) return { runIds: [], blocked: true };
    }
    return { runIds, blocked: false };
  }

  private async receiptUnresolvedExists(db: SqlDb | SqlTx, ownerUserId: string, runId: string): Promise<boolean> {
    const rows = await db.query<{ present: number }>(
      `SELECT 1 AS present FROM agent_receipts
       WHERE owner_user_id=? AND run_id=? AND status NOT IN ('succeeded','failed') LIMIT 1`,
      [ownerUserId, runId],
    );
    return rows.length > 0;
  }

  private async approvalUnresolvedExists(db: SqlDb | SqlTx, ownerUserId: string, runId: string): Promise<boolean> {
    const rows = await db.query<{ present: number }>(
      `SELECT 1 AS present FROM agent_approvals
       WHERE owner_user_id=? AND run_id=? AND status NOT IN ('approved','denied','expired') LIMIT 1`,
      [ownerUserId, runId],
    );
    return rows.length > 0;
  }

  private async controlTaskUnreleased(db: SqlDb | SqlTx, ownerUserId: string, runId: string): Promise<boolean> {
    const rows = await db.query<{ control_task_id: string; control_release_state: string }>(
      `SELECT control_task_id, control_release_state FROM agent_runs WHERE id=? AND user_id=?`,
      [runId, ownerUserId],
    );
    const row = rows[0];
    if (!row) return false;
    const taskId = toText(row.control_task_id);
    const releaseState = toText(row.control_release_state);
    if (taskId === '' && releaseState === '') return false;
    return releaseState !== 'released';
  }

  private async purgeRunTx(tx: SqlTx, ownerUserId: string, runId: string): Promise<void> {
    const steps: Array<{ sql: string; params: (string | number)[] }> = [
      {
        sql: `DELETE FROM agent_approval_decisions
              WHERE approval_id IN (SELECT id FROM agent_approvals WHERE owner_user_id=? AND run_id=?)`,
        params: [ownerUserId, runId],
      },
      { sql: `DELETE FROM agent_approvals WHERE owner_user_id=? AND run_id=?`, params: [ownerUserId, runId] },
      { sql: `DELETE FROM agent_receipts WHERE owner_user_id=? AND run_id=?`, params: [ownerUserId, runId] },
      {
        sql: `DELETE FROM agent_run_events WHERE run_id=? AND run_id IN (SELECT id FROM agent_runs WHERE user_id=?)`,
        params: [runId, ownerUserId],
      },
      {
        sql: `DELETE FROM agent_run_snapshots WHERE run_id=? AND run_id IN (SELECT id FROM agent_runs WHERE user_id=?)`,
        params: [runId, ownerUserId],
      },
      {
        sql: `DELETE FROM agent_run_checkpoints WHERE run_id=? AND run_id IN (SELECT id FROM agent_runs WHERE user_id=?)`,
        params: [runId, ownerUserId],
      },
      { sql: `DELETE FROM agent_runs WHERE user_id=? AND id=?`, params: [ownerUserId, runId] },
    ];
    for (const step of steps) {
      await tx.run(step.sql, step.params);
    }
  }
}

export type { RunOccupancy };
