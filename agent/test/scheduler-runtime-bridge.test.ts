import { test } from "node:test";
import assert from "node:assert/strict";
import { BridgeError } from "../src/bridge.js";
import { PlatformError, type PlatformClaim } from "../src/platform/index.js";
import { createRuntimeBridge, type RecoverySnapshotProvider } from "../src/scheduler/index.js";
import type { Lease, Snapshot, ToolSpec } from "../src/frames.js";
import type { LeaseGuard, Run } from "../src/store/index.js";
import {
  claimFor,
  createFakePlatform,
  createTestEnv,
  makeSnapshot,
  modelStepOk,
  seedQueuedMessage,
  TEXT_TOOL,
  unique,
  type TestEnv,
} from "./scheduler-helpers.js";

interface Setup {
  runId: string;
  sessionId: string;
  messageId: string;
  delegation: string;
  snapshot: Snapshot;
  claim: PlatformClaim;
  registration: { epoch: number; leaseExpiresAt: string; writeExpiresAt: string };
  guard: LeaseGuard;
  run: Run;
  lease: Lease;
}

async function setupRunning(
  env: TestEnv,
  options: {
    runId?: string;
    tools?: ToolSpec[];
    ttlMs?: number;
    fence?: number;
    delegation?: string;
    delegationTtlMs?: number;
    snapshotOverrides?: Partial<Snapshot>;
  } = {},
): Promise<Setup> {
  const runId = options.runId ?? unique("run");
  const delegation = options.delegation ?? "deleg-bridge-1";
  const seeded = await seedQueuedMessage(env, "alice", "hello agent", {
    delegation,
    delegationTtlMs: options.delegationTtlMs ?? 86_400_000,
  });
  await env.store.sessions.claimQueuedMessage("alice", seeded.sessionId, seeded.messageId, seeded.revision);
  const snapshot = makeSnapshot(runId, seeded.sessionId, "alice", "hello agent", {
    tools: options.tools ?? [],
    ...options.snapshotOverrides,
  });
  await env.store.runs.startRunForMessage({
    runId,
    ownerUserId: "alice",
    sessionId: seeded.sessionId,
    messageId: seeded.messageId,
    snapshotJson: JSON.stringify(snapshot),
  });
  const t0 = env.clock.value.getTime();
  const expiresAt = new Date(t0 + (options.ttlMs ?? 120_000)).toISOString();
  const claim = claimFor({
    runId,
    ownerUserId: "alice",
    taskId: `task-${runId}`,
    leaseId: `task-${runId}`,
    fence: options.fence ?? 7,
    expiresAt,
    cancelRequested: false,
  });
  const registration = await env.store.leases.registerControlClaim({
    ownerUserId: "alice",
    runId,
    taskId: claim.task_id,
    leaseId: claim.lease_id,
    fence: claim.fence,
    workerId: "worker-a",
    expiresAt,
  });
  const guard: LeaseGuard = {
    workerId: "worker-a",
    fence: claim.fence,
    epoch: registration.epoch,
    taskId: registration.taskId,
    leaseId: registration.leaseId,
  };
  const run = await env.store.runs.markRunRunning(guard, "alice", runId);
  return {
    runId,
    sessionId: seeded.sessionId,
    messageId: seeded.messageId,
    delegation,
    snapshot,
    claim,
    registration: {
      epoch: registration.epoch,
      leaseExpiresAt: registration.leaseExpiresAt,
      writeExpiresAt: registration.writeExpiresAt,
    },
    guard,
    run,
    lease: { run_id: runId, lease_id: claim.lease_id, fence: claim.fence },
  };
}

