import { test } from "node:test";
import assert from "node:assert/strict";
import { NodeScheduler } from "../src/scheduler/index.js";
import { PlatformError, type PlatformClaim } from "../src/platform/index.js";
import type { ExecuteClaimedRunOptions } from "../src/worker/run.js";
import { expectCode } from "./store-helpers.js";
import { stamp } from "../src/store/index.js";
import {
  claimFor,
  createFakePlatform,
  createSnapshotBuilder,
  createTestEnv,
  makeSnapshot,
  seedQueuedMessage,
  unique,
  type TestEnv,
} from "./scheduler-helpers.js";

function makeScheduler(
  env: TestEnv,
  platform: ReturnType<typeof createFakePlatform>["platform"],
  buildSnapshot: ReturnType<typeof createSnapshotBuilder>["buildSnapshot"],
  executeRun: (options: ExecuteClaimedRunOptions) => Promise<void>,
  overrides: Partial<ConstructorParameters<typeof NodeScheduler>[0]> = {},
): { scheduler: NodeScheduler; logs: string[] } {
  const logs: string[] = [];
  const scheduler = new NodeScheduler({
    store: env.store,
    platform,
    workerId: "worker-a",
    concurrency: 2,
    workRoot: unique("work-root"),
    buildSnapshot,
    executeRun,
    pollIntervalMs: 60_000,
    claimRetryMs: 60_000,
    drainGraceMs: 0,
    maintenanceIntervalMs: 60_000,
    now: () => env.clock.value.getTime(),
    log: (line) => logs.push(line),
    ...overrides,
  });
  return { scheduler, logs };
}

async function claimFromRun(
  env: TestEnv,
  sessionId: string,
  options: { owner?: string; fence?: number; cancelRequested?: boolean } = {},
): Promise<PlatformClaim | null> {
  const owner = options.owner ?? "alice";
  const runs = await env.store.runs.listSessionRuns(owner, sessionId, 10);
  const run = runs.find((candidate) => candidate.status === "queued" || candidate.status === "running") ?? runs[0];
  if (!run) return null;
  return claimFor({
    runId: run.id,
    ownerUserId: owner,
    scope: { type: run.scopeType, id: run.scopeId },
    taskId: `task-${run.id}`,
    fence: options.fence ?? 7,
    expiresAt: new Date(env.clock.value.getTime() + 120_000).toISOString(),
    cancelRequested: options.cancelRequested ?? false,
  });
}

async function seedClaimedRun(env: TestEnv, runId: string, text = "hello agent"): Promise<{ sessionId: string; messageId: string }> {
  const seeded = await seedQueuedMessage(env, "alice", text);
  await env.store.sessions.claimQueuedMessage("alice", seeded.sessionId, seeded.messageId, seeded.revision);
  const snapshot = makeSnapshot(runId, seeded.sessionId, "alice", text);
  await env.store.runs.startRunForMessage({
    runId,
    ownerUserId: "alice",
    sessionId: seeded.sessionId,
    messageId: seeded.messageId,
    snapshotJson: JSON.stringify(snapshot),
  });
  return { sessionId: seeded.sessionId, messageId: seeded.messageId };
}

