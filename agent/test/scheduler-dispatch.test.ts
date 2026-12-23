import { test } from "node:test";
import assert from "node:assert/strict";
import { NodeScheduler } from "../src/scheduler/index.js";
import type { PlatformClaim } from "../src/platform/index.js";
import { PlatformError } from "../src/platform/index.js";
import { stamp } from "../src/store/index.js";
import type { ExecuteClaimedRunOptions } from "../src/worker/run.js";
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

/** Turn the first queued/running run into the Go claim a real Task would issue. */
async function claimFromRun(
  env: TestEnv,
  sessionId: string,
  options: { owner?: string; fence?: number; cancelRequested?: boolean; taskId?: (runId: string) => string } = {},
): Promise<PlatformClaim | null> {
  const owner = options.owner ?? "alice";
  const runs = await env.store.runs.listSessionRuns(owner, sessionId, 10);
  const run = runs.find((candidate) => candidate.status === "queued" || candidate.status === "running") ?? runs[0];
  if (!run) return null;
  return claimFor({
    runId: run.id,
    ownerUserId: owner,
    taskId: options.taskId ? options.taskId(run.id) : `task-${run.id}`,
    fence: options.fence ?? 7,
    expiresAt: new Date(env.clock.value.getTime() + 120_000).toISOString(),
    cancelRequested: options.cancelRequested ?? false,
  });
}

