/**
 * Shared store context, trusted owner gating and the B02 §6 write-generation
 * guard. Every run-row mutation goes through `lockRun` inside a transaction so
 * PostgreSQL serialises on `SELECT ... FOR UPDATE` and SQLite serialises on
 * `BEGIN IMMEDIATE`.
 */
import { AgentStoreError } from './errors.js';
import { RUN_COLUMNS, mapRun } from './mappers.js';
import { isBefore, stamp } from './time.js';
import type { SqlDb, SqlTx } from './sql.js';
import type {
  Dialect,
  LeaseGuard,
  LeaseRegistration,
  OwnerGate,
  Run,
  RunOccupancy,
} from './types.js';
import { isTerminalRunStatus } from './types.js';

/** Default `CLOCK_SKEW_MS` (B02 §6): local write deadline = Task expiry - 5s. */
export const DEFAULT_LEASE_SKEW_MS = 5000;

export interface StoreDeps {
  db: SqlDb;
  /** Trusted active-owner gate. Required: fail closed if the account is inactive or the check throws. */
  ownerGate: OwnerGate;
  /** Task occupancy gate used by cleanup (E3). Required; errors retain evidence. */
  runOccupancy: RunOccupancy;
  now?: () => Date;
  newId?: () => string;
  /** Clock skew subtracted from the Task lease expiry for the local write deadline. Default 5000ms. */
  leaseSkewMs?: number;
}

export interface StoreContext {
  db: SqlDb;
  dialect: Dialect;
  now: () => Date;
  newId: () => string;
  ownerGate: OwnerGate;
  runOccupancy: RunOccupancy;
  leaseSkewMs: number;
}

export function createContext(deps: StoreDeps): StoreContext {
  if (!deps.db) throw new AgentStoreError('invalid', 'store deps.db is required');
  if (typeof deps.ownerGate !== 'function') {
    throw new AgentStoreError('invalid', 'store deps.ownerGate is required (fail-closed owner check)');
  }
  if (typeof deps.runOccupancy !== 'function') {
    throw new AgentStoreError('invalid', 'store deps.runOccupancy is required (cleanup must not guess)');
  }
  const leaseSkewMs = deps.leaseSkewMs ?? DEFAULT_LEASE_SKEW_MS;
  if (!Number.isFinite(leaseSkewMs) || leaseSkewMs < 0) {
    throw new AgentStoreError('invalid', 'leaseSkewMs must be a non-negative finite number');
  }
  return {
    db: deps.db,
    dialect: deps.db.dialect,
    now: deps.now ?? (() => new Date()),
    newId: deps.newId ?? (() => globalThis.crypto.randomUUID()),
    ownerGate: deps.ownerGate,
    runOccupancy: deps.runOccupancy,
    leaseSkewMs,
  };
}

export function nowOf(ctx: StoreContext, override?: Date): Date {
  return override ? new Date(override.getTime()) : ctx.now();
}

export function nowStampOf(ctx: StoreContext, override?: Date): string {
  return stamp(nowOf(ctx, override));
}

export function requireText(value: unknown, field: string): string {
  if (typeof value !== 'string' || value.trim() === '') {
    throw new AgentStoreError('invalid', `${field} is required`);
  }
  return value;
}

export function optionalText(value: unknown, field: string): string {
  if (value === undefined || value === null) return '';
  if (typeof value !== 'string') throw new AgentStoreError('invalid', `${field} must be a string`);
  return value;
}

export function requirePositiveInt(value: unknown, field: string): number {
  if (typeof value !== 'number' || !Number.isInteger(value) || value < 1) {
    throw new AgentStoreError('invalid', `${field} must be a positive integer`);
  }
  return value;
}

export function requireNonNegativeInt(value: unknown, field: string): number {
  if (typeof value !== 'number' || !Number.isInteger(value) || value < 0) {
    throw new AgentStoreError('invalid', `${field} must be a non-negative integer`);
  }
  return value;
}

export function validateJsonText(value: unknown, field: string, allowEmpty = false): string {
  if (typeof value !== 'string') throw new AgentStoreError('invalid', `${field} must be a JSON string`);
  const raw = value.trim();
  if (raw === '') {
    if (allowEmpty) return '';
    throw new AgentStoreError('invalid', `${field} is required`);
  }
  try {
    JSON.parse(raw);
  } catch {
    throw new AgentStoreError('invalid', `${field} must be valid JSON`);
  }
  return value;
}

/**
 * Trusted active-owner gate for work-creating / work-claiming operations.
 * `ownerActive` (per-call trusted answer) wins when supplied; otherwise the
 * injected gate is consulted. Any false/throw refuses with `owner_inactive`.
 */