function makeBridge(
  env: TestEnv,
  setup: Setup,
  platform: ReturnType<typeof createFakePlatform>["platform"],
  options: {
    snapshotProvider?: RecoverySnapshotProvider;
    approvalTtlMs?: number;
    workerId?: string;
    run?: Run;
    guard?: LeaseGuard;
    claim?: PlatformClaim;
    onSessionChanged?: () => void;
  } = {},
): { bridge: ReturnType<typeof createRuntimeBridge>; stops: unknown[] } {
  const stops: unknown[] = [];
  const bridge = createRuntimeBridge({
    store: env.store,
    platform,
    run: options.run ?? setup.run,
    claim: options.claim ?? setup.claim,
    guard: options.guard ?? setup.guard,
    workerId: options.workerId ?? "worker-a",
    writeExpiresAt: options.guard ? new Date(env.clock.value.getTime() + 115_000).toISOString() : setup.registration.writeExpiresAt,
    now: () => env.clock.value.getTime(),
    ...(options.snapshotProvider ? { snapshotProvider: options.snapshotProvider } : {}),
    ...(options.approvalTtlMs !== undefined ? { approvalTtlMs: options.approvalTtlMs } : {}),
    ...(options.onSessionChanged ? { onSessionChanged: options.onSessionChanged } : {}),
    onStop: (reason: unknown) => stops.push(reason),
  });
  return { bridge, stops };
}

async function expectBridgeError(promise: Promise<unknown>, code: string): Promise<BridgeError> {
  let caught: unknown;
  try {
    await promise;
  } catch (error) {
    caught = error;
  }
  assert.ok(caught instanceof BridgeError, `expected BridgeError(${code}), got ${String(caught)}`);
  assert.equal((caught as BridgeError).code, code);
  return caught as BridgeError;
}

test("renew extends the local deadline only via renewControlClaim (new expires_at - skew) and reports cancel_requested", async () => {
  const env = await createTestEnv();
  try {
    const setup = await setupRunning(env);
    const newExpiryMs = env.clock.value.getTime() + 30_000 + 120_000;
    const fake = createFakePlatform({
      async controlRenew() {
        return {
          ...setup.claim,
          expires_at: new Date(newExpiryMs).toISOString(),
          cancel_requested: false,
        };
      },
    });
    const { bridge, stops } = makeBridge(env, setup, fake.platform);
    env.clock.advance(30_000);
    const result = await bridge.renew(setup.lease);
    assert.equal(result.type, "renew.result");
    assert.equal(result.cancel_requested, false);
    assert.equal(Date.parse(result.lease_expires_at), newExpiryMs - 5_000, "worker tracks the conservative write deadline");
    assert.equal(fake.calls.controlRenew.length, 1);
    assert.deepEqual(fake.calls.controlRenew[0], {
      workerId: "worker-a",
      runId: setup.runId,
      scope: setup.claim.scope,
      leaseId: setup.claim.lease_id,
      fence: setup.claim.fence,
    });
    assert.equal(stops.length, 0);
    const run = await env.store.runs.getRun("alice", setup.runId);
    assert.equal(run.control.epoch, 1, "renewal never changes the write generation");
    assert.equal(run.control.fence, setup.claim.fence);
    assert.equal(run.control.workerId, "worker-a");
    assert.equal(run.control.state, "active");
    assert.equal(Date.parse(run.control.leaseExpiresAt ?? ""), newExpiryMs);
    assert.equal(Date.parse(run.control.writeExpiresAt ?? ""), newExpiryMs - 5_000);

    // Node-side cancel intent (requestCancel) is surfaced on the next renewal.
    await env.store.runs.requestCancel("alice", setup.runId, "user pressed stop");
    env.clock.advance(1_000);
    const cancelled = await bridge.renew(setup.lease);
    assert.equal(cancelled.cancel_requested, true);
  } finally {
    await env.close();
  }
});

