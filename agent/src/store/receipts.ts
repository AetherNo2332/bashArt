/**
 * Receipt journal: the intent row is written before the owner domain is called,
 * and the stable operation key survives recovery. `beginReceipt` is idempotent
 * for the same request identity (owner, run, call, tool, version, request
 * digest); the same key with a different request, or the same (run, call) under
 * another key, is a conflict. Completion/failure are guarded writes: after a
 * run becomes terminal they fail `lease_lost` and the intent row is retained as
 * unresolved evidence (cleanup keeps the session).
 */
import { AgentStoreError, isUniqueViolation } from './errors.js';
import {
  assertLease,
  lockRun,
  requirePositiveInt,
  requireText,
  validateJsonText,
  type StoreContext,
} from './core.js';
import { RECEIPT_COLUMNS, mapReceipt } from './mappers.js';
import { stamp } from './time.js';
import { toText, type SqlDb, type SqlTx } from './sql.js';
import type {
  BeginReceiptInput,
  BeginReceiptResult,
  LeaseGuard,
  Receipt,
} from './types.js';

function sameRequest(existing: Receipt, input: BeginReceiptInput): boolean {
  return (
    existing.ownerUserId === input.ownerUserId &&
    existing.runId === input.runId &&
    existing.callId === input.callId &&
    existing.toolName === input.toolName &&
    existing.toolVersion === input.toolVersion &&
    existing.requestDigest === input.requestDigest
  );
}

export class ReceiptsStore {
  constructor(private readonly ctx: StoreContext) {}

  private async readReceiptWith(
    db: SqlDb | SqlTx,
    ownerUserId: string,
    operationKey: string,
  ): Promise<Receipt | null> {
    const rows = await db.query<Record<string, unknown>>(
      `SELECT ${RECEIPT_COLUMNS} FROM agent_receipts WHERE operation_key=? AND owner_user_id=?`,
      [operationKey, ownerUserId],
    );
    const row = rows[0];
    return row ? mapReceipt(row) : null;
  }

  private async readReceipt(ownerUserId: string, operationKey: string): Promise<Receipt | null> {
    return this.readReceiptWith(this.ctx.db, ownerUserId, operationKey);
  }

