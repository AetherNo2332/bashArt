/**
 * Per-session latest restricted user delegation (opaque token).
 *
 * The token is stored only so a restarted Node worker can continue a session's
 * user-scoped platform calls; it is never returned by a public API, never
 * logged and never put into an event payload. `getSessionDelegation` returns
 * the stored token for internal worker use only.
 */
import { AgentStoreError, isUniqueViolation } from './errors.js';
import { requireText, type StoreContext } from './core.js';
import { DELEGATION_COLUMNS, mapDelegation } from './mappers.js';
import type { SqlDb, SqlTx } from './sql.js';
import { isBefore, normalizeStamp, stamp } from './time.js';
import type { SaveSessionDelegationInput, SessionDelegation } from './types.js';

export class DelegationsStore {
  constructor(private readonly ctx: StoreContext) {}

  private async readWith(
    db: SqlDb | SqlTx,
    ownerUserId: string,
    sessionId: string,
  ): Promise<SessionDelegation | null> {
    const rows = await db.query<Record<string, unknown>>(
      `SELECT ${DELEGATION_COLUMNS} FROM agent_session_delegations WHERE session_id=? AND user_id=?`,
      [sessionId, ownerUserId],
    );
    const row = rows[0];
    return row ? mapDelegation(row) : null;
  }

  private async read(ownerUserId: string, sessionId: string): Promise<SessionDelegation | null> {
    return this.readWith(this.ctx.db, ownerUserId, sessionId);
  }

  /**
   * Store/replace the latest delegation for an owner's live session. The
   * session must exist for the same owner; a session owned by someone else is
   * `not_found` (no existence leak).
   */
  async saveSessionDelegation(input: SaveSessionDelegationInput): Promise<SessionDelegation> {
    requireText(input.sessionId, 'sessionId');
    requireText(input.ownerUserId, 'ownerUserId');
    requireText(input.delegation, 'delegation');
    const now = input.now ?? this.ctx.now();
    const nowStr = stamp(now);
    const issuedAt = input.issuedAt === undefined ? nowStr : normalizeStamp(input.issuedAt);
    const expiresAt = normalizeStamp(input.expiresAt);
    const ctx = this.ctx;
    try {
      return await ctx.db.transaction(async (tx) => {
      const sessions = await tx.query<{ deleted_at: string | null }>(
        `SELECT deleted_at FROM agent_sessions WHERE id=? AND user_id=?`,
        [input.sessionId, input.ownerUserId],
      );
      const sessionRow = sessions[0];
      if (!sessionRow) throw new AgentStoreError('not_found', 'session not found');
      if (sessionRow.deleted_at !== null && sessionRow.deleted_at !== undefined && sessionRow.deleted_at !== '') {
        throw new AgentStoreError('not_found', 'session not found');
      }
      const existing = await this.readWith(tx, input.ownerUserId, input.sessionId);
      if (existing) {
        await tx.run(
          `UPDATE agent_session_delegations SET delegation=?, issued_at=?, expires_at=?, updated_at=?
           WHERE session_id=? AND user_id=?`,
          [input.delegation, issuedAt, expiresAt, nowStr, input.sessionId, input.ownerUserId],
        );
      } else {
        await tx.run(
          `INSERT INTO agent_session_delegations (session_id, user_id, delegation, issued_at, expires_at, updated_at)
           VALUES (?,?,?,?,?,?)`,
          [input.sessionId, input.ownerUserId, input.delegation, issuedAt, expiresAt, nowStr],
        );
      }
      const saved = await this.readWith(tx, input.ownerUserId, input.sessionId);
      if (!saved) throw new AgentStoreError('internal', 'delegation was not persisted');
      return saved;
      });
    } catch (error) {
      if (isUniqueViolation(error)) throw new AgentStoreError('conflict', 'session delegation changed concurrently');
      throw error;
    }
  }

  /** Internal worker read; returns the stored token even if it has expired (caller checks validity). */
  async getSessionDelegation(ownerUserId: string, sessionId: string): Promise<SessionDelegation | null> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(sessionId, 'sessionId');
    return this.read(ownerUserId, sessionId);
  }

  /** Returns the delegation only when `now < expires_at`; otherwise null (fail closed). */
  async getValidSessionDelegation(
    ownerUserId: string,
    sessionId: string,
    nowOverride?: Date,
  ): Promise<SessionDelegation | null> {
    const delegation = await this.getSessionDelegation(ownerUserId, sessionId);
    if (!delegation) return null;
    const now = nowOverride ?? this.ctx.now();
    return isBefore(now, delegation.expiresAt) ? delegation : null;
  }

  async deleteSessionDelegation(ownerUserId: string, sessionId: string): Promise<boolean> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(sessionId, 'sessionId');
    const result = await this.ctx.db.run(
      `DELETE FROM agent_session_delegations WHERE session_id=? AND user_id=?`,
      [sessionId, ownerUserId],
    );
    return result.changes > 0;
  }
}
