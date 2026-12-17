/**
 * Legacy compatibility backfill.
 *
 * Before Node owned the Agent database, the association between a Run and its
 * control Task, and the control-Task release attempts, lived in the
 * authoritative event log (`control_task` and `control_lease_release` events).
 * Migration 0002 adds explicit columns on `agent_runs`. This helper derives
 * those columns from the event log so a migrated legacy database:
 *
 * - keeps a pending/abandoned release blocking cleanup and retryable by the
 *   maintenance sweep (E2);
 * - keeps `event_id` idempotency for worker events written by the old store.
 *
 * It only fills rows whose new columns are still empty, so it is safe to run
 * after a normal Node migration or after importing a legacy dump.
 */
import type { SqlTx } from './sql.js';
import { toInt, toText } from './sql.js';
import { stamp } from './time.js';

interface LegacyEventRow {
  run_id: string;
  payload_json: string;
  created_at: string;
}

interface LegacyRunRow {
  id: string;
  status: string;
  control_task_id: string;
  control_release_state: string;
}

function parseJson(raw: unknown): Record<string, unknown> | null {
  try {
    const parsed: unknown = JSON.parse(toText(raw));
    return parsed !== null && typeof parsed === 'object' && !Array.isArray(parsed)
      ? (parsed as Record<string, unknown>)
      : null;
  } catch {
    return null;
  }
}

export async function backfillLegacyControlState(tx: SqlTx, now: () => Date): Promise<void> {
  // 1. Backfill event_id from the JSON payload for legacy worker events.
  const missingEventIds = await tx.query<{ run_id: string; seq: number; payload_json: string }>(
    `SELECT run_id, seq, payload_json FROM agent_run_events WHERE event_id IS NULL`,
  );
  for (const row of missingEventIds) {
    const payload = parseJson(row.payload_json);
    const eventId = payload && typeof payload['event_id'] === 'string' ? payload['event_id'] : '';
    if (eventId.trim() === '') continue;
    await tx.run(`UPDATE agent_run_events SET event_id=? WHERE run_id=? AND seq=?`, [
      eventId,
      row.run_id,
      toInt(row.seq),
    ]);
  }

  // 2. Derive control Task association and release state from legacy events.
  const runs = await tx.query<LegacyRunRow>(
    `SELECT id, status, control_task_id, control_release_state FROM agent_runs`,
  );
  if (runs.length === 0) return;
  const taskEvents = await tx.query<LegacyEventRow>(
    `SELECT run_id, payload_json, created_at FROM agent_run_events
     WHERE kind='control_task' ORDER BY seq ASC`,
  );
  const releaseEvents = await tx.query<LegacyEventRow>(
    `SELECT run_id, payload_json, created_at FROM agent_run_events
     WHERE kind='control_lease_release' ORDER BY seq ASC`,
  );
  const latestTask = new Map<string, string>();
  for (const ev of taskEvents) {
    const payload = parseJson(ev.payload_json);
    const taskId = payload && typeof payload['task_id'] === 'string' ? payload['task_id'] : '';
    if (taskId.trim() !== '') latestTask.set(ev.run_id, taskId);
  }
  const latestRelease = new Map<string, { payload: Record<string, unknown>; createdAt: string }>();
  for (const ev of releaseEvents) {
    const payload = parseJson(ev.payload_json);
    if (payload) latestRelease.set(ev.run_id, { payload, createdAt: ev.created_at });
  }

  const nowStr = stamp(now());
  for (const run of runs) {
    const taskId = latestTask.get(run.id) ?? '';
    const release = latestRelease.get(run.id);
    const releaseTaskId =
      release && typeof release.payload['task_id'] === 'string' ? release.payload['task_id'] : '';
    if (taskId.trim() === '' && releaseTaskId.trim() === '') continue;

    // Do not overwrite a row already written by Node.
    if (toText(run.control_task_id) !== '' || toText(run.control_release_state) !== '') {
      continue;
    }

    const resolvedTaskId = releaseTaskId.trim() !== '' ? releaseTaskId : taskId;
    if (release) {
      const state = toText(release.payload['state']);
      const attempt = toInt(release.payload['attempt']);
      const fence = toInt(release.payload['fence']);
      const workerId = toText(release.payload['worker_id']);
      const status = toText(release.payload['status']);
      const reason = toText(release.payload['reason']);
      const lastCode = toText(release.payload['last_code']);
      const resolvedState =
        state === 'released' ? 'released' : state === 'abandoned' ? 'abandoned' : 'pending';
      await tx.run(
        `UPDATE agent_runs SET
           control_task_id=?, control_worker_id=?, control_fence=?,
           control_state=?, control_release_state=?, control_release_attempt=?,
           control_release_error=?, control_release_status=?, control_release_reason=?,
           control_release_at=?, control_release_next_attempt_at=?
         WHERE id=? AND control_task_id='' AND control_release_state=''`,
        [
          resolvedTaskId,
          workerId,
          fence,
          resolvedState === 'released' ? 'released' : resolvedState === 'abandoned' ? 'abandoned' : 'active',
          resolvedState,
          attempt,
          lastCode,
          status,
          reason,
          resolvedState === 'pending' ? null : release.createdAt,
          resolvedState === 'pending' ? nowStr : null,
          run.id,
        ],
      );
      continue;
    }

    // A bound control Task without any release trace: keep the association. A
    // terminal run becomes a pending release so cleanup blocks and maintenance
    // retries; a live run stays available for a new worker to register.
    if (run.status === 'succeeded' || run.status === 'failed' || run.status === 'canceled') {
      await tx.run(
        `UPDATE agent_runs SET
           control_task_id=?, control_state='active', control_release_state='pending',
           control_release_attempt=0, control_release_error='', control_release_status=?,
           control_release_reason=?, control_release_next_attempt_at=?
         WHERE id=? AND control_task_id='' AND control_release_state=''`,
        [taskId, run.status, run.status, nowStr, run.id],
      );
    } else {
      await tx.run(
        `UPDATE agent_runs SET control_task_id=?
         WHERE id=? AND control_task_id='' AND control_release_state=''`,
        [taskId, run.id],
      );
    }
  }
}