test("two replicas: a new claim cannot register while the first writer's local permission is unexpired; only one executes", async () => {
  const env = await createTestEnv();
  try {
    const seeded = await seedQueuedMessage(env);
    const probe = createSnapshotBuilder();
    let claimA: PlatformClaim | null = null;
    const fake = createFakePlatform({
      async controlClaim(input) {
        if (input.workerId === "worker-a") {
          if (claimA === null) {
            claimA = await claimFromRun(env, seeded.sessionId, { fence: 7 });
            return { claim: claimA, retry_after_ms: 0 };
          }
          return { claim: null, retry_after_ms: 0 };
        }
        if (input.workerId === "worker-b") {
          // A hostile/early Go claim for the same non-terminal run with a new fence,
          // issued while worker-a's local write permission is still unexpired.
          const runs = await env.store.runs.listSessionRuns("alice", seeded.sessionId, 10);
          const run = runs[0];
          if (!run || run.status === "succeeded" || run.status === "failed" || run.status === "canceled") {
            return { claim: null, retry_after_ms: 0 };
          }
          return {
            claim: claimFor({
              runId: run.id,
              ownerUserId: "alice",
              taskId: `task-${run.id}`,
              fence: 8,
              expiresAt: new Date(env.clock.value.getTime() + 120_000).toISOString(),
            }),
            retry_after_ms: 0,
          };
        }
        return { claim: null, retry_after_ms: 0 };
      },
    });

    const executedA: ExecuteClaimedRunOptions[] = [];
    const executedB: ExecuteClaimedRunOptions[] = [];
    let releaseA: (() => void) | undefined;
    const gate = new Promise<void>((resolve) => {
      releaseA = resolve;
    });
    const executeA = async (options: ExecuteClaimedRunOptions): Promise<void> => {
      executedA.push(options);
      await gate;
      await options.bridge.terminal(
        { run_id: options.claim.run_id, lease_id: options.claim.lease_id, fence: options.claim.fence },
        { status: "succeeded", final_text: "from-a" },
      );
    };
    const executeB = async (options: ExecuteClaimedRunOptions): Promise<void> => {
      executedB.push(options);
    };

    const a = makeScheduler(env, fake.platform, probe.buildSnapshot, executeA, { workerId: "worker-a" }).scheduler;
    const b = makeScheduler(env, fake.platform, probe.buildSnapshot, executeB, { workerId: "worker-b" }).scheduler;
    await a.maintenance.firstSweep.catch(() => undefined);
    await b.maintenance.firstSweep.catch(() => undefined);

    await a.tick();
    assert.equal(a.activeCount, 1, "worker-a registered and launched");
    const runs = await env.store.runs.listSessionRuns("alice", seeded.sessionId, 10);
    assert.equal(runs.length, 1);
    const runId = runs[0]!.id;
    let run = await env.store.runs.getRun("alice", runId);
    assert.equal(run.status, "running");
    assert.equal(run.control.workerId, "worker-a");
    assert.equal(run.control.fence, 7);
    assert.equal(run.control.epoch, 1);
    assert.equal(run.control.state, "active");

    // worker-b receives a claim with fence 8 but must not bypass worker-a's unexpired write permission.
    await b.tick();
    await b.whenIdle();
    assert.equal(executedB.length, 0, "worker-b must not execute while the old write permission is unexpired");
    assert.equal(b.activeCount, 0);
    run = await env.store.runs.getRun("alice", runId);
    assert.equal(run.control.workerId, "worker-a", "holder is unchanged by a refused registration");
    assert.equal(run.control.fence, 7);
    assert.equal(run.control.epoch, 1);
    assert.equal(run.control.state, "active");
    assert.equal(fake.calls.controlRelease.length, 0, "a refused registration never releases the Task");

    releaseA?.();
    await a.whenIdle();
    run = await env.store.runs.getRun("alice", runId);
    assert.equal(executedA.length, 1);
    assert.equal(executedB.length, 0, "one execution across both replicas");
    assert.equal(run.status, "succeeded");
    assert.equal(run.control.workerId, "worker-a");
    assert.equal(run.control.fence, 7);
    assert.equal(run.control.epoch, 1);
    assert.equal(run.control.releaseState, "released");
    assert.equal(fake.calls.controlRelease.length, 1, "only the live holder released the control Task");

    await a.stop();
    await b.stop();
  } finally {
    await env.close();
  }
});