  async getReceipt(ownerUserId: string, operationKey: string): Promise<Receipt> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(operationKey, 'operationKey');
    const receipt = await this.readReceipt(ownerUserId, operationKey);
    if (!receipt) throw new AgentStoreError('not_found', 'receipt not found');
    return receipt;
  }

  /**
   * Write the intent row before any side effect. If the same operation key
   * already exists with the same request identity, returns that row with
   * `created=false` and the caller must reconcile it (never blind-dispatch again
   * when the result is unknown). A different request digest on the same key is
   * a conflict.
   */
  async beginReceipt(guard: LeaseGuard, input: BeginReceiptInput): Promise<BeginReceiptResult> {
    requireText(input.operationKey, 'operationKey');
    requireText(input.ownerUserId, 'ownerUserId');
    requireText(input.runId, 'runId');
    requireText(input.callId, 'callId');
    requireText(input.toolName, 'toolName');
    requirePositiveInt(input.toolVersion, 'toolVersion');
    requireText(input.requestDigest, 'requestDigest');
    const intent = input.intentJson === undefined || input.intentJson.trim() === '' ? '{}' : validateJsonText(input.intentJson, 'intentJson');
    const ctx = this.ctx;
    const now = ctx.now();
    const nowStr = stamp(now);
    try {
      return await ctx.db.transaction(async (tx) => {
        const run = await lockRun(tx, ctx, input.ownerUserId, input.runId);
        assertLease(run, guard, now);
        const existingRows = await tx.query<Record<string, unknown>>(
          `SELECT ${RECEIPT_COLUMNS} FROM agent_receipts WHERE operation_key=? AND owner_user_id=?`,
          [input.operationKey, input.ownerUserId],
        );
        const existingRow = existingRows[0];
        if (existingRow) {
          const existing = mapReceipt(existingRow);
          if (!sameRequest(existing, input)) {
            throw new AgentStoreError('conflict', 'receipt operation key was reused for a different request');
          }
          return { receipt: existing, created: false };
        }
        const byCall = await tx.query<{ operation_key: string }>(
          `SELECT operation_key FROM agent_receipts WHERE run_id=? AND call_id=?`,
          [input.runId, input.callId],
        );
        if (byCall.length > 0) {
          throw new AgentStoreError('conflict', 'run/call already has a receipt under another operation key');
        }
        await tx.run(
          `INSERT INTO agent_receipts
           (operation_key, owner_user_id, run_id, call_id, tool_name, tool_version, request_digest,
            status, intent_json, result_json, created_at, updated_at)
           VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
          [
            input.operationKey,
            input.ownerUserId,
            input.runId,
            input.callId,
            input.toolName,
            input.toolVersion,
            input.requestDigest,
            'intent',
            intent,
            '',
            nowStr,
            nowStr,
          ],
        );
        const created = await this.readReceiptWith(tx, input.ownerUserId, input.operationKey);
        if (!created) throw new AgentStoreError('internal', 'receipt intent was not persisted');
        return { receipt: created, created: true };
      });
    } catch (error) {
      if (isUniqueViolation(error)) {
        const existing = await this.readReceipt(input.ownerUserId, input.operationKey);
        if (existing) {
          if (!sameRequest(existing, input)) {
            throw new AgentStoreError('conflict', 'receipt operation key was reused for a different request');
          }
          return { receipt: existing, created: false };
        }
      }
      throw error;
    }
  }

  /**
   * Store the owner-domain result for an intent row. A repeated completion
   * returns the first stored result; a failed receipt cannot be completed.
   */
  async completeReceipt(
    guard: LeaseGuard,
    ownerUserId: string,
    operationKey: string,
    resultJson: string,
  ): Promise<Receipt> {
    return this.finishReceipt(guard, ownerUserId, operationKey, resultJson, 'succeeded');
  }

  /** Record an explicit terminal failure. A succeeded receipt is immutable. */
  async failReceipt(
    guard: LeaseGuard,
    ownerUserId: string,
    operationKey: string,
    resultJson: string,
  ): Promise<Receipt> {
    return this.finishReceipt(guard, ownerUserId, operationKey, resultJson, 'failed');
  }

  private async finishReceipt(
    guard: LeaseGuard,
    ownerUserId: string,
    operationKey: string,
    resultJson: string,
    target: 'succeeded' | 'failed',
  ): Promise<Receipt> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(operationKey, 'operationKey');
    if (typeof resultJson !== 'string') throw new AgentStoreError('invalid', 'resultJson must be a string');
    const ctx = this.ctx;
    const now = ctx.now();
    const nowStr = stamp(now);
    // Find the run first (consistent lock order: run then receipt row).
    const lookup = await ctx.db.query<{ run_id: string }>(
      `SELECT run_id FROM agent_receipts WHERE operation_key=? AND owner_user_id=?`,
      [operationKey, ownerUserId],
    );
    const lookupRow = lookup[0];
    if (!lookupRow) throw new AgentStoreError('not_found', 'receipt not found');
    return ctx.db.transaction(async (tx) => {
      const run = await lockRun(tx, ctx, ownerUserId, toText(lookupRow.run_id));
      assertLease(run, guard, now);
      const rows = await tx.query<Record<string, unknown>>(
        `SELECT ${RECEIPT_COLUMNS} FROM agent_receipts WHERE operation_key=? AND owner_user_id=?${
          ctx.dialect === 'postgres' ? ' FOR UPDATE' : ''
        }`,
        [operationKey, ownerUserId],
      );
      const row = rows[0];
      if (!row) throw new AgentStoreError('not_found', 'receipt not found');
      const receipt = mapReceipt(row);
      if (target === 'succeeded') {
        if (receipt.status === 'succeeded') return receipt;
        if (receipt.status === 'failed') throw new AgentStoreError('conflict', 'receipt is failed');
      } else {
        if (receipt.status === 'failed') return receipt;
        if (receipt.status === 'succeeded') throw new AgentStoreError('conflict', 'receipt already succeeded');
      }
      const updated = await tx.run(
        `UPDATE agent_receipts SET status=?, result_json=?, updated_at=?
         WHERE operation_key=? AND owner_user_id=? AND status='intent'`,
        [target, resultJson, nowStr, operationKey, ownerUserId],
      );
      if (updated.changes !== 1) throw new AgentStoreError('conflict', 'receipt status changed concurrently');
      const finalRow = (
        await tx.query<Record<string, unknown>>(
          `SELECT ${RECEIPT_COLUMNS} FROM agent_receipts WHERE operation_key=? AND owner_user_id=?`,
          [operationKey, ownerUserId],
        )
      )[0]!;
      return mapReceipt(finalRow);
    });
  }

  /** Owner-scoped intent (not yet succeeded/failed) receipts for a run, oldest first. */
  async listPendingReceipts(ownerUserId: string, runId: string): Promise<Receipt[]> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(runId, 'runId');
    const rows = await this.ctx.db.query<Record<string, unknown>>(
      `SELECT ${RECEIPT_COLUMNS} FROM agent_receipts
       WHERE owner_user_id=? AND run_id=? AND status='intent' ORDER BY created_at, operation_key`,
      [ownerUserId, runId],
    );
    return rows.map(mapReceipt);
  }

  /** Every receipt of one owner's run, in creation order (includes intent rows). */
  async listRunReceipts(ownerUserId: string, runId: string): Promise<Receipt[]> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(runId, 'runId');
    const rows = await this.ctx.db.query<Record<string, unknown>>(
      `SELECT ${RECEIPT_COLUMNS} FROM agent_receipts
       WHERE owner_user_id=? AND run_id=? ORDER BY created_at ASC, operation_key ASC`,
      [ownerUserId, runId],
    );
    return rows.map(mapReceipt);
  }
}
