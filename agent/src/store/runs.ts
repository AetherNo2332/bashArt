/**
 * Runs, frozen snapshots, authoritative event log, checkpoints and tool-batch
 * state.
 *
 * Worker-generation writes (snapshot, events, confirm, checkpoint, tool batch,
 * mark-running, terminal) all lock the run row and require a live `LeaseGuard`.
 * Owner cancel is a management terminal transition: it is authorised by the
 * owner, serialised on the same run row and blocked from overwriting an existing
 * terminal state, but does not require a worker generation (a dead worker must
 * not make a run uncancellable). After a terminal transition, every guarded
 * write fails `lease_lost` with zero mutation.
 */
import { titleFromText } from './sessions.js';
import { AgentStoreError, isUniqueViolation } from './errors.js';
import {
  assertLease,
  lockRun,
  nowOf,
  readRun,
  requireActiveOwner,
  requireNonNegativeInt,
  requirePositiveInt,
  requireText,
  validateJsonText,
  type StoreContext,
} from './core.js';
import {
  CHECKPOINT_COLUMNS,
  RUN_COLUMNS,
  mapCheckpoint,
  mapRun,
  mapRunEvent,
} from './mappers.js';
import { loadLiveSession, loadMessage, loadQueue } from './sessions.js';
import { toText, type SqlTx } from './sql.js';
import { stamp } from './time.js';
import type {
  AppendWorkerEventsResult,
  CancelResult,
  CheckpointInput,
  CreateRunInput,
  LeaseGuard,
  Run,
  RunCheckpoint,
  RunEvent,
  SaveCheckpointResult,
  StartRunForMessageInput,
  TerminalInput,
  TerminalResult,
  TerminalUsage,
  TerminalUsageBreakdown,
  TerminalUsageBucket,
  WorkerEvent,
} from './types.js';
import { isTerminalRunStatus } from './types.js';

export const TOOL_BATCH_EVENT_KIND = 'tool_batch';
export const CHECKPOINT_EVENT_KIND = 'checkpoint';
export const TERMINAL_EVENT_KIND = 'terminal';

/** Event kinds that are safe to expose on the public SSE stream (B01 §2). */
export const PUBLIC_RUN_EVENT_KINDS: readonly string[] = [
  'text_delta',
  'tool_call',
  'tool_result',
  'status',
  'terminal',
];

/** Internal event kinds that must never leave the Node process on public SSE. */
export const INTERNAL_RUN_EVENT_KINDS: readonly string[] = [
  'control_task',
  'control_lease_release',
  'tool_batch',
  'checkpoint',
];

export function isPublicRunEventKind(kind: string): boolean {
  return PUBLIC_RUN_EVENT_KINDS.includes(kind);
}

function truth(value: boolean): number {
  return value ? 1 : 0;
}

function encodeRunHistoryCursor(createdAt: string, id: string): string {
  return Buffer.from(`${createdAt}|${id}`, 'utf8').toString('base64url');
}

function decodeRunHistoryCursor(cursor: string): { createdAt: string; id: string } {
  let raw: string;
  try {
    raw = Buffer.from(cursor, 'base64url').toString('utf8');
  } catch {
    throw new AgentStoreError('invalid', 'invalid run history cursor');
  }
  const index = raw.indexOf('|');
  if (index <= 0 || index === raw.length - 1) throw new AgentStoreError('invalid', 'invalid run history cursor');
  const createdAt = raw.slice(0, index);
  const id = raw.slice(index + 1);
  if (Number.isNaN(new Date(createdAt).getTime())) throw new AgentStoreError('invalid', 'invalid run history cursor');
  return { createdAt, id };
}

function buildWorkerEventPayload(event: WorkerEvent): string {
  const payload: Record<string, string> = { event_id: event.eventId, kind: event.kind };
  if (event.text !== undefined && event.text !== '') payload.text = event.text;
  if (event.callId !== undefined && event.callId !== '') payload.call_id = event.callId;
  if (event.name !== undefined && event.name !== '') payload.name = event.name;
  if (event.status !== undefined && event.status !== '') payload.status = event.status;
  return JSON.stringify(payload);
}

function terminalUsagePayload(usage: TerminalUsage): Record<string, number> {
  const payload: Record<string, number> = {
    input_tokens: requireNonNegativeInt(usage.inputTokens, 'usage.inputTokens'),
    output_tokens: requireNonNegativeInt(usage.outputTokens, 'usage.outputTokens'),
  };
  if (usage.cachedTokens !== undefined) {
    payload.cached_tokens = requireNonNegativeInt(usage.cachedTokens, 'usage.cachedTokens');
  }
  if (usage.cacheWriteTokens !== undefined) {
    payload.cache_write_tokens = requireNonNegativeInt(usage.cacheWriteTokens, 'usage.cacheWriteTokens');
  }
  return payload;
}

function terminalUsageBucketPayload(bucket: TerminalUsageBucket): Record<string, number> {
  return {
    steps: requireNonNegativeInt(bucket.steps, 'usageBreakdown.steps'),
    input_tokens: requireNonNegativeInt(bucket.inputTokens, 'usageBreakdown.inputTokens'),
    output_tokens: requireNonNegativeInt(bucket.outputTokens, 'usageBreakdown.outputTokens'),
    ...(bucket.cachedTokens !== undefined
      ? { cached_tokens: requireNonNegativeInt(bucket.cachedTokens, 'usageBreakdown.cachedTokens') }
      : {}),
    ...(bucket.cacheWriteTokens !== undefined
      ? {
          cache_write_tokens: requireNonNegativeInt(
            bucket.cacheWriteTokens,
            'usageBreakdown.cacheWriteTokens',
          ),
        }
      : {}),
    cache_countable_input_tokens: requireNonNegativeInt(
      bucket.cacheCountableInputTokens,
      'usageBreakdown.cacheCountableInputTokens',
    ),
  };
}

function terminalUsageBreakdownPayload(breakdown: TerminalUsageBreakdown): Record<string, Record<string, number>> {
  return {
    chat: terminalUsageBucketPayload(breakdown.chat),
    compaction: terminalUsageBucketPayload(breakdown.compaction),
  };
}