test("expired local write is taken over with the next epoch; the old generation's writes fail lease_lost with zero mutation", async () => {
  const env = await createTestEnv();
  try {
    const runId = "run-old";
    const seeded = await seedClaimedRun(env, runId);
    const t0 = env.clock.value.getTime();
    const oldRegistration = await env.store.leases.registerControlClaim({
      ownerUserId: "alice",
      runId,
      taskId: `task-${runId}`,
      leaseId: `task-${runId}`,
      fence: 7,
      workerId: "old-worker",
      expiresAt: new Date(t0 + 120_000),
    });
    const oldGuard = {
      workerId: "old-worker",
      fence: 7,
      epoch: oldRegistration.epoch,
      taskId: `task-${runId}`,
      leaseId: `task-${runId}`,
    };
    await env.store.runs.markRunRunning(oldGuard, "alice", runId);
    assert.equal(oldRegistration.epoch, 1);
    assert.equal(oldRegistration.writeExpiresAt, stamp(new Date(t0 + 115_000)));

    // Crash past both the local write deadline and the Task lease expiry.
    env.clock.advance(121_000);

    const probe = createSnapshotBuilder();
    let claimServed = false;
    const fake = createFakePlatform({
      async controlClaim() {
        if (claimServed) return { claim: null, retry_after_ms: 0 };
        claimServed = true;
        const run = await env.store.runs.getRun("alice", runId);
        assert.equal(run.control.state, "active", "the crashed holder's expired row is still active before takeover");
        return {
          claim: claimFor({
            runId,
            ownerUserId: "alice",
            taskId: `task-${runId}`,
            leaseId: `task-${runId}`,
            fence: 8,
            expiresAt: new Date(env.clock.value.getTime() + 120_000).toISOString(),
          }),
          retry_after_ms: 0,
        };
      },
    });

    const observations: Array<{ workerId: string; fence: number; epoch: number; status: string }> = [];
    const executeRun = async (options: ExecuteClaimedRunOptions): Promise<void> => {
      const started = await env.store.runs.getRun("alice", runId);
      observations.push({
        workerId: started.control.workerId,
        fence: started.control.fence,
        epoch: started.control.epoch,
        status: started.status,
      });
      // A stale holder's guarded write must fail lease_lost without appending anything.
      await expectCode(env.store.runs.appendRunEvent(oldGuard, "alice", runId, "text_delta", "{}"), "lease_lost");
      await expectCode(
        env.store.runs.finishRunTerminal(oldGuard, "alice", runId, { status: "failed", errorCode: "stale", errorMessage: "stale" }),
        "lease_lost",
      );
      const unchanged = await env.store.runs.getRun("alice", runId);
      assert.equal(unchanged.status, "running");
      assert.equal(unchanged.latestSeq, 0, "stale holder wrote zero events");
      await options.bridge.terminal(
        { run_id: options.claim.run_id, lease_id: options.claim.lease_id, fence: options.claim.fence },
        { status: "succeeded", final_text: "taken over" },
      );
    };

    const { scheduler } = makeScheduler(env, fake.platform, probe.buildSnapshot, executeRun, { workerId: "worker-b" });
    await scheduler.maintenance.firstSweep.catch(() => undefined);
    await scheduler.tick();
    await scheduler.whenIdle();

    assert.deepEqual(observations, [{ workerId: "worker-b", fence: 8, epoch: 2, status: "running" }]);
    const run = await env.store.runs.getRun("alice", runId);
    assert.equal(run.status, "succeeded");
    assert.equal(run.control.workerId, "worker-b");
    assert.equal(run.control.fence, 8);
    assert.equal(run.control.epoch, 2);
    assert.equal(run.control.releaseState, "released");
    assert.equal(run.latestSeq, 1, "only the new generation's terminal event exists");
    const events = await env.store.runs.listRunEventsAfter("alice", runId, 0, 10);
    assert.equal(events.length, 1);
    assert.equal(events[0]?.kind, "terminal");
    assert.equal(fake.calls.controlRelease.length, 1);
    assert.equal(fake.calls.controlRelease[0]?.fence, 8);
    assert.equal(fake.calls.controlRelease[0]?.workerId, "worker-b");
    await scheduler.stop();
  } finally {
    await env.close();
  }
});

test("a claim for an already-terminal run is released and recorded, never executed", async () => {
  const env = await createTestEnv();
  try {
    const seeded = await seedQueuedMessage(env);
    await env.store.sessions.claimQueuedMessage("alice", seeded.sessionId, seeded.messageId, seeded.revision);
    const runId = "run-canceled";
    await env.store.runs.startRunForMessage({
      runId,
      ownerUserId: "alice",
      sessionId: seeded.sessionId,
      messageId: seeded.messageId,
      snapshotJson: JSON.stringify(makeSnapshot(runId, seeded.sessionId, "alice", "hello agent")),
    });
    await env.store.runs.cancelRun("alice", runId, "owner canceled");

    const probe = createSnapshotBuilder();
    let claimServed = false;
    const fake = createFakePlatform({
      async controlClaim() {
        if (claimServed) return { claim: null, retry_after_ms: 0 };
        claimServed = true;
        return {
          claim: claimFor({
            runId,
            ownerUserId: "alice",
            taskId: `task-${runId}`,
            fence: 4,
            expiresAt: new Date(env.clock.value.getTime() + 120_000).toISOString(),
          }),
          retry_after_ms: 0,
        };
      },
    });
    const executed: ExecuteClaimedRunOptions[] = [];
    const { scheduler } = makeScheduler(env, fake.platform, probe.buildSnapshot, async (options) => {
      executed.push(options);
    }, { workerId: "worker-b" });
    await scheduler.maintenance.firstSweep.catch(() => undefined);
    await scheduler.tick();
    await scheduler.whenIdle();

    assert.equal(executed.length, 0, "a terminal run is never executed");
    assert.equal(probe.requests.length, 0, "no snapshot/profile call for a terminal claim");
    assert.equal(fake.calls.controlRelease.length, 1);
    assert.deepEqual(fake.calls.controlRelease[0], {
      workerId: "worker-b",
      runId,
      scope: { type: "asset", id: "asset-1" },
      leaseId: `task-${runId}`,
      fence: 4,
      status: "canceled",
      reason: "owner canceled",
    });
    const run = await env.store.runs.getRun("alice", runId);
    assert.equal(run.status, "canceled");
    assert.equal(run.control.taskId, `task-${runId}`, "the first observed claim is adopted on the terminal run");
    assert.equal(run.control.leaseId, `task-${runId}`);
    assert.equal(run.control.workerId, "worker-b");
    assert.equal(run.control.fence, 4);
    assert.equal(run.control.epoch, 1);
    assert.equal(run.control.releaseState, "released");
    assert.equal(run.control.releaseAttempt, 1);
    assert.equal(run.control.releaseStatus, "canceled");
    assert.equal(run.latestSeq, 1, "only the cancel terminal event exists");
    await scheduler.stop();
  } finally {
    await env.close();
  }
});

