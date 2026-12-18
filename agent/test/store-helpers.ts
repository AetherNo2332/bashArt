/**
 * Shared test harness for the Node Agent store SQLite tests. Not a test file
 * itself (no `.test.ts` suffix), so `node --test` never executes it.
 */
import { mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import {
  applyMigrations,
  createAgentStore,
  createSqliteDb,
  type AgentStore,
  type LeaseGuard,
  type LeaseRegistration,
  type SqlDb,
} from '../src/store/index.js';

export interface TestClock {
  value: Date;
  set(date: Date): void;
  advance(ms: number): void;
}

export interface TestEnv {
  store: AgentStore;
  db: SqlDb;
  dir: string;
  path: string;
  clock: TestClock;
  ownerActive: { value: boolean };
  occupancy: { busy: boolean; fail: Error | null };
  close(): Promise<void>;
}

export async function createTestEnv(
  options: { ownerActive?: boolean; skewMs?: number; now?: Date } = {},
): Promise<TestEnv> {
  const dir = mkdtempSync(join(tmpdir(), 'bashart-agent-store-'));
  const path = join(dir, 'agent.sqlite');
  const db = createSqliteDb(path);
  await applyMigrations(db);
  const clock: TestClock = {
    value: options.now ?? new Date('2026-12-17T12:00:00.000Z'),
    set(date: Date) {
      this.value = new Date(date.getTime());
    },
    advance(ms: number) {
      this.value = new Date(this.value.getTime() + ms);
    },
  };
  const ownerActive = { value: options.ownerActive ?? true };
  const occupancy = { busy: false, fail: null as Error | null };
  const store = await createAgentStore({
    db,
    ownerGate: async () => ownerActive.value,
    runOccupancy: async () => {
      if (occupancy.fail) throw occupancy.fail;
      return occupancy.busy;
    },
    now: () => clock.value,
    leaseSkewMs: options.skewMs ?? 5000,
  });
  return {
    store,
    db,
    dir,
    path,
    clock,
    ownerActive,
    occupancy,
    async close() {
      await store.close().catch(() => undefined);
      rmSync(dir, { recursive: true, force: true });
    },
  };
}

let counter = 0;
export function unique(prefix: string): string {
  counter += 1;
  return `${prefix}-${counter}-${Math.random().toString(36).slice(2, 8)}`;
}

export interface SeedRun {
  ownerUserId: string;
  sessionId: string;
  messageId: string;
  runId: string;
  taskId: string;
  leaseId: string;
  guard: LeaseGuard;
  registration: LeaseRegistration;
}

export interface SeedOptions {
  runId?: string;
  taskId?: string;
  leaseId?: string;
  workerId?: string;
  fence?: number;
  /** Lease TTL from the current fake clock; default 120s. */
  ttlMs?: number;
  /** Default true: mark the run running after registration. */
  markRunning?: boolean;
  /** Default true: register a control claim. */
  register?: boolean;
}

/** First-send -> claim -> queued run + snapshot -> control claim -> running. */
export async function seedRunningRun(
  env: TestEnv,
  ownerUserId = 'alice',
  options: SeedOptions = {},
): Promise<SeedRun> {
  const store = env.store;
  const send = await store.sessions.sendFirst({
    ownerUserId,
    idempotencyKey: unique('send-key'),
    fingerprint: unique('fingerprint'),
    text: 'hello agent',
    scopeType: 'asset',
    scopeId: 'asset-1',
    definitionId: 'definition-1',
    definitionVersion: 1,
  });
  await store.sessions.claimQueuedMessage(ownerUserId, send.sessionId, send.messageId, send.revision);
  const runId = options.runId ?? unique('run');
  await store.runs.startRunForMessage({
    ownerUserId,
    sessionId: send.sessionId,
    messageId: send.messageId,
    runId,
    snapshotJson: JSON.stringify({ run_id: runId, session_id: send.sessionId, messages: [] }),
  });
  const taskId = options.taskId ?? unique('task');
  const leaseId = options.leaseId ?? unique('lease');
  const workerId = options.workerId ?? 'worker-1';
  const fence = options.fence ?? 7;
  const registration = await store.leases.registerControlClaim({
    ownerUserId,
    runId,
    taskId,
    leaseId,
    fence,
    workerId,
    expiresAt: new Date(env.clock.value.getTime() + (options.ttlMs ?? 120_000)),
  });
  const guard: LeaseGuard = { workerId, fence, epoch: registration.epoch, taskId, leaseId };
  if (options.markRunning !== false) {
    await store.runs.markRunRunning(guard, ownerUserId, runId);
  }
  return {
    ownerUserId,
    sessionId: send.sessionId,
    messageId: send.messageId,
    runId,
    taskId,
    leaseId,
    guard,
    registration,
  };
}

/** Create a queued (unclaimed) run with a fresh session, for terminal/cancel tests. */
export async function seedQueuedRun(
  env: TestEnv,
  ownerUserId = 'alice',
): Promise<{ sessionId: string; messageId: string; runId: string }> {
  const store = env.store;
  const send = await store.sessions.sendFirst({
    ownerUserId,
    idempotencyKey: unique('send-key'),
    fingerprint: unique('fingerprint'),
    text: 'queued run',
    scopeType: 'asset',
    scopeId: 'asset-1',
    definitionId: 'definition-1',
    definitionVersion: 1,
  });
  await store.sessions.claimQueuedMessage(ownerUserId, send.sessionId, send.messageId, send.revision);
  const runId = unique('run');
  await store.runs.startRunForMessage({
    ownerUserId,
    sessionId: send.sessionId,
    messageId: send.messageId,
    runId,
    snapshotJson: JSON.stringify({ run_id: runId, session_id: send.sessionId, messages: [] }),
  });
  return { sessionId: send.sessionId, messageId: send.messageId, runId };
}

export async function expectCode(promise: Promise<unknown>, code: string): Promise<void> {
  let caught: unknown;
  try {
    await promise;
  } catch (error) {
    caught = error;
  }
  if (caught === undefined) {
    throw new Error(`expected store error ${code}, but the promise resolved`);
  }
  const actual = (caught as { code?: unknown }).code;
  if (actual !== code) {
    throw new Error(`expected store error ${code}, got ${String(actual)}: ${(caught as Error).message}`);
  }
}