test("renew refuses past the old local write deadline or on platform lease_lost without extending the lease", async () => {
  const env = await createTestEnv();
  try {
    const setup = await setupRunning(env);
    const fake = createFakePlatform({
      async controlRenew() {
        return { ...setup.claim, expires_at: new Date(env.clock.value.getTime() + 120_000).toISOString() };
      },
    });
    const { bridge, stops } = makeBridge(env, setup, fake.platform);
    // Old local write deadline is T0 + 115_000.
    env.clock.advance(115_000);
    const expired = await expectBridgeError(bridge.renew(setup.lease), "lease_lost");
    assert.equal(expired.retryable, false);
    assert.equal(fake.calls.controlRenew.length, 0, "no Go call is made once local write permission has expired");
    assert.equal(stops.length, 1);
    let run = await env.store.runs.getRun("alice", setup.runId);
    assert.equal(Date.parse(run.control.writeExpiresAt ?? ""), Date.parse(setup.registration.writeExpiresAt));
    assert.equal(run.control.state, "active");
  } finally {
    await env.close();
  }

  const env2 = await createTestEnv();
  try {
    const setup = await setupRunning(env2);
    const fake = createFakePlatform({
      async controlRenew() {
        throw new PlatformError("lease_lost", "control lease is no longer valid", { retryable: false, httpStatus: 409 });
      },
    });
    const { bridge, stops } = makeBridge(env2, setup, fake.platform);
    env2.clock.advance(30_000);
    const lost = await expectBridgeError(bridge.renew(setup.lease), "lease_lost");
    assert.equal(lost.retryable, false);
    assert.equal(stops.length, 1);
    const run = await env2.store.runs.getRun("alice", setup.runId);
    assert.equal(run.control.epoch, 1);
    assert.equal(Date.parse(run.control.writeExpiresAt ?? ""), Date.parse(setup.registration.writeExpiresAt), "lease deadline was not extended");
  } finally {
    await env2.close();
  }
});

test("renew on a terminal run returns cancel_requested without extending the local generation", async () => {
  const env = await createTestEnv();
  try {
    const setup = await setupRunning(env);
    await env.store.runs.cancelRun("alice", setup.runId, "owner canceled");
    const fake = createFakePlatform({
      async controlRenew() {
        return { ...setup.claim, expires_at: new Date(env.clock.value.getTime() + 120_000).toISOString(), cancel_requested: false };
      },
    });
    const { bridge } = makeBridge(env, setup, fake.platform);
    env.clock.advance(10_000);
    const result = await bridge.renew(setup.lease);
    assert.equal(result.cancel_requested, true);
    const run = await env.store.runs.getRun("alice", setup.runId);
    assert.equal(run.status, "canceled");
    assert.equal(Date.parse(run.control.writeExpiresAt ?? ""), Date.parse(setup.registration.writeExpiresAt), "terminal run never extends its lease row");
  } finally {
    await env.close();
  }
});

test("modelStep carries the control triple + stored delegation and maps platform errors", async () => {
  const env = await createTestEnv();
  try {
    const setup = await setupRunning(env);
    const fake = createFakePlatform({
      async modelStep(input) {
        return modelStepOk(input.stepId, "hello from go");
      },
    });
    const { bridge, stops } = makeBridge(env, setup, fake.platform);
    const snapshot = await bridge.snapshot(setup.lease);
    assert.equal(snapshot.run_id, setup.runId);
    assert.equal(snapshot.cancel_requested, false);
    const request = { messages: [{ role: "user" as const, content: "hi" }], tools: [TEXT_TOOL.name], max_output_tokens: 4096 };
    const result = await bridge.modelStep(setup.lease, "ms_1", 0, request);
    assert.deepEqual(result, {
      type: "model-step.result",
      protocol: "agentprotocol/v1",
      ...modelStepOk("ms_1", "hello from go"),
    });
    assert.equal(fake.calls.modelStep.length, 1);
    assert.deepEqual(fake.calls.modelStep[0], {
      ownerUserId: "alice",
      runId: setup.runId,
      stepId: "ms_1",
      stepIndex: 0,
      modelId: "agent-text",
      maxOutputTokens: 4096,
      control: { worker_id: "worker-a", lease_id: setup.claim.lease_id, fence: 7 },
      request,
      delegation: "deleg-bridge-1",
    });
    assert.equal(stops.length, 0);
  } finally {
    await env.close();
  }

  const env2 = await createTestEnv();
  try {
    const setup = await setupRunning(env2);
    const fake = createFakePlatform({
      async modelStep() {
        throw new PlatformError("budget_exhausted", "balance is exhausted", { retryable: false, httpStatus: 409 });
      },
    });
    const { bridge, stops } = makeBridge(env2, setup, fake.platform);
    await bridge.snapshot(setup.lease);
    const request = { messages: [{ role: "user" as const, content: "hi" }] };
    const err = await expectBridgeError(bridge.modelStep(setup.lease, "ms_1", 0, request), "budget_exhausted");
    assert.equal(err.retryable, false);
    assert.equal(stops.length, 0, "budget exhaustion is a terminal-class run failure, not a lease stop");
  } finally {
    await env2.close();
  }

  const env3 = await createTestEnv();
  try {
    const setup = await setupRunning(env3);
    const fake = createFakePlatform({
      async modelStep() {
        throw new PlatformError("unavailable", "platform is down", { retryable: true, httpStatus: 503, retryAfterMs: 750 });
      },
    });
    const { bridge } = makeBridge(env3, setup, fake.platform);
    await bridge.snapshot(setup.lease);
    const err = await expectBridgeError(
      bridge.modelStep(setup.lease, "ms_1", 0, { messages: [{ role: "user", content: "hi" }] }),
      "unavailable",
    );
    assert.equal(err.retryable, true);
    assert.equal(err.retryAfterMs, 750);
  } finally {
    await env3.close();
  }
});