function buildTerminalPayload(input: TerminalInput): string {
  const payload: Record<string, unknown> = {};
  if (
    (input.errorCode !== undefined && input.errorCode.trim() !== '') ||
    (input.errorMessage !== undefined && input.errorMessage.trim() !== '')
  ) {
    const error: Record<string, unknown> = {
      code: input.errorCode ?? '',
      message: input.errorMessage ?? '',
    };
    if (input.errorRetryable) error['retryable'] = true;
    payload['error'] = error;
  }
  if (input.finalText !== undefined && input.finalText.trim() !== '') payload['final_text'] = input.finalText;
  payload['status'] = input.status;
  if (input.usage) payload['usage'] = terminalUsagePayload(input.usage);
  if (input.lastUsage) payload['last_usage'] = terminalUsagePayload(input.lastUsage);
  if (input.lastChatUsage) payload['last_chat_usage'] = terminalUsagePayload(input.lastChatUsage);
  if (input.usageBreakdown) payload['usage_breakdown'] = terminalUsageBreakdownPayload(input.usageBreakdown);
  return JSON.stringify(payload);
}

function buildCheckpointPayload(input: CheckpointInput, confirmedSeq: number): string {
  // Keys follow the old Go map (alphabetical) for byte-compatible event bodies.
  return JSON.stringify({
    checkpoint_id: input.compactionId,
    confirmed_seq: confirmedSeq,
    replaces_through_index: input.replacesThroughIndex,
    summary: input.summary,
    tokens_after: input.tokensAfter,
    tokens_before: input.tokensBefore,
  });
}

export class RunsStore {
  constructor(private readonly ctx: StoreContext) {}

