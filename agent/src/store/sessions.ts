/**
 * Sessions, queue control, queued messages and atomic first-send idempotency.
 *
 * Owner gating (E1): new sends, continuations, resumes, promotions and claims
 * refuse when the trusted owner gate says inactive. Pausing stays allowed,
 * edit/withdraw stay allowed, and a committed send replays from its durable
 * receipt even after the account was suspended.
 */
import { AgentStoreError, isUniqueViolation } from './errors.js';
import {
  requireActiveOwner,
  requireNonNegativeInt,
  requireText,
  validateJsonText,
  type StoreContext,
} from './core.js';
import {
  MESSAGE_COLUMNS,
  QUEUE_COLUMNS,
  SESSION_COLUMNS,
  mapMessage,
  mapQueue,
  mapSession,
} from './mappers.js';
import { toInt, toText, type SqlDb, type SqlTx } from './sql.js';
import { stamp } from './time.js';
import type {
  CreateSessionInput,
  DispatchableMessage,
  EditQueuedMessageInput,
  Message,
  Queue,
  SendInput,
  SendOutput,
  Session,
  UpdateQueueInput,
} from './types.js';

export function titleFromText(text: string): string {
  const normalized = text.trim().split(/\s+/).filter(Boolean).join(' ');
  const chars = [...normalized].slice(0, 60).join('');
  return chars === '' ? 'untitled' : chars;
}

function truth(value: boolean): number {
  return value ? 1 : 0;
}

function encodeSessionCursor(updatedAt: string, id: string): string {
  return Buffer.from(`${updatedAt}|${id}`, 'utf8').toString('base64url');
}

function decodeSessionCursor(cursor: string): { updatedAt: string; id: string } {
  let raw: string;
  try {
    raw = Buffer.from(cursor, 'base64url').toString('utf8');
  } catch {
    throw new AgentStoreError('invalid', 'invalid session cursor');
  }
  const index = raw.indexOf('|');
  if (index <= 0 || index === raw.length - 1) throw new AgentStoreError('invalid', 'invalid session cursor');
  const updatedAt = raw.slice(0, index);
  const id = raw.slice(index + 1);
  if (Number.isNaN(new Date(updatedAt).getTime())) throw new AgentStoreError('invalid', 'invalid session cursor');
  return { updatedAt, id };
}

export async function loadLiveSession(
  db: SqlDb | SqlTx,
  ctx: StoreContext,
  ownerUserId: string,
  sessionId: string,
): Promise<Session> {
  const rows = await db.query<Record<string, unknown>>(
    `SELECT ${SESSION_COLUMNS} FROM agent_sessions WHERE id=? AND user_id=?`,
    [sessionId, ownerUserId],
  );
  const row = rows[0];
  if (!row) throw new AgentStoreError('not_found', 'session not found');
  const session = mapSession(row);
  if (session.deletedAt !== null) throw new AgentStoreError('not_found', 'session not found');
  return session;
}

export async function loadQueue(
  db: SqlDb | SqlTx,
  ctx: StoreContext,
  ownerUserId: string,
  sessionId: string,
): Promise<Queue> {
  const rows = await db.query<Record<string, unknown>>(
    `SELECT ${QUEUE_COLUMNS} FROM agent_session_queues WHERE session_id=? AND user_id=?`,
    [sessionId, ownerUserId],
  );
  const row = rows[0];
  if (!row) throw new AgentStoreError('not_found', 'session queue not found');
  return mapQueue(row);
}

export async function loadMessage(
  db: SqlDb | SqlTx,
  ctx: StoreContext,
  ownerUserId: string,
  messageId: string,
): Promise<Message> {
  const rows = await db.query<Record<string, unknown>>(
    `SELECT ${MESSAGE_COLUMNS} FROM agent_messages WHERE id=? AND user_id=?`,
    [messageId, ownerUserId],
  );
  const row = rows[0];
  if (!row) throw new AgentStoreError('not_found', 'message not found');
  return mapMessage(row);
}

interface SendRequestRecord {
  fingerprint: string;
  sessionId: string;
  messageId: string;
  revision: number;
}

async function lookupSendRequest(
  db: SqlDb | SqlTx,
  ownerUserId: string,
  idempotencyKey: string,
): Promise<SendRequestRecord | null> {
  const rows = await db.query<Record<string, unknown>>(
    `SELECT fingerprint, session_id, message_id, revision FROM agent_send_requests
     WHERE user_id=? AND idempotency_key=?`,
    [ownerUserId, idempotencyKey],
  );
  const row = rows[0];
  if (!row) return null;
  return {
    fingerprint: toText(row['fingerprint']),
    sessionId: toText(row['session_id']),
    messageId: toText(row['message_id']),
    revision: toInt(row['revision']),
  };
}