test("modelStep/tool/model calls fail closed when the stored delegation is expired or the local write deadline passed", async () => {
  const env = await createTestEnv();
  try {
    const setup = await setupRunning(env, { delegationTtlMs: 60_000 });
    const fake = createFakePlatform();
    const { bridge, stops } = makeBridge(env, setup, fake.platform);
    await bridge.snapshot(setup.lease);
    // Delegation expires after 60s while the local write deadline is 115s.
    env.clock.advance(61_000);
    const request = { messages: [{ role: "user" as const, content: "hi" }] };
    const err = await expectBridgeError(bridge.modelStep(setup.lease, "ms_1", 0, request), "forbidden");
    assert.equal(err.retryable, false);
    assert.equal(fake.calls.modelStep.length, 0, "no platform execution call without a valid delegation");
    assert.equal(stops.length, 1, "missing delegation stops local work without a terminal write");

    // Local write deadline: no platform call at all.
    env.clock.advance(60_000);
    const late = await expectBridgeError(bridge.modelStep(setup.lease, "ms_2", 1, request), "lease_lost");
    assert.equal(late.retryable, false);
    assert.equal(fake.calls.modelStep.length, 0);
    assert.equal(stops.length, 2);
    let run = await env.store.runs.getRun("alice", setup.runId);
    assert.equal(run.status, "running", "no terminal outcome was fabricated by the stopped worker");

    // A stale lease shape is refused before any platform call.
    const wrong = await expectBridgeError(
      bridge.modelStep({ run_id: setup.runId, lease_id: setup.claim.lease_id, fence: 99 }, "ms_3", 2, request),
      "lease_lost",
    );
    assert.equal(wrong.retryable, false);
    assert.equal(fake.calls.modelStep.length, 0);
    run = await env.store.runs.getRun("alice", setup.runId);
    assert.equal(run.latestSeq, 0);
  } finally {
    await env.close();
  }
});

test("worker event outbox batches are idempotent, confirm sequences and reject id reuse with different content", async () => {
  const env = await createTestEnv();
  try {
    const setup = await setupRunning(env);
    const fake = createFakePlatform();
    const { bridge } = makeBridge(env, setup, fake.platform);
    const first = await bridge.events(setup.lease, [
      { event_id: "ev_one", kind: "text_delta", text: "hi" },
      { event_id: "ev_two", kind: "tool_call", call_id: "c1", name: TEXT_TOOL.name },
    ]);
    assert.deepEqual(first, { type: "events.result", protocol: "agentprotocol/v1", accepted: 2, latest_seq: 2 });
    let events = await env.store.runs.listRunEventsAfter("alice", setup.runId, 0, 10);
    assert.equal(events.length, 2);
    assert.deepEqual(JSON.parse(events[0]!.payloadJson), { event_id: "ev_one", kind: "text_delta", text: "hi" });
    assert.equal(events[1]!.eventId, "ev_two");
    let run = await env.store.runs.getRun("alice", setup.runId);
    assert.equal(run.latestSeq, 2);
    assert.equal(run.confirmedSeq, 2);

    // Replaying the exact same batch confirms it again without adding rows.
    const replay = await bridge.events(setup.lease, [
      { event_id: "ev_one", kind: "text_delta", text: "hi" },
      { event_id: "ev_two", kind: "tool_call", call_id: "c1", name: TEXT_TOOL.name },
    ]);
    assert.deepEqual(replay, { type: "events.result", protocol: "agentprotocol/v1", accepted: 2, latest_seq: 2 });
    events = await env.store.runs.listRunEventsAfter("alice", setup.runId, 0, 10);
    assert.equal(events.length, 2);
    run = await env.store.runs.getRun("alice", setup.runId);
    assert.equal(run.latestSeq, 2);

    // Same event id with different content fails the whole batch.
    const bad = await expectBridgeError(
      bridge.events(setup.lease, [
        { event_id: "ev_three", kind: "text_delta", text: "new" },
        { event_id: "ev_one", kind: "text_delta", text: "different" },
      ]),
      "duplicate_id",
    );
    assert.equal(bad.retryable, false);
    events = await env.store.runs.listRunEventsAfter("alice", setup.runId, 0, 10);
    assert.equal(events.length, 2, "the failed batch rolled back as a whole");
    run = await env.store.runs.getRun("alice", setup.runId);
    assert.equal(run.latestSeq, 2);
  } finally {
    await env.close();
  }
});