test("queued message -> queued Run + snapshot -> control submit -> claim -> register -> execute -> terminal -> release", async () => {
  const env = await createTestEnv();
  try {
    const seeded = await seedQueuedMessage(env, "alice", "hello agent", { delegation: "deleg-1" });
    const probe = createSnapshotBuilder();
    const executed: ExecuteClaimedRunOptions[] = [];
    const observed: Array<{
      status: string;
      controlState: string;
      epoch: number;
      workerId: string;
      writeExpiresAt: string;
      leaseExpiresAt: string;
    }> = [];
    const terminals: Array<{ status: string; duplicate: boolean }> = [];
    let claimServed = false;

    const fake = createFakePlatform({
      async controlClaim() {
        if (claimServed) return { claim: null, retry_after_ms: 0 };
        const claim = await claimFromRun(env, seeded.sessionId, { fence: 7 });
        if (claim) claimServed = true;
        return { claim, retry_after_ms: claim ? 0 : 1000 };
      },
    });

    const executeRun = async (options: ExecuteClaimedRunOptions): Promise<void> => {
      executed.push(options);
      // Registration must already be durable and the run must already be running.
      const run = await env.store.runs.getRun("alice", options.claim.run_id);
      observed.push({
        status: run.status,
        controlState: run.control.state,
        epoch: run.control.epoch,
        workerId: run.control.workerId,
        writeExpiresAt: run.control.writeExpiresAt ?? "",
        leaseExpiresAt: run.control.leaseExpiresAt ?? "",
      });
      const result = await options.bridge.terminal(
        { run_id: options.claim.run_id, lease_id: options.claim.lease_id, fence: options.claim.fence },
        {
          status: "succeeded",
          final_text: "done",
          usage: { input_tokens: 1, output_tokens: 2, cached_tokens: 0, cache_write_tokens: 0 },
        },
      );
      terminals.push({ status: result.status, duplicate: result.duplicate });
    };

    const { scheduler } = makeScheduler(env, fake.platform, probe.buildSnapshot, executeRun);
    await scheduler.maintenance.firstSweep.catch(() => undefined);

    await scheduler.tick();
    await scheduler.whenIdle();

    const runs = await env.store.runs.listSessionRuns("alice", seeded.sessionId, 10);
    assert.equal(runs.length, 1, "exactly one Run is created");
    const run = runs[0]!;
    const expectedLeaseExpires = stamp(new Date(env.clock.value.getTime() + 120_000));
    const expectedWriteExpires = stamp(new Date(env.clock.value.getTime() + 115_000));

    assert.equal(probe.requests.length, 1);
    assert.equal(probe.requests[0]?.runId, run.id);
    assert.equal(probe.requests[0]?.sessionId, seeded.sessionId);
    assert.equal(probe.requests[0]?.messageId, seeded.messageId);
    assert.equal(probe.requests[0]?.delegation, "deleg-1");

    assert.equal(executed.length, 1);
    assert.equal(executed[0]?.claim.run_id, run.id);
    assert.equal(executed[0]?.claim.lease_id, `task-${run.id}`);
    assert.equal(executed[0]?.claim.fence, 7);
    assert.equal(executed[0]?.claim.lease_expires_at, expectedWriteExpires, "worker lease expiry is the conservative write deadline");

    // Registration preceded execution with a write deadline at expires_at - skew.
    assert.deepEqual(observed[0], {
      status: "running",
      controlState: "active",
      epoch: 1,
      workerId: "worker-a",
      writeExpiresAt: expectedWriteExpires,
      leaseExpiresAt: expectedLeaseExpires,
    });

    // Snapshot frozen with the run.
    assert.deepEqual(
      JSON.parse(await env.store.runs.getRunSnapshot("alice", run.id)),
      makeSnapshot(run.id, seeded.sessionId, "alice", "hello agent"),
    );

    // Platform calls: fixed idempotency key, delegation on user-scoped submit.
    assert.equal(fake.calls.controlSubmit.length, 1);
    assert.deepEqual(fake.calls.controlSubmit[0], {
      ownerUserId: "alice",
      runId: run.id,
      idempotencyKey: `agent.run:${run.id}`,
      delegation: "deleg-1",
    });
    assert.equal(fake.calls.controlClaim[0]?.workerId, "worker-a");
    assert.equal(fake.calls.controlClaim[0]?.slotsFree, 2);

    // Terminal + release recorded through B03's guarded transitions.
    assert.equal(terminals.length, 1);
    assert.deepEqual(terminals[0], { status: "succeeded", duplicate: false });
    assert.equal(fake.calls.controlRelease.length, 1);
    assert.deepEqual(fake.calls.controlRelease[0], {
      workerId: "worker-a",
      runId: run.id,
      leaseId: `task-${run.id}`,
      fence: 7,
      status: "succeeded",
      reason: "succeeded",
    });

    const finalRun = await env.store.runs.getRun("alice", run.id);
    assert.equal(finalRun.status, "succeeded");
    assert.equal(finalRun.control.taskId, `task-${run.id}`);
    assert.equal(finalRun.control.leaseId, `task-${run.id}`);
    assert.equal(finalRun.control.workerId, "worker-a");
    assert.equal(finalRun.control.fence, 7);
    assert.equal(finalRun.control.epoch, 1);
    assert.equal(finalRun.control.state, "released");
    assert.equal(finalRun.control.releaseState, "released");
    assert.equal(finalRun.control.releaseAttempt, 1);
    assert.equal(finalRun.control.releaseStatus, "succeeded");
    assert.equal(finalRun.confirmedSeq, 0);
    assert.equal(finalRun.latestSeq, 1, "only the terminal event was written by this fake executor");
    assert.equal(scheduler.activeCount, 0);

    // The message was claimed and completed; the queue has no active run.
    const message = await env.store.sessions.getMessage("alice", seeded.messageId);
    assert.equal(message.status, "completed");
    const queue = await env.store.sessions.getQueue("alice", seeded.sessionId);
    assert.equal(queue.queue.activeRunId, "");

    await scheduler.stop();
  } finally {
    await env.close();
  }
});

