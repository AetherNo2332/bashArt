import { test } from "node:test";
import assert from "node:assert/strict";
import type { Lease, Snapshot } from "../src/frames.js";
import type { LeaseGuard, Run } from "../src/store/index.js";
import { createRuntimeBridge } from "../src/scheduler/index.js";
import {
  claimFor,
  createFakePlatform,
  createTestEnv,
  makeSnapshot,
  modelStepOk,
  unique,
  type TestEnv,
} from "./scheduler-helpers.js";
import { isHomeSession, shouldTitleSession } from "../src/agentcore/index.js";

interface HomeSetup {
  runId: string;
  sessionId: string;
  claim: ReturnType<typeof claimFor>;
  snapshot: Snapshot;
  lease: Lease;
  run: Run;
  guard: LeaseGuard;
  writeExpiresAt: string;
}

async function setupHome(
  env: TestEnv,
  options: { history?: Snapshot["history"]; text?: string } = {},
): Promise<HomeSetup> {
  const runId = unique("run-home");
  const text = options.text ?? "帮我设计一张水彩风格的海边日落海报";
  const send = await env.store.sessions.sendFirst({
    ownerUserId: "alice",
    idempotencyKey: unique("key"),
    fingerprint: unique("fp"),
    text,
    scopeType: "home",
    scopeId: "self",
    definitionId: "platform.agent",
    definitionVersion: 1,
  });
  await env.store.delegations.saveSessionDelegation({
    sessionId: send.sessionId,
    ownerUserId: "alice",
    delegation: "deleg-home-title",
    expiresAt: new Date(env.clock.value.getTime() + 86_400_000),
  });
  await env.store.sessions.claimQueuedMessage("alice", send.sessionId, send.messageId, send.revision);
  const snapshot = makeSnapshot(runId, send.sessionId, "alice", text, {
    scope: { type: "home", id: "self" },
    ...(options.history !== undefined ? { history: options.history } : {}),
  });
  await env.store.runs.startRunForMessage({
    runId,
    ownerUserId: "alice",
    sessionId: send.sessionId,
    messageId: send.messageId,
    snapshotJson: JSON.stringify(snapshot),
  });
  const expiresAt = new Date(env.clock.value.getTime() + 120_000).toISOString();
  const claim = claimFor({
    runId,
    taskId: `task-${runId}`,
    leaseId: `task-${runId}`,
    fence: 7,
    expiresAt,
    scope: { type: "home", id: "self" },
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
    sessionId: send.sessionId,
    claim,
    snapshot,
    lease: { run_id: runId, lease_id: claim.lease_id, fence: claim.fence },
    run,
    guard,
    writeExpiresAt: registration.writeExpiresAt,
  };
}

function bridgeFor(
  env: TestEnv,
  setup: HomeSetup,
  platform: ReturnType<typeof createFakePlatform>["platform"],
  snapshotOverride?: Snapshot,
) {
  return createRuntimeBridge({
    store: env.store,
    platform,
    run: setup.run,
    claim: setup.claim,
    guard: setup.guard,
    workerId: "worker-a",
    writeExpiresAt: setup.writeExpiresAt,
    now: () => env.clock.value.getTime(),
    ...(snapshotOverride !== undefined ? { snapshotProvider: async () => snapshotOverride } : {}),
  });
}

test("Home first answer keeps a stable title instruction and strips only the metadata", async () => {
  const env = await createTestEnv();
  try {
    const setup = await setupHome(env);
    const fake = createFakePlatform({
      async modelStep(input) {
        return modelStepOk(input.stepId, "<session_title>水彩日落海报</session_title>\n建议使用暖色。");
      },
    });
    const bridge = bridgeFor(env, setup, fake.platform);
    await bridge.snapshot(setup.lease);
    const first = await bridge.modelStep(setup.lease, "ms_first", 0, {
      messages: [{ role: "user", content: setup.snapshot.input.text }],
    });
    assert.match(fake.calls.modelStep[0]!.request.system!, /<session_title>/);
    assert.equal(first.message.text, "建议使用暖色。");
    assert.equal(shouldTitleSession(setup.snapshot), true);
    assert.equal(isHomeSession(setup.snapshot), true);

    await bridge.terminal(setup.lease, { status: "succeeded", final_text: first.message.text });
    assert.equal((await env.store.sessions.getSession("alice", setup.sessionId)).title, "水彩日落海报");
  } finally {
    await env.close();
  }
});

test("a later Home round keeps the same instruction (stable prefix) but cannot rewrite the title", async () => {
  const env = await createTestEnv();
  try {
    const setup = await setupHome(env, {
      history: [{ role: "user", content: "之前的问题" }, { role: "assistant", content: "之前的回答" }],
    });
    const fake = createFakePlatform({
      async modelStep(input) {
        return modelStepOk(input.stepId, "<session_title>不应覆盖</session_title>\n第二轮回答。");
      },
    });
    const bridge = bridgeFor(env, setup, fake.platform);
    await bridge.snapshot(setup.lease);
    const later = await bridge.modelStep(setup.lease, "ms_later", 0, {
      messages: [{ role: "user", content: setup.snapshot.input.text }],
    });
    assert.equal(shouldTitleSession(setup.snapshot), false, "only the first formal answer may write a title");
    // The system text is still the stable Home prompt, not a shortened prompt.
    assert.match(fake.calls.modelStep[0]!.request.system!, /<session_title>/);
    assert.ok(fake.calls.modelStep[0]!.request.system!.includes("When giving the final answer"));
    // Model output still honors the retained instruction: strip the metadata,
    // but never write it because this run is not the first Home answer.
    assert.equal(later.message.text, "第二轮回答。");
    const before = (await env.store.sessions.getSession("alice", setup.sessionId)).title;
    await bridge.terminal(setup.lease, { status: "succeeded", final_text: later.message.text });
    assert.equal((await env.store.sessions.getSession("alice", setup.sessionId)).title, before);
  } finally {
    await env.close();
  }
});

test("a compaction model turn never receives or parses the Home title instruction", async () => {
  const env = await createTestEnv();
  try {
    const setup = await setupHome(env);
    const fake = createFakePlatform({
      async modelStep(input) {
        return modelStepOk(input.stepId, "<session_title>内部摘要不得解析</session_title>\n摘要正文");
      },
    });
    const bridge = bridgeFor(env, setup, fake.platform);
    await bridge.snapshot(setup.lease);
    const summary = await bridge.modelStep(
      setup.lease,
      "ms_compact",
      0,
      { messages: [{ role: "user", content: "summarize the conversation" }], tools: [] },
      undefined,
      "compaction",
    );
    assert.doesNotMatch(fake.calls.modelStep[0]!.request.system ?? "", /<session_title>/);
    assert.equal(summary.message.text, "<session_title>内部摘要不得解析</session_title>\n摘要正文");

    // The following normal Home call gets the instruction/parser again.
    const normal = await bridge.modelStep(setup.lease, "ms_answer", 1, {
      messages: [{ role: "user", content: setup.snapshot.input.text }],
    });
    assert.match(fake.calls.modelStep[1]!.request.system!, /<session_title>/);
    assert.equal(normal.message.text, "摘要正文");
    await bridge.terminal(setup.lease, { status: "succeeded", final_text: "摘要正文" });
    assert.equal((await env.store.sessions.getSession("alice", setup.sessionId)).title, "内部摘要不得解析");
  } finally {
    await env.close();
  }
});

test("non-Home scopes never ask for a title", async () => {
  const env = await createTestEnv();
  try {
    const setup = await setupHome(env);
    // Flip only the snapshot-provider scope; the model-step branch keys off it.
    const nonHome: Snapshot = { ...setup.snapshot, scope: { type: "asset", id: "asset-1" } };
    const fake = createFakePlatform({
      async modelStep(input) {
        return modelStepOk(input.stepId, "普通回答");
      },
    });
    const bridge = bridgeFor(env, setup, fake.platform, nonHome);
    await bridge.snapshot(setup.lease);
    await bridge.modelStep(setup.lease, "ms_plain", 0, { messages: [{ role: "user", content: "hi" }] });
    assert.doesNotMatch(fake.calls.modelStep[0]!.request.system ?? "", /<session_title>/);
    assert.equal(shouldTitleSession(nonHome), false);
  } finally {
    await env.close();
  }
});