test("a claim for a run that does not exist locally is released with failed/run_not_found and never executed", async () => {
  const env = await createTestEnv();
  try {
    const probe = createSnapshotBuilder();
    let claimServed = false;
    const fake = createFakePlatform({
      async controlClaim() {
        if (claimServed) return { claim: null, retry_after_ms: 0 };
        claimServed = true;
        return {
          claim: claimFor({
            runId: "run-missing",
            ownerUserId: "alice",
            taskId: "task-missing",
            leaseId: "task-missing",
            fence: 2,
            expiresAt: new Date(env.clock.value.getTime() + 120_000).toISOString(),
          }),
          retry_after_ms: 0,
        };
      },
    });
    const executed: ExecuteClaimedRunOptions[] = [];
    const { scheduler } = makeScheduler(env, fake.platform, probe.buildSnapshot, async (options) => {
      executed.push(options);
    }, { workerId: "worker-b" });
    await scheduler.maintenance.firstSweep.catch(() => undefined);
    await scheduler.tick();
    await scheduler.whenIdle();

    assert.equal(executed.length, 0);
    assert.equal(fake.calls.controlRelease.length, 1);
    assert.deepEqual(fake.calls.controlRelease[0], {
      workerId: "worker-b",
      runId: "run-missing",
      scope: { type: "asset", id: "asset-1" },
      leaseId: "task-missing",
      fence: 2,
      status: "failed",
      reason: "run_not_found",
    });
    assert.equal((await env.store.sessions.listSessionsPage("alice", {})).sessions.length, 0);
    assert.equal(scheduler.activeCount, 0);
    await scheduler.stop();
  } finally {
    await env.close();
  }
});

test("a claim with cancel_requested is registered, then canceled and released without a model call", async () => {
  const env = await createTestEnv();
  try {
    const seeded = await seedQueuedMessage(env);
    const probe = createSnapshotBuilder();
    let claimServed = false;
    const fake = createFakePlatform({
      async controlClaim() {
        if (claimServed) return { claim: null, retry_after_ms: 0 };
        const claim = await claimFromRun(env, seeded.sessionId, { fence: 6, cancelRequested: true });
        if (claim) claimServed = true;
        return { claim, retry_after_ms: 0 };
      },
    });
    const snapshots: boolean[] = [];
    const cancels: string[] = [];
    const executeRun = async (options: ExecuteClaimedRunOptions): Promise<void> => {
      const lease = { run_id: options.claim.run_id, lease_id: options.claim.lease_id, fence: options.claim.fence };
      const snapshot = await options.bridge.snapshot(lease);
      snapshots.push(snapshot.cancel_requested);
      if (snapshot.cancel_requested) {
        const result = await options.bridge.cancel(lease, "canceled");
        cancels.push(result.status);
        return;
      }
      throw new Error("cancel_requested claim must not execute the run");
    };
    const { scheduler } = makeScheduler(env, fake.platform, probe.buildSnapshot, executeRun);
    await scheduler.maintenance.firstSweep.catch(() => undefined);
    await scheduler.tick();
    await scheduler.whenIdle();

    assert.deepEqual(snapshots, [true]);
    assert.deepEqual(cancels, ["canceled"]);
    assert.equal(fake.calls.modelStep.length, 0);
    assert.equal(fake.calls.toolsInvoke.length, 0);
    const runs = await env.store.runs.listSessionRuns("alice", seeded.sessionId, 10);
    assert.equal(runs.length, 1);
    const run = runs[0]!;
    assert.equal(run.status, "canceled");
    assert.equal(run.errorCode, "canceled");
    assert.equal(run.control.state, "released");
    assert.equal(run.control.releaseState, "released");
    assert.equal(run.control.releaseStatus, "canceled");
    assert.equal(fake.calls.controlRelease.length, 1);
    assert.equal(fake.calls.controlRelease[0]?.status, "canceled");
    assert.equal(fake.calls.controlRelease[0]?.fence, 6);
    await scheduler.stop();
  } finally {
    await env.close();
  }
});

