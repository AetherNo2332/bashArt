import { test } from "node:test";
import assert from "node:assert/strict";
import { NodeScheduler } from "../src/scheduler/index.js";
import { createSnapshotBuilder as createAgentCoreSnapshotBuilder } from "../src/agentcore/index.js";
import type { PlatformClaim } from "../src/platform/index.js";
import { PlatformError } from "../src/platform/index.js";
import { stamp } from "../src/store/index.js";
import { executeClaimedRun, type ExecuteClaimedRunOptions } from "../src/worker/run.js";
import { RunEvents } from "../src/worker/event-scheduler.js";
import type { LoopProvider } from "../src/loop/contract/ports.js";
import {
  DEFAULT_PROFILE,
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
    scope: { type: run.scopeType, id: run.scopeId },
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
      scope: { type: run.scopeType, id: run.scopeId },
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
      scope: { type: run.scopeType, id: run.scopeId },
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
        return { task_id: `task-${input.runId}`, run_id: input.runId, owner_user_id: input.ownerUserId, scope: input.scope };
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

test("runtime-only systemPrompt flows from frozen skillIdsJson to executeRun without entering the frozen snapshot", async () => {
  const env = await createTestEnv();
  try {
    const send = await env.store.sessions.sendFirst({
      ownerUserId: "alice",
      idempotencyKey: unique("send-sp"),
      fingerprint: unique("fp-sp"),
      text: "hello with prompt",
      scopeType: "asset",
      scopeId: "asset-1",
      definitionId: "platform.agent",
      definitionVersion: 1,
      skillIdsJson: JSON.stringify(["concise"]),
    });
    await env.store.delegations.saveSessionDelegation({
      sessionId: send.sessionId,
      ownerUserId: "alice",
      delegation: "deleg-sp-1",
      expiresAt: new Date(env.clock.value.getTime() + 86_400_000),
    });
    const executed: ExecuteClaimedRunOptions[] = [];
    let claimServed = false;
    const fake = createFakePlatform({
      async profile() {
        return {
          ...DEFAULT_PROFILE,
          skills: [
            { id: "concise", name: "Concise", source: "user", summary: "Be concise.", entry_path: "SKILL.md" },
            { id: "extra", name: "Extra Default", source: "default", summary: "Must not leak.", entry_path: "SKILL.md" },
          ],
        };
      },
      async controlClaim() {
        if (claimServed) return { claim: null, retry_after_ms: 0 };
        const claim = await claimFromRun(env, send.sessionId, { fence: 9 });
        if (claim) claimServed = true;
        return { claim, retry_after_ms: claim ? 0 : 1000 };
      },
    });
    const buildSnapshot = async (input: Parameters<ReturnType<typeof createSnapshotBuilder>["buildSnapshot"]>[0]) => {
      const snapshot = makeSnapshot(input.runId, input.sessionId, input.ownerUserId, input.message.text);
      return { snapshot, snapshotJson: JSON.stringify(snapshot), systemPrompt: "stale builder prompt" };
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

    const runs = await env.store.runs.listSessionRuns("alice", send.sessionId, 10);
    assert.equal(runs.length, 1);
    const run = runs[0]!;
    const rawSnapshot = await env.store.runs.getRunSnapshot("alice", run.id);
    assert.equal(rawSnapshot.includes("systemPrompt"), false);
    assert.equal(rawSnapshot.includes("[bashart-skills]"), false);
    assert.equal(rawSnapshot.includes("Be concise."), false);
    assert.deepEqual(JSON.parse(rawSnapshot), makeSnapshot(run.id, send.sessionId, "alice", "hello with prompt"));
    assert.equal(executed.length, 1);
    assert.equal(executed[0]?.systemPrompt?.includes("Be concise."), true);
    assert.equal(executed[0]?.systemPrompt?.includes("Must not leak."), false);
    assert.equal(executed[0]?.systemPrompt?.includes("stale builder prompt"), false);

    await scheduler.stop();
  } finally {
    await env.close();
  }

  // Empty frozen skillIdsJson never forwards a stale/default-expanded systemPrompt from buildSnapshot.
  const env2 = await createTestEnv();
  try {
    const seeded = await seedQueuedMessage(env2, "alice", "hello plain", { delegation: "deleg-sp-2" });
    const executed: ExecuteClaimedRunOptions[] = [];
    let claimServed = false;
    const fake = createFakePlatform({
      async profile() {
        return {
          ...DEFAULT_PROFILE,
          limits: { ...DEFAULT_PROFILE.limits, max_tool_calls_per_step: 3 },
          skills: [{ id: "def-added", name: "Added Later", source: "default", summary: "Added after send." }],
        };
      },
      async controlClaim() {
        if (claimServed) return { claim: null, retry_after_ms: 0 };
        const claim = await claimFromRun(env2, seeded.sessionId, { fence: 10 });
        if (claim) claimServed = true;
        return { claim, retry_after_ms: claim ? 0 : 1000 };
      },
    });
    const buildSnapshot = async (input: Parameters<ReturnType<typeof createSnapshotBuilder>["buildSnapshot"]>[0]) => {
      const snapshot = makeSnapshot(input.runId, input.sessionId, input.ownerUserId, input.message.text);
      return { snapshot, snapshotJson: JSON.stringify(snapshot), systemPrompt: "Added after send." };
    };
    const executeRun = async (options: ExecuteClaimedRunOptions): Promise<void> => {
      executed.push(options);
      await options.bridge.terminal(
        { run_id: options.claim.run_id, lease_id: options.claim.lease_id, fence: options.claim.fence },
        { status: "succeeded", final_text: "done" },
      );
    };
    const { scheduler } = makeScheduler(env2, fake.platform, buildSnapshot, executeRun);
    await scheduler.maintenance.firstSweep.catch(() => undefined);

    await scheduler.tick();
    await scheduler.whenIdle();

    assert.equal(executed.length, 1);
    assert.equal("systemPrompt" in (executed[0] ?? {}), false);
    assert.equal(executed[0]?.systemPrompt, undefined);
    // The frozen [] list stays empty (no skill prompt), but the current policy
    // ceiling is still read and forwarded for the first execution.
    assert.equal(executed[0]?.maxToolCallsPerStep, 3);
    assert.equal("resolveRuntimePolicy" in (executed[0] ?? {}), false);
    assert.ok(fake.calls.profile.length >= 1, "empty frozen skillIdsJson still reads current policy");
    const rawSnapshot = await env2.store.runs.getRunSnapshot("alice", executed[0]!.claim.run_id);
    assert.equal(rawSnapshot.includes("maxToolCallsPerStep"), false);
    assert.equal(rawSnapshot.includes("max_tool_calls_per_step"), false);
    assert.equal(rawSnapshot.includes("systemPrompt"), false);

    await scheduler.stop();
  } finally {
    await env2.close();
  }
});

test("frozen skillIdsJson keeps first execute and recovery identical with createSnapshotBuilder when defaults change", async () => {
  // Case 1: frozen [] with a default skill added after send -> neither first execute nor recovery pulls it in.
  const env = await createTestEnv();
  try {
    const seeded = await seedQueuedMessage(env, "alice", "no defaults at send", { delegation: "deleg-empty-1" });
    const servedWorkers = new Set<string>();
    let currentLimit = 3;
    const fake = createFakePlatform({
      async profile() {
        return {
          ...DEFAULT_PROFILE,
          limits: { ...DEFAULT_PROFILE.limits, max_tool_calls_per_step: currentLimit },
          skills: [{ id: "def-late", name: "Late Default", source: "default", summary: "LATE_DEFAULT_ONLY" }],
        };
      },
      async controlClaim(input) {
        if (servedWorkers.has(input.workerId)) return { claim: null, retry_after_ms: 0 };
        const fence = input.workerId === "worker-a" ? 1 : 2;
        const claim = await claimFromRun(env, seeded.sessionId, { fence });
        if (claim) servedWorkers.add(input.workerId);
        return { claim, retry_after_ms: 0 };
      },
    });
    const realBuilder = createAgentCoreSnapshotBuilder({ platform: fake.platform });
    const firstObserved: Array<string | undefined> = [];
    const firstLimits: Array<number | undefined> = [];
    const { scheduler: s1 } = makeScheduler(env, fake.platform, realBuilder, async (options) => {
      const snapshot = await options.bridge.snapshot({
        run_id: options.claim.run_id,
        lease_id: options.claim.lease_id,
        fence: options.claim.fence,
      });
      const policy = options.resolveRuntimePolicy
        ? await options.resolveRuntimePolicy({
            snapshot,
            lease: { run_id: options.claim.run_id, lease_id: options.claim.lease_id, fence: options.claim.fence },
          })
        : undefined;
      const prompt = options.systemPrompt ?? policy?.systemPrompt;
      firstObserved.push(prompt);
      firstLimits.push(options.maxToolCallsPerStep);
      // Leave run running past lease expiry so s2 takes over (recovery path).
    });
    await s1.maintenance.firstSweep.catch(() => undefined);
    await s1.tick();
    await s1.whenIdle();
    await s1.stop();

    assert.deepEqual(firstObserved, [undefined]);
    assert.deepEqual(firstLimits, [3]);
    currentLimit = 2;
    const profileCallsBeforeRecovery = fake.calls.profile.length;
    env.clock.advance(121_000);

    const recoveryObserved: Array<string | undefined> = [];
    const recoveryLimits: Array<number | undefined> = [];
    const { scheduler: s2 } = makeScheduler(env, fake.platform, realBuilder, async (options) => {
      const snapshot = await options.bridge.snapshot({
        run_id: options.claim.run_id,
        lease_id: options.claim.lease_id,
        fence: options.claim.fence,
      });
      const policy = options.resolveRuntimePolicy
        ? await options.resolveRuntimePolicy({
            snapshot,
            lease: { run_id: options.claim.run_id, lease_id: options.claim.lease_id, fence: options.claim.fence },
          })
        : undefined;
      const prompt = options.systemPrompt ?? policy?.systemPrompt;
      recoveryObserved.push(prompt);
      recoveryLimits.push(policy?.maxToolCallsPerStep ?? options.maxToolCallsPerStep);
      await options.bridge.terminal(
        { run_id: options.claim.run_id, lease_id: options.claim.lease_id, fence: options.claim.fence },
        { status: "succeeded", final_text: "ok" },
      );
    }, { workerId: "worker-b" });
    await s2.maintenance.firstSweep.catch(() => undefined);
    await s2.tick();
    await s2.whenIdle();
    await s2.stop();

    assert.deepEqual(recoveryObserved, [undefined]);
    assert.deepEqual(recoveryLimits, [2], "recovery reads the current policy limit even with an empty frozen skill list");
    assert.ok(
      fake.calls.profile.length > profileCallsBeforeRecovery,
      "recovery on another worker calls /profile even when frozen skillIdsJson is []",
    );
  } finally {
    await env.close();
  }

  // Case 2: frozen ["def-a"], then def-a is demoted to user and def-b added as default -> both inject only def-a.
  const env2 = await createTestEnv();
  try {
    const send = await env2.store.sessions.sendFirst({
      ownerUserId: "alice",
      idempotencyKey: unique("send-frozen"),
      fingerprint: unique("fp-frozen"),
      text: "frozen def-a",
      scopeType: "asset",
      scopeId: "asset-1",
      definitionId: "platform.agent",
      definitionVersion: 1,
      skillIdsJson: JSON.stringify(["def-a"]),
    });
    await env2.store.delegations.saveSessionDelegation({
      sessionId: send.sessionId,
      ownerUserId: "alice",
      delegation: "deleg-frozen-1",
      expiresAt: new Date(env2.clock.value.getTime() + 86_400_000),
    });
    const servedWorkers = new Set<string>();
    const fake = createFakePlatform({
      async profile() {
        return {
          ...DEFAULT_PROFILE,
          skills: [
            { id: "def-a", name: "Frozen A", source: "user", summary: "FROZEN_RULE_A" },
            { id: "def-b", name: "New Default B", source: "default", summary: "NEW_DEFAULT_B" },
          ],
        };
      },
      async controlClaim(input) {
        if (servedWorkers.has(input.workerId)) return { claim: null, retry_after_ms: 0 };
        const fence = input.workerId === "worker-a" ? 1 : 2;
        const claim = await claimFromRun(env2, send.sessionId, { fence });
        if (claim) servedWorkers.add(input.workerId);
        return { claim, retry_after_ms: 0 };
      },
    });
    const realBuilder = createAgentCoreSnapshotBuilder({ platform: fake.platform });
    const firstObserved: Array<string | undefined> = [];
    const { scheduler: s1 } = makeScheduler(env2, fake.platform, realBuilder, async (options) => {
      firstObserved.push(options.systemPrompt);
    });
    await s1.maintenance.firstSweep.catch(() => undefined);
    await s1.tick();
    await s1.whenIdle();
    await s1.stop();

    env2.clock.advance(121_000);
    const recoveryObserved: Array<string | undefined> = [];
    const { scheduler: s2 } = makeScheduler(env2, fake.platform, realBuilder, async (options) => {
      const snapshot = await options.bridge.snapshot({
        run_id: options.claim.run_id,
        lease_id: options.claim.lease_id,
        fence: options.claim.fence,
      });
      const policy = options.resolveRuntimePolicy
        ? await options.resolveRuntimePolicy({
            snapshot,
            lease: { run_id: options.claim.run_id, lease_id: options.claim.lease_id, fence: options.claim.fence },
          })
        : undefined;
      const prompt = options.systemPrompt ?? policy?.systemPrompt;
      recoveryObserved.push(prompt);
      await options.bridge.terminal(
        { run_id: options.claim.run_id, lease_id: options.claim.lease_id, fence: options.claim.fence },
        { status: "succeeded", final_text: "ok" },
      );
    }, { workerId: "worker-b" });
    await s2.maintenance.firstSweep.catch(() => undefined);
    await s2.tick();
    await s2.whenIdle();
    await s2.stop();

    assert.equal(firstObserved.length, 1);
    assert.equal(recoveryObserved.length, 1);
    assert.equal(firstObserved[0], recoveryObserved[0]);
    assert.equal(firstObserved[0]?.includes("FROZEN_RULE_A"), true);
    assert.equal(firstObserved[0]?.includes("NEW_DEFAULT_B"), false);
  } finally {
    await env2.close();
  }
});

test("frozen user-only skill list stays exact on first execute and recovery while old and new defaults exist", async () => {
  const env = await createTestEnv();
  try {
    const send = await env.store.sessions.sendFirst({
      ownerUserId: "alice",
      idempotencyKey: unique("send-user-only"),
      fingerprint: unique("fp-user-only"),
      text: "frozen user only",
      scopeType: "asset",
      scopeId: "asset-1",
      definitionId: "platform.agent",
      definitionVersion: 1,
      skillIdsJson: JSON.stringify(["user-only"]),
    });
    await env.store.delegations.saveSessionDelegation({
      sessionId: send.sessionId,
      ownerUserId: "alice",
      delegation: "deleg-user-only-1",
      expiresAt: new Date(env.clock.value.getTime() + 86_400_000),
    });
    const servedWorkers = new Set<string>();
    let defaultIds = ["old-default"];
    let currentLimit = 4;
    const fake = createFakePlatform({
      async profile() {
        return {
          ...DEFAULT_PROFILE,
          limits: { ...DEFAULT_PROFILE.limits, max_tool_calls_per_step: currentLimit },
          skills: [
            ...defaultIds.map((id) => ({
              id,
              name: id,
              source: "default" as const,
              summary: id === "old-default" ? "OLD_DEFAULT_RULE" : "NEW_DEFAULT_RULE",
            })),
            { id: "user-only", name: "User Only", source: "user" as const, summary: "USER_ONLY_RULE" },
          ],
        };
      },
      async controlClaim(input) {
        if (servedWorkers.has(input.workerId)) return { claim: null, retry_after_ms: 0 };
        const fence = input.workerId === "worker-a" ? 1 : 2;
        const claim = await claimFromRun(env, send.sessionId, { fence });
        if (claim) servedWorkers.add(input.workerId);
        return { claim, retry_after_ms: 0 };
      },
    });
    const realBuilder = createAgentCoreSnapshotBuilder({ platform: fake.platform });
    const firstObserved: Array<string | undefined> = [];
    const firstLimits: Array<number | undefined> = [];
    const { scheduler: s1 } = makeScheduler(env, fake.platform, realBuilder, async (options) => {
      firstObserved.push(options.systemPrompt);
      firstLimits.push(options.maxToolCallsPerStep);
      // Leave the run running so worker-b takes over after lease expiry.
    });
    await s1.maintenance.firstSweep.catch(() => undefined);
    await s1.tick();
    await s1.whenIdle();
    await s1.stop();

    assert.equal(firstObserved.length, 1);
    assert.equal(firstObserved[0]?.includes("USER_ONLY_RULE"), true);
    assert.equal(firstObserved[0]?.includes("OLD_DEFAULT_RULE"), false);
    assert.equal(firstObserved[0]?.includes("NEW_DEFAULT_RULE"), false);
    assert.deepEqual(firstLimits, [4]);
    const run = (await env.store.runs.listSessionRuns("alice", send.sessionId, 10))[0]!;
    const rawSnapshot = await env.store.runs.getRunSnapshot("alice", run.id);
    assert.equal(rawSnapshot.includes("USER_ONLY_RULE"), false);
    assert.equal(rawSnapshot.includes("maxToolCallsPerStep"), false);
    assert.equal(rawSnapshot.includes("max_tool_calls_per_step"), false);

    // A new default appears and the policy ceiling tightens before recovery.
    defaultIds = ["old-default", "new-default"];
    currentLimit = 2;
    env.clock.advance(121_000);

    const recoveryObserved: Array<string | undefined> = [];
    const recoveryLimits: Array<number | undefined> = [];
    const { scheduler: s2 } = makeScheduler(env, fake.platform, realBuilder, async (options) => {
      const snapshot = await options.bridge.snapshot({
        run_id: options.claim.run_id,
        lease_id: options.claim.lease_id,
        fence: options.claim.fence,
      });
      const policy = options.resolveRuntimePolicy
        ? await options.resolveRuntimePolicy({
            snapshot,
            lease: { run_id: options.claim.run_id, lease_id: options.claim.lease_id, fence: options.claim.fence },
          })
        : undefined;
      recoveryObserved.push(options.systemPrompt ?? policy?.systemPrompt);
      recoveryLimits.push(policy?.maxToolCallsPerStep ?? options.maxToolCallsPerStep);
      await options.bridge.terminal(
        { run_id: options.claim.run_id, lease_id: options.claim.lease_id, fence: options.claim.fence },
        { status: "succeeded", final_text: "ok" },
      );
    }, { workerId: "worker-b" });
    await s2.maintenance.firstSweep.catch(() => undefined);
    await s2.tick();
    await s2.whenIdle();
    await s2.stop();

    assert.equal(recoveryObserved.length, 1);
    assert.equal(recoveryObserved[0]?.includes("USER_ONLY_RULE"), true);
    assert.equal(recoveryObserved[0]?.includes("OLD_DEFAULT_RULE"), false);
    assert.equal(recoveryObserved[0]?.includes("NEW_DEFAULT_RULE"), false);
    assert.deepEqual(recoveryLimits, [2]);
  } finally {
    await env.close();
  }
});

test("scheduler forwards profile maxToolCallsPerStep end-to-end: an over-limit model step fails invalid_value", async () => {
  const env = await createTestEnv();
  try {
    const seeded = await seedQueuedMessage(env, "alice", "limit check", { delegation: "deleg-limit-1" });
    let claimServed = false;
    const fake = createFakePlatform({
      async profile() {
        return {
          ...DEFAULT_PROFILE,
          limits: { ...DEFAULT_PROFILE.limits, max_tool_calls_per_step: 1 },
        };
      },
      async controlClaim() {
        if (claimServed) return { claim: null, retry_after_ms: 0 };
        const claim = await claimFromRun(env, seeded.sessionId, { fence: 11 });
        if (claim) claimServed = true;
        return { claim, retry_after_ms: claim ? 0 : 1000 };
      },
      async modelStep(input) {
        return {
          step_id: input.stepId,
          status: "completed" as const,
          message: {
            text: "",
            tool_calls: [
              { call_id: "c1", name: "critique.report.read", args: {} },
              { call_id: "c2", name: "critique.report.read", args: {} },
            ],
          },
          usage: { input_tokens: 3, output_tokens: 2 },
          stop_reason: "tool_use" as const,
          cost_microcredits: 1,
        };
      },
    });
    const provider: LoopProvider = {
      id: "limit-check",
      capabilities: {
        tool_ordering: "sequential",
        durable_session: "none",
        resume_from_transcript: true,
        compaction: "external",
        parallel_tool_calls: false,
      },
      async run(_input, host) {
        await host.modelTurn({
          messages: [{ role: "user", parts: [{ type: "text", text: "hi" }] }],
          tools: [],
        });
        return { status: "succeeded", final_text: "must not reach" };
      },
    };
    const probe = createSnapshotBuilder();
    const { scheduler } = makeScheduler(env, fake.platform, probe.buildSnapshot, executeClaimedRun, {
      loopProvider: provider,
    });
    await scheduler.maintenance.firstSweep.catch(() => undefined);
    await scheduler.tick();
    await scheduler.whenIdle();

    const runs = await env.store.runs.listSessionRuns("alice", seeded.sessionId, 10);
    assert.equal(runs.length, 1);
    const run = runs[0]!;
    assert.equal(run.status, "failed");
    assert.equal(run.errorCode, "invalid_value");
    assert.match(run.errorMessage, /emitted 2 tool calls \(limit 1\)/);
    assert.equal(fake.calls.modelStep.length, 1);
    assert.ok(fake.calls.modelStep[0]?.maxOutputTokens);
    assert.equal(fake.calls.toolsInvoke.length, 0, "the over-limit batch is never submitted");
    const rawSnapshot = await env.store.runs.getRunSnapshot("alice", run.id);
    assert.equal(rawSnapshot.includes("max_tool_calls_per_step"), false);
    assert.equal(rawSnapshot.includes("maxToolCallsPerStep"), false);
    await scheduler.stop();
  } finally {
    await env.close();
  }
});

test("rejected skill_not_allowed dispatch uses queueRevision CAS and never clobbers a concurrent edit", async () => {
  const env = await createTestEnv();
  try {
    const send = await env.store.sessions.sendFirst({
      ownerUserId: "alice",
      idempotencyKey: unique("send-revoked"),
      fingerprint: unique("fp-revoked"),
      text: "revoked skill",
      scopeType: "asset",
      scopeId: "asset-1",
      definitionId: "platform.agent",
      definitionVersion: 1,
      skillIdsJson: JSON.stringify(["revoked"]),
    });
    await env.store.delegations.saveSessionDelegation({
      sessionId: send.sessionId,
      ownerUserId: "alice",
      delegation: "deleg-revoked-1",
      expiresAt: new Date(env.clock.value.getTime() + 86_400_000),
    });
    const fake = createFakePlatform({
      async profile() {
        return {
          ...DEFAULT_PROFILE,
          skills: [{ id: "ok", name: "Ok", source: "user", summary: "OK_RULE" }],
        };
      },
    });
    const realBuilder = createAgentCoreSnapshotBuilder({ platform: fake.platform });
    let editOnce = true;
    const racingBuilder: typeof realBuilder = async (input) => {
      if (editOnce) {
        editOnce = false;
        // Concurrent edit fixes the skill list and advances queue.revision.
        await env.store.sessions.editQueuedMessage({
          ownerUserId: "alice",
          sessionId: send.sessionId,
          messageId: send.messageId,
          expectedRevision: send.revision,
          skillIdsJson: JSON.stringify(["ok"]),
        });
      }
      return realBuilder(input);
    };
    const { scheduler } = makeScheduler(env, fake.platform, racingBuilder, async () => {
      throw new Error("must not execute before claim");
    });
    await scheduler.maintenance.firstSweep.catch(() => undefined);

    // First tick sees skill_not_allowed for the pre-edit snapshot, but stale revision stops failDispatchMessage.
    await scheduler.tick();
    const afterRace = await env.store.sessions.getMessage("alice", send.messageId);
    assert.equal(afterRace.status, "queued");
    assert.equal(afterRace.skillIdsJson, JSON.stringify(["ok"]));
    assert.equal((await env.store.runs.listSessionRuns("alice", send.sessionId, 10)).length, 0);

    // Second tick dispatches the edited valid message cleanly.
    await scheduler.tick();
    const afterRetry = await env.store.sessions.getMessage("alice", send.messageId);
    assert.equal(afterRetry.status, "claimed");
    assert.equal((await env.store.runs.listSessionRuns("alice", send.sessionId, 10)).length, 1);

    await scheduler.stop();
  } finally {
    await env.close();
  }
});

test("scheduler resolves maxReadCallsPerRun and frozen skill versions across first execute and recovery", async () => {
  const env = await createTestEnv();
  try {
    const send = await env.store.sessions.sendFirst({
      ownerUserId: "alice",
      idempotencyKey: unique("send-pins"),
      fingerprint: unique("fp-pins"),
      text: "pinned skills",
      scopeType: "asset",
      scopeId: "asset-1",
      definitionId: "platform.agent",
      definitionVersion: 1,
      skillIdsJson: JSON.stringify(["skill-a"]),
      skillVersionsJson: JSON.stringify({ "skill-a": "ver-a-1" }),
    });
    await env.store.delegations.saveSessionDelegation({
      sessionId: send.sessionId,
      ownerUserId: "alice",
      delegation: "deleg-pins-1",
      expiresAt: new Date(env.clock.value.getTime() + 86_400_000),
    });
    let currentLimit = 7;
    const servedWorkers = new Set<string>();
    const fake = createFakePlatform({
      async profile() {
        return {
          ...DEFAULT_PROFILE,
          limits: { ...DEFAULT_PROFILE.limits, max_read_calls_per_run: currentLimit },
          skills: [
            {
              id: "skill-a",
              name: "Skill A",
              version: "2",
              version_id: "ver-a-2",
              source: "user",
              summary: "LIVE_SUMMARY_V2",
              entry_path: "SKILL.md",
              files: ["SKILL.md"],
            },
          ],
        };
      },
      async controlClaim(input) {
        if (servedWorkers.has(input.workerId)) return { claim: null, retry_after_ms: 0 };
        const fence = input.workerId === "worker-a" ? 1 : 2;
        const claim = await claimFromRun(env, send.sessionId, { fence });
        if (claim) servedWorkers.add(input.workerId);
        return { claim, retry_after_ms: 0 };
      },
    });
    const realBuilder = createAgentCoreSnapshotBuilder({ platform: fake.platform });
    const first: ExecuteClaimedRunOptions[] = [];
    const { scheduler: s1 } = makeScheduler(env, fake.platform, realBuilder, async (options) => {
      first.push(options);
      // Leave the run running so worker-b takes over after lease expiry.
    });
    await s1.maintenance.firstSweep.catch(() => undefined);
    await s1.tick();
    await s1.whenIdle();
    await s1.stop();

    assert.equal(first.length, 1);
    assert.equal(first[0]?.maxReadCallsPerRun, 7);
    assert.deepEqual(first[0]?.skillVersions, { "skill-a": "ver-a-1" });
    assert.ok(first[0]?.systemPrompt?.includes("LIVE_SUMMARY_V2"));
    const run = (await env.store.runs.listSessionRuns("alice", send.sessionId, 10))[0]!;
    assert.equal(run.skillVersionsJson, JSON.stringify({ "skill-a": "ver-a-1" }));
    const rawSnapshot = await env.store.runs.getRunSnapshot("alice", run.id);
    assert.equal(rawSnapshot.includes("ver-a-1"), false);
    assert.equal(rawSnapshot.includes("LIVE_SUMMARY_V2"), false);
    assert.equal(rawSnapshot.includes("maxReadCallsPerRun"), false);
    assert.equal(rawSnapshot.includes("max_read_calls_per_run"), false);

    // Recovery on another worker reads the current limit but the frozen run pins
    // (never the live profile's newer ver-a-2).
    currentLimit = 3;
    env.clock.advance(121_000);
    let recoveryPolicy: Awaited<ReturnType<NonNullable<ExecuteClaimedRunOptions["resolveRuntimePolicy"]>>> | undefined;
    const recovery: ExecuteClaimedRunOptions[] = [];
    const { scheduler: s2 } = makeScheduler(
      env,
      fake.platform,
      realBuilder,
      async (options) => {
        recovery.push(options);
        const snapshot = await options.bridge.snapshot({
          run_id: options.claim.run_id,
          lease_id: options.claim.lease_id,
          fence: options.claim.fence,
        });
        recoveryPolicy = options.resolveRuntimePolicy
          ? await options.resolveRuntimePolicy({
              snapshot,
              lease: { run_id: options.claim.run_id, lease_id: options.claim.lease_id, fence: options.claim.fence },
            })
          : undefined;
        await options.bridge.terminal(
          { run_id: options.claim.run_id, lease_id: options.claim.lease_id, fence: options.claim.fence },
          { status: "succeeded", final_text: "ok" },
        );
      },
      { workerId: "worker-b" },
    );
    await s2.maintenance.firstSweep.catch(() => undefined);
    await s2.tick();
    await s2.whenIdle();
    await s2.stop();

    assert.equal(recovery.length, 1);
    assert.equal(recovery[0]?.maxReadCallsPerRun, undefined, "recovery resolves the policy through the resolver");
    assert.equal(recovery[0]?.skillVersions, undefined);
    assert.equal(recoveryPolicy?.maxReadCallsPerRun, 3);
    assert.deepEqual(recoveryPolicy?.skillVersions, { "skill-a": "ver-a-1" });
    assert.ok(recoveryPolicy?.systemPrompt?.includes("LIVE_SUMMARY_V2"));
  } finally {
    await env.close();
  }

  // Old runs without skill_versions_json never inherit the live profile version.
  const env2 = await createTestEnv();
  try {
    const send = await env2.store.sessions.sendFirst({
      ownerUserId: "alice",
      idempotencyKey: unique("send-unpinned"),
      fingerprint: unique("fp-unpinned"),
      text: "old unpinned skill",
      scopeType: "asset",
      scopeId: "asset-1",
      definitionId: "platform.agent",
      definitionVersion: 1,
      skillIdsJson: JSON.stringify(["skill-a"]),
    });
    await env2.store.delegations.saveSessionDelegation({
      sessionId: send.sessionId,
      ownerUserId: "alice",
      delegation: "deleg-unpinned-1",
      expiresAt: new Date(env2.clock.value.getTime() + 86_400_000),
    });
    let claimed = false;
    const fake = createFakePlatform({
      async profile() {
        return {
          ...DEFAULT_PROFILE,
          skills: [
            { id: "skill-a", name: "Skill A", version: "9", version_id: "live-ver-9", source: "user", summary: "LIVE_ONLY" },
          ],
        };
      },
      async controlClaim() {
        if (claimed) return { claim: null, retry_after_ms: 0 };
        const claim = await claimFromRun(env2, send.sessionId, { fence: 5 });
        if (claim) claimed = true;
        return { claim, retry_after_ms: claim ? 0 : 1000 };
      },
    });
    const builder = createAgentCoreSnapshotBuilder({ platform: fake.platform });
    const executed: ExecuteClaimedRunOptions[] = [];
    const { scheduler } = makeScheduler(env2, fake.platform, builder, async (options) => {
      executed.push(options);
      await options.bridge.terminal(
        { run_id: options.claim.run_id, lease_id: options.claim.lease_id, fence: options.claim.fence },
        { status: "succeeded", final_text: "ok" },
      );
    });
    await scheduler.maintenance.firstSweep.catch(() => undefined);
    await scheduler.tick();
    await scheduler.whenIdle();
    assert.equal(executed.length, 1);
    assert.equal(executed[0]?.maxReadCallsPerRun, 20, "profile default limit is 20");
    assert.deepEqual(executed[0]?.skillVersions, {}, "no fallback to the live profile's version_id");
    const run = (await env2.store.runs.listSessionRuns("alice", send.sessionId, 10))[0]!;
    assert.equal(run.skillVersionsJson, "{}");
    await scheduler.stop();
  } finally {
    await env2.close();
  }
});

test("scheduler end-to-end: skill.file.read pins, budget exhaustion and non-fatal tool error through executeClaimedRun", async () => {
  const env = await createTestEnv();
  try {
    const seeded = await seedQueuedMessage(env, "alice", "read skill files", {
      delegation: "deleg-e2e-skill",
      skillIdsJson: JSON.stringify(["skill-a"]),
      skillVersionsJson: JSON.stringify({ "skill-a": "ver-a-1" }),
    });
    let claimServed = false;
    const skillTool = {
      name: "skill.file.read",
      version: 1,
      description: "read a skill file",
      input_schema: {
        type: "object",
        properties: { skill_id: { type: "string" }, path: { type: "string" } },
        required: ["skill_id", "path"],
      },
      output_schema: null,
      write: false,
      approval: "none",
      cost: {},
      surfaces: ["agent"],
      scopes: ["asset"],
    };
    let modelStepIndex = 0;
    const fake = createFakePlatform({
      async profile() {
        return {
          ...DEFAULT_PROFILE,
          limits: { ...DEFAULT_PROFILE.limits, max_read_calls_per_run: 2 },
          tools: [skillTool],
          skills: [
            {
              id: "skill-a",
              name: "Skill A",
              version: "1",
              version_id: "ver-a-1",
              source: "user",
              summary: "READ_THE_FILES_SUMMARY",
              entry_path: "SKILL.md",
              files: ["SKILL.md", "references/a.md"],
            },
          ],
        };
      },
      async controlClaim() {
        if (claimServed) return { claim: null, retry_after_ms: 0 };
        const claim = await claimFromRun(env, seeded.sessionId, { fence: 14 });
        if (claim) claimServed = true;
        return { claim, retry_after_ms: claim ? 0 : 1000 };
      },
      async modelStep(input) {
        modelStepIndex += 1;
        const toolCalls =
          modelStepIndex === 1
            ? [
                { call_id: "c1", name: "skill.file.read", args: { skill_id: "skill-a", path: "SKILL.md" } },
                { call_id: "c2", name: "skill.file.read", args: { skill_id: "skill-a", path: "references/a.md" } },
                { call_id: "c3", name: "skill.file.read", args: { skill_id: "skill-a", path: "references/b.md" } },
              ]
            : [];
        return {
          step_id: input.stepId,
          status: "completed" as const,
          message: { text: "", tool_calls: toolCalls },
          usage: { input_tokens: 3, output_tokens: 2 },
          stop_reason: toolCalls.length > 0 ? ("tool_use" as const) : ("stop" as const),
          cost_microcredits: 1,
        };
      },
      async toolsInvoke(input) {
        return {
          status: "ok" as const,
          content: [{ kind: "text", text: `CONTENT:${String(input.args["path"])}` }],
        };
      },
    });
    const toolTexts: string[] = [];
    const provider: LoopProvider = {
      id: "skill-file-read-e2e",
      capabilities: {
        tool_ordering: "sequential",
        durable_session: "none",
        resume_from_transcript: true,
        compaction: "external",
        parallel_tool_calls: false,
      },
      async run(_input, host) {
        const turn = await host.modelTurn({
          messages: [{ role: "user", parts: [{ type: "text", text: "read the files" }] }],
          tools: [],
        });
        for (const call of turn.tool_calls) {
          const result = await host.executeTool(
            { call_id: call.call_id, name: call.name, args: call.args },
            undefined,
          );
          toolTexts.push(JSON.stringify(result));
        }
        return { status: "succeeded", final_text: "done" };
      },
    };
    const builder = createAgentCoreSnapshotBuilder({ platform: fake.platform });
    const { scheduler } = makeScheduler(env, fake.platform, builder, executeClaimedRun, { loopProvider: provider });
    await scheduler.maintenance.firstSweep.catch(() => undefined);
    await scheduler.tick();
    await scheduler.whenIdle();

    const runs = await env.store.runs.listSessionRuns("alice", seeded.sessionId, 10);
    assert.equal(runs.length, 1);
    const run = runs[0]!;
    assert.equal(run.status, "succeeded");
    assert.equal(run.skillVersionsJson, JSON.stringify({ "skill-a": "ver-a-1" }));
    assert.equal(fake.calls.toolsInvoke.length, 2, "only the first two reads reach Go; the third is over budget");
    for (const invoke of fake.calls.toolsInvoke) {
      assert.equal(invoke.skillVersionId, "ver-a-1");
      assert.equal("skill_version_id" in invoke.args, false);
    }
    assert.equal(toolTexts[0]?.includes("CONTENT:SKILL.md"), true);
    assert.equal(toolTexts[1]?.includes("CONTENT:references/a.md"), true);
    assert.equal(toolTexts[2]?.includes("budget exhausted [2/2]"), true);
    assert.equal(
      fake.calls.modelStep[0]?.request.system?.includes("- Skill A (v1) [skill_id=skill-a, entry=SKILL.md]: READ_THE_FILES_SUMMARY"),
      true,
    );
    assert.equal(fake.calls.modelStep[0]?.request.system?.includes("references/a.md"), false);
    const rawSnapshot = await env.store.runs.getRunSnapshot("alice", run.id);
    assert.equal(rawSnapshot.includes("READ_THE_FILES_SUMMARY"), false);
    assert.equal(rawSnapshot.includes("SKILL.md"), false);
    assert.equal(rawSnapshot.includes("ver-a-1"), false);
    await scheduler.stop();
  } finally {
    await env.close();
  }
});

for (const renamed of [false, true]) {
  test('home first answer: strip metadata and ' + (renamed ? 'respect a concurrent rename' : 'save the suggested title'), async () => {
    const env = await createTestEnv();
    try {
      const { sessionId } = await env.store.sessions.sendFirst({
        ownerUserId: "alice", idempotencyKey: unique("key"), fingerprint: unique("fp"),
        text: "帮我设计一张水彩风格的海边日落海报", scopeType: "home", scopeId: "self",
        definitionId: "platform.agent", definitionVersion: 1,
      });
      await env.store.delegations.saveSessionDelegation({
        sessionId, ownerUserId: "alice", delegation: "deleg-title",
        expiresAt: new Date(env.clock.value.getTime() + 86_400_000),
      });
      let served = false;
      const fake = createFakePlatform({
        async controlClaim() {
          const claim = served ? null : await claimFromRun(env, sessionId);
          if (claim) served = true;
          return { claim, retry_after_ms: claim ? 0 : 1000 };
        },
        async modelStep(input) {
          if (renamed) await env.store.sessions.renameSession("alice", sessionId, "我的作品");
          return {
            step_id: input.stepId, status: "completed",
            message: { text: "<session_title>水彩日落海报</session_title>\n建议使用暖色。", tool_calls: [] },
            usage: { input_tokens: 2, output_tokens: 5 }, stop_reason: "stop", cost_microcredits: 1,
          };
        },
      });
      const probe = createSnapshotBuilder({ scope: { type: "home", id: "self" } });
      let answer = "";
      const { scheduler } = makeScheduler(env, fake.platform, probe.buildSnapshot, async ({ bridge, claim }) => {
        const lease = { run_id: claim.run_id, lease_id: claim.lease_id, fence: claim.fence };
        const snapshot = await bridge.snapshot(lease);
        const result = await bridge.modelStep(lease, "step_1", 0, {
          messages: [{ role: "user", content: snapshot.input.text }],
        });
        answer = result.message.text;
        await bridge.terminal(lease, { status: "succeeded", final_text: answer });
      });
      await scheduler.maintenance.firstSweep;
      await scheduler.tick();
      await scheduler.whenIdle();
      await scheduler.stop();
      assert.equal(fake.calls.modelStep.length, 1);
      assert.match(fake.calls.modelStep[0]!.request.system!, /<session_title>/);
      assert.equal(answer, "建议使用暖色。");
      assert.equal((await env.store.sessions.getSession("alice", sessionId)).title, renamed ? "我的作品" : "水彩日落海报");
    } finally {
      await env.close();
    }
  });
}

test("session wake hub: claim/create, running, terminal bridge write and promise settlement wake the session key", async () => {
  const env = await createTestEnv();
  try {
    const seeded = await seedQueuedMessage(env, "alice", "hello wake", { delegation: "deleg-wake-1" });
    const probe = createSnapshotBuilder();
    const fake = createFakePlatform({
      async controlClaim() {
        const claim = await claimFromRun(env, seeded.sessionId, { fence: 7 });
        return { claim, retry_after_ms: claim ? 0 : 1000 };
      },
    });
    const events = new RunEvents();
    const woke: string[] = [];
    const originalWake = events.wake.bind(events);
    events.wake = (key: string) => {
      woke.push(key);
      originalWake(key);
    };
    const wakesFor = (): number => woke.filter((key) => key === seeded.sessionId).length;
    const observed: Array<{ atExecution: number; afterTerminal: number; runStatus: string; activeRunId: string; queueRevision: number }> = [];

    const executeRun = async (options: ExecuteClaimedRunOptions): Promise<void> => {
      // startRunFromMessage + claimQueuedMessage + running claim already woke.
      const atExecution = wakesFor();
      const run = await env.store.runs.getRun("alice", options.claim.run_id);
      const queue = await env.store.sessions.getQueue("alice", seeded.sessionId);
      await options.bridge.terminal(
        { run_id: options.claim.run_id, lease_id: options.claim.lease_id, fence: options.claim.fence },
        { status: "succeeded", final_text: "done" },
      );
      const afterTerminal = wakesFor();
      observed.push({
        atExecution,
        afterTerminal,
        runStatus: run.status,
        activeRunId: queue.queue.activeRunId,
        queueRevision: queue.queue.revision,
      });
    };

    const { scheduler } = makeScheduler(env, fake.platform, probe.buildSnapshot, executeRun, {
      sessionEvents: events,
    });
    await scheduler.maintenance.firstSweep.catch(() => undefined);
    await scheduler.tick();
    await scheduler.whenIdle();
    const afterIdle = wakesFor();
    await scheduler.stop();

    assert.equal(observed.length, 1);
    const seen = observed[0]!;
    assert.equal(seen.runStatus, "running", "the run was marked running before execution");
    assert.equal(seen.activeRunId.length > 0, true, "the queue active run binding existed before execution");
    assert.ok(seen.atExecution >= 3, `claim, run creation and running each wake the session (got ${seen.atExecution})`);
    assert.equal(seen.afterTerminal, seen.atExecution + 1, "the terminal bridge write wakes the session exactly once");
    assert.equal(afterIdle, seen.afterTerminal + 1, "the executeRun promise settlement/finally wakes once more");
    assert.ok(woke.every((key) => key === seeded.sessionId), "wakes target the dispatched session key");
    const runs = await env.store.runs.listSessionRuns("alice", seeded.sessionId, 10);
    assert.equal(runs.length, 1);
    assert.equal(runs[0]!.status, "succeeded");
    const finalQueue = await env.store.sessions.getQueue("alice", seeded.sessionId);
    assert.equal(finalQueue.queue.activeRunId, "", "terminal release cleared the active run");
  } finally {
    await env.close();
  }
});
