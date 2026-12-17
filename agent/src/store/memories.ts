/**
 * Long-term memory: owner + exact scope + namespace + key is the identity.
 * Every read/write includes the owner; scopes never collide across accounts.
 * Expired rows are hidden by default (`expires_at <= now`) and can be purged
 * explicitly. Version is an optimistic CAS token for `putMemory`.
 */
import { AgentStoreError, isUniqueViolation } from './errors.js';
import { requireNonNegativeInt, requireText, type StoreContext } from './core.js';
import { MEMORY_COLUMNS, mapMemory } from './mappers.js';
import type { SqlDb, SqlTx } from './sql.js';
import { isBefore, normalizeStamp, stamp } from './time.js';
import type {
  ListMemoriesInput,
  Memory,
  MemoryPage,
  PutMemoryInput,
} from './types.js';

function escapeLike(value: string): string {
  return value.replace(/\\/g, '\\\\').replace(/%/g, '\\%').replace(/_/g, '\\_');
}

function encodeMemoryCursor(namespace: string, key: string): string {
  return Buffer.from(JSON.stringify({ n: namespace, k: key }), 'utf8').toString('base64url');
}

function decodeMemoryCursor(cursor: string): { namespace: string; key: string } {
  try {
    const parsed = JSON.parse(Buffer.from(cursor, 'base64url').toString('utf8')) as { n?: unknown; k?: unknown };
    if (typeof parsed.n !== 'string' || typeof parsed.k !== 'string' || parsed.n === '' || parsed.k === '') {
      throw new Error('bad cursor');
    }
    return { namespace: parsed.n, key: parsed.k };
  } catch {
    throw new AgentStoreError('invalid', 'invalid memory cursor');
  }
}

export class MemoriesStore {
  constructor(private readonly ctx: StoreContext) {}

  private async readMemoryWith(
    db: SqlDb | SqlTx,
    ownerUserId: string,
    scopeType: string,
    scopeId: string,
    namespace: string,
    key: string,
  ): Promise<Memory | null> {
    const rows = await db.query<Record<string, unknown>>(
      `SELECT ${MEMORY_COLUMNS} FROM agent_memories
       WHERE owner_user_id=? AND scope_type=? AND scope_id=? AND namespace=? AND key=?`,
      [ownerUserId, scopeType, scopeId, namespace, key],
    );
    const row = rows[0];
    return row ? mapMemory(row) : null;
  }

  private async readMemory(
    ownerUserId: string,
    scopeType: string,
    scopeId: string,
    namespace: string,
    key: string,
  ): Promise<Memory | null> {
    return this.readMemoryWith(this.ctx.db, ownerUserId, scopeType, scopeId, namespace, key);
  }