test("a failed release at terminal is recorded with 30s backoff; maintenance retries and converges", async () => {
  const env = await createTestEnv();
  try {
    const seeded = await seedQueuedMessage(env);
    const probe = createSnapshotBuilder();
    let releaseCalls = 0;
    const fake = createFakePlatform({
      async controlClaim() {
        const claim = await claimFromRun(env, seeded.sessionId, { fence: 7 });
        // Only one claim per run: the second call sees the launched run is active only
        // in the scheduler map, so return null once a terminal event exists.
        if (!claim) return { claim: null, retry_after_ms: 0 };
        const run = await env.store.runs.getRun("alice", claim.run_id);
        if (run.status === "succeeded") return { claim: null, retry_after_ms: 0 };
        const claimed = run.control.taskId === "" || run.control.state === "released";
        return { claim: claimed ? claim : null, retry_after_ms: 0 };
      },
      async controlRelease() {
        releaseCalls += 1;
        if (releaseCalls === 1) throw new PlatformError("unavailable", "platform is unavailable", { retryable: true });
        return { converged: true, already: false };
      },
    });
    const executeRun = async (options: ExecuteClaimedRunOptions): Promise<void> => {
      await options.bridge.terminal(
        { run_id: options.claim.run_id, lease_id: options.claim.lease_id, fence: options.claim.fence },
        { status: "succeeded", final_text: "done" },
      );
    };
    const { scheduler } = makeScheduler(env, fake.platform, probe.buildSnapshot, executeRun);
    await scheduler.maintenance.firstSweep.catch(() => undefined);
    await scheduler.tick();
    await scheduler.whenIdle();

    const runs = await env.store.runs.listSessionRuns("alice", seeded.sessionId, 10);
    assert.equal(runs.length, 1);
    const runId = runs[0]!.id;
    let run = await env.store.runs.getRun("alice", runId);
    assert.equal(run.status, "succeeded", "release failure never rolls the terminal state back");
    assert.equal(run.control.releaseState, "pending");
    assert.equal(run.control.releaseAttempt, 1);
    assert.equal(run.control.releaseError, "unavailable");
    const firstDeadline = Date.parse(run.control.releaseNextAttemptAt ?? "");
    assert.equal(firstDeadline, env.clock.value.getTime() + 30_000, "first failed release backs off 30s");
    assert.equal(releaseCalls, 1);

    env.clock.advance(29_000);
    await scheduler.maintenance.tick();
    run = await env.store.runs.getRun("alice", runId);
    assert.equal(run.control.releaseAttempt, 1, "not due before the backoff deadline");
    assert.equal(releaseCalls, 1);

    env.clock.advance(2_000);
    await scheduler.maintenance.tick();
    run = await env.store.runs.getRun("alice", runId);
    assert.equal(run.control.releaseState, "released");
    assert.equal(run.control.releaseAttempt, 2);
    assert.equal(run.control.releaseError, "");
    assert.equal(releaseCalls, 2);
    await scheduler.stop();
  } finally {
    await env.close();
  }
});

