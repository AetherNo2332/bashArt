/**
 * Approval ledger: one binding row per (run, operation), at most one decision
 * per approval, owner-scoped idempotency keys, and opaque Go credential storage.
 *
 * Security: `Approval.credential` (and credential timestamps) are internal
 * only. `getApprovalView`, `listRunApprovals` and every decision result strip
 * them. Never serialize a raw `Approval` to a client or log it.
 *
 * Write guard: creating an approval, attaching/clearing a credential, deciding
 * and consuming all require a live write generation (`LeaseGuard`), except
 * pure idempotent decision replays (no mutation) and the maintenance expiry
 * sweep (pending -> expired, no run state change).
 */
import { AgentStoreError, isUniqueViolation } from './errors.js';
import {
  assertLease,
  lockRun,
  nowOf,
  requirePositiveInt,
  requireText,
  type StoreContext,
} from './core.js';
import { mapApproval, toApprovalView } from './mappers.js';
import { isBefore, normalizeStamp, stamp } from './time.js';
import { toText, type SqlDb, type SqlTx } from './sql.js';
import type {
  Approval,
  ApprovalView,
  CheckApprovalResult,
  CreateApprovalInput,
  DecideApprovalInput,
  DecideApprovalResult,
  LeaseGuard,
} from './types.js';

const APPROVAL_TABLE_COLUMNS = `id, owner_user_id, run_id, operation_id, target_kind, target_id,
  definition_id, definition_version, tool_name, tool_version, call_digest, binding_digest,
  summary, status, requested_at, expires_at, decided_at, decided_by, updated_at,
  credential, credential_expires_at, credential_updated_at, consumed_at`;

function validateApprovalInput(input: CreateApprovalInput): void {
  requireText(input.id, 'id');
  requireText(input.ownerUserId, 'ownerUserId');
  requireText(input.runId, 'runId');
  requireText(input.operationId, 'operationId');
  requireText(input.targetKind, 'targetKind');
  requireText(input.targetId, 'targetId');
  requireText(input.definitionId, 'definitionId');
  requirePositiveInt(input.definitionVersion, 'definitionVersion');
  requireText(input.toolName, 'toolName');
  requirePositiveInt(input.toolVersion, 'toolVersion');
  requireText(input.callDigest, 'callDigest');
  requireText(input.bindingDigest, 'bindingDigest');
  const expires = normalizeStamp(input.expiresAt);
  if (Number.isNaN(new Date(expires).getTime())) throw new AgentStoreError('invalid', 'expiresAt is invalid');
}

export class ApprovalsStore {
  constructor(private readonly ctx: StoreContext) {}

  private async readApprovalWith(
    db: SqlDb | SqlTx,
    ownerUserId: string,
    approvalId: string,
  ): Promise<Approval> {
    const rows = await db.query<Record<string, unknown>>(
      `SELECT ${APPROVAL_TABLE_COLUMNS} FROM agent_approvals WHERE id=? AND owner_user_id=?`,
      [approvalId, ownerUserId],
    );
    const row = rows[0];
    if (!row) throw new AgentStoreError('not_found', 'approval not found');
    return mapApproval(row);
  }

  private async getApprovalFull(ownerUserId: string, approvalId: string): Promise<Approval> {
    return this.readApprovalWith(this.ctx.db, ownerUserId, approvalId);
  }

  /**
   * Safe owner-scoped read: credential-free view. Use
   * `getApprovalWithCredential` only inside the worker/recovery path.
   */
  async getApproval(ownerUserId: string, approvalId: string): Promise<ApprovalView> {
    return toApprovalView(await this.getApprovalWithCredential(ownerUserId, approvalId));
  }