test("compaction persists the confirmed checkpoint; a stale replacement leaves the previous checkpoint intact", async () => {
  const env = await createTestEnv();
  try {
    const setup = await setupRunning(env);
    const fake = createFakePlatform();
    const { bridge } = makeBridge(env, setup, fake.platform);
    const accepted = await bridge.compaction(setup.lease, "cmp_1", "budget", {
      summary: "summary one",
      replaces_through_index: 1,
      tokens_before: 1000,
      tokens_after: 200,
    });
    assert.deepEqual(accepted, {
      type: "compaction.result",
      protocol: "agentprotocol/v1",
      compaction_id: "cmp_1",
      status: "accepted",
      checkpoint_id: "cmp_1",
    });
    const checkpoint = await env.store.runs.getRunCheckpoint("alice", setup.runId);
    assert.equal(checkpoint?.checkpointId, "cmp_1");
    assert.equal(checkpoint?.summary, "summary one");
    assert.equal(checkpoint?.throughEntryId, "index:1");
    assert.equal(checkpoint?.confirmedSeq, 0);
    let run = await env.store.runs.getRun("alice", setup.runId);
    assert.equal(run.latestSeq, 1, "checkpoint event appended");
    const events = await env.store.runs.listRunEventsAfter("alice", setup.runId, 0, 10);
    assert.equal(events[0]?.kind, "checkpoint");

    // confirmedSeq is still 0, so a different replacement is stale and never applied.
    const stale = await bridge.compaction(setup.lease, "cmp_2", "budget", {
      summary: "summary two",
      replaces_through_index: 2,
      tokens_before: 800,
      tokens_after: 100,
    });
    assert.equal(stale.status, "stale");
    assert.equal(stale.compaction_id, "cmp_2");
    const unchanged = await env.store.runs.getRunCheckpoint("alice", setup.runId);
    assert.equal(unchanged?.checkpointId, "cmp_1");
    run = await env.store.runs.getRun("alice", setup.runId);
    assert.equal(run.latestSeq, 1, "stale checkpoint appended no event");
  } finally {
    await env.close();
  }
});