  private async insertRunTx(
    tx: SqlTx,
    input: {
      id: string;
      ownerUserId: string;
      sessionId: string;
      scopeType: string;
      scopeId: string;
      messageId: string;
      status: 'queued';
      model: string;
      skillIdsJson: string;
      skillVersionsJson: string;
      budgetMicrocredits: number;
      definitionId: string;
      definitionVersion: number;
      createdAt: string;
      updatedAt: string;
    },
  ): Promise<void> {
    await tx.run(
      `INSERT INTO agent_runs
       (id, session_id, user_id, scope_type, scope_id, message_id, status, model, skill_ids_json, skill_versions_json,
        budget_microcredits, definition_id, definition_version, latest_seq, event_count, confirmed_seq,
        cleanup_pending, error_code, error_message, error_retryable, created_at, updated_at,
        started_at, completed_at)
       VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
      [
        input.id,
        input.sessionId,
        input.ownerUserId,
        input.scopeType,
        input.scopeId,
        input.messageId,
        input.status,
        input.model,
        input.skillIdsJson,
        input.skillVersionsJson,
        input.budgetMicrocredits,
        input.definitionId,
        input.definitionVersion,
        0,
        0,
        0,
        0,
        '',
        '',
        0,
        input.createdAt,
        input.updatedAt,
        null,
        null,
      ],
    );
  }

  private async insertSnapshotTx(tx: SqlTx, runId: string, snapshotJson: string, nowStr: string): Promise<void> {
    await tx.run(
      `INSERT INTO agent_run_snapshots (run_id, snapshot_json, updated_at) VALUES (?,?,?)`,
      [runId, snapshotJson, nowStr],
    );
  }

  /** Insert one queued run (plus optional initial snapshot). No Task lease is created. */
  async createRun(input: CreateRunInput): Promise<Run> {
    requireText(input.ownerUserId, 'ownerUserId');
    requireText(input.sessionId, 'sessionId');
    requireText(input.scopeType, 'scopeType');
    requireText(input.scopeId, 'scopeId');
    requireText(input.definitionId, 'definitionId');
    requirePositiveInt(input.definitionVersion, 'definitionVersion');
    if (input.status !== undefined && input.status !== 'queued') {
      throw new AgentStoreError('invalid', 'createRun only creates a queued run');
    }
    let snapshotJson = '';
    if (input.snapshotJson !== undefined) {
      snapshotJson = validateJsonText(input.snapshotJson, 'snapshotJson');
    }
    let skillVersionsJson = '{}';
    if (input.skillVersionsJson !== undefined && input.skillVersionsJson.trim() !== '') {
      skillVersionsJson = validateJsonText(input.skillVersionsJson, 'skillVersionsJson');
    }
    const id = input.id ?? (await this.ctx.newId());
    if (snapshotJson !== '') {
      this.assertSnapshotBelongs(snapshotJson, id, input.sessionId);
    }
    await requireActiveOwner(this.ctx, input.ownerUserId, input.ownerActive);
    const ctx = this.ctx;
    const now = ctx.now();
    const createdAt = input.createdAt ?? stamp(now);
    const updatedAt = input.updatedAt ?? createdAt;
    try {
      await ctx.db.transaction(async (tx) => {
        await loadLiveSession(tx, ctx, input.ownerUserId, input.sessionId);
        await this.insertRunTx(tx, {
          id,
          ownerUserId: input.ownerUserId,
          sessionId: input.sessionId,
          scopeType: input.scopeType,
          scopeId: input.scopeId,
          messageId: input.messageId ?? '',
          status: 'queued',
          model: input.model ?? '',
          skillIdsJson: input.skillIdsJson && input.skillIdsJson.trim() !== '' ? input.skillIdsJson : '[]',
          skillVersionsJson,
          budgetMicrocredits: input.budgetMicrocredits ?? 0,
          definitionId: input.definitionId,
          definitionVersion: input.definitionVersion,
          createdAt,
          updatedAt,
        });
        if (snapshotJson !== '') {
          await this.insertSnapshotTx(tx, id, snapshotJson, createdAt);
        }
      });
    } catch (error) {
      if (isUniqueViolation(error)) throw new AgentStoreError('conflict', 'run id already exists');
      throw error;
    }
    return this.getRun(input.ownerUserId, id);
  }

  private assertSnapshotBelongs(snapshotJson: string, runId: string, sessionId: string): void {
    let parsed: unknown;
    try {
      parsed = JSON.parse(snapshotJson);
    } catch {
      throw new AgentStoreError('invalid', 'snapshot must be valid JSON');
    }
    if (parsed === null || typeof parsed !== 'object' || Array.isArray(parsed)) {
      throw new AgentStoreError('invalid', 'snapshot must be a JSON object');
    }
    const doc = parsed as { run_id?: unknown; session_id?: unknown };
    if (doc.run_id !== runId || doc.session_id !== sessionId) {
      throw new AgentStoreError('invalid', 'snapshot does not belong to this run/session');
    }
  }

  async getRun(ownerUserId: string, runId: string): Promise<Run> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(runId, 'runId');
    return readRun(this.ctx.db, this.ctx, ownerUserId, runId);
  }

  async listSessionRuns(ownerUserId: string, sessionId: string, limit = 50): Promise<Run[]> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(sessionId, 'sessionId');
    let bounded = limit;
    if (bounded <= 0) bounded = 50;
    if (bounded > 200) bounded = 200;
    const rows = await this.ctx.db.query<Record<string, unknown>>(
      `SELECT ${RUN_COLUMNS} FROM agent_runs WHERE user_id=? AND session_id=?
       ORDER BY created_at DESC, id DESC LIMIT ?`,
      [ownerUserId, sessionId, bounded],
    );
    return rows.map(mapRun);
  }

  /**
   * Owner-scoped read of every run of one session in creation order. Used by
   * the management transcript/context/trace projections, which need the whole
   * stored chain rather than the newest-first history page.
   */
  async listSessionRunsAscending(ownerUserId: string, sessionId: string): Promise<Run[]> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(sessionId, 'sessionId');
    const rows = await this.ctx.db.query<Record<string, unknown>>(
      `SELECT ${RUN_COLUMNS} FROM agent_runs WHERE user_id=? AND session_id=?
       ORDER BY created_at ASC, id ASC`,
      [ownerUserId, sessionId],
    );
    return rows.map(mapRun);
  }

  /**
   * Owner-scoped event log of one session's runs in (run creation order, seq)
   * order. Callers own any kind filtering before projection.
   */
  async listSessionRunEvents(ownerUserId: string, sessionId: string): Promise<RunEvent[]> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(sessionId, 'sessionId');
    const rows = await this.ctx.db.query<Record<string, unknown>>(
      `SELECT e.seq, e.run_id, e.kind, e.payload_json, e.event_id, e.created_at
       FROM agent_run_events e
       JOIN agent_runs r ON r.id = e.run_id AND r.user_id = ?
       WHERE r.session_id = ?
       ORDER BY r.created_at ASC, r.id ASC, e.seq ASC`,
      [ownerUserId, sessionId],
    );
    return rows.map(mapRunEvent);
  }

  /**
   * Frozen snapshots of one session's runs (owner-scoped). Snapshots are
   * optional (runs created without one have no row); callers must treat a
   * missing or malformed snapshot as unknown, never as an empty success.
   */
  async listSessionRunSnapshots(
    ownerUserId: string,
    sessionId: string,
  ): Promise<Array<{ runId: string; snapshotJson: string }>> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(sessionId, 'sessionId');
    const rows = await this.ctx.db.query<Record<string, unknown>>(
      `SELECT s.run_id, s.snapshot_json
       FROM agent_run_snapshots s
       JOIN agent_runs r ON r.id = s.run_id AND r.user_id = ?
       WHERE r.session_id = ?
       ORDER BY r.created_at ASC, r.id ASC`,
      [ownerUserId, sessionId],
    );
    return rows.map((row) => ({
      runId: toText(row['run_id']),
      snapshotJson: toText(row['snapshot_json']),
    }));
  }

  /**
   * Keyset page of one session's runs for Sessions.History. Ordered by
   * (created_at DESC, id DESC) and keyed by an opaque
   * base64url("<created_at>|<id>") cursor, matching the session list cursor
   * shape. Deleted sessions keep their runs until cleanup, so this reads the
   * same rows as listSessionRuns.
   */
  async listSessionRunsPage(
    ownerUserId: string,
    sessionId: string,
    options: { cursor?: string; limit?: number } = {},
  ): Promise<{ runs: Run[]; nextCursor: string }> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(sessionId, 'sessionId');
    let limit = options.limit ?? 50;
    if (limit <= 0) limit = 50;
    if (limit > 200) limit = 200;
    let query = `SELECT ${RUN_COLUMNS} FROM agent_runs WHERE user_id=? AND session_id=?`;
    const args: (string | number)[] = [ownerUserId, sessionId];
    if (options.cursor) {
      const { createdAt, id } = decodeRunHistoryCursor(options.cursor);
      query += ` AND (created_at < ? OR (created_at = ? AND id < ?))`;
      args.push(createdAt, createdAt, id);
    }
    query += ` ORDER BY created_at DESC, id DESC LIMIT ?`;
    args.push(limit + 1);
    const rows = (await this.ctx.db.query<Record<string, unknown>>(query, args)).map(mapRun);
    let nextCursor = '';
    if (rows.length > limit) {
      rows.length = limit;
      const last = rows[rows.length - 1]!;
      nextCursor = encodeRunHistoryCursor(last.createdAt, last.id);
    }
    return { runs: rows, nextCursor };
  }

  /**
   * Recovery builder read: no limit clamp so the caller can ask for `cap+1` and
   * detect truncation instead of silently recovering a partial history.
   */
  async listSessionRunsForRecovery(ownerUserId: string, sessionId: string, limit: number): Promise<Run[]> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(sessionId, 'sessionId');
    if (!Number.isInteger(limit) || limit <= 0) {
      throw new AgentStoreError('invalid', 'recovery limit must be a positive integer');
    }
    const rows = await this.ctx.db.query<Record<string, unknown>>(
      `SELECT ${RUN_COLUMNS} FROM agent_runs WHERE user_id=? AND session_id=?
       ORDER BY created_at DESC, id DESC LIMIT ?`,
      [ownerUserId, sessionId, limit],
    );
    return rows.map(mapRun);
  }

  /** Durable Task id associated with the run; a missing association is `not_found`. */
  async getRunControlTask(ownerUserId: string, runId: string): Promise<string> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(runId, 'runId');
    const run = await readRun(this.ctx.db, this.ctx, ownerUserId, runId);
    if (run.control.taskId === '') throw new AgentStoreError('not_found', 'run has no control task');
    return run.control.taskId;
  }

  /**
   * Atomically bind one claimed message to a new queued run for the session,
   * optionally with its frozen initial snapshot. Requires no active run, the
   * message claimed, and the queue not paused (unless the message is promoted).
   */
  async startRunForMessage(input: StartRunForMessageInput): Promise<Run> {
    requireText(input.ownerUserId, 'ownerUserId');
    requireText(input.sessionId, 'sessionId');
    requireText(input.messageId, 'messageId');
    let snapshotJson = '';
    if (input.snapshotJson !== undefined) {
      snapshotJson = validateJsonText(input.snapshotJson, 'snapshotJson');
    }
    const runId = input.runId ?? (await this.ctx.newId());
    if (snapshotJson !== '') this.assertSnapshotBelongs(snapshotJson, runId, input.sessionId);
    await requireActiveOwner(this.ctx, input.ownerUserId, input.ownerActive);
    const ctx = this.ctx;
    await ctx.db.transaction(async (tx) => {
      const queue = await loadQueue(tx, ctx, input.ownerUserId, input.sessionId);
      if (queue.activeRunId !== '') {
        throw new AgentStoreError('conflict', 'session already has an active run');
      }
      const message = await loadMessage(tx, ctx, input.ownerUserId, input.messageId);
      if (message.sessionId !== input.sessionId) throw new AgentStoreError('not_found', 'message not found');
      if (message.status !== 'claimed') throw new AgentStoreError('conflict', `message is ${message.status}`);
      if (queue.paused && !message.promoted) throw new AgentStoreError('queue_paused', 'queue is paused');
      const session = await loadLiveSession(tx, ctx, input.ownerUserId, input.sessionId);
      const now = ctx.now();
      const nowStr = stamp(now);
      const skillIds =
        input.skillIdsJson !== undefined && input.skillIdsJson !== ''
          ? input.skillIdsJson
          : message.skillIdsJson !== ''
            ? message.skillIdsJson
            : '[]';
      const skillVersionsJson =
        input.skillVersionsJson !== undefined && input.skillVersionsJson.trim() !== ''
          ? validateJsonText(input.skillVersionsJson, 'skillVersionsJson')
          : message.skillVersionsJson !== undefined && message.skillVersionsJson.trim() !== ''
            ? message.skillVersionsJson
            : '{}';
      const budget =
        input.budgetMicrocredits !== undefined && input.budgetMicrocredits !== 0
          ? input.budgetMicrocredits
          : message.budgetMicrocredits;
      try {
        await this.insertRunTx(tx, {
          id: runId,
          ownerUserId: input.ownerUserId,
          sessionId: input.sessionId,
          scopeType: session.scopeType,
          scopeId: session.scopeId,
          messageId: input.messageId,
          status: 'queued',
          model: input.model !== undefined && input.model !== '' ? input.model : message.modelId,
          skillIdsJson: skillIds,
          skillVersionsJson,
          budgetMicrocredits: budget,
          definitionId: session.definitionId,
          definitionVersion: session.definitionVersion,
          createdAt: nowStr,
          updatedAt: nowStr,
        });
      } catch (error) {
        if (isUniqueViolation(error)) throw new AgentStoreError('conflict', 'run id already exists');
        throw error;
      }
      if (snapshotJson !== '') {
        await this.insertSnapshotTx(tx, runId, snapshotJson, nowStr);
      }
      const bound = await tx.run(
        `UPDATE agent_session_queues SET active_run_id=?, updated_at=?
         WHERE session_id=? AND user_id=? AND revision=? AND COALESCE(active_run_id,'')=''`,
        [runId, nowStr, input.sessionId, input.ownerUserId, queue.revision],
      );
      if (bound.changes !== 1) throw new AgentStoreError('conflict', 'queue active run changed concurrently');
    });
    return this.getRun(input.ownerUserId, runId);
  }

  /** Queued runs whose claimed message/queue binding exists but no control Task is associated. */
  async nextQueuedRunsWithoutControlTask(limit = 20): Promise<Run[]> {
    let bounded = limit;
    if (bounded <= 0) bounded = 20;
    if (bounded > 200) bounded = 200;
    const rows = await this.ctx.db.query<Record<string, unknown>>(
      `SELECT ${RUN_COLUMNS} FROM agent_runs
       WHERE status='queued' AND control_task_id='' AND id IN (
         SELECT r.id FROM agent_runs r
         JOIN agent_messages m ON m.id=r.message_id AND m.session_id=r.session_id AND m.user_id=r.user_id
         JOIN agent_session_queues q ON q.session_id=r.session_id AND q.user_id=r.user_id AND q.active_run_id=r.id
         WHERE r.status='queued' AND r.control_task_id='' AND m.status='claimed'
       )
       ORDER BY created_at ASC, id ASC LIMIT ?`,
      [bounded],
    );
    return rows.map(mapRun);
  }

  /** Move queued -> running once (guarded); an already-running run returns unchanged. */
  async markRunRunning(guard: LeaseGuard, ownerUserId: string, runId: string): Promise<Run> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(runId, 'runId');
    // Starting execution is a claim: a suspended owner may not start a run (E1).
    await requireActiveOwner(this.ctx, ownerUserId);
    const ctx = this.ctx;
    const now = ctx.now();
    return ctx.db.transaction(async (tx) => {
      const run = await lockRun(tx, ctx, ownerUserId, runId);
      assertLease(run, guard, now);
      if (run.status === 'running') return run;
      if (run.status !== 'queued') throw new AgentStoreError('conflict', `run status ${run.status} cannot start`);
      const nowStr = stamp(now);
      const updated = await tx.run(
        `UPDATE agent_runs SET status='running', started_at=COALESCE(started_at, ?), updated_at=?
         WHERE id=? AND user_id=? AND status='queued' AND control_epoch=?`,
        [nowStr, nowStr, runId, ownerUserId, guard.epoch],
      );
      if (updated.changes !== 1) throw new AgentStoreError('conflict', 'run status changed concurrently');
      return readRun(tx, ctx, ownerUserId, runId);
    });
  }

  /**
   * Append one raw event under the next monotonic seq. Prefer
   * `appendWorkerEvents` for idempotent worker outbox events.
   */
  async appendRunEvent(
    guard: LeaseGuard,
    ownerUserId: string,
    runId: string,
    kind: string,
    payloadJson?: string,
  ): Promise<number> {
    requireText(kind, 'event kind');
    const payload = payloadJson === undefined || payloadJson.trim() === '' ? '{}' : validateJsonText(payloadJson, 'payloadJson');
    const ctx = this.ctx;
    const now = ctx.now();
    const nowStr = stamp(now);
    return ctx.db.transaction(async (tx) => {
      const run = await lockRun(tx, ctx, ownerUserId, runId);
      assertLease(run, guard, now);
      const seq = run.latestSeq + 1;
      await tx.run(
        `INSERT INTO agent_run_events (run_id, seq, kind, payload_json, event_id, created_at)
         VALUES (?,?,?,?,?,?)`,
        [runId, seq, kind, payload, null, nowStr],
      );
      const updated = await tx.run(
        `UPDATE agent_runs SET latest_seq=?, event_count=event_count+1, updated_at=?
         WHERE id=? AND user_id=? AND latest_seq=? AND control_epoch=?`,
        [seq, nowStr, runId, ownerUserId, run.latestSeq, guard.epoch],
      );
      if (updated.changes !== 1) throw new AgentStoreError('conflict', 'run event head changed concurrently');
      return seq;
    });
  }

  /**
   * Append the not-yet-seen worker events in request order. `eventId` is the
   * idempotency key: a seen id with identical content is confirmed again
   * (accepted, no new row); a seen id with different content fails
   * `duplicate_event` and rolls back the whole batch. Accepted events advance
   * `confirmed_seq` monotonically.
   */
  async appendWorkerEvents(
    guard: LeaseGuard,
    ownerUserId: string,
    runId: string,
    events: readonly WorkerEvent[],
  ): Promise<AppendWorkerEventsResult> {
    if (!Array.isArray(events)) throw new AgentStoreError('invalid', 'events must be an array');
    for (const event of events) {
      requireText(event.eventId, 'event.eventId');
      requireText(event.kind, 'event.kind');
    }
    const ctx = this.ctx;
    const now = ctx.now();
    const nowStr = stamp(now);
    return ctx.db.transaction(async (tx) => {
      const run = await lockRun(tx, ctx, ownerUserId, runId);
      assertLease(run, guard, now);
      const existingRows = await tx.query<Record<string, unknown>>(
        `SELECT event_id, payload_json FROM agent_run_events WHERE run_id=? ORDER BY seq ASC`,
        [runId],
      );
      const seen = new Map<string, string>();
      for (const row of existingRows) {
        let eventId = toText(row['event_id']);
        const payload = toText(row['payload_json']);
        if (eventId === '') {
          try {
            const probe = JSON.parse(payload) as { event_id?: unknown };
            if (typeof probe.event_id === 'string' && probe.event_id.trim() !== '') eventId = probe.event_id;
          } catch {
            // Non-JSON or non-worker events have no idempotency key.
          }
        }
        if (eventId !== '') seen.set(eventId, payload);
      }
      let seq = run.latestSeq;
      let accepted = 0;
      let inserted = 0;
      for (const event of events) {
        const body = buildWorkerEventPayload(event);
        const previous = seen.get(event.eventId);
        if (previous !== undefined) {
          if (previous !== body) {
            throw new AgentStoreError('duplicate_event', `event id ${event.eventId} was reused with different content`);
          }
          accepted += 1;
          continue;
        }
        seq += 1;
        await tx.run(
          `INSERT INTO agent_run_events (run_id, seq, kind, payload_json, event_id, created_at)
           VALUES (?,?,?,?,?,?)`,
          [runId, seq, event.kind, body, event.eventId, nowStr],
        );
        seen.set(event.eventId, body);
        accepted += 1;
        inserted += 1;
      }
      if (inserted > 0) {
        const updated = await tx.run(
          `UPDATE agent_runs SET latest_seq=?,
             confirmed_seq=CASE WHEN confirmed_seq < ? THEN ? ELSE confirmed_seq END,
             event_count=event_count+?, updated_at=?
           WHERE id=? AND user_id=? AND latest_seq=? AND control_epoch=?`,
          [seq, seq, seq, inserted, nowStr, runId, ownerUserId, run.latestSeq, guard.epoch],
        );
        if (updated.changes !== 1) throw new AgentStoreError('conflict', 'run event head changed concurrently');
      }
      return { accepted, latestSeq: seq };
    });
  }

  /** Owner-scoped events strictly after `afterSeq`, ascending. */
  async listRunEventsAfter(
    ownerUserId: string,
    runId: string,
    afterSeq: number,
    limit = 100,
  ): Promise<RunEvent[]> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(runId, 'runId');
    requireNonNegativeInt(afterSeq, 'afterSeq');
    let bounded = limit;
    if (bounded <= 0) bounded = 100;
    if (bounded > 500) bounded = 500;
    await readRun(this.ctx.db, this.ctx, ownerUserId, runId);
    const rows = await this.ctx.db.query<Record<string, unknown>>(
      `SELECT seq, run_id, kind, payload_json, event_id, created_at FROM agent_run_events
       WHERE run_id=? AND seq>? ORDER BY seq ASC LIMIT ?`,
      [runId, afterSeq, bounded],
    );
    return rows.map(mapRunEvent);
  }

  /**
   * SSE read helper: owner-scoped run state plus events strictly after
   * `afterSeq`, in ascending order, and whether the run is terminal.
   */
  async readRunStream(input: {
    ownerUserId: string;
    runId: string;
    afterSeq?: number;
    limit?: number;
  }): Promise<{ run: Run; events: RunEvent[]; terminal: boolean }> {
    const run = await this.getRun(input.ownerUserId, input.runId);
    const events = await this.listRunEventsAfter(
      input.ownerUserId,
      input.runId,
      input.afterSeq ?? 0,
      input.limit ?? 100,
    );
    return { run, events, terminal: isTerminalRunStatus(run.status) };
  }

  /**
   * Advance the confirmed watermark monotonically. `seq` may not exceed
   * `latest_seq`: unconfirmed events do not exist yet.
   */
  async confirmRunSeq(guard: LeaseGuard, ownerUserId: string, runId: string, seq: number): Promise<Run> {
    requireNonNegativeInt(seq, 'seq');
    const ctx = this.ctx;
    const now = ctx.now();
    const nowStr = stamp(now);
    return ctx.db.transaction(async (tx) => {
      const run = await lockRun(tx, ctx, ownerUserId, runId);
      assertLease(run, guard, now);
      if (seq > run.latestSeq) {
        throw new AgentStoreError('invalid', 'cannot confirm a sequence beyond latest_seq');
      }
      await tx.run(
        `UPDATE agent_runs SET confirmed_seq = CASE WHEN confirmed_seq < ? THEN ? ELSE confirmed_seq END,
           updated_at=? WHERE id=? AND user_id=? AND control_epoch=?`,
        [seq, seq, nowStr, runId, ownerUserId, guard.epoch],
      );
      return readRun(tx, ctx, ownerUserId, runId);
    });
  }

  async saveRunSnapshot(guard: LeaseGuard, ownerUserId: string, runId: string, snapshotJson: string): Promise<void> {
    const snapshot = validateJsonText(snapshotJson, 'snapshotJson');
    const ctx = this.ctx;
    const now = ctx.now();
    const nowStr = stamp(now);
    await ctx.db.transaction(async (tx) => {
      const run = await lockRun(tx, ctx, ownerUserId, runId);
      assertLease(run, guard, now);
      await tx.run(
        `INSERT INTO agent_run_snapshots (run_id, snapshot_json, updated_at) VALUES (?,?,?)
         ON CONFLICT (run_id) DO UPDATE SET snapshot_json=excluded.snapshot_json, updated_at=excluded.updated_at`,
        [runId, snapshot, nowStr],
      );
    });
  }

  async getRunSnapshot(ownerUserId: string, runId: string): Promise<string> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(runId, 'runId');
    const rows = await this.ctx.db.query<Record<string, unknown>>(
      `SELECT s.snapshot_json FROM agent_run_snapshots s
       JOIN agent_runs r ON r.id = s.run_id AND r.user_id = ? WHERE s.run_id = ?`,
      [ownerUserId, runId],
    );
    const row = rows[0];
    if (!row) throw new AgentStoreError('not_found', 'run snapshot not found');
    return toText(row['snapshot_json']);
  }

  /**
   * Persist at most one current checkpoint per run. Same compaction id + same
   * content is accepted idempotently; a stale/older-confirmed replacement
   * leaves the old row untouched and appends no event.
   */
  async saveRunCheckpoint(
    guard: LeaseGuard,
    ownerUserId: string,
    runId: string,
    input: CheckpointInput,
  ): Promise<SaveCheckpointResult> {
    requireText(input.compactionId, 'compactionId');
    requireText(input.summary, 'summary');
    requireNonNegativeInt(input.replacesThroughIndex, 'replacesThroughIndex');
    requireNonNegativeInt(input.tokensBefore, 'tokensBefore');
    requireNonNegativeInt(input.tokensAfter, 'tokensAfter');
    const through = `index:${input.replacesThroughIndex}`;
    const ctx = this.ctx;
    const now = ctx.now();
    const nowStr = stamp(now);
    return ctx.db.transaction(async (tx) => {
      const run = await lockRun(tx, ctx, ownerUserId, runId);
      assertLease(run, guard, now);
      const existingRows = await tx.query<Record<string, unknown>>(
        `SELECT ${CHECKPOINT_COLUMNS} FROM agent_run_checkpoints WHERE run_id=?`,
        [runId],
      );
      const existingRow = existingRows[0];
      if (existingRow) {
        const existing = mapCheckpoint(existingRow);
        if (existing.checkpointId === input.compactionId) {
          if (existing.summary !== input.summary || existing.throughEntryId !== through) {
            return { status: 'stale' as const, checkpointId: '' };
          }
          return { status: 'accepted' as const, checkpointId: existing.checkpointId };
        }
        if (existing.confirmedSeq >= run.confirmedSeq) {
          return { status: 'stale' as const, checkpointId: '' };
        }
        const updated = await tx.run(
          `UPDATE agent_run_checkpoints SET checkpoint_id=?, summary=?, through_entry_id=?,
             confirmed_seq=?, updated_at=? WHERE run_id=? AND checkpoint_id=?`,
          [input.compactionId, input.summary, through, run.confirmedSeq, nowStr, runId, existing.checkpointId],
        );
        if (updated.changes !== 1) throw new AgentStoreError('conflict', 'checkpoint changed concurrently');
      } else {
        await tx.run(
          `INSERT INTO agent_run_checkpoints
           (run_id, checkpoint_id, summary, through_entry_id, confirmed_seq, created_at, updated_at)
           VALUES (?,?,?,?,?,?,?)`,
          [runId, input.compactionId, input.summary, through, run.confirmedSeq, nowStr, nowStr],
        );
      }
      const seq = run.latestSeq + 1;
      await tx.run(
        `INSERT INTO agent_run_events (run_id, seq, kind, payload_json, event_id, created_at)
         VALUES (?,?,?,?,?,?)`,
        [runId, seq, CHECKPOINT_EVENT_KIND, buildCheckpointPayload(input, run.confirmedSeq), null, nowStr],
      );
      const updatedRun = await tx.run(
        `UPDATE agent_runs SET latest_seq=?, event_count=event_count+1, updated_at=?
         WHERE id=? AND user_id=? AND latest_seq=? AND control_epoch=?`,
        [seq, nowStr, runId, ownerUserId, run.latestSeq, guard.epoch],
      );
      if (updatedRun.changes !== 1) throw new AgentStoreError('conflict', 'run event head changed concurrently');
      return { status: 'accepted' as const, checkpointId: input.compactionId };
    });
  }

  async getRunCheckpoint(ownerUserId: string, runId: string): Promise<RunCheckpoint | null> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(runId, 'runId');
    await readRun(this.ctx.db, this.ctx, ownerUserId, runId);
    const rows = await this.ctx.db.query<Record<string, unknown>>(
      `SELECT ${CHECKPOINT_COLUMNS} FROM agent_run_checkpoints WHERE run_id=?`,
      [runId],
    );
    const row = rows[0];
    return row ? mapCheckpoint(row) : null;
  }

  /** Append one new state snapshot for a tool batch (authoritative event log). */
  async saveToolBatch(
    guard: LeaseGuard,
    ownerUserId: string,
    runId: string,
    batchId: string,
    payloadJson: string,
  ): Promise<number> {
    requireText(batchId, 'batchId');
    const payload = validateJsonText(payloadJson, 'payloadJson');
    let probe: unknown;
    try {
      probe = JSON.parse(payload);
    } catch {
      throw new AgentStoreError('invalid', 'tool batch payload must be valid JSON');
    }
    if (probe === null || typeof probe !== 'object' || Array.isArray(probe)) {
      throw new AgentStoreError('invalid', 'tool batch payload must be a JSON object');
    }
    if ((probe as { batch_id?: unknown }).batch_id !== batchId) {
      throw new AgentStoreError('invalid', 'tool batch payload batch_id does not match');
    }
    const ctx = this.ctx;
    const now = ctx.now();
    const nowStr = stamp(now);
    return ctx.db.transaction(async (tx) => {
      const run = await lockRun(tx, ctx, ownerUserId, runId);
      assertLease(run, guard, now);
      const seq = run.latestSeq + 1;
      await tx.run(
        `INSERT INTO agent_run_events (run_id, seq, kind, payload_json, event_id, created_at)
         VALUES (?,?,?,?,?,?)`,
        [runId, seq, TOOL_BATCH_EVENT_KIND, payload, null, nowStr],
      );
      const updated = await tx.run(
        `UPDATE agent_runs SET latest_seq=?, event_count=event_count+1, updated_at=?
         WHERE id=? AND user_id=? AND latest_seq=? AND control_epoch=?`,
        [seq, nowStr, runId, ownerUserId, run.latestSeq, guard.epoch],
      );
      if (updated.changes !== 1) throw new AgentStoreError('conflict', 'run event head changed concurrently');
      return seq;
    });
  }

  /** Latest persisted state of one tool batch, or null when never written. */
  async getToolBatch(ownerUserId: string, runId: string, batchId: string): Promise<string | null> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(runId, 'runId');
    requireText(batchId, 'batchId');
    await readRun(this.ctx.db, this.ctx, ownerUserId, runId);
    const rows = await this.ctx.db.query<Record<string, unknown>>(
      `SELECT payload_json FROM agent_run_events WHERE run_id=? AND kind=? ORDER BY seq ASC`,
      [runId, TOOL_BATCH_EVENT_KIND],
    );
    let latest: string | null = null;
    for (const row of rows) {
      const payload = toText(row['payload_json']);
      try {
        const probe = JSON.parse(payload) as { batch_id?: unknown };
        if (probe.batch_id === batchId) latest = payload;
      } catch {
        // Ignore unrelated corrupt rows; only matching batch state is returned.
      }
    }
    return latest;
  }

  /**
   * Unique guarded terminal transition. Writes the terminal event, run status,
   * error/usage payload, queue/message cleanup and the pending control-Task
   * release record in ONE transaction. Repeating the same terminal status is an
   * idempotent read-only duplicate; a different status is refused. A failed Go
   * release never rolls the terminal state back.
   */
  async finishRunTerminal(
    guard: LeaseGuard,
    ownerUserId: string,
    runId: string,
    input: TerminalInput,
  ): Promise<TerminalResult> {
    if (!isTerminalRunStatus(input.status)) {
      throw new AgentStoreError('invalid', `invalid terminal status ${String(input.status)}`);
    }
    const reason =
      input.reason !== undefined && input.reason.trim() !== ''
        ? input.reason
        : input.errorMessage !== undefined && input.errorMessage.trim() !== ''
          ? input.errorMessage
          : input.status;
    const ctx = this.ctx;
    const now = ctx.now();
    const nowStr = stamp(now);
    return ctx.db.transaction(async (tx) => {
      const run = await lockRun(tx, ctx, ownerUserId, runId);
      if (isTerminalRunStatus(run.status)) {
        if (run.status === input.status) {
          const releasePending =
            run.control.taskId !== '' &&
            run.control.releaseState !== 'released' &&
            run.control.releaseState !== 'abandoned';
          return { duplicate: true, run, releasePending };
        }
        throw new AgentStoreError('lease_lost', `run is already terminal as ${run.status}`);
      }
      assertLease(run, guard, now);
      const payload = buildTerminalPayload(input);
      const seq = run.latestSeq + 1;
      await tx.run(
        `INSERT INTO agent_run_events (run_id, seq, kind, payload_json, event_id, created_at)
         VALUES (?,?,?,?,?,?)`,
        [runId, seq, TERMINAL_EVENT_KIND, payload, null, nowStr],
      );
      const hasControlTask = run.control.taskId !== '';
      const updated = await tx.run(
        `UPDATE agent_runs SET
           status=?, error_code=?, error_message=?, error_retryable=?,
           latest_seq=?, event_count=event_count+1, completed_at=?, updated_at=?,
           control_release_state=CASE WHEN control_task_id <> '' THEN 'pending' ELSE control_release_state END,
           control_release_attempt=CASE WHEN control_task_id <> '' THEN 0 ELSE control_release_attempt END,
           control_release_error=CASE WHEN control_task_id <> '' THEN '' ELSE control_release_error END,
           control_release_status=CASE WHEN control_task_id <> '' THEN ? ELSE control_release_status END,
           control_release_reason=CASE WHEN control_task_id <> '' THEN ? ELSE control_release_reason END,
           control_release_last_attempt_at=NULL,
           control_release_next_attempt_at=CASE WHEN control_task_id <> '' THEN ? ELSE control_release_next_attempt_at END,
           control_release_at=NULL
         WHERE id=? AND user_id=? AND status=? AND latest_seq=? AND control_epoch=?`,
        [
          input.status,
          input.errorCode ?? '',
          input.errorMessage ?? '',
          truth(Boolean(input.errorRetryable)),
          seq,
          nowStr,
          nowStr,
          input.status,
          reason,
          nowStr,
          runId,
          ownerUserId,
          run.status,
          run.latestSeq,
          guard.epoch,
        ],
      );
      if (updated.changes !== 1) throw new AgentStoreError('conflict', 'run terminal transition lost a race');
      await this.releaseQueueAndMessageTx(tx, ownerUserId, run, nowStr);
      if (input.status === 'succeeded' && input.suggestedTitle && run.scopeType === 'home') {
        // Same lease and transaction as the terminal event. A concurrent rename wins.
        await tx.run(
          `UPDATE agent_sessions SET title=?
           WHERE id=? AND user_id=? AND status='active' AND deleted_at IS NULL AND title=?`,
          [input.suggestedTitle.title, run.sessionId, ownerUserId, titleFromText(input.suggestedTitle.firstText)],
        );
      }
      const finalRun = await readRun(tx, ctx, ownerUserId, runId);
      return { duplicate: false, run: finalRun, releasePending: hasControlTask };
    });
  }

  /**
   * Owner-authorised cancel. Idempotent: an already terminal run is returned
   * unchanged (old `CancelRun` behaviour), never re-terminated. Appends the
   * terminal event and marks a pending control-Task release atomically.
   *
   * This is the management terminal path (owner authority, no worker
   * generation required, so a dead worker cannot make a run uncancellable).
   * Callers that want the §6 generation check on the cancel write may pass
   * `options.guard` (e.g. `leases.currentGuard(owner, runId)`); the worker
   * terminal path is `finishRunTerminal`, which always requires a guard.
   */
  async cancelRun(
    ownerUserId: string,
    runId: string,
    reason = 'canceled',
    options: { guard?: LeaseGuard } = {},
  ): Promise<CancelResult> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(runId, 'runId');
    const cancelReason = reason.trim() === '' ? 'canceled' : reason;
    const ctx = this.ctx;
    const now = ctx.now();
    const nowStr = stamp(now);
    return ctx.db.transaction(async (tx) => {
      const run = await lockRun(tx, ctx, ownerUserId, runId);
      if (isTerminalRunStatus(run.status)) {
        return { status: run.status, duplicate: true, run };
      }
      if (options.guard) assertLease(run, options.guard, now);
      const seq = run.latestSeq + 1;
      const payload = JSON.stringify({ error: { code: 'canceled', message: cancelReason }, status: 'canceled' });
      await tx.run(
        `INSERT INTO agent_run_events (run_id, seq, kind, payload_json, event_id, created_at)
         VALUES (?,?,?,?,?,?)`,
        [runId, seq, TERMINAL_EVENT_KIND, payload, null, nowStr],
      );
      const updated = await tx.run(
        `UPDATE agent_runs SET
           status='canceled', error_code='canceled', error_message=?, error_retryable=0,
           latest_seq=?, event_count=event_count+1, completed_at=?, updated_at=?,
           cancel_requested=1, cancel_reason=?, cancel_requested_at=COALESCE(cancel_requested_at, ?),
           control_release_state=CASE WHEN control_task_id <> '' THEN 'pending' ELSE control_release_state END,
           control_release_attempt=CASE WHEN control_task_id <> '' THEN 0 ELSE control_release_attempt END,
           control_release_error=CASE WHEN control_task_id <> '' THEN '' ELSE control_release_error END,
           control_release_status=CASE WHEN control_task_id <> '' THEN 'canceled' ELSE control_release_status END,
           control_release_reason=CASE WHEN control_task_id <> '' THEN ? ELSE control_release_reason END,
           control_release_last_attempt_at=NULL,
           control_release_next_attempt_at=CASE WHEN control_task_id <> '' THEN ? ELSE control_release_next_attempt_at END,
           control_release_at=NULL
         WHERE id=? AND user_id=? AND status=? AND latest_seq=? AND control_epoch=?`,
        [
          cancelReason,
          seq,
          nowStr,
          nowStr,
          cancelReason,
          nowStr,
          cancelReason,
          nowStr,
          runId,
          ownerUserId,
          run.status,
          run.latestSeq,
          run.control.epoch,
        ],
      );
      if (updated.changes !== 1) throw new AgentStoreError('conflict', 'run cancel lost a race');
      await this.releaseQueueAndMessageTx(tx, ownerUserId, run, nowStr);
      const finalRun = await readRun(tx, ctx, ownerUserId, runId);
      return { status: 'canceled', duplicate: false, run: finalRun };
    });
  }

  /**
   * Record a durable cancel intent without terminating the run. B08 can poll
   * `run.control.cancelRequested` and let the holder drive the guarded terminal
   * transition; `cancelRun` is the direct owner terminal path.
   */
  async requestCancel(ownerUserId: string, runId: string, reason = 'canceled'): Promise<Run> {
    requireText(ownerUserId, 'ownerUserId');
    requireText(runId, 'runId');
    const cancelReason = reason.trim() === '' ? 'canceled' : reason;
    const ctx = this.ctx;
    const nowStr = stamp(ctx.now());
    return ctx.db.transaction(async (tx) => {
      const run = await lockRun(tx, ctx, ownerUserId, runId);
      if (isTerminalRunStatus(run.status)) return run;
      await tx.run(
        `UPDATE agent_runs SET cancel_requested=1, cancel_reason=?,
           cancel_requested_at=COALESCE(cancel_requested_at, ?), updated_at=?
         WHERE id=? AND user_id=?`,
        [cancelReason, nowStr, nowStr, runId, ownerUserId],
      );
      return readRun(tx, ctx, ownerUserId, runId);
    });
  }

  private async releaseQueueAndMessageTx(
    tx: SqlTx,
    ownerUserId: string,
    run: Run,
    nowStr: string,
  ): Promise<void> {
    await tx.run(
      `UPDATE agent_session_queues SET active_run_id='', updated_at=?
       WHERE session_id=? AND user_id=? AND active_run_id=?`,
      [nowStr, run.sessionId, ownerUserId, run.id],
    );
    if (run.messageId !== '') {
      await tx.run(
        `UPDATE agent_messages SET status='completed', completed_at=?, updated_at=?
         WHERE id=? AND user_id=? AND session_id=? AND status='claimed'`,
        [nowStr, nowStr, run.messageId, ownerUserId, run.sessionId],
      );
    }
  }
}