  /**
   * Full internal record including the opaque credential. INTERNAL ONLY: never
   * return this from an API handler, log it, or serialize it. Prefer
   * `getApproval` (view), `getApprovalView`, or `listRunApprovals`.
   */
  async getApprovalWithCredential(ownerUserId: string, approvalId: string): Promise<Approval> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(approvalId, 'approvalId');
    return this.getApprovalFull(ownerUserId, approvalId);
  }

  async getApprovalView(ownerUserId: string, approvalId: string): Promise<ApprovalView> {
    return this.getApproval(ownerUserId, approvalId);
  }

  /** Owner-scoped approvals for a run, newest last; credential-free views. */
  async listRunApprovals(ownerUserId: string, runId: string): Promise<ApprovalView[]> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(runId, 'runId');
    const rows = await this.ctx.db.query<Record<string, unknown>>(
      `SELECT ${APPROVAL_TABLE_COLUMNS} FROM agent_approvals
       WHERE owner_user_id=? AND run_id=? ORDER BY requested_at, id`,
      [ownerUserId, runId],
    );
    return rows.map((row) => toApprovalView(mapApproval(row)));
  }

  /**
   * Record one pending approval. (run_id, operation_id) is the unique operation
   * slot; repeating it is a conflict. Guarded: the run must be live and held by
   * this generation.
   */
  async createApproval(guard: LeaseGuard, input: CreateApprovalInput): Promise<ApprovalView> {
    validateApprovalInput(input);
    const ctx = this.ctx;
    const now = ctx.now();
    const nowStr = stamp(now);
    const requestedAt = input.requestedAt !== undefined ? normalizeStamp(input.requestedAt) : nowStr;
    const expiresAt = normalizeStamp(input.expiresAt);
    return ctx.db.transaction(async (tx) => {
      const run = await lockRun(tx, ctx, input.ownerUserId, input.runId);
      assertLease(run, guard, now);
      try {
        await tx.run(
          `INSERT INTO agent_approvals
           (id, owner_user_id, run_id, operation_id, target_kind, target_id, definition_id,
            definition_version, tool_name, tool_version, call_digest, binding_digest, summary,
            status, requested_at, expires_at, decided_at, decided_by, updated_at,
            credential, credential_expires_at, credential_updated_at, consumed_at)
           VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
          [
            input.id,
            input.ownerUserId,
            input.runId,
            input.operationId,
            input.targetKind,
            input.targetId,
            input.definitionId,
            input.definitionVersion,
            input.toolName,
            input.toolVersion,
            input.callDigest,
            input.bindingDigest,
            input.summary ?? '',
            'pending',
            requestedAt,
            expiresAt,
            null,
            '',
            nowStr,
            '',
            null,
            null,
            null,
          ],
        );
      } catch (error) {
        if (isUniqueViolation(error)) {
          throw new AgentStoreError('conflict', 'approval already exists for this run and operation');
        }
        throw error;
      }
      return toApprovalView(await this.readApprovalWith(tx, input.ownerUserId, input.id));
    });
  }

  /**
   * Record one user decision (approve/deny) with owner+idempotency-key
   * semantics:
   *  - same owner + key + same approval + same decision -> replay the original
   *    result (no second decision row); for approve, a re-signed credential may
   *    refresh the stored credential when the run still has a live generation;
   *  - same owner + key with a different approval or decision -> `idempotency_conflict`;
   *  - approval already decided the same way -> idempotent replay; differently -> conflict;
   *  - pending approval past `expires_at` -> marked expired and refused.
   * New decisions require a live guard; pure replays do not mutate without one.
   */
  async decideApproval(input: DecideApprovalInput): Promise<DecideApprovalResult> {
    if (input.decision !== 'approve' && input.decision !== 'deny') {
      throw new AgentStoreError('invalid', 'decision must be approve or deny');
    }
    requireText(input.ownerUserId, 'ownerUserId');
    requireText(input.approvalId, 'approvalId');
    requireText(input.idempotencyKey, 'idempotencyKey');
    const ctx = this.ctx;
    const now = nowOf(ctx, input.now);
    const nowStr = stamp(now);
    const credential = input.credential ?? '';
    const credentialExpiresAt =
      input.credentialExpiresAt === undefined || input.credentialExpiresAt === null
        ? null
        : normalizeStamp(input.credentialExpiresAt);
    let expiredNow = false;
    let result: DecideApprovalResult;
    try {
      result = await ctx.db.transaction(async (tx) => {
        // Find the run without locking the approval first (consistent lock order: run then approval).
        const lookup = await tx.query<Record<string, unknown>>(
          `SELECT run_id FROM agent_approvals WHERE id=? AND owner_user_id=?`,
          [input.approvalId, input.ownerUserId],
        );
        const lookupRow = lookup[0];
        if (!lookupRow) throw new AgentStoreError('not_found', 'approval not found');
        const runId = toText(lookupRow['run_id']);
        const run = await lockRun(tx, ctx, input.ownerUserId, runId);
        const approvalRows = await tx.query<Record<string, unknown>>(
          `SELECT ${APPROVAL_TABLE_COLUMNS} FROM agent_approvals WHERE id=? AND owner_user_id=?${
            ctx.dialect === 'postgres' ? ' FOR UPDATE' : ''
          }`,
          [input.approvalId, input.ownerUserId],
        );
        const approvalRow = approvalRows[0];
        if (!approvalRow) throw new AgentStoreError('not_found', 'approval not found');
        let approval = mapApproval(approvalRow);

        const guardValid = (() => {
          try {
            assertLease(run, input.guard, now);
            return true;
          } catch {
            return false;
          }
        })();

        // Replay by owner + idempotency key.
        const byKey = await tx.query<Record<string, unknown>>(
          `SELECT approval_id, decision FROM agent_approval_decisions
           WHERE owner_user_id=? AND idempotency_key=?`,
          [input.ownerUserId, input.idempotencyKey],
        );
        const keyRow = byKey[0];
        if (keyRow) {
          if (toText(keyRow['approval_id']) !== input.approvalId || toText(keyRow['decision']) !== input.decision) {
            throw new AgentStoreError('idempotency_conflict', 'idempotency key was reused for a different approval decision');
          }
          if (input.decision === 'approve' && credential !== '' && guardValid) {
            await tx.run(
              `UPDATE agent_approvals SET credential=?, credential_expires_at=?, credential_updated_at=?
               WHERE id=? AND owner_user_id=?`,
              [credential, credentialExpiresAt, nowStr, input.approvalId, input.ownerUserId],
            );
            approval = mapApproval(
              (
                await tx.query<Record<string, unknown>>(
                  `SELECT ${APPROVAL_TABLE_COLUMNS} FROM agent_approvals WHERE id=? AND owner_user_id=?`,
                  [input.approvalId, input.ownerUserId],
                )
              )[0]!,
            );
          }
          return { approval: toApprovalView(approval), replayed: true };
        }

        // Replay / conflict for an approval that already has a decision row.
        const byApproval = await tx.query<Record<string, unknown>>(
          `SELECT owner_user_id, decision, idempotency_key FROM agent_approval_decisions WHERE approval_id=?`,
          [input.approvalId],
        );
        const approvalDecision = byApproval[0];
        if (approvalDecision) {
          if (toText(approvalDecision['owner_user_id']) !== input.ownerUserId) {
            throw new AgentStoreError('not_found', 'approval not found');
          }
          if (toText(approvalDecision['decision']) !== input.decision) {
            throw new AgentStoreError('conflict', `approval already decided ${toText(approvalDecision['decision'])}`);
          }
          if (input.decision === 'approve' && credential !== '' && guardValid) {
            await tx.run(
              `UPDATE agent_approvals SET credential=?, credential_expires_at=?, credential_updated_at=?
               WHERE id=? AND owner_user_id=?`,
              [credential, credentialExpiresAt, nowStr, input.approvalId, input.ownerUserId],
            );
            approval = mapApproval(
              (
                await tx.query<Record<string, unknown>>(
                  `SELECT ${APPROVAL_TABLE_COLUMNS} FROM agent_approvals WHERE id=? AND owner_user_id=?`,
                  [input.approvalId, input.ownerUserId],
                )
              )[0]!,
            );
          }
          return { approval: toApprovalView(approval), replayed: true };
        }

        // A new decision is a worker-generation write: enforce the live guard.
        assertLease(run, input.guard, now);
        if (approval.status === 'expired') throw new AgentStoreError('approval_expired', 'approval has expired');
        if (approval.status === 'denied') throw new AgentStoreError('approval_denied', 'approval was denied');
        if (approval.status !== 'pending') {
          throw new AgentStoreError('conflict', `approval status is ${approval.status}`);
        }
        if (!isBefore(now, approval.expiresAt)) {
          const expired = await tx.run(
            `UPDATE agent_approvals SET status='expired', updated_at=? WHERE id=? AND owner_user_id=? AND status='pending'`,
            [nowStr, input.approvalId, input.ownerUserId],
          );
          if (expired.changes !== 1) throw new AgentStoreError('conflict', 'approval status changed concurrently');
          expiredNow = true;
          return { approval: toApprovalView(approval), replayed: false };
        }
        const newStatus = input.decision === 'approve' ? 'approved' : 'denied';
        const storedCredential = input.decision === 'approve' ? credential : '';
        const storedCredentialExpires = input.decision === 'approve' ? credentialExpiresAt : null;
        const storedCredentialUpdated = nowStr;
        try {
          await tx.run(
            `INSERT INTO agent_approval_decisions (approval_id, owner_user_id, decision, idempotency_key, decided_at)
             VALUES (?,?,?,?,?)`,
            [input.approvalId, input.ownerUserId, input.decision, input.idempotencyKey, nowStr],
          );
        } catch (error) {
          if (isUniqueViolation(error)) {
            throw new AgentStoreError('idempotency_conflict', 'idempotency key was reused concurrently');
          }
          throw error;
        }
        const updated = await tx.run(
          `UPDATE agent_approvals SET status=?, decided_at=?, decided_by=?, updated_at=?,
             credential=?, credential_expires_at=?, credential_updated_at=?, consumed_at=NULL
           WHERE id=? AND owner_user_id=? AND status='pending'`,
          [
            newStatus,
            nowStr,
            input.ownerUserId,
            nowStr,
            storedCredential,
            storedCredentialExpires,
            storedCredentialUpdated,
            input.approvalId,
            input.ownerUserId,
          ],
        );
        if (updated.changes !== 1) throw new AgentStoreError('conflict', 'approval status changed concurrently');
        const finalRow = (
          await tx.query<Record<string, unknown>>(
            `SELECT ${APPROVAL_TABLE_COLUMNS} FROM agent_approvals WHERE id=? AND owner_user_id=?`,
            [input.approvalId, input.ownerUserId],
          )
        )[0]!;
        return { approval: toApprovalView(mapApproval(finalRow)), replayed: false };
      });
    } catch (error) {
      if (isUniqueViolation(error)) {
        // A concurrent identical decision may have committed first: replay it.
        const rows = await ctx.db.query<Record<string, unknown>>(
          `SELECT approval_id, decision, owner_user_id FROM agent_approval_decisions
           WHERE owner_user_id=? AND idempotency_key=?`,
          [input.ownerUserId, input.idempotencyKey],
        );
        const row = rows[0];
        if (
          row &&
          toText(row['approval_id']) === input.approvalId &&
          toText(row['decision']) === input.decision &&
          toText(row['owner_user_id']) === input.ownerUserId
        ) {
          const approval = await this.getApprovalView(input.ownerUserId, input.approvalId);
          return { approval, replayed: true };
        }
        throw new AgentStoreError('idempotency_conflict', 'idempotency key was reused concurrently');
      }
      throw error;
    }
    if (expiredNow) throw new AgentStoreError('approval_expired', 'approval has expired');
    return result;
  }

  /**
   * Store-side execution gate: only the owner's approved, unexpired decision
   * bound to exactly this binding digest, with a stored credential, may proceed.
   * Does not consume the approval.
   */
  async checkApproval(
    ownerUserId: string,
    approvalId: string,
    bindingDigest: string,
    nowOverride?: Date,
  ): Promise<CheckApprovalResult> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(approvalId, 'approvalId');
    requireText(bindingDigest, 'bindingDigest');
    const now = nowOf(this.ctx, nowOverride);
    const approval = await this.getApprovalFull(ownerUserId, approvalId);
    if (approval.bindingDigest !== bindingDigest) {
      throw new AgentStoreError('approval_mismatch', 'approval binding does not match this call');
    }
    switch (approval.status) {
      case 'approved': {
        if (!isBefore(now, approval.expiresAt)) {
          throw new AgentStoreError('approval_expired', 'approval has expired');
        }
        if (approval.decidedAt === null) {
          throw new AgentStoreError('approval_mismatch', 'approval has no decision timestamp');
        }
        if (approval.credential === '') {
          throw new AgentStoreError('approval_invalid', 'approval has no stored credential');
        }
        if (approval.credentialExpiresAt !== null && !isBefore(now, approval.credentialExpiresAt)) {
          throw new AgentStoreError('approval_expired', 'approval credential has expired');
        }
        return {
          approval: toApprovalView(approval),
          credential: approval.credential,
          alreadyConsumed: approval.consumedAt !== null,
        };
      }
      case 'denied':
        throw new AgentStoreError('approval_denied', 'approval was denied');
      case 'expired':
        throw new AgentStoreError('approval_expired', 'approval has expired');
      case 'pending':
        throw new AgentStoreError('approval_pending', 'approval is still pending');
      default:
        throw new AgentStoreError('approval_denied', 'approval is not approved');
    }
  }

  /**
   * Consume an approved credential for its bound operation. Guarded and
   * idempotent for the same approval (the approval is bound to exactly one
   * operation id); it records `consumed_at` for audit and returns the opaque
   * credential to forward to Go `tools/invoke`. A retry after an unknown result
   * must use the receipt/platform lookup instead of invoking again.
   */
  async consumeApproval(input: {
    guard: LeaseGuard;
    ownerUserId: string;
    approvalId: string;
    bindingDigest: string;
    now?: Date;
  }): Promise<CheckApprovalResult> {
    requireText(input.ownerUserId, 'ownerUserId');
    requireText(input.approvalId, 'approvalId');
    requireText(input.bindingDigest, 'bindingDigest');
    const ctx = this.ctx;
    const now = nowOf(ctx, input.now);
    const nowStr = stamp(now);
    return ctx.db.transaction(async (tx) => {
      const lookup = await tx.query<Record<string, unknown>>(
        `SELECT run_id FROM agent_approvals WHERE id=? AND owner_user_id=?`,
        [input.approvalId, input.ownerUserId],
      );
      const lookupRow = lookup[0];
      if (!lookupRow) throw new AgentStoreError('not_found', 'approval not found');
      const run = await lockRun(tx, ctx, input.ownerUserId, toText(lookupRow['run_id']));
      assertLease(run, input.guard, now);
      const rows = await tx.query<Record<string, unknown>>(
        `SELECT ${APPROVAL_TABLE_COLUMNS} FROM agent_approvals WHERE id=? AND owner_user_id=?${
          ctx.dialect === 'postgres' ? ' FOR UPDATE' : ''
        }`,
        [input.approvalId, input.ownerUserId],
      );
      const row = rows[0];
      if (!row) throw new AgentStoreError('not_found', 'approval not found');
      const approval = mapApproval(row);
      if (approval.bindingDigest !== input.bindingDigest) {
        throw new AgentStoreError('approval_mismatch', 'approval binding does not match this call');
      }
      if (approval.status !== 'approved') {
        if (approval.status === 'pending') throw new AgentStoreError('approval_pending', 'approval is still pending');
        if (approval.status === 'expired') throw new AgentStoreError('approval_expired', 'approval has expired');
        throw new AgentStoreError('approval_denied', 'approval was denied');
      }
      if (!isBefore(now, approval.expiresAt)) throw new AgentStoreError('approval_expired', 'approval has expired');
      if (approval.credential === '') throw new AgentStoreError('approval_invalid', 'approval has no stored credential');
      if (approval.credentialExpiresAt !== null && !isBefore(now, approval.credentialExpiresAt)) {
        throw new AgentStoreError('approval_expired', 'approval credential has expired');
      }
      if (approval.consumedAt !== null) {
        return { approval: toApprovalView(approval), credential: approval.credential, alreadyConsumed: true };
      }
      const updated = await tx.run(
        `UPDATE agent_approvals SET consumed_at=?, updated_at=?
         WHERE id=? AND owner_user_id=? AND status='approved' AND consumed_at IS NULL`,
        [nowStr, nowStr, input.approvalId, input.ownerUserId],
      );
      if (updated.changes !== 1) throw new AgentStoreError('conflict', 'approval changed concurrently');
      const finalRow = (
        await tx.query<Record<string, unknown>>(
          `SELECT ${APPROVAL_TABLE_COLUMNS} FROM agent_approvals WHERE id=? AND owner_user_id=?`,
          [input.approvalId, input.ownerUserId],
        )
      )[0]!;
      const finalApproval = mapApproval(finalRow);
      return { approval: toApprovalView(finalApproval), credential: finalApproval.credential, alreadyConsumed: false };
    });
  }

  /**
   * Maintenance expiry sweep: pending approvals whose `expires_at` has passed
   * become `expired`, so cleanup is not blocked forever by an approval nobody
   * will decide. No run state changes; returns the number of rows expired.
   */
  async expirePendingApprovals(limit = 100, nowOverride?: Date): Promise<number> {
    let bounded = limit;
    if (bounded <= 0) bounded = 100;
    if (bounded > 500) bounded = 500;
    const nowStr = stamp(nowOf(this.ctx, nowOverride));
    const rows = await this.ctx.db.query<{ id: string; owner_user_id: string }>(
      `SELECT id, owner_user_id FROM agent_approvals
       WHERE status='pending' AND expires_at <= ? ORDER BY expires_at ASC, id ASC LIMIT ?`,
      [nowStr, bounded],
    );
    let expired = 0;
    for (const row of rows) {
      const result = await this.ctx.db.run(
        `UPDATE agent_approvals SET status='expired', updated_at=?
         WHERE id=? AND owner_user_id=? AND status='pending' AND expires_at <= ?`,
        [nowStr, toText(row.id), toText(row.owner_user_id), nowStr],
      );
      expired += result.changes;
    }
    return expired;
  }
}