  /**
   * Read one memory for its owner. Expired rows are returned only when
   * `includeExpired` is true; `null` means absent (or expired and hidden).
   */
  async getMemory(
    ownerUserId: string,
    scopeType: string,
    scopeId: string,
    key: string,
    options: { namespace?: string; includeExpired?: boolean; now?: Date } = {},
  ): Promise<Memory | null> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(scopeType, 'scopeType');
    requireText(scopeId, 'scopeId');
    requireText(key, 'key');
    const namespace = options.namespace ?? 'default';
    const memory = await this.readMemory(ownerUserId, scopeType, scopeId, namespace, key);
    if (!memory) return null;
    if (!options.includeExpired) {
      const now = options.now ?? this.ctx.now();
      if (memory.expiresAt !== null && !isBefore(now, memory.expiresAt)) return null;
    }
    return memory;
  }

  /**
   * Write one memory.
   * - `expectedVersion` omitted: upsert (insert version 1, or bump the current version).
   * - `expectedVersion === 0`: create-only; a conflict is returned when the key exists.
   * - `expectedVersion > 0`: compare-and-swap against the current version.
   */
  async putMemory(input: PutMemoryInput): Promise<Memory> {
    requireText(input.ownerUserId, 'ownerUserId');
    requireText(input.scopeType, 'scopeType');
    requireText(input.scopeId, 'scopeId');
    requireText(input.key, 'key');
    if (typeof input.content !== 'string') throw new AgentStoreError('invalid', 'content must be a string');
    const namespace = input.namespace ?? 'default';
    requireText(namespace, 'namespace');
    const expiresAt =
      input.expiresAt === undefined || input.expiresAt === null ? null : normalizeStamp(input.expiresAt);
    if (input.expectedVersion !== undefined) requireNonNegativeInt(input.expectedVersion, 'expectedVersion');
    const ctx = this.ctx;
    const now = ctx.now();
    const nowStr = stamp(now);
    try {
      return await ctx.db.transaction(async (tx) => {
      const existingRows = await tx.query<Record<string, unknown>>(
        `SELECT ${MEMORY_COLUMNS} FROM agent_memories
         WHERE owner_user_id=? AND scope_type=? AND scope_id=? AND namespace=? AND key=?${
           ctx.dialect === 'postgres' ? ' FOR UPDATE' : ''
         }`,
        [input.ownerUserId, input.scopeType, input.scopeId, namespace, input.key],
      );
      const existingRow = existingRows[0];
      const existing = existingRow ? mapMemory(existingRow) : null;
      const expected = input.expectedVersion;
      if (expected === 0) {
        if (existing) throw new AgentStoreError('conflict', 'memory already exists at this version');
        await tx.run(
          `INSERT INTO agent_memories
           (owner_user_id, scope_type, scope_id, namespace, key, content, version, expires_at, created_at, updated_at)
           VALUES (?,?,?,?,?,?,?,?,?,?)`,
          [input.ownerUserId, input.scopeType, input.scopeId, namespace, input.key, input.content, 1, expiresAt, nowStr, nowStr],
        );
      } else if (expected !== undefined) {
        if (!existing) throw new AgentStoreError('conflict', 'memory does not exist for the expected version');
        if (existing.version !== expected) {
          throw new AgentStoreError('conflict', `memory version is ${existing.version}, expected ${expected}`);
        }
        const updated = await tx.run(
          `UPDATE agent_memories SET content=?, version=?, expires_at=?, updated_at=?
           WHERE owner_user_id=? AND scope_type=? AND scope_id=? AND namespace=? AND key=? AND version=?`,
          [
            input.content,
            existing.version + 1,
            expiresAt,
            nowStr,
            input.ownerUserId,
            input.scopeType,
            input.scopeId,
            namespace,
            input.key,
            existing.version,
          ],
        );
        if (updated.changes !== 1) throw new AgentStoreError('conflict', 'memory changed concurrently');
      } else if (existing) {
        await tx.run(
          `UPDATE agent_memories SET content=?, version=?, expires_at=?, updated_at=?
           WHERE owner_user_id=? AND scope_type=? AND scope_id=? AND namespace=? AND key=?`,
          [
            input.content,
            existing.version + 1,
            expiresAt,
            nowStr,
            input.ownerUserId,
            input.scopeType,
            input.scopeId,
            namespace,
            input.key,
          ],
        );
      } else {
        await tx.run(
          `INSERT INTO agent_memories
           (owner_user_id, scope_type, scope_id, namespace, key, content, version, expires_at, created_at, updated_at)
           VALUES (?,?,?,?,?,?,?,?,?,?)`,
          [input.ownerUserId, input.scopeType, input.scopeId, namespace, input.key, input.content, 1, expiresAt, nowStr, nowStr],
        );
      }
      const result = await this.readMemoryWith(
        tx,
        input.ownerUserId,
        input.scopeType,
        input.scopeId,
        namespace,
        input.key,
      );
      if (!result) throw new AgentStoreError('internal', 'memory was not persisted');
      return result;
      });
    } catch (error) {
      if (isUniqueViolation(error)) throw new AgentStoreError('conflict', 'memory changed concurrently');
      throw error;
    }
  }

  async deleteMemory(
    ownerUserId: string,
    scopeType: string,
    scopeId: string,
    key: string,
    namespace = 'default',
  ): Promise<boolean> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(scopeType, 'scopeType');
    requireText(scopeId, 'scopeId');
    requireText(key, 'key');
    const result = await this.ctx.db.run(
      `DELETE FROM agent_memories WHERE owner_user_id=? AND scope_type=? AND scope_id=? AND namespace=? AND key=?`,
      [ownerUserId, scopeType, scopeId, namespace, key],
    );
    return result.changes > 0;
  }

  /**
   * Keyset page of owner memories ordered by (namespace, key). A cursor is
   * opaque; a malformed cursor is refused. Expired rows are excluded unless
   * `includeExpired` is true.
   */
  async listMemories(input: ListMemoriesInput): Promise<MemoryPage> {
    requireText(input.ownerUserId, 'ownerUserId');
    requireText(input.scopeType, 'scopeType');
    requireText(input.scopeId, 'scopeId');
    let limit = input.limit ?? 100;
    if (limit <= 0) limit = 100;
    if (limit > 500) limit = 500;
    const now = input.now ?? this.ctx.now();
    let query = `SELECT ${MEMORY_COLUMNS} FROM agent_memories
                 WHERE owner_user_id=? AND scope_type=? AND scope_id=?`;
    const args: (string | number | null)[] = [input.ownerUserId, input.scopeType, input.scopeId];
    if (input.namespace !== undefined && input.namespace !== '') {
      query += ` AND namespace=?`;
      args.push(input.namespace);
    }
    if (!input.includeExpired) {
      query += ` AND (expires_at IS NULL OR expires_at > ?)`;
      args.push(stamp(now));
    }
    if (input.keyPrefix !== undefined && input.keyPrefix !== '') {
      query += ` AND key LIKE ? ESCAPE '\\'`;
      args.push(`${escapeLike(input.keyPrefix)}%`);
    }
    if (input.cursor) {
      const cursor = decodeMemoryCursor(input.cursor);
      query += ` AND (namespace > ? OR (namespace = ? AND key > ?))`;
      args.push(cursor.namespace, cursor.namespace, cursor.key);
    }
    query += ` ORDER BY namespace ASC, key ASC LIMIT ?`;
    args.push(limit + 1);
    const rows = await this.ctx.db.query<Record<string, unknown>>(query, args);
    const items = rows.map(mapMemory);
    let nextCursor = '';
    if (items.length > limit) {
      items.length = limit;
      const last = items[items.length - 1]!;
      nextCursor = encodeMemoryCursor(last.namespace, last.key);
    }
    return { items, nextCursor };
  }

  /**
   * Delete memories by owner and optional scope / namespace / expiry filter.
   * Returns the number of rows deleted. Callers must pass the narrowest filter
   * they mean: owner-only purges everything for that account.
   */
  async purgeMemories(filter: {
    ownerUserId: string;
    scopeType?: string;
    scopeId?: string;
    namespace?: string;
    expiredBefore?: Date;
  }): Promise<number> {
    requireText(filter.ownerUserId, 'ownerUserId');
    let query = `DELETE FROM agent_memories WHERE owner_user_id=?`;
    const args: (string | number | null)[] = [filter.ownerUserId];
    if (filter.scopeType !== undefined && filter.scopeType !== '') {
      query += ` AND scope_type=?`;
      args.push(filter.scopeType);
    }
    if (filter.scopeId !== undefined && filter.scopeId !== '') {
      query += ` AND scope_id=?`;
      args.push(filter.scopeId);
    }
    if (filter.namespace !== undefined && filter.namespace !== '') {
      query += ` AND namespace=?`;
      args.push(filter.namespace);
    }
    if (filter.expiredBefore !== undefined) {
      query += ` AND expires_at IS NOT NULL AND expires_at <= ?`;
      args.push(stamp(filter.expiredBefore));
    }
    const result = await this.ctx.db.run(query, args);
    return result.changes;
  }
}