export class SessionsStore {
  constructor(private readonly ctx: StoreContext) {}

  /**
   * Answer a retry of a committed send without resolving definitions or
   * re-authorizing a new write. Same key + different body -> `idempotency_conflict`.
   */
  async lookupSendReplay(ownerUserId: string, idempotencyKey: string, fingerprint: string): Promise<SendOutput | null> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(idempotencyKey, 'idempotencyKey');
    requireText(fingerprint, 'fingerprint');
    const record = await lookupSendRequest(this.ctx.db, ownerUserId, idempotencyKey);
    if (!record) return null;
    if (record.fingerprint !== fingerprint) {
      throw new AgentStoreError('idempotency_conflict', 'idempotency key was reused with a different body');
    }
    return { sessionId: record.sessionId, messageId: record.messageId, revision: record.revision, replayed: true };
  }

  /**
   * Atomic first-send / continuation transaction. Creates session + queue +
   * message + send_request together (no Run is inserted). The idempotency key is
   * owner-scoped. Replays never need the owner gate; new work does.
   */
  async sendFirst(input: SendInput): Promise<SendOutput> {
    requireText(input.ownerUserId, 'ownerUserId');
    requireText(input.idempotencyKey, 'idempotencyKey');
    requireText(input.fingerprint, 'fingerprint');
    requireText(input.text, 'text');
    if (!input.sessionId) {
      requireText(input.scopeType, 'scopeType');
      requireText(input.scopeId, 'scopeId');
      requireText(input.definitionId, 'definitionId');
      if (typeof input.definitionVersion !== 'number' || !Number.isInteger(input.definitionVersion) || input.definitionVersion < 1) {
        throw new AgentStoreError('invalid', 'definitionVersion must be a positive integer');
      }
    }
    const replay = await this.lookupSendReplay(input.ownerUserId, input.idempotencyKey, input.fingerprint);
    if (replay) return replay;

    await requireActiveOwner(this.ctx, input.ownerUserId, input.ownerActive);

    const ctx = this.ctx;
    const owner = input.ownerUserId;
    try {
      return await ctx.db.transaction(async (tx) => {
        // 1. Idempotency check inside the same transaction.
        const existing = await lookupSendRequest(tx, owner, input.idempotencyKey);
        if (existing) {
          if (existing.fingerprint !== input.fingerprint) {
            throw new AgentStoreError('idempotency_conflict', 'idempotency key was reused with a different body');
          }
          return { sessionId: existing.sessionId, messageId: existing.messageId, revision: existing.revision, replayed: true };
        }

        const now = ctx.now();
        const nowStr = stamp(now);
        let sessionId = input.sessionId ?? '';
        if (!sessionId) {
          sessionId = await ctx.newId();
          const title = input.title && input.title.trim() !== '' ? input.title : titleFromText(input.text);
          await tx.run(
            `INSERT INTO agent_sessions
             (id, user_id, scope_type, scope_id, definition_id, definition_version, title, status,
              created_at, updated_at, archived_at, deleted_at)
             VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
            [
              sessionId,
              owner,
              input.scopeType!,
              input.scopeId!,
              input.definitionId!,
              input.definitionVersion!,
              title,
              'active',
              nowStr,
              nowStr,
              null,
              null,
            ],
          );
          await tx.run(
            `INSERT INTO agent_session_queues (session_id, user_id, paused, revision, active_run_id, updated_at)
             VALUES (?,?,?,?,?,?)`,
            [sessionId, owner, 0, 0, '', nowStr],
          );
        } else {
          const session = await loadLiveSession(tx, ctx, owner, sessionId);
          if (session.status !== 'active') {
            throw new AgentStoreError('conflict', `session is ${session.status}`);
          }
          if (input.scopeType !== undefined && input.scopeType !== '') {
            if (input.scopeType !== session.scopeType || (input.scopeId ?? '') !== session.scopeId) {
              throw new AgentStoreError('conflict', 'scope does not match the session');
            }
          }
          if (input.definitionId !== undefined && input.definitionId !== '') {
            if (input.definitionId !== session.definitionId || (input.definitionVersion ?? 0) !== session.definitionVersion) {
              throw new AgentStoreError('conflict', 'definition does not match the session binding');
            }
          }
        }

        // 2. Queue limits + revision CAS + message insert.
        const queue = await loadQueue(tx, ctx, owner, sessionId);
        if (input.maxQueuePerSession !== undefined && input.maxQueuePerSession > 0) {
          const sessionCountRows = await tx.query<Record<string, unknown>>(
            `SELECT COUNT(*) AS n FROM agent_messages WHERE session_id=? AND user_id=? AND status IN ('queued','claimed')`,
            [sessionId, owner],
          );
          if (toInt(sessionCountRows[0]?.["n"]) >= input.maxQueuePerSession) {
            throw new AgentStoreError('conflict', `session queue limit reached (${input.maxQueuePerSession})`);
          }
        }
        if (input.maxQueuePerUser !== undefined && input.maxQueuePerUser > 0) {
          const userCountRows = await tx.query<Record<string, unknown>>(
            `SELECT COUNT(*) AS n FROM agent_messages WHERE user_id=? AND status IN ('queued','claimed')`,
            [owner],
          );
          if (toInt(userCountRows[0]?.["n"]) >= input.maxQueuePerUser) {
            throw new AgentStoreError('conflict', `user queue limit reached (${input.maxQueuePerUser})`);
          }
        }
        const newRevision = queue.revision + 1;
        const messageId = await ctx.newId();
        const selections = input.selectionsJson && input.selectionsJson.trim() !== '' ? input.selectionsJson : '[]';
        const skillIds = input.skillIdsJson && input.skillIdsJson.trim() !== '' ? input.skillIdsJson : '[]';
        const skillVersions =
          input.skillVersionsJson && input.skillVersionsJson.trim() !== ''
            ? validateJsonText(input.skillVersionsJson, 'skillVersionsJson')
            : '{}';
        await tx.run(
          `INSERT INTO agent_messages
           (id, session_id, user_id, text, selections_json, model_id, reasoning_level, skill_ids_json, skill_versions_json, budget_microcredits,
            status, mode, revision, promoted, created_at, updated_at)
           VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
          [
            messageId,
            sessionId,
            owner,
            input.text,
            selections,
            input.modelId ?? '',
            input.reasoningLevel ?? '',
            skillIds,
            skillVersions,
            input.budgetMicrocredits ?? 0,
            'queued',
            input.mode ?? '',
            newRevision,
            0,
            nowStr,
            nowStr,
          ],
        );
        const updated = await tx.run(
          `UPDATE agent_session_queues SET revision=?, updated_at=?
           WHERE session_id=? AND user_id=? AND revision=?`,
          [newRevision, nowStr, sessionId, owner, queue.revision],
        );
        if (updated.changes !== 1) throw new AgentStoreError('conflict', 'queue revision changed concurrently');
        await tx.run(`UPDATE agent_sessions SET updated_at=? WHERE id=? AND user_id=?`, [nowStr, sessionId, owner]);

        // 3. Idempotency record commits with the message.
        await tx.run(
          `INSERT INTO agent_send_requests
           (user_id, idempotency_key, fingerprint, session_id, message_id, run_id, revision, created_at)
           VALUES (?,?,?,?,?,?,?,?)`,
          [owner, input.idempotencyKey, input.fingerprint, sessionId, messageId, '', newRevision, nowStr],
        );
        return { sessionId, messageId, revision: newRevision, replayed: false };
      });
    } catch (error) {
      // A concurrent request for the same (owner, key) may have committed while
      // this transaction was losing the unique insert: answer as its replay.
      if (isUniqueViolation(error) || (error instanceof AgentStoreError && error.code === 'conflict')) {
        const record = await lookupSendRequest(ctx.db, owner, input.idempotencyKey);
        if (record) {
          if (record.fingerprint !== input.fingerprint) {
            throw new AgentStoreError('idempotency_conflict', 'idempotency key was reused with a different body');
          }
          return { sessionId: record.sessionId, messageId: record.messageId, revision: record.revision, replayed: true };
        }
      }
      throw error;
    }
  }

  async createSession(input: CreateSessionInput): Promise<Session> {
    requireText(input.ownerUserId, 'ownerUserId');
    requireText(input.scopeType, 'scopeType');
    requireText(input.scopeId, 'scopeId');
    requireText(input.definitionId, 'definitionId');
    if (typeof input.definitionVersion !== 'number' || !Number.isInteger(input.definitionVersion) || input.definitionVersion < 1) {
      throw new AgentStoreError('invalid', 'definitionVersion must be a positive integer');
    }
    await requireActiveOwner(this.ctx, input.ownerUserId, input.ownerActive);
    const ctx = this.ctx;
    const id = input.id ?? (await ctx.newId());
    const now = ctx.now();
    const createdAt = input.createdAt ?? stamp(now);
    const updatedAt = input.updatedAt ?? createdAt;
    try {
      await ctx.db.transaction(async (tx) => {
        await tx.run(
          `INSERT INTO agent_sessions
           (id, user_id, scope_type, scope_id, definition_id, definition_version, title, status,
            created_at, updated_at, archived_at, deleted_at)
           VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
          [
            id,
            input.ownerUserId,
            input.scopeType,
            input.scopeId,
            input.definitionId,
            input.definitionVersion,
            input.title ?? '',
            input.status ?? 'active',
            createdAt,
            updatedAt,
            null,
            null,
          ],
        );
        await tx.run(
          `INSERT INTO agent_session_queues (session_id, user_id, paused, revision, active_run_id, updated_at)
           VALUES (?,?,?,?,?,?)`,
          [id, input.ownerUserId, 0, 0, '', updatedAt],
        );
      });
    } catch (error) {
      if (isUniqueViolation(error)) throw new AgentStoreError('conflict', 'session id already exists');
      throw error;
    }
    return this.getSession(input.ownerUserId, id);
  }

  /** Owner-scoped read; a soft-deleted row is still returned with `deletedAt` set. */
  async getSession(ownerUserId: string, id: string): Promise<Session> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(id, 'sessionId');
    const rows = await this.ctx.db.query<Record<string, unknown>>(
      `SELECT ${SESSION_COLUMNS} FROM agent_sessions WHERE id=? AND user_id=?`,
      [id, ownerUserId],
    );
    const row = rows[0];
    if (!row) throw new AgentStoreError('not_found', 'session not found');
    return mapSession(row);
  }

  async listSessionsPage(
    ownerUserId: string,
    options: { scopeType?: string; scopeId?: string; cursor?: string; limit?: number } = {},
  ): Promise<{ sessions: Session[]; nextCursor: string }> {
    requireText(ownerUserId, 'ownerUserId');
    let limit = options.limit ?? 50;
    if (limit <= 0) limit = 50;
    if (limit > 200) limit = 200;
    let query = `SELECT ${SESSION_COLUMNS} FROM agent_sessions WHERE user_id=? AND deleted_at IS NULL`;
    const args: (string | number | null)[] = [ownerUserId];
    if (options.scopeType !== undefined && options.scopeType !== '') {
      query += ` AND scope_type=? AND scope_id=?`;
      args.push(options.scopeType, options.scopeId ?? '');
    }
    if (options.cursor) {
      const { updatedAt, id } = decodeSessionCursor(options.cursor);
      query += ` AND (updated_at < ? OR (updated_at = ? AND id < ?))`;
      args.push(updatedAt, updatedAt, id);
    }
    query += ` ORDER BY updated_at DESC, id DESC LIMIT ?`;
    args.push(limit + 1);
    const rows = await this.ctx.db.query<Record<string, unknown>>(query, args);
    const sessions = rows.map(mapSession);
    let nextCursor = '';
    if (sessions.length > limit) {
      sessions.length = limit;
      const last = sessions[sessions.length - 1]!;
      nextCursor = encodeSessionCursor(last.updatedAt, last.id);
    }
    return { sessions, nextCursor };
  }

  async renameSession(ownerUserId: string, id: string, title: string): Promise<Session> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(id, 'sessionId');
    if (typeof title !== 'string') throw new AgentStoreError('invalid', 'title must be a string');
    const nowStr = stamp(this.ctx.now());
    const result = await this.ctx.db.run(
      `UPDATE agent_sessions SET title=?, updated_at=? WHERE id=? AND user_id=? AND deleted_at IS NULL`,
      [title, nowStr, id, ownerUserId],
    );
    if (result.changes === 0) throw new AgentStoreError('not_found', 'session not found');
    return this.getSession(ownerUserId, id);
  }

  /** Archive is idempotent; re-archiving returns the existing row unchanged. */
  async archiveSession(ownerUserId: string, id: string): Promise<Session> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(id, 'sessionId');
    const session = await this.getSession(ownerUserId, id);
    if (session.deletedAt !== null) throw new AgentStoreError('not_found', 'session not found');
    if (session.status === 'archived') return session;
    const nowStr = stamp(this.ctx.now());
    const result = await this.ctx.db.run(
      `UPDATE agent_sessions SET status='archived', archived_at=?, updated_at=?
       WHERE id=? AND user_id=? AND deleted_at IS NULL AND status <> 'archived'`,
      [nowStr, nowStr, id, ownerUserId],
    );
    if (result.changes === 0) {
      // A concurrent archive may have won; re-read to return the canonical row.
      return this.getSession(ownerUserId, id);
    }
    return this.getSession(ownerUserId, id);
  }

  /**
   * Soft-delete marker (re-entrant). Marks the session's runs cleanup_pending=1
   * in the same transaction. Purging is the separate idempotent cleanup pass.
   */
  async softDeleteSession(ownerUserId: string, id: string): Promise<Session> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(id, 'sessionId');
    // Verify existence for owner isolation before the idempotent marker write.
    await this.getSession(ownerUserId, id);
    const ctx = this.ctx;
    await ctx.db.transaction(async (tx) => {
      const rows = await tx.query<Record<string, unknown>>(
        `SELECT deleted_at FROM agent_sessions WHERE id=? AND user_id=?`,
        [id, ownerUserId],
      );
      const row = rows[0];
      if (!row) throw new AgentStoreError('not_found', 'session not found');
      if (row['deleted_at'] !== null && row['deleted_at'] !== undefined && row['deleted_at'] !== '') return;
      const nowStr = stamp(ctx.now());
      await tx.run(
        `UPDATE agent_sessions SET deleted_at=?, updated_at=? WHERE id=? AND user_id=? AND deleted_at IS NULL`,
        [nowStr, nowStr, id, ownerUserId],
      );
      await tx.run(
        `UPDATE agent_runs SET cleanup_pending=1, updated_at=? WHERE session_id=? AND user_id=?`,
        [nowStr, id, ownerUserId],
      );
    });
    return this.getSession(ownerUserId, id);
  }

  async getQueue(ownerUserId: string, sessionId: string): Promise<{ queue: Queue; messages: Message[] }> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(sessionId, 'sessionId');
    const queue = await loadQueue(this.ctx.db, this.ctx, ownerUserId, sessionId);
    const rows = await this.ctx.db.query<Record<string, unknown>>(
      `SELECT ${MESSAGE_COLUMNS} FROM agent_messages
       WHERE session_id=? AND user_id=? AND status <> 'withdrawn' ORDER BY created_at, id`,
      [sessionId, ownerUserId],
    );
    return { queue, messages: rows.map(mapMessage) };
  }

  /**
   * Owner-scoped conversation messages of one session in creation order.
   * Withdrawn messages were never dispatched and are not part of the transcript.
   */
  async listSessionMessages(ownerUserId: string, sessionId: string): Promise<Message[]> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(sessionId, 'sessionId');
    const rows = await this.ctx.db.query<Record<string, unknown>>(
      `SELECT ${MESSAGE_COLUMNS} FROM agent_messages
       WHERE session_id=? AND user_id=? AND status <> 'withdrawn' ORDER BY created_at ASC, id ASC`,
      [sessionId, ownerUserId],
    );
    return rows.map(mapMessage);
  }

  /**
   * Pause/resume and/or explicitly promote one not-yet-dispatched message under
   * a queue revision CAS. Suspended owners may pause but may not resume or promote.
   */
  async updateQueue(input: UpdateQueueInput): Promise<Queue> {
    requireText(input.ownerUserId, 'ownerUserId');
    requireText(input.sessionId, 'sessionId');
    requireNonNegativeInt(input.expectedRevision, 'expectedRevision');
    if (input.paused === undefined && !input.promoteMessageId) {
      throw new AgentStoreError('invalid', 'paused or promoteMessageId is required');
    }
    if (input.promoteMessageId !== undefined && input.promoteMessageId !== '') {
      requireText(input.promoteMessageId, 'promoteMessageId');
    }
    if (input.promoteMessageId || (input.paused !== undefined && input.paused === false)) {
      await requireActiveOwner(this.ctx, input.ownerUserId, input.ownerActive);
    }
    const ctx = this.ctx;
    return ctx.db.transaction(async (tx) => {
      const queue = await loadQueue(tx, ctx, input.ownerUserId, input.sessionId);
      if (queue.revision !== input.expectedRevision) {
        throw new AgentStoreError('conflict', 'queue revision is stale');
      }
      const nowStr = stamp(ctx.now());
      const newPaused = input.paused ?? queue.paused;
      const newRevision = queue.revision + 1;
      if (input.promoteMessageId) {
        const promoted = await tx.run(
          `UPDATE agent_messages SET promoted=1, updated_at=?
           WHERE id=? AND session_id=? AND user_id=? AND status IN ('queued','claimed')`,
          [nowStr, input.promoteMessageId, input.sessionId, input.ownerUserId],
        );
        if (promoted.changes === 0) throw new AgentStoreError('not_found', 'message not found');
      }
      const updated = await tx.run(
        `UPDATE agent_session_queues SET paused=?, revision=?, updated_at=?
         WHERE session_id=? AND user_id=? AND revision=?`,
        [truth(newPaused), newRevision, nowStr, input.sessionId, input.ownerUserId, queue.revision],
      );
      if (updated.changes !== 1) throw new AgentStoreError('conflict', 'queue revision is stale');
      return { ...queue, paused: newPaused, revision: newRevision, updatedAt: nowStr };
    });
  }

  async withdrawMessage(
    ownerUserId: string,
    sessionId: string,
    messageId: string,
    expectedRevision: number,
  ): Promise<Queue> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(sessionId, 'sessionId');
    requireText(messageId, 'messageId');
    requireNonNegativeInt(expectedRevision, 'expectedRevision');
    const ctx = this.ctx;
    return ctx.db.transaction(async (tx) => {
      const queue = await loadQueue(tx, ctx, ownerUserId, sessionId);
      if (queue.revision !== expectedRevision) throw new AgentStoreError('conflict', 'queue revision is stale');
      const message = await loadMessage(tx, ctx, ownerUserId, messageId);
      if (message.sessionId !== sessionId) throw new AgentStoreError('not_found', 'message not found');
      if (message.status !== 'queued') throw new AgentStoreError('conflict', `message is ${message.status}`);
      const nowStr = stamp(ctx.now());
      const newRevision = queue.revision + 1;
      const withdrawn = await tx.run(
        `UPDATE agent_messages SET status='withdrawn', withdrawn_at=?, updated_at=?, revision=?
         WHERE id=? AND user_id=? AND session_id=? AND status='queued'`,
        [nowStr, nowStr, newRevision, messageId, ownerUserId, sessionId],
      );
      if (withdrawn.changes !== 1) throw new AgentStoreError('conflict', 'message state changed concurrently');
      const updated = await tx.run(
        `UPDATE agent_session_queues SET revision=?, updated_at=?
         WHERE session_id=? AND user_id=? AND revision=?`,
        [newRevision, nowStr, sessionId, ownerUserId, queue.revision],
      );
      if (updated.changes !== 1) throw new AgentStoreError('conflict', 'queue revision is stale');
      return { ...queue, revision: newRevision, updatedAt: nowStr };
    });
  }

  async editQueuedMessage(input: EditQueuedMessageInput): Promise<Message> {
    requireText(input.ownerUserId, 'ownerUserId');
    requireText(input.sessionId, 'sessionId');
    requireText(input.messageId, 'messageId');
    requireNonNegativeInt(input.expectedRevision, 'expectedRevision');
    const fields: string[] = [];
    const values: (string | number | null)[] = [];
    if (input.text !== undefined) {
      requireText(input.text, 'text');
      fields.push('text=?');
      values.push(input.text);
    }
    if (input.selectionsJson !== undefined) {
      fields.push('selections_json=?');
      values.push(validateJsonText(input.selectionsJson, 'selectionsJson'));
    }
    if (input.modelId !== undefined) {
      fields.push('model_id=?');
      values.push(input.modelId);
    }
    if (input.skillIdsJson !== undefined) {
      fields.push('skill_ids_json=?');
      values.push(validateJsonText(input.skillIdsJson, 'skillIdsJson'));
    }
    if (input.budgetMicrocredits !== undefined) {
      fields.push('budget_microcredits=?');
      values.push(requireNonNegativeInt(input.budgetMicrocredits, 'budgetMicrocredits'));
    }
    if (input.mode !== undefined) {
      fields.push('mode=?');
      values.push(input.mode);
    }
    if (fields.length === 0) throw new AgentStoreError('invalid', 'no editable field was provided');
    const ctx = this.ctx;
    return ctx.db.transaction(async (tx) => {
      const queue = await loadQueue(tx, ctx, input.ownerUserId, input.sessionId);
      if (queue.revision !== input.expectedRevision) throw new AgentStoreError('conflict', 'queue revision is stale');
      const message = await loadMessage(tx, ctx, input.ownerUserId, input.messageId);
      if (message.sessionId !== input.sessionId) throw new AgentStoreError('not_found', 'message not found');
      if (message.status !== 'queued') throw new AgentStoreError('conflict', `message is ${message.status}`);
      const nowStr = stamp(ctx.now());
      const newRevision = queue.revision + 1;
      const updated = await tx.run(
        `UPDATE agent_messages SET ${fields.join(', ')}, updated_at=?, revision=?
         WHERE id=? AND user_id=? AND session_id=? AND status='queued'`,
        [...values, nowStr, newRevision, input.messageId, input.ownerUserId, input.sessionId],
      );
      if (updated.changes !== 1) throw new AgentStoreError('conflict', 'message state changed concurrently');
      const queueUpdated = await tx.run(
        `UPDATE agent_session_queues SET revision=?, updated_at=?
         WHERE session_id=? AND user_id=? AND revision=?`,
        [newRevision, nowStr, input.sessionId, input.ownerUserId, queue.revision],
      );
      if (queueUpdated.changes !== 1) throw new AgentStoreError('conflict', 'queue revision is stale');
      return loadMessage(tx, ctx, input.ownerUserId, input.messageId);
    });
  }

  async getMessage(ownerUserId: string, messageId: string): Promise<Message> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(messageId, 'messageId');
    return loadMessage(this.ctx.db, this.ctx, ownerUserId, messageId);
  }

  /**
   * Move one queued message to claimed under the queue revision CAS. A paused
   * queue rejects a normal claim; only an explicitly promoted message passes.
   * Claiming is the durable entry into dispatch and needs an active owner.
   */
  async claimQueuedMessage(
    ownerUserId: string,
    sessionId: string,
    messageId: string,
    expectedRevision: number,
    options: { ownerActive?: boolean } = {},
  ): Promise<Message> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(sessionId, 'sessionId');
    requireText(messageId, 'messageId');
    requireNonNegativeInt(expectedRevision, 'expectedRevision');
    await requireActiveOwner(this.ctx, ownerUserId, options.ownerActive);
    const ctx = this.ctx;
    return ctx.db.transaction(async (tx) => {
      const queue = await loadQueue(tx, ctx, ownerUserId, sessionId);
      if (queue.revision !== expectedRevision) throw new AgentStoreError('conflict', 'queue revision is stale');
      const message = await loadMessage(tx, ctx, ownerUserId, messageId);
      if (message.sessionId !== sessionId) throw new AgentStoreError('not_found', 'message not found');
      if (message.status !== 'queued') throw new AgentStoreError('conflict', `message is ${message.status}`);
      if (queue.paused && !message.promoted) throw new AgentStoreError('queue_paused', 'queue is paused');
      const now = ctx.now();
      const nowStr = stamp(now);
      const newRevision = queue.revision + 1;
      const claimed = await tx.run(
        `UPDATE agent_messages SET status='claimed', claimed_at=?, updated_at=?, revision=?
         WHERE id=? AND user_id=? AND session_id=? AND status='queued'`,
        [nowStr, nowStr, newRevision, messageId, ownerUserId, sessionId],
      );
      if (claimed.changes !== 1) throw new AgentStoreError('conflict', 'message state changed concurrently');
      const updated = await tx.run(
        `UPDATE agent_session_queues SET revision=?, updated_at=?
         WHERE session_id=? AND user_id=? AND revision=?`,
        [newRevision, nowStr, sessionId, ownerUserId, queue.revision],
      );
      if (updated.changes !== 1) throw new AgentStoreError('conflict', 'queue revision is stale');
      return { ...message, status: 'claimed', revision: newRevision, claimedAt: nowStr, updatedAt: nowStr };
    });
  }

  /**
   * Mark a queued/claimed message permanently failed when dispatch rejects it
   * with a non-retryable validation error (e.g. `skill_not_allowed`), preventing
   * head-of-line starvation of `nextDispatchableMessages`.
   *
   * Enforces the same queue revision CAS, active-run, paused/promoted, and
   * status guards as `claimQueuedMessage` + dispatch scans, returning `false`
   * on conflict or stale state instead of clobbering concurrent queue updates.
   */
  async failDispatchMessage(
    ownerUserId: string,
    sessionId: string,
    messageId: string,
    expectedQueueRevision: number,
  ): Promise<boolean> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(sessionId, 'sessionId');
    requireText(messageId, 'messageId');
    requireNonNegativeInt(expectedQueueRevision, 'expectedQueueRevision');
    const ctx = this.ctx;
    const conflict = Symbol('fail_dispatch_conflict');
    try {
      return await ctx.db.transaction(async (tx) => {
        const queue = await loadQueue(tx, ctx, ownerUserId, sessionId);
        if (queue.revision !== expectedQueueRevision) return false;
        if (queue.activeRunId !== '') return false;
        const rows = await tx.query<Record<string, unknown>>(
          `SELECT ${MESSAGE_COLUMNS} FROM agent_messages WHERE id=? AND user_id=? AND session_id=?`,
          [messageId, ownerUserId, sessionId],
        );
        const row = rows[0];
        if (!row) return false;
        const message = mapMessage(row);
        if (message.status !== 'queued' && message.status !== 'claimed') return false;
        if (queue.paused && !message.promoted) return false;
        const nowStr = stamp(ctx.now());
        const newRevision = queue.revision + 1;
        // Claim the queue CAS first so concurrent queue edits/claims/starts lose
        // cleanly with zero mutation and consistent lock ordering.
        const queueUpdated = await tx.run(
          `UPDATE agent_session_queues SET revision=?, updated_at=?
           WHERE session_id=? AND user_id=? AND revision=? AND COALESCE(active_run_id,'')='' AND (paused=0 OR ?=1)`,
          [newRevision, nowStr, sessionId, ownerUserId, expectedQueueRevision, truth(message.promoted)],
        );
        if (queueUpdated.changes !== 1) return false;
        const updated = await tx.run(
          `UPDATE agent_messages SET status='failed', completed_at=?, updated_at=?, revision=?
           WHERE id=? AND user_id=? AND session_id=? AND status=?`,
          [nowStr, nowStr, newRevision, messageId, ownerUserId, sessionId, message.status],
        );
        if (updated.changes !== 1) throw conflict;
        return true;
      });
    } catch (error) {
      if (error === conflict) return false;
      throw error;
    }
  }

  /**
   * Oldest ready queued messages across all owners for the scheduler. The
   * caller still claims each via `claimQueuedMessage`/`startRunForMessage`,
   * which re-check CAS and the owner gate.
   */
  async nextDispatchableMessages(limit = 20): Promise<DispatchableMessage[]> {
    let bounded = limit;
    if (bounded <= 0) bounded = 20;
    if (bounded > 200) bounded = 200;
    const rows = await this.ctx.db.query<Record<string, unknown>>(
      `SELECT m.user_id, m.session_id, m.id, q.revision AS queue_revision, m.revision AS message_revision, m.promoted
       FROM agent_messages m
       JOIN agent_session_queues q ON q.session_id=m.session_id AND q.user_id=m.user_id
       JOIN agent_sessions s ON s.id=m.session_id AND s.user_id=m.user_id
       WHERE m.status='queued' AND COALESCE(q.active_run_id,'')='' AND (q.paused=0 OR m.promoted=1)
         AND s.deleted_at IS NULL AND s.archived_at IS NULL
       ORDER BY m.promoted DESC, m.created_at ASC, m.id ASC LIMIT ?`,
      [bounded],
    );
    return rows.map((row) => ({
      ownerUserId: toText(row['user_id']),
      sessionId: toText(row['session_id']),
      messageId: toText(row['id']),
      queueRevision: toInt(row['queue_revision']),
      messageRevision: toInt(row['message_revision']),
      promoted: toInt(row['promoted']) !== 0,
    }));
  }

  /**
   * Claimed messages whose queue has no active run: the crash window between
   * `claimQueuedMessage` and the atomic run+snapshot bind.
   */
  async nextClaimedMessagesWithoutRun(limit = 20): Promise<DispatchableMessage[]> {
    let bounded = limit;
    if (bounded <= 0) bounded = 20;
    if (bounded > 200) bounded = 200;
    const rows = await this.ctx.db.query<Record<string, unknown>>(
      `SELECT m.user_id, m.session_id, m.id, q.revision AS queue_revision, m.revision AS message_revision, m.promoted
       FROM agent_messages m
       JOIN agent_session_queues q ON q.session_id=m.session_id AND q.user_id=m.user_id
       JOIN agent_sessions s ON s.id=m.session_id AND s.user_id=m.user_id
       WHERE m.status='claimed' AND COALESCE(q.active_run_id,'')='' AND (q.paused=0 OR m.promoted=1)
         AND s.deleted_at IS NULL AND s.archived_at IS NULL
       ORDER BY m.created_at ASC, m.id ASC LIMIT ?`,
      [bounded],
    );
    return rows.map((row) => ({
      ownerUserId: toText(row['user_id']),
      sessionId: toText(row['session_id']),
      messageId: toText(row['id']),
      queueRevision: toInt(row['queue_revision']),
      messageRevision: toInt(row['message_revision']),
      promoted: toInt(row['promoted']) !== 0,
    }));
  }
}