test("terminal writes the unique transition + pending release, then releases; failures keep pending evidence; duplicate replay converges", async () => {
  const env = await createTestEnv();
  try {
    const setup = await setupRunning(env);
    let releaseCalls = 0;
    const fake = createFakePlatform({
      async controlRelease() {
        releaseCalls += 1;
        if (releaseCalls === 1) throw new PlatformError("unavailable", "platform is down", { retryable: true, httpStatus: 503 });
        return { converged: true, already: false };
      },
    });
    const { bridge, stops } = makeBridge(env, setup, fake.platform);
    const first = await bridge.terminal(setup.lease, {
      status: "succeeded",
      final_text: "done",
      usage: { input_tokens: 9, output_tokens: 3, cached_tokens: 1, cache_write_tokens: 0 },
    });
    assert.deepEqual(first, { type: "terminal.result", protocol: "agentprotocol/v1", status: "succeeded", duplicate: false });
    let run = await env.store.runs.getRun("alice", setup.runId);
    assert.equal(run.status, "succeeded");
    assert.equal(run.control.releaseState, "pending", "release failure never rolls the terminal state back");
    assert.equal(run.control.releaseAttempt, 1);
    assert.equal(run.control.releaseError, "unavailable");
    assert.equal(Date.parse(run.control.releaseNextAttemptAt ?? ""), env.clock.value.getTime() + 30_000);
    assert.equal(fake.calls.controlRelease.length, 1);
    assert.deepEqual(fake.calls.controlRelease[0], {
      workerId: "worker-a",
      runId: setup.runId,
      scope: setup.claim.scope,
      leaseId: setup.claim.lease_id,
      fence: 7,
      status: "succeeded",
      reason: "succeeded",
    });
    assert.equal(run.latestSeq, 1);
    const events = await env.store.runs.listRunEventsAfter("alice", setup.runId, 0, 10);
    assert.equal(events[0]?.kind, "terminal");
    const payload = JSON.parse(events[0]!.payloadJson) as Record<string, unknown>;
    assert.equal(payload["status"], "succeeded");
    assert.equal(payload["final_text"], "done");
    assert.deepEqual(payload["usage"], { input_tokens: 9, output_tokens: 3, cached_tokens: 1, cache_write_tokens: 0 });
    assert.equal(stops.length, 0);

    // Repeated terminal report with the same status is a read-only replay; the
    // pending release is retried and converges.
    const replay = await bridge.terminal(setup.lease, { status: "succeeded", final_text: "done" });
    assert.deepEqual(replay, { type: "terminal.result", protocol: "agentprotocol/v1", status: "succeeded", duplicate: true });
    run = await env.store.runs.getRun("alice", setup.runId);
    assert.equal(run.control.releaseState, "released");
    assert.equal(run.control.releaseAttempt, 2);
    assert.equal(run.latestSeq, 1, "duplicate terminal appended no event");
    assert.equal(fake.calls.controlRelease.length, 2);

    // A different terminal status is refused with lease_lost and stops local work.
    const conflict = await expectBridgeError(bridge.terminal(setup.lease, { status: "failed", error: { code: "internal", message: "late" } }), "lease_lost");
    assert.equal(conflict.retryable, false);
    assert.equal(stops.length, 1);
    run = await env.store.runs.getRun("alice", setup.runId);
    assert.equal(run.status, "succeeded");
    assert.equal(run.latestSeq, 1);
    assert.equal(fake.calls.controlRelease.length, 2);
  } finally {
    await env.close();
  }
});

test("terminal failure includes error fields and releases with the failed status", async () => {
  const env = await createTestEnv();
  try {
    const setup = await setupRunning(env);
    const fake = createFakePlatform();
    const { bridge } = makeBridge(env, setup, fake.platform);
    const result = await bridge.terminal(setup.lease, {
      status: "failed",
      error: { code: "internal", message: "model step crashed", retryable: false },
    });
    assert.equal(result.status, "failed");
    assert.equal(result.duplicate, false);
    const run = await env.store.runs.getRun("alice", setup.runId);
    assert.equal(run.status, "failed");
    assert.equal(run.errorCode, "internal");
    assert.equal(run.errorMessage, "model step crashed");
    assert.equal(run.control.releaseStatus, "failed");
    assert.equal(run.control.releaseReason, "model step crashed");
    assert.equal(run.control.releaseState, "released");
    assert.deepEqual(fake.calls.controlRelease[0], {
      workerId: "worker-a",
      runId: setup.runId,
      scope: setup.claim.scope,
      leaseId: setup.claim.lease_id,
      fence: 7,
      status: "failed",
      reason: "model step crashed",
    });
    const events = await env.store.runs.listRunEventsAfter("alice", setup.runId, 0, 10);
    const payload = JSON.parse(events[0]!.payloadJson) as { error?: { code?: string; message?: string }; status?: string };
    assert.deepEqual(payload.error, { code: "internal", message: "model step crashed" });
    assert.equal(payload.status, "failed");
  } finally {
    await env.close();
  }
});