test("a lost controlSubmit response is retried with the same idempotency key; one Run, one Task binding, one execution", async () => {
  const env = await createTestEnv();
  try {
    const seeded = await seedQueuedMessage(env);
    const probe = createSnapshotBuilder();
    const executed: ExecuteClaimedRunOptions[] = [];
    let submitAttempts = 0;
    let taskReady = false;
    let claimServed = false;

    const fake = createFakePlatform({
      async controlSubmit(input) {
        submitAttempts += 1;
        if (submitAttempts === 1) {
          // The Go side accepted the submission but the response was lost.
          throw new PlatformError("unavailable", "connection reset before response", { retryable: true });
        }
        taskReady = true;
        return { task_id: `task-${input.runId}`, run_id: input.runId, owner_user_id: input.ownerUserId };
      },
      async controlClaim() {
        if (!taskReady || claimServed) return { claim: null, retry_after_ms: 0 };
        const claim = await claimFromRun(env, seeded.sessionId, { fence: 3 });
        if (claim) claimServed = true;
        return { claim, retry_after_ms: claim ? 0 : 1000 };
      },
    });

    const executeRun = async (options: ExecuteClaimedRunOptions): Promise<void> => {
      executed.push(options);
      await options.bridge.terminal(
        { run_id: options.claim.run_id, lease_id: options.claim.lease_id, fence: options.claim.fence },
        { status: "succeeded", final_text: "ok" },
      );
    };

    const { scheduler } = makeScheduler(env, fake.platform, probe.buildSnapshot, executeRun);
    await scheduler.maintenance.firstSweep.catch(() => undefined);

    await scheduler.tick();
    await scheduler.whenIdle();
    // First pass: the run exists, submit response was lost, no claim was issued.
    let runs = await env.store.runs.listSessionRuns("alice", seeded.sessionId, 10);
    assert.equal(runs.length, 1);
    const runId = runs[0]!.id;
    assert.equal(executed.length, 0);
    assert.equal(runs[0]!.control.taskId, "", "no Task binding before a successful claim");
    assert.equal(fake.calls.controlSubmit.length, 1);

    await scheduler.tick();
    await scheduler.whenIdle();

    runs = await env.store.runs.listSessionRuns("alice", seeded.sessionId, 10);
    assert.equal(runs.length, 1, "resubmission never creates a second Run");
    assert.equal(executed.length, 1, "exactly one execution");
    assert.equal(fake.calls.controlSubmit.length, 2);
    assert.deepEqual(
      fake.calls.controlSubmit.map((call) => call.idempotencyKey),
      [`agent.run:${runId}`, `agent.run:${runId}`],
      "both attempts use the same stable idempotency key",
    );
    assert.deepEqual(fake.calls.controlSubmit[0], fake.calls.controlSubmit[1]);
    const finalRun = await env.store.runs.getRun("alice", runId);
    assert.equal(finalRun.status, "succeeded");
    assert.equal(finalRun.control.taskId, `task-${runId}`);
    assert.equal(finalRun.control.releaseState, "released");
    await scheduler.stop();
  } finally {
    await env.close();
  }
});

test("a failed snapshot build or missing delegation leaves the message queued and creates nothing", async () => {
  const env = await createTestEnv();
  try {
    const seeded = await seedQueuedMessage(env);
    let builderCalls = 0;
    const fake = createFakePlatform();
    const { scheduler } = makeScheduler(
      env,
      fake.platform,
      async () => {
        builderCalls += 1;
        throw new PlatformError("unavailable", "profile is unavailable", { retryable: true });
      },
      async () => {
        throw new Error("must not execute without a snapshot");
      },
    );
    await scheduler.maintenance.firstSweep.catch(() => undefined);
    await scheduler.tick();

    assert.equal(builderCalls, 1);
    assert.equal((await env.store.sessions.getMessage("alice", seeded.messageId)).status, "queued");
    assert.equal((await env.store.runs.listSessionRuns("alice", seeded.sessionId, 10)).length, 0);
    assert.equal(fake.calls.controlSubmit.length, 0);
    await scheduler.stop();
  } finally {
    await env.close();
  }

  const env2 = await createTestEnv();
  try {
    const seeded = await seedQueuedMessage(env2, "alice", "no delegation here", { delegation: null });
    const probe = createSnapshotBuilder();
    const fake = createFakePlatform();
    const { scheduler } = makeScheduler(
      env2,
      fake.platform,
      probe.buildSnapshot,
      async () => {
        throw new Error("must not execute without a delegation");
      },
    );
    await scheduler.maintenance.firstSweep.catch(() => undefined);
    await scheduler.tick();

    assert.equal(probe.requests.length, 0, "no profile/context call without a valid delegation");
    assert.equal((await env2.store.sessions.getMessage("alice", seeded.messageId)).status, "queued");
    assert.equal((await env2.store.runs.listSessionRuns("alice", seeded.sessionId, 10)).length, 0);
    assert.equal(fake.calls.controlSubmit.length, 0);
    await scheduler.stop();
  } finally {
    await env2.close();
  }
});