export async function requireActiveOwner(
  ctx: StoreContext,
  ownerUserId: string,
  ownerActive?: boolean,
): Promise<void> {
  if (typeof ownerUserId !== 'string' || ownerUserId.trim() === '') {
    throw new AgentStoreError('invalid', 'ownerUserId is required');
  }
  if (ownerActive === false) {
    throw new AgentStoreError('owner_inactive', 'owner account is not active');
  }
  if (ownerActive === true) return;
  let active: boolean;
  try {
    active = await ctx.ownerGate(ownerUserId);
  } catch (error) {
    throw new AgentStoreError('owner_inactive', 'owner account status could not be verified', {
      cause: error,
    });
  }
  if (!active) throw new AgentStoreError('owner_inactive', 'owner account is not active');
}

/** Read one owner-scoped run inside the current executor. */
export async function readRun(
  db: SqlDb | SqlTx,
  ctx: StoreContext,
  ownerUserId: string,
  runId: string,
): Promise<Run> {
  const rows = await db.query<Record<string, unknown>>(
    `SELECT ${RUN_COLUMNS} FROM agent_runs WHERE id=? AND user_id=?`,
    [runId, ownerUserId],
  );
  const row = rows[0];
  if (!row) throw new AgentStoreError('not_found', 'run not found');
  return mapRun(row);
}

/**
 * Lock the owner's run row for the rest of the transaction. PostgreSQL uses
 * `SELECT ... FOR UPDATE`; SQLite already holds the write lock via
 * `BEGIN IMMEDIATE`. This is the serialization point for claim registration,
 * renew, seal, guarded writes, terminal transitions and cancel.
 */
export async function lockRun(
  tx: SqlTx,
  ctx: StoreContext,
  ownerUserId: string,
  runId: string,
): Promise<Run> {
  const lock = ctx.dialect === 'postgres' ? ' FOR UPDATE' : '';
  const rows = await tx.query<Record<string, unknown>>(
    `SELECT ${RUN_COLUMNS} FROM agent_runs WHERE id=? AND user_id=?${lock}`,
    [runId, ownerUserId],
  );
  const row = rows[0];
  if (!row) throw new AgentStoreError('not_found', 'run not found');
  return mapRun(row);
}

/** Human-readable but secret-free reason for a guard refusal. */
function leaseReason(run: Run, guard: LeaseGuard, now: Date): string | null {
  if (isTerminalRunStatus(run.status)) return 'run is terminal';
  if (run.control.state !== 'active') return `control state is ${run.control.state}`;
  if (run.control.workerId !== guard.workerId) return 'worker is not the current holder';
  if (run.control.fence !== guard.fence) return 'fence is stale';
  if (run.control.epoch !== guard.epoch) return 'write generation is stale';
  if (guard.taskId !== undefined && run.control.taskId !== guard.taskId) return 'task id does not match';
  if (guard.leaseId !== undefined && run.control.leaseId !== guard.leaseId) return 'lease id does not match';
  if (!isBefore(now, run.control.writeExpiresAt)) return 'write permission has expired';
  return null;
}

/**
 * Enforce §6: non-terminal run, holder = self, fence/epoch current, and
 * `now < write_expires_at`. Callers MUST have locked the run row in the same
 * transaction first, and must throw before any mutation when this rejects.
 */
export function assertLease(run: Run, guard: LeaseGuard, now: Date): void {
  if (!guard || typeof guard.workerId !== 'string' || guard.workerId.trim() === '') {
    throw new AgentStoreError('lease_lost', 'a live write guard is required');
  }
  const reason = leaseReason(run, guard, now);
  if (reason !== null) {
    throw new AgentStoreError('lease_lost', `lease is not valid: ${reason}`);
  }
}

export function isValidLeaseNow(run: Run, now: Date): boolean {
  return (
    !isTerminalRunStatus(run.status) &&
    run.control.state === 'active' &&
    isBefore(now, run.control.writeExpiresAt)
  );
}

/** Build the guard token for the current live holder (management helpers, e.g. approval decide). */
export function guardFromRun(run: Run, now: Date): LeaseGuard | null {
  if (!isValidLeaseNow(run, now)) return null;
  return {
    workerId: run.control.workerId,
    fence: run.control.fence,
    epoch: run.control.epoch,
    taskId: run.control.taskId,
    leaseId: run.control.leaseId,
  };
}

export function toRegistration(run: Run): LeaseRegistration {
  return {
    ownerUserId: run.ownerUserId,
    runId: run.id,
    taskId: run.control.taskId,
    leaseId: run.control.leaseId,
    workerId: run.control.workerId,
    fence: run.control.fence,
    epoch: run.control.epoch,
    leaseExpiresAt: run.control.leaseExpiresAt ?? '',
    writeExpiresAt: run.control.writeExpiresAt ?? '',
  };
}