test("cancel settles canceled + releases once; cancel on an already succeeded run reports terminal without a second event", async () => {
  const env = await createTestEnv();
  try {
    const setup = await setupRunning(env);
    const fake = createFakePlatform();
    const { bridge } = makeBridge(env, setup, fake.platform);
    const result = await bridge.cancel(setup.lease, "user pressed stop");
    assert.deepEqual(result, { type: "cancel.result", protocol: "agentprotocol/v1", status: "canceled" });
    let run = await env.store.runs.getRun("alice", setup.runId);
    assert.equal(run.status, "canceled");
    assert.equal(run.errorCode, "canceled");
    assert.equal(run.errorMessage, "user pressed stop");
    assert.equal(run.control.releaseState, "released");
    assert.equal(run.control.releaseStatus, "canceled");
    assert.equal(run.control.releaseReason, "user pressed stop");
    assert.equal(run.latestSeq, 1);
    assert.equal(fake.calls.controlRelease.length, 1);
    assert.equal(fake.calls.controlRelease[0]?.status, "canceled");
    assert.equal(fake.calls.controlRelease[0]?.reason, "user pressed stop");

    // Idempotent second cancel on the already-canceled run reports canceled and adds nothing.
    const again = await bridge.cancel(setup.lease, "duplicate cancel");
    assert.equal(again.status, "canceled");
    run = await env.store.runs.getRun("alice", setup.runId);
    assert.equal(run.latestSeq, 1);
    assert.equal(fake.calls.controlRelease.length, 1, "released release is not attempted again");
  } finally {
    await env.close();
  }

  const env2 = await createTestEnv();
  try {
    const setup = await setupRunning(env2);
    const fake = createFakePlatform();
    const { bridge } = makeBridge(env2, setup, fake.platform);
    await bridge.terminal(setup.lease, { status: "succeeded", final_text: "finished first" });
    const late = await bridge.cancel(setup.lease, "too late");
    assert.deepEqual(late, { type: "cancel.result", protocol: "agentprotocol/v1", status: "terminal" });
    const run = await env2.store.runs.getRun("alice", setup.runId);
    assert.equal(run.status, "succeeded");
    assert.equal(run.latestSeq, 1);
    assert.equal(fake.calls.controlRelease.length, 1);
  } finally {
    await env2.close();
  }

  const env3 = await createTestEnv();
  try {
    const setup = await setupRunning(env3);
    const fake = createFakePlatform();
    const { bridge } = makeBridge(env3, setup, fake.platform);
    // A cancel arriving after the lease was lost cannot write; the run stays recoverable.
    env3.clock.advance(116_000);
    const lost = await expectBridgeError(bridge.cancel(setup.lease, "late cancel"), "lease_lost");
    assert.equal(lost.retryable, false);
    const run = await env3.store.runs.getRun("alice", setup.runId);
    assert.equal(run.status, "running", "a stale holder cannot cancel or write after its deadline");
    assert.equal(run.latestSeq, 0);
    assert.equal(fake.calls.controlRelease.length, 0);
  } finally {
    await env3.close();
  }
});

test("snapshot reflects local cancel intent and an injected recovery provider enriches it", async () => {
  const env = await createTestEnv();
  try {
    const setup = await setupRunning(env);
    const fake = createFakePlatform();
    const providerCalls: Array<{ runId: string; guardEpoch: number; snapshotRunId: string }> = [];
    const snapshotProvider: RecoverySnapshotProvider = async (input) => {
      providerCalls.push({ runId: input.run.id, guardEpoch: input.guard.epoch, snapshotRunId: input.snapshot.run_id });
      return {
        ...input.snapshot,
        recovery: {
          format: "agent-recovery/v1",
          entries: [
            {
              id: "e1",
              parent_id: null,
              run_id: input.run.id,
              role: "user",
              content: [{ type: "text", text: "hello agent" }],
              message_id: input.run.messageId,
            },
          ],
          leaf_id: "e1",
          injected_message_ids: [input.run.messageId],
          confirmed_seq: 0,
        },
        cancel_requested: false,
      };
    };
    const { bridge, stops } = makeBridge(env, setup, fake.platform, { snapshotProvider });
    const plain = await bridge.snapshot(setup.lease);
    assert.equal(plain.run_id, setup.runId);
    assert.equal(plain.cancel_requested, false);
    // Snapshot reads do not call the platform or write store state.
    assert.equal(fake.calls.ownerCheck.length + fake.calls.profile.length + fake.calls.modelStep.length, 0);
    assert.equal((await env.store.runs.getRun("alice", setup.runId)).latestSeq, 0);

    await env.store.runs.requestCancel("alice", setup.runId, "user pressed stop");
    const enriched = await bridge.snapshot(setup.lease);
    assert.equal(providerCalls.length, 2);
    assert.deepEqual(providerCalls[1], { runId: setup.runId, guardEpoch: 1, snapshotRunId: setup.runId });
    assert.equal(enriched.recovery?.entries.length, 1);
    assert.equal(enriched.recovery?.leaf_id, "e1");
    assert.equal(enriched.cancel_requested, true, "local cancel intent is never hidden by the provider");
    assert.equal(stops.length, 0);
  } finally {
    await env.close();
  }
});