test("the owner gate blocks message claim and claim registration; reactivation dispatches once", async () => {
  const env = await createTestEnv();
  try {
    const seeded = await seedQueuedMessage(env);
    const probe = createSnapshotBuilder();
    const executed: ExecuteClaimedRunOptions[] = [];
    let serveClaim = false;

    const fake = createFakePlatform({
      async controlClaim() {
        if (!serveClaim) return { claim: null, retry_after_ms: 0 };
        const claim = await claimFromRun(env, seeded.sessionId, { fence: 5 });
        return { claim, retry_after_ms: claim ? 0 : 1000 };
      },
    });
    const executeRun = async (options: ExecuteClaimedRunOptions): Promise<void> => {
      executed.push(options);
      await options.bridge.terminal(
        { run_id: options.claim.run_id, lease_id: options.claim.lease_id, fence: options.claim.fence },
        { status: "succeeded", final_text: "ok" },
      );
    };
    const { scheduler } = makeScheduler(env, fake.platform, probe.buildSnapshot, executeRun, {
      workerId: "worker-a",
    });
    await scheduler.maintenance.firstSweep.catch(() => undefined);

    // Owner inactive before the first dispatch: the message stays queued and no Run exists.
    env.ownerActive.value = false;
    await scheduler.tick();
    assert.equal((await env.store.sessions.getMessage("alice", seeded.messageId)).status, "queued");
    assert.equal((await env.store.runs.listSessionRuns("alice", seeded.sessionId, 10)).length, 0);
    assert.equal(fake.calls.controlSubmit.length, 0);

    // Owner active: the message is claimed and a Run is created + submitted.
    env.ownerActive.value = true;
    await scheduler.tick();
    let runs = await env.store.runs.listSessionRuns("alice", seeded.sessionId, 10);
    assert.equal(runs.length, 1);
    const runId = runs[0]!.id;
    assert.equal(runs[0]!.status, "queued");
    assert.equal(fake.calls.controlSubmit.length, 1);
    assert.equal(executed.length, 0);

    // A claim arrives while the owner gate says inactive: registration is refused.
    env.ownerActive.value = false;
    serveClaim = true;
    await scheduler.tick();
    await scheduler.whenIdle();
    assert.equal(executed.length, 0, "no execution for an inactive owner");
    let run = await env.store.runs.getRun("alice", runId);
    assert.equal(run.status, "queued");
    assert.equal(run.control.state, "none");
    assert.equal(run.control.taskId, "");
    assert.equal(fake.calls.controlRelease.length, 0, "an inactive owner's claim is not turned into a release");

    // Reactivated owner: the next claim registers and executes exactly once.
    env.ownerActive.value = true;
    await scheduler.tick();
    await scheduler.whenIdle();
    runs = await env.store.runs.listSessionRuns("alice", seeded.sessionId, 10);
    assert.equal(runs.length, 1, "no duplicate Run after reactivation");
    run = await env.store.runs.getRun("alice", runId);
    assert.equal(executed.length, 1, "the run is not dispatched twice after reactivation");
    assert.equal(run.status, "succeeded");
    assert.equal(run.control.epoch, 1);
    assert.equal(run.control.workerId, "worker-a");
    assert.equal(run.control.releaseState, "released");
    await scheduler.stop();
  } finally {
    await env.close();
  }
});

test("NodeScheduler refuses to construct without a snapshot builder (fail closed)", () => {
  assert.throws(() => {
    const env = { store: {} as never, platform: createFakePlatform().platform } as never;
    new NodeScheduler({
      store: (env as { store: never }).store,
      platform: createFakePlatform().platform,
      workerId: "worker-a",
      concurrency: 1,
      workRoot: "/tmp/x",
      buildSnapshot: undefined as never,
    });
  }, /buildSnapshot/);
});