test("eight failed release attempts mark the release abandoned and keep it for manual reconciliation", async () => {
  const env = await createTestEnv();
  try {
    const seeded = await seedQueuedMessage(env);
    const probe = createSnapshotBuilder();
    let releaseCalls = 0;
    const fake = createFakePlatform({
      async controlClaim() {
        const claim = await claimFromRun(env, seeded.sessionId, { fence: 7 });
        if (!claim) return { claim: null, retry_after_ms: 0 };
        const run = await env.store.runs.getRun("alice", claim.run_id);
        if (run.status === "succeeded") return { claim: null, retry_after_ms: 0 };
        return { claim: run.control.taskId === "" || run.control.state === "released" ? claim : null, retry_after_ms: 0 };
      },
      async controlRelease() {
        releaseCalls += 1;
        throw new PlatformError("unavailable", "platform is down", { retryable: true });
      },
    });
    const executeRun = async (options: ExecuteClaimedRunOptions): Promise<void> => {
      await options.bridge.terminal(
        { run_id: options.claim.run_id, lease_id: options.claim.lease_id, fence: options.claim.fence },
        { status: "failed", error: { code: "internal", message: "boom", retryable: false } },
      );
    };
    const { scheduler } = makeScheduler(env, fake.platform, probe.buildSnapshot, executeRun);
    await scheduler.maintenance.firstSweep.catch(() => undefined);
    await scheduler.tick();
    await scheduler.whenIdle();

    const runs = await env.store.runs.listSessionRuns("alice", seeded.sessionId, 10);
    assert.equal(runs.length, 1);
    const runId = runs[0]!.id;
    let run = await env.store.runs.getRun("alice", runId);
    assert.equal(run.status, "failed");
    assert.equal(run.control.releaseState, "pending");
    assert.equal(run.control.releaseAttempt, 1);
    assert.equal(releaseCalls, 1);

    for (let attempt = 2; attempt <= 8; attempt++) {
      env.clock.advance(301_000);
      await scheduler.maintenance.tick();
      run = await env.store.runs.getRun("alice", runId);
      assert.equal(run.control.releaseAttempt, attempt, `attempt ${attempt} is recorded`);
      assert.equal(releaseCalls, attempt);
    }
    assert.equal(run.control.releaseState, "abandoned");
    assert.equal(run.control.state, "abandoned");
    assert.equal(run.control.releaseError, "unavailable");
    assert.equal(run.control.releaseNextAttemptAt, null);

    env.clock.advance(600_000);
    await scheduler.maintenance.tick();
    assert.equal(releaseCalls, 8, "abandoned releases are not retried automatically");
    run = await env.store.runs.getRun("alice", runId);
    assert.equal(run.control.releaseState, "abandoned");
    assert.equal(run.control.releaseAttempt, 8);
    await scheduler.stop();
  } finally {
    await env.close();
  }
});

test("startup maintenance sweep adopts a pending release left by a crashed worker (E2)", async () => {
  const env = await createTestEnv();
  try {
    const runId = "run-crashed";
    await seedClaimedRun(env, runId);
    const t0 = env.clock.value.getTime();
    const registration = await env.store.leases.registerControlClaim({
      ownerUserId: "alice",
      runId,
      taskId: `task-${runId}`,
      leaseId: `task-${runId}`,
      fence: 7,
      workerId: "crashed-worker",
      expiresAt: new Date(t0 + 120_000),
    });
    const guard = {
      workerId: "crashed-worker",
      fence: 7,
      epoch: registration.epoch,
      taskId: `task-${runId}`,
      leaseId: `task-${runId}`,
    };
    await env.store.runs.markRunRunning(guard, "alice", runId);
    // Crash window: terminal was durably written, then the process died before releasing.
    await env.store.runs.finishRunTerminal(guard, "alice", runId, {
      status: "failed",
      errorCode: "internal",
      errorMessage: "worker crashed after terminal write",
    });
    let before = await env.store.runs.getRun("alice", runId);
    assert.equal(before.control.releaseState, "pending");
    assert.equal(before.control.releaseAttempt, 0);

    const probe = createSnapshotBuilder();
    const fake = createFakePlatform();
    const executed: ExecuteClaimedRunOptions[] = [];
    const { scheduler } = makeScheduler(env, fake.platform, probe.buildSnapshot, async (options) => {
      executed.push(options);
    }, { workerId: "worker-b" });
    // No tick() needed: the constructor's maintenance loop runs its first sweep immediately.
    await scheduler.maintenance.firstSweep;

    before = await env.store.runs.getRun("alice", runId);
    assert.equal(before.control.releaseState, "released");
    assert.equal(before.control.releaseAttempt, 1);
    assert.equal(before.control.releaseError, "");
    assert.equal(executed.length, 0);
    assert.equal(fake.calls.controlRelease.length, 1);
    assert.deepEqual(fake.calls.controlRelease[0], {
      workerId: "crashed-worker",
      runId,
      scope: { type: "asset", id: "asset-1" },
      leaseId: `task-${runId}`,
      fence: 7,
      status: "failed",
      reason: "worker crashed after terminal write",
    });
    assert.equal(fake.calls.controlClaim.length, 0, "adoption of releases does not claim a run");
    await scheduler.stop();
  } finally {
    await env.close();
  }
});