test("a snapshot provider error classifies lease_lost and stops local work; a mismatched snapshot is invalid_frame", async () => {
  const env = await createTestEnv();
  try {
    const setup = await setupRunning(env);
    const fake = createFakePlatform();
    const provider: RecoverySnapshotProvider = async () => {
      throw new PlatformError("lease_lost", "control lease is no longer valid", { httpStatus: 409 });
    };
    const { bridge, stops } = makeBridge(env, setup, fake.platform, { snapshotProvider: provider });
    const err = await expectBridgeError(bridge.snapshot(setup.lease), "lease_lost");
    assert.equal(err.retryable, false);
    assert.equal(stops.length, 1);
  } finally {
    await env.close();
  }

  const env2 = await createTestEnv();
  try {
    const setup = await setupRunning(env2);
    const fake = createFakePlatform();
    const provider: RecoverySnapshotProvider = async (input) => ({ ...input.snapshot, run_id: "another-run" });
    const { bridge } = makeBridge(env2, setup, fake.platform, { snapshotProvider: provider });
    const err = await expectBridgeError(bridge.snapshot(setup.lease), "invalid_frame");
    assert.equal(err.retryable, false);
  } finally {
    await env2.close();
  }
});

test("session wake hint fires after a committed cancel and after terminal, and a failed/stale write does not wake", async () => {
  const env = await createTestEnv();
  try {
    const setup = await setupRunning(env);
    const fake = createFakePlatform();
    let wakes = 0;
    const { bridge } = makeBridge(env, setup, fake.platform, {
      onSessionChanged: () => {
        wakes += 1;
      },
    });
    assert.equal(wakes, 0);
    const result = await bridge.cancel(setup.lease, "user pressed stop");
    assert.deepEqual(result, { type: "cancel.result", protocol: "agentprotocol/v1", status: "canceled" });
    assert.equal(wakes, 1, "cancel wakes after its terminal transition + release attempt");

    // Idempotent replay still reports the settled state, so it wakes again (hint only).
    const again = await bridge.cancel(setup.lease, "duplicate cancel");
    assert.equal(again.status, "canceled");
    assert.equal(wakes, 2);
  } finally {
    await env.close();
  }

  const env2 = await createTestEnv();
  try {
    const setup = await setupRunning(env2);
    const fake = createFakePlatform();
    let wakes = 0;
    const { bridge } = makeBridge(env2, setup, fake.platform, {
      onSessionChanged: () => {
        wakes += 1;
      },
    });
    await bridge.terminal(setup.lease, { status: "succeeded", final_text: "finished" });
    assert.equal(wakes, 1, "terminal wakes after the terminal + release write");
  } finally {
    await env2.close();
  }

  const env3 = await createTestEnv();
  try {
    const setup = await setupRunning(env3);
    const fake = createFakePlatform();
    let wakes = 0;
    const { bridge } = makeBridge(env3, setup, fake.platform, {
      onSessionChanged: () => {
        wakes += 1;
      },
    });
    // Past the local write deadline: nothing commits, so there is nothing to wake.
    env3.clock.advance(116_000);
    await expectBridgeError(bridge.cancel(setup.lease, "late cancel"), "lease_lost");
    assert.equal(wakes, 0, "a stale-holder failure does not wake readers");
  } finally {
    await env3.close();
  }
});