test("runtime-only systemPrompt flows from buildSnapshot to executeRun without entering the frozen snapshot", async () => {
  const env = await createTestEnv();
  try {
    const prompt = "You are bashArt.\n\n[bashart-skills]\nBe concise.\n[/bashart-skills]";
    const seeded = await seedQueuedMessage(env, "alice", "hello with prompt", { delegation: "deleg-sp-1" });
    const executed: ExecuteClaimedRunOptions[] = [];
    let claimServed = false;
    const fake = createFakePlatform({
      async controlClaim() {
        if (claimServed) return { claim: null, retry_after_ms: 0 };
        const claim = await claimFromRun(env, seeded.sessionId, { fence: 9 });
        if (claim) claimServed = true;
        return { claim, retry_after_ms: claim ? 0 : 1000 };
      },
    });
    const buildSnapshot = async (input: Parameters<ReturnType<typeof createSnapshotBuilder>["buildSnapshot"]>[0]) => {
      const snapshot = makeSnapshot(input.runId, input.sessionId, input.ownerUserId, input.message.text);
      return { snapshot, snapshotJson: JSON.stringify(snapshot), systemPrompt: prompt };
    };
    const executeRun = async (options: ExecuteClaimedRunOptions): Promise<void> => {
      executed.push(options);
      await options.bridge.terminal(
        { run_id: options.claim.run_id, lease_id: options.claim.lease_id, fence: options.claim.fence },
        { status: "succeeded", final_text: "done" },
      );
    };
    const { scheduler } = makeScheduler(env, fake.platform, buildSnapshot, executeRun);
    await scheduler.maintenance.firstSweep.catch(() => undefined);

    await scheduler.tick();
    await scheduler.whenIdle();

    const runs = await env.store.runs.listSessionRuns("alice", seeded.sessionId, 10);
    assert.equal(runs.length, 1);
    const run = runs[0]!;
    const rawSnapshot = await env.store.runs.getRunSnapshot("alice", run.id);
    assert.equal(rawSnapshot.includes("systemPrompt"), false);
    assert.equal(rawSnapshot.includes("[bashart-skills]"), false);
    assert.deepEqual(JSON.parse(rawSnapshot), makeSnapshot(run.id, seeded.sessionId, "alice", "hello with prompt"));
    assert.equal(executed.length, 1);
    assert.equal(executed[0]?.systemPrompt, prompt);

    await scheduler.stop();
  } finally {
    await env.close();
  }

  // Omitted systemPrompt keeps executeRun options free of systemPrompt.
  const env2 = await createTestEnv();
  try {
    const seeded = await seedQueuedMessage(env2, "alice", "hello plain", { delegation: "deleg-sp-2" });
    const probe = createSnapshotBuilder();
    const executed: ExecuteClaimedRunOptions[] = [];
    let claimServed = false;
    const fake = createFakePlatform({
      async controlClaim() {
        if (claimServed) return { claim: null, retry_after_ms: 0 };
        const claim = await claimFromRun(env2, seeded.sessionId, { fence: 10 });
        if (claim) claimServed = true;
        return { claim, retry_after_ms: claim ? 0 : 1000 };
      },
    });
    const executeRun = async (options: ExecuteClaimedRunOptions): Promise<void> => {
      executed.push(options);
      await options.bridge.terminal(
        { run_id: options.claim.run_id, lease_id: options.claim.lease_id, fence: options.claim.fence },
        { status: "succeeded", final_text: "done" },
      );
    };
    const { scheduler } = makeScheduler(env2, fake.platform, probe.buildSnapshot, executeRun);
    await scheduler.maintenance.firstSweep.catch(() => undefined);

    await scheduler.tick();
    await scheduler.whenIdle();

    assert.equal(executed.length, 1);
    assert.equal("systemPrompt" in (executed[0] ?? {}), false);
    assert.equal(executed[0]?.systemPrompt, undefined);

    await scheduler.stop();
  } finally {
    await env2.close();
  }
});
