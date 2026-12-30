import { test } from "node:test";
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { readFileSync } from "node:fs";
import { BridgeError } from "../src/bridge.js";
import { sha256Hex } from "../src/canonical-json.js";
import { PlatformError, type PlatformClaim } from "../src/platform/index.js";
import {
  approvalIdFor,
  argsDigest,
  canonicalJson,
  createRuntimeBridge,
  operationKeyFor,
} from "../src/scheduler/index.js";
import type { Lease, ToolCall, ToolSpec } from "../src/frames.js";
import type { LeaseGuard, Run } from "../src/store/index.js";
import {
  claimFor,
  createFakePlatform,
  createTestEnv,
  makeSnapshot,
  seedQueuedMessage,
  TEXT_TOOL,
  toolOk,
  unique,
  type TestEnv,
} from "./scheduler-helpers.js";

const WRITE_TOOL: ToolSpec = {
  name: "critique.review.cancel",
  version: 1,
  description: "Cancel a review",
  input_schema: { type: "object", properties: { review_id: { type: "string" } } },
  output_schema: null,
  write: true,
  approval: "always",
};

const POLICY_TOOL: ToolSpec = {
  name: "drama.episode.publish",
  version: 2,
  description: "Publish an episode",
  input_schema: { type: "object", properties: {} },
  output_schema: null,
  write: true,
  approval: "by_policy",
};

const SKILL_READ_TOOL: ToolSpec = {
  name: "skill.file.read",
  version: 1,
  description: "Read one file of a pinned skill version",
  input_schema: {
    type: "object",
    properties: { skill_id: { type: "string" }, path: { type: "string" } },
    required: ["skill_id", "path"],
  },
  output_schema: null,
  write: false,
  approval: "none",
};

const SKILL_LIST_TOOL: ToolSpec = {
  name: "skill.file.list",
  version: 1,
  description: "List readable files of a pinned skill version",
  input_schema: {
    type: "object",
    properties: { skill_id: { type: "string" }, prefix: { type: "string" } },
    required: ["skill_id"],
  },
  output_schema: null,
  write: false,
  approval: "none",
};

interface ToolSetup {
  runId: string;
  sessionId: string;
  lease: Lease;
  claim: PlatformClaim;
  guard: LeaseGuard;
  run: Run;
}

async function setupToolRun(
  env: TestEnv,
  tools: ToolSpec[] = [TEXT_TOOL, WRITE_TOOL],
  options: { delegation?: string; skillIdsJson?: string; skillVersionsJson?: string } = {},
): Promise<ToolSetup> {
  const runId = unique("run");
  const seeded = await seedQueuedMessage(env, "alice", "use a tool", {
    delegation: options.delegation ?? "deleg-tools-1",
    ...(options.skillIdsJson !== undefined ? { skillIdsJson: options.skillIdsJson } : {}),
    ...(options.skillVersionsJson !== undefined ? { skillVersionsJson: options.skillVersionsJson } : {}),
  });
  await env.store.sessions.claimQueuedMessage("alice", seeded.sessionId, seeded.messageId, seeded.revision);
  const snapshot = makeSnapshot(runId, seeded.sessionId, "alice", "use a tool", { tools });
  await env.store.runs.startRunForMessage({
    runId,
    ownerUserId: "alice",
    sessionId: seeded.sessionId,
    messageId: seeded.messageId,
    snapshotJson: JSON.stringify(snapshot),
  });
  const expiresAt = new Date(env.clock.value.getTime() + 120_000).toISOString();
  const claim = claimFor({ runId, ownerUserId: "alice", taskId: `task-${runId}`, leaseId: `task-${runId}`, fence: 7, expiresAt });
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
    lease: { run_id: runId, lease_id: claim.lease_id, fence: claim.fence },
    claim,
    guard,
    run,
  };
}

function bridgeFor(
  env: TestEnv,
  setup: ToolSetup,
  platform: ReturnType<typeof createFakePlatform>["platform"],
  options: {
    approvalTtlMs?: number;
    maxReadCallsPerRun?: number;
    skillVersions?: Readonly<Record<string, string>>;
    onSessionChanged?: () => void;
  } = {},
): { bridge: ReturnType<typeof createRuntimeBridge>; stops: unknown[]; runId: string } {
  const stops: unknown[] = [];
  const bridge = createRuntimeBridge({
    store: env.store,
    platform,
    run: setup.run,
    claim: setup.claim,
    guard: setup.guard,
    workerId: "worker-a",
    writeExpiresAt: setup.run.control.writeExpiresAt ?? new Date(env.clock.value.getTime() + 115_000).toISOString(),
    now: () => env.clock.value.getTime(),
    ...(options.approvalTtlMs !== undefined ? { approvalTtlMs: options.approvalTtlMs } : {}),
    ...(options.maxReadCallsPerRun !== undefined ? { maxReadCallsPerRun: options.maxReadCallsPerRun } : {}),
    ...(options.skillVersions !== undefined ? { skillVersions: options.skillVersions } : {}),
    ...(options.onSessionChanged ? { onSessionChanged: options.onSessionChanged } : {}),
    onStop: (reason: unknown) => stops.push(reason),
  });
  return { bridge, stops, runId: setup.runId };
}

async function decide(
  env: TestEnv,
  runId: string,
  approvalId: string,
  decision: "approve" | "deny",
  credential = "go-approval-cred-1",
): Promise<void> {
  const guard = await env.store.leases.currentGuard("alice", runId);
  assert.ok(guard, "a live guard is required to decide an approval");
  const view = await env.store.approvals.getApprovalView("alice", approvalId);
  await env.store.approvals.decideApproval({
    ownerUserId: "alice",
    approvalId,
    decision,
    idempotencyKey: unique("decide"),
    ...(decision === "approve" ? { credential, credentialExpiresAt: view.expiresAt } : {}),
    guard,
  });
}

async function expectError(promise: Promise<unknown>, code: string): Promise<BridgeError> {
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

async function receiptOrNull(env: TestEnv, key: string) {
  try {
    return await env.store.receipts.getReceipt("alice", key);
  } catch {
    return null;
  }
}

test("server preview is frozen before approval without executing the write", async () => {
  const env = await createTestEnv();
  try {
    const fake = createFakePlatform();
    const setup = await setupToolRun(env, [WRITE_TOOL]);
    const summary = JSON.stringify({ amount_microcredits: 125, prompt: "sky" });
    fake.platform.toolsPreview = async (input) => {
      assert.equal(input.runId, setup.runId);
      assert.equal(input.operationId, "tb_preview:0");
      assert.deepEqual(input.args, { review_id: "x" });
      return { callDigest: "e".repeat(64), summary };
    };
    const { bridge } = bridgeFor(env, setup, fake.platform);
    await bridge.snapshot(setup.lease);
    const batch = await bridge.toolBatch(setup.lease, "tb_preview", "ms_step", [
      { call_id: "p1", name: WRITE_TOOL.name, args: { review_id: "x" } },
    ]);
    const decision = batch.decisions[0]!;
    assert.equal(decision.status, "pending_approval");
    const view = await env.store.approvals.getApprovalView("alice", decision.approval_id!);
    assert.equal(view.summary, summary);
    assert.equal(view.callDigest, "e".repeat(64));
    assert.equal(fake.calls.toolsInvoke.length, 0);
  } finally {
    await env.close();
  }
});

test("canonical JSON and args digest are deterministic and key-sorted", () => {
  const args = { b: 1, a: { d: [2, { z: 1, y: 2 }], c: "x" } };
  const canonical = '{"a":{"c":"x","d":[2,{"y":2,"z":1}]},"b":1}';
  assert.equal(canonicalJson(args), canonical);
  assert.equal(canonicalJson({ a: 1, b: 1 }), canonicalJson({ b: 1, a: 1 }));
  assert.equal(argsDigest(args), createHash("sha256").update(canonical).digest("hex"));
  assert.match(approvalIdFor("run-1", "tb_1", 0, "c1"), /^apr_[0-9a-f]{32}$/);
  assert.match(operationKeyFor("run-1", "tb_1:0"), /^op_[0-9a-f]{32}$/);
  assert.notEqual(operationKeyFor("run-1", "tb_1:0"), operationKeyFor("run-1", "tb_1:1"));
});

test("shared contract args digest vectors: canonical JSON matches Go HTML/line-separator escaping", () => {
  const doc = JSON.parse(
    readFileSync(new URL("../../../contracts/agentworker/v1/cases.json", import.meta.url), "utf8"),
  ) as {
    args_digest_vectors: Array<{ name: string; args: Record<string, unknown>; canonical: string; sha256: string }>;
  };
  assert.ok(doc.args_digest_vectors.length > 0);
  for (const vector of doc.args_digest_vectors) {
    assert.equal(canonicalJson(vector.args), vector.canonical, `${vector.name}: canonical JSON`);
    assert.equal(argsDigest(vector.args), vector.sha256, `${vector.name}: sha256`);
  }
});

test("read-only tool: classify execute, intent receipt before invoke, complete, replay without dispatch", async () => {
  const env = await createTestEnv();
  try {
    const fake = createFakePlatform({
      async toolsInvoke() {
        return toolOk("report body");
      },
    });
    const setup = await setupToolRun(env, [TEXT_TOOL]);
    const { bridge } = bridgeFor(env, setup, fake.platform);
    await bridge.snapshot(setup.lease);
    const calls: ToolCall[] = [{ call_id: "c1", name: TEXT_TOOL.name, args: { id: "x" } }];
    const batch = await bridge.toolBatch(setup.lease, "tb_1", "ms_step", calls);
    assert.deepEqual(batch, {
      type: "tool-batch.result",
      protocol: "agentprotocol/v1",
      batch_id: "tb_1",
      decisions: [{ call_id: "c1", status: "execute" }],
      next_index: 1,
    });
    const advance = await bridge.toolAdvance(setup.lease, "tb_1", 0);
    assert.deepEqual(advance, {
      type: "tool-advance.result",
      protocol: "agentprotocol/v1",
      batch_id: "tb_1",
      status: "complete",
      results: [
        {
          call_id: "c1",
          status: "ok",
          content: [{ kind: "text", text: "report body" }],
          cost: [{ unit: "none", amount: 0, ledger: "" }],
        },
      ],
      next_index: 1,
    });
    assert.equal(fake.calls.toolsInvoke.length, 1);
    const invoke = fake.calls.toolsInvoke[0]!;
    const idemKey = operationKeyFor(setup.runId, "tb_1:0");
    assert.deepEqual(invoke, {
      ownerUserId: "alice",
      runId: setup.runId,
      operationId: "tb_1:0",
      idemKey,
      control: { worker_id: "worker-a", lease_id: setup.claim.lease_id, fence: 7 },
      toolName: TEXT_TOOL.name,
      toolVersion: 1,
      args: { id: "x" },
      scope: { type: "asset", id: "asset-1" },
      delegation: "deleg-tools-1",
    });
    assert.equal("approval" in invoke, false, "read-only tools send no approval credential");
    const receipt = await env.store.receipts.getReceipt("alice", idemKey);
    assert.equal(receipt.status, "succeeded");
    assert.equal(receipt.callId, "c1");
    assert.equal(receipt.toolName, TEXT_TOOL.name);
    assert.equal(receipt.toolVersion, 1);
    assert.equal(receipt.operationKey, idemKey);
    assert.ok(receipt.requestDigest.length > 0);
    assert.deepEqual(JSON.parse(receipt.resultJson), advance.results[0]);
    assert.equal(fake.calls.toolsResult.length, 0, "successful invokes never need reconciliation");
    const storedBatch = await env.store.runs.getToolBatch("alice", setup.runId, "tb_1");
    assert.ok(storedBatch);
    assert.equal((JSON.parse(storedBatch) as { batch_id: string }).batch_id, "tb_1");
    let run = await env.store.runs.getRun("alice", setup.runId);
    assert.equal(run.latestSeq, 1, "one internal tool_batch event; the tool runtime writes no worker events");

    // Same bridge replay: settled receipt replays, no second invoke.
    const replay = await bridge.toolAdvance(setup.lease, "tb_1", 0);
    assert.deepEqual(replay, advance);
    assert.equal(fake.calls.toolsInvoke.length, 1);

    // Restarted worker (new bridge instance): persisted batch + settled receipt
    // replay without dispatching the side effect again.
    const restarted = bridgeFor(env, setup, fake.platform).bridge;
    await restarted.snapshot(setup.lease);
    const batchAgain = await restarted.toolBatch(setup.lease, "tb_1", "ms_step", calls);
    assert.deepEqual(batchAgain, batch);
    const replay2 = await restarted.toolAdvance(setup.lease, "tb_1", 0);
    assert.deepEqual(replay2, advance);
    assert.equal(fake.calls.toolsInvoke.length, 1, "restart never re-invokes a settled operation");
    run = await env.store.runs.getRun("alice", setup.runId);
    assert.equal(run.latestSeq, 1, "replaying toolBatch did not append another event");
  } finally {
    await env.close();
  }
});

test("write tool: batch creates a bound pending approval; advance pauses; approval consumes credential and invokes once", async () => {
  const env = await createTestEnv();
  try {
    const fake = createFakePlatform({
      async toolsInvoke() {
        return toolOk("review canceled");
      },
    });
    const setup = await setupToolRun(env, [WRITE_TOOL]);
    const { bridge } = bridgeFor(env, setup, fake.platform);
    await bridge.snapshot(setup.lease);
    const calls: ToolCall[] = [{ call_id: "w1", name: WRITE_TOOL.name, args: { review_id: "rv-1" } }];
    const batch = await bridge.toolBatch(setup.lease, "tb_w", "ms_w", calls);
    const approvalId = approvalIdFor(setup.runId, "tb_w", 0, "w1");
    assert.deepEqual(batch, {
      type: "tool-batch.result",
      protocol: "agentprotocol/v1",
      batch_id: "tb_w",
      decisions: [{ call_id: "w1", status: "pending_approval", approval_id: approvalId }],
      next_index: 0,
    });
    const approvals = await env.store.approvals.listRunApprovals("alice", setup.runId);
    assert.equal(approvals.length, 1);
    const view = approvals[0]!;
    assert.equal(view.id, approvalId);
    assert.equal(view.operationId, "tb_w:0");
    assert.equal(view.runId, setup.runId);
    assert.equal(view.status, "pending");
    assert.equal(view.toolName, WRITE_TOOL.name);
    assert.equal(view.toolVersion, 1);
    assert.equal(view.targetKind, "asset");
    assert.equal(view.targetId, "asset-1");
    assert.equal(view.definitionId, "platform.agent");
    assert.equal(view.definitionVersion, 1);
    assert.equal(view.callDigest, argsDigest({ review_id: "rv-1" }));
    assert.equal(Date.parse(view.expiresAt), env.clock.value.getTime() + 1_800_000, "default approval TTL is 30 minutes");
    assert.equal(view.hasCredential, false);

    const paused = await bridge.toolAdvance(setup.lease, "tb_w", 0);
    assert.deepEqual(paused, {
      type: "tool-advance.result",
      protocol: "agentprotocol/v1",
      batch_id: "tb_w",
      status: "pending_approval",
      results: [{ call_id: "w1", status: "pending_approval" }],
      next_index: 0,
      approval: { approval_id: approvalId, status: "pending" },
    });
    assert.equal(fake.calls.toolsInvoke.length, 0, "pending approval never invokes Go");
    assert.equal(fake.calls.toolsResult.length, 0);

    await decide(env, setup.runId, approvalId, "approve", "go-approval-cred-secret-1");
    const executed = await bridge.toolAdvance(setup.lease, "tb_w", 0);
    assert.equal(executed.status, "complete");
    assert.equal(executed.next_index, 1);
    assert.equal(executed.results.length, 1);
    assert.equal(executed.results[0]?.call_id, "w1");
    assert.equal(executed.results[0]?.status, "ok");
    assert.ok(!JSON.stringify(executed).includes("go-approval-cred-secret-1"), "approval credential never appears in results");
    assert.equal(fake.calls.toolsInvoke.length, 1);
    const invoke = fake.calls.toolsInvoke[0]!;
    assert.deepEqual(invoke.approval, { credential: "go-approval-cred-secret-1" });
    assert.equal(invoke.operationId, "tb_w:0");
    assert.equal(invoke.toolName, WRITE_TOOL.name);
    assert.equal(invoke.toolVersion, 1);
    assert.deepEqual(invoke.args, { review_id: "rv-1" });
    assert.deepEqual(invoke.scope, { type: "asset", id: "asset-1" });
    assert.deepEqual(invoke.control, { worker_id: "worker-a", lease_id: setup.claim.lease_id, fence: 7 });
    assert.equal(invoke.delegation, "deleg-tools-1");
    const consumedView = await env.store.approvals.getApprovalView("alice", approvalId);
    assert.equal(consumedView.status, "approved");
    assert.ok(consumedView.consumedAt !== null, "approval was consumed for the bound operation");
    assert.equal(consumedView.hasCredential, true);
    const receipt = await env.store.receipts.getReceipt("alice", operationKeyFor(setup.runId, "tb_w:0"));
    assert.equal(receipt.status, "succeeded");
    assert.ok(!receipt.resultJson.includes("go-approval-cred-secret-1"));
    assert.ok(!receipt.intentJson.includes("go-approval-cred-secret-1"));

    // Replay from a fresh bridge: the settled receipt wins; no second invoke/consume.
    const restarted = bridgeFor(env, setup, fake.platform).bridge;
    await restarted.snapshot(setup.lease);
    const replay = await restarted.toolAdvance(setup.lease, "tb_w", 0);
    assert.deepEqual(replay, executed);
    assert.equal(fake.calls.toolsInvoke.length, 1);
  } finally {
    await env.close();
  }
});

test("a denied approval produces a denied result and never invokes the write tool", async () => {
  const env = await createTestEnv();
  try {
    const fake = createFakePlatform();
    const setup = await setupToolRun(env, [WRITE_TOOL]);
    const { bridge } = bridgeFor(env, setup, fake.platform);
    await bridge.snapshot(setup.lease);
    const calls: ToolCall[] = [{ call_id: "w1", name: WRITE_TOOL.name, args: { review_id: "rv-2" } }];
    await bridge.toolBatch(setup.lease, "tb_deny", "ms_deny", calls);
    const approvalId = approvalIdFor(setup.runId, "tb_deny", 0, "w1");
    const pending = await bridge.toolAdvance(setup.lease, "tb_deny", 0);
    assert.equal(pending.status, "pending_approval");
    await decide(env, setup.runId, approvalId, "deny");
    const denied = await bridge.toolAdvance(setup.lease, "tb_deny", 0);
    assert.deepEqual(denied, {
      type: "tool-advance.result",
      protocol: "agentprotocol/v1",
      batch_id: "tb_deny",
      status: "denied",
      results: [{ call_id: "w1", status: "denied", error: { class: "denied", message: "approval was denied" } }],
      next_index: 1,
    });
    assert.equal(fake.calls.toolsInvoke.length, 0, "denied approval never calls Go tools/invoke");
    assert.equal(fake.calls.toolsResult.length, 0);
    assert.equal(await receiptOrNull(env, operationKeyFor(setup.runId, "tb_deny:0")), null, "denied approval creates no side-effect receipt");
    const view = await env.store.approvals.getApprovalView("alice", approvalId);
    assert.equal(view.status, "denied");
    assert.equal(view.hasCredential, false, "deny clears any credential");
  } finally {
    await env.close();
  }
});

test("approval expiry: a pending approval past its TTL never invokes and yields a denied result", async () => {
  const env = await createTestEnv();
  try {
    const fake = createFakePlatform();
    const setup = await setupToolRun(env, [WRITE_TOOL]);
    const { bridge } = bridgeFor(env, setup, fake.platform, { approvalTtlMs: 60_000 });
    await bridge.snapshot(setup.lease);
    await bridge.toolBatch(setup.lease, "tb_exp", "ms_exp", [{ call_id: "w1", name: WRITE_TOOL.name, args: {} }]);
    const approvalId = approvalIdFor(setup.runId, "tb_exp", 0, "w1");
    const view = await env.store.approvals.getApprovalView("alice", approvalId);
    assert.equal(Date.parse(view.expiresAt), env.clock.value.getTime() + 60_000);
    env.clock.advance(61_000);
    const expired = await bridge.toolAdvance(setup.lease, "tb_exp", 0);
    assert.equal(expired.status, "denied");
    assert.equal(expired.next_index, 1);
    assert.equal(expired.results[0]?.status, "denied");
    assert.match(expired.results[0]?.error?.message ?? "", /expired/);
    assert.equal(fake.calls.toolsInvoke.length, 0);
  } finally {
    await env.close();
  }
});

test("unknown outcome: partial + retained intent; tools/result intent keeps waiting without re-dispatch", async () => {
  const env = await createTestEnv();
  try {
    const fake = createFakePlatform({
      async toolsInvoke() {
        throw new PlatformError("unavailable", "connection reset after request", { retryable: true, httpStatus: 0 });
      },
      async toolsResult() {
        return { found: true, status: "intent" as const };
      },
    });
    const setup = await setupToolRun(env, [TEXT_TOOL]);
    const { bridge } = bridgeFor(env, setup, fake.platform);
    await bridge.snapshot(setup.lease);
    const calls: ToolCall[] = [{ call_id: "c1", name: TEXT_TOOL.name, args: { id: "x" } }];
    await bridge.toolBatch(setup.lease, "tb_unknown", "ms_unknown", calls);
    const invokeKey = operationKeyFor(setup.runId, "tb_unknown:0");

    const partial = await bridge.toolAdvance(setup.lease, "tb_unknown", 0);
    assert.deepEqual(partial, {
      type: "tool-advance.result",
      protocol: "agentprotocol/v1",
      batch_id: "tb_unknown",
      status: "partial",
      results: [
        {
          call_id: "c1",
          status: "error",
          error: {
            class: "unavailable",
            message: "tool outcome is not yet known; reconcile through tools/result before retrying",
          },
        },
      ],
      next_index: 0,
    });
    let receipt = await env.store.receipts.getReceipt("alice", invokeKey);
    assert.equal(receipt.status, "intent", "unknown outcome keeps the intent receipt as evidence");
    assert.equal(fake.calls.toolsInvoke.length, 1);
    assert.equal(fake.calls.toolsResult.length, 1, "invoke was followed by exactly one reconciliation lookup");

    const stillUnknown = await bridge.toolAdvance(setup.lease, "tb_unknown", 0);
    assert.equal(stillUnknown.status, "partial");
    assert.match(stillUnknown.results[0]?.error?.message ?? "", /not yet known/);
    assert.equal(fake.calls.toolsInvoke.length, 1, "intent outcome is never blindly re-dispatched");
    assert.equal(fake.calls.toolsResult.length, 2);
    receipt = await env.store.receipts.getReceipt("alice", invokeKey);
    assert.equal(receipt.status, "intent");
  } finally {
    await env.close();
  }
});

test("unknown outcome with tools/result found=false re-dispatches once with the same operation id + idem key", async () => {
  const env = await createTestEnv();
  try {
    let invokes = 0;
    const platform = createFakePlatform({
      async toolsInvoke() {
        invokes += 1;
        if (invokes === 1) {
          throw new PlatformError("unavailable", "connection reset", { retryable: true, httpStatus: 0 });
        }
        return toolOk("second invoke result");
      },
      async toolsResult() {
        return { found: false };
      },
    });
    const setup = await setupToolRun(env, [TEXT_TOOL]);
    const { bridge } = bridgeFor(env, setup, platform.platform);
    await bridge.snapshot(setup.lease);
    await bridge.toolBatch(setup.lease, "tb_retry", "ms_retry", [{ call_id: "c1", name: TEXT_TOOL.name, args: { id: "x" } }]);
    const key = operationKeyFor(setup.runId, "tb_retry:0");

    // First pass: invoke lost; tools/result says no journal entry yet -> partial unknown,
    // and no second invoke happens in the same advance.
    const first = await bridge.toolAdvance(setup.lease, "tb_retry", 0);
    assert.equal(first.status, "partial");
    assert.match(first.results[0]?.error?.message ?? "", /unknown/);
    assert.equal(platform.calls.toolsInvoke.length, 1);
    assert.equal(platform.calls.toolsResult.length, 1);
    assert.equal((await env.store.receipts.getReceipt("alice", key)).status, "intent");

    // Second pass: the existing intent is reconciled; found=false now permits the
    // first real invocation under the same stable operation id + idem key.
    const second = await bridge.toolAdvance(setup.lease, "tb_retry", 0);
    assert.equal(second.status, "complete");
    assert.equal(second.next_index, 1);
    assert.equal(second.results[0]?.status, "ok");
    assert.equal(second.results[0]?.content?.[0]?.text, "second invoke result");
    assert.equal(platform.calls.toolsInvoke.length, 2);
    const [firstInvoke, secondInvoke] = platform.calls.toolsInvoke;
    assert.equal(firstInvoke?.operationId, "tb_retry:0");
    assert.equal(secondInvoke?.operationId, "tb_retry:0");
    assert.equal(firstInvoke?.idemKey, key);
    assert.equal(secondInvoke?.idemKey, key);
    assert.equal(firstInvoke?.idemKey, secondInvoke?.idemKey, "retry reuses the stable idem key");
    assert.equal((await env.store.receipts.getReceipt("alice", key)).status, "succeeded");
  } finally {
    await env.close();
  }
});

test("unknown outcome with tools/result succeeded reconciles the receipt without another invoke", async () => {
  const env = await createTestEnv();
  try {
    let lookups = 0;
    const platform = createFakePlatform({
      async toolsInvoke() {
        throw new PlatformError("timeout", "response timed out", { retryable: true, httpStatus: 0 });
      },
      async toolsResult() {
        lookups += 1;
        if (lookups === 1) return { found: true, status: "intent" as const };
        return { found: true, status: "succeeded" as const, result: toolOk("reconciled body") };
      },
    });
    const setup = await setupToolRun(env, [TEXT_TOOL]);
    const { bridge } = bridgeFor(env, setup, platform.platform);
    await bridge.snapshot(setup.lease);
    await bridge.toolBatch(setup.lease, "tb_rec", "ms_rec", [{ call_id: "c1", name: TEXT_TOOL.name, args: { id: "x" } }]);
    const key = operationKeyFor(setup.runId, "tb_rec:0");
    const first = await bridge.toolAdvance(setup.lease, "tb_rec", 0);
    assert.equal(first.status, "partial");
    assert.equal(platform.calls.toolsInvoke.length, 1);
    assert.equal((await env.store.receipts.getReceipt("alice", key)).status, "intent");

    const second = await bridge.toolAdvance(setup.lease, "tb_rec", 0);
    assert.equal(second.status, "complete");
    assert.equal(second.results[0]?.status, "ok");
    assert.equal(second.results[0]?.content?.[0]?.text, "reconciled body");
    assert.equal(platform.calls.toolsInvoke.length, 1, "reconciliation never invokes again");
    assert.equal(platform.calls.toolsResult.length, 2);
    const receipt = await env.store.receipts.getReceipt("alice", key);
    assert.equal(receipt.status, "succeeded");
    assert.ok(receipt.resultJson.includes("reconciled body"));
  } finally {
    await env.close();
  }
});

test("approved write with a lost invoke response: found=false re-invokes the same key with the consumed credential", async () => {
  const env = await createTestEnv();
  try {
    let invokes = 0;
    const platform = createFakePlatform({
      async toolsInvoke(input) {
        invokes += 1;
        if (invokes === 1) {
          throw new PlatformError("timeout", "response lost", { retryable: true, httpStatus: 0 });
        }
        return toolOk(`canceled ${String(input.args["review_id"])}`);
      },
      async toolsResult() {
        return { found: false };
      },
    });
    const setup = await setupToolRun(env, [WRITE_TOOL]);
    const { bridge } = bridgeFor(env, setup, platform.platform);
    await bridge.snapshot(setup.lease);
    await bridge.toolBatch(setup.lease, "tb_aw", "ms_aw", [{ call_id: "w1", name: WRITE_TOOL.name, args: { review_id: "rv-9" } }]);
    const approvalId = approvalIdFor(setup.runId, "tb_aw", 0, "w1");
    assert.equal((await bridge.toolAdvance(setup.lease, "tb_aw", 0)).status, "pending_approval");
    await decide(env, setup.runId, approvalId, "approve", "go-approval-cred-retry");

    const first = await bridge.toolAdvance(setup.lease, "tb_aw", 0);
    assert.equal(first.status, "partial");
    assert.equal(platform.calls.toolsInvoke.length, 1);
    assert.equal(platform.calls.toolsInvoke[0]?.approval?.credential, "go-approval-cred-retry");
    assert.equal(platform.calls.toolsResult.length, 1);
    const key = operationKeyFor(setup.runId, "tb_aw:0");
    assert.equal((await env.store.receipts.getReceipt("alice", key)).status, "intent");
    const approvalAfterFirst = await env.store.approvals.getApprovalView("alice", approvalId);
    assert.ok(approvalAfterFirst.consumedAt !== null, "credential was consumed before the first invoke");

    const second = await bridge.toolAdvance(setup.lease, "tb_aw", 0);
    assert.equal(second.status, "complete");
    assert.equal(second.results[0]?.status, "ok");
    assert.equal(second.results[0]?.content?.[0]?.text, "canceled rv-9");
    assert.equal(platform.calls.toolsInvoke.length, 2);
    assert.equal(platform.calls.toolsResult.length, 2);
    const [firstInvoke, secondInvoke] = platform.calls.toolsInvoke;
    assert.equal(firstInvoke?.operationId, "tb_aw:0");
    assert.equal(secondInvoke?.operationId, "tb_aw:0");
    assert.equal(firstInvoke?.idemKey, secondInvoke?.idemKey);
    assert.equal(secondInvoke?.approval?.credential, "go-approval-cred-retry", "the same approved credential is reused for the same operation");
    assert.equal((await env.store.receipts.getReceipt("alice", key)).status, "succeeded");
  } finally {
    await env.close();
  }
});

test("platform approval rejection is a definite non-execution: denied result, failed receipt, never re-dispatched", async () => {
  const env = await createTestEnv();
  try {
    const platform = createFakePlatform({
      async toolsInvoke() {
        throw new PlatformError("approval_invalid", "approval credential is invalid", { retryable: false, httpStatus: 403 });
      },
    });
    const setup = await setupToolRun(env, [WRITE_TOOL]);
    const { bridge } = bridgeFor(env, setup, platform.platform);
    await bridge.snapshot(setup.lease);
    await bridge.toolBatch(setup.lease, "tb_bad", "ms_bad", [{ call_id: "w1", name: WRITE_TOOL.name, args: {} }]);
    const approvalId = approvalIdFor(setup.runId, "tb_bad", 0, "w1");
    await bridge.toolAdvance(setup.lease, "tb_bad", 0);
    await decide(env, setup.runId, approvalId, "approve", "go-approval-cred-bad");
    const rejected = await bridge.toolAdvance(setup.lease, "tb_bad", 0);
    assert.deepEqual(rejected, {
      type: "tool-advance.result",
      protocol: "agentprotocol/v1",
      batch_id: "tb_bad",
      status: "denied",
      results: [
        { call_id: "w1", status: "denied", error: { class: "denied", message: "approval credential is invalid" } },
      ],
      next_index: 1,
    });
    assert.equal(platform.calls.toolsInvoke.length, 1);
    assert.equal(platform.calls.toolsResult.length, 0, "definite platform rejection needs no reconciliation");
    const key = operationKeyFor(setup.runId, "tb_bad:0");
    const receipt = await env.store.receipts.getReceipt("alice", key);
    assert.equal(receipt.status, "failed");
    assert.ok(receipt.resultJson.includes("approval credential is invalid"));

    const restarted = bridgeFor(env, setup, platform.platform).bridge;
    await restarted.snapshot(setup.lease);
    const replay = await restarted.toolAdvance(setup.lease, "tb_bad", 0);
    assert.deepEqual(replay, rejected);
    assert.equal(platform.calls.toolsInvoke.length, 1);
  } finally {
    await env.close();
  }
});

test("lease_lost from Go tools/invoke aborts local work and leaves the intent receipt as evidence", async () => {
  const env = await createTestEnv();
  try {
    const platform = createFakePlatform({
      async toolsInvoke() {
        throw new PlatformError("lease_lost", "control lease is no longer valid", { retryable: false, httpStatus: 409 });
      },
    });
    const setup = await setupToolRun(env, [TEXT_TOOL]);
    const { bridge, stops } = bridgeFor(env, setup, platform.platform);
    await bridge.snapshot(setup.lease);
    await bridge.toolBatch(setup.lease, "tb_lost", "ms_lost", [{ call_id: "c1", name: TEXT_TOOL.name, args: {} }]);
    const err = await expectError(bridge.toolAdvance(setup.lease, "tb_lost", 0), "lease_lost");
    assert.equal(err.retryable, false);
    assert.ok(stops.length >= 1, "local work is aborted via onStop");
    const receipt = await env.store.receipts.getReceipt("alice", operationKeyFor(setup.runId, "tb_lost:0"));
    assert.equal(receipt.status, "intent", "the intent is kept for reconciliation after the lease was lost");
    const run = await env.store.runs.getRun("alice", setup.runId);
    assert.equal(run.status, "running");
    assert.equal(run.latestSeq, 1, "no worker events written");
    assert.equal(platform.calls.toolsResult.length, 0);
  } finally {
    await env.close();
  }
});

test("unknown tools are denied at classification; ordered batches run writes then read-only calls in order", async () => {
  const env = await createTestEnv();
  try {
    const platform = createFakePlatform({
      async toolsInvoke(input) {
        return toolOk(`result:${input.toolName}`);
      },
    });
    const setup = await setupToolRun(env, [TEXT_TOOL, WRITE_TOOL]);
    const { bridge } = bridgeFor(env, setup, platform.platform);
    await bridge.snapshot(setup.lease);

    const unknownBatch = await bridge.toolBatch(setup.lease, "tb_unknown_tool", "ms_u", [
      { call_id: "x1", name: "not.a.tool", args: {} },
    ]);
    assert.deepEqual(unknownBatch.decisions, [
      { call_id: "x1", status: "denied", reason: "tool is not in the frozen profile" },
    ]);
    assert.equal(unknownBatch.next_index, 0);
    const unknownAdvance = await bridge.toolAdvance(setup.lease, "tb_unknown_tool", 0);
    assert.deepEqual(unknownAdvance, {
      type: "tool-advance.result",
      protocol: "agentprotocol/v1",
      batch_id: "tb_unknown_tool",
      status: "denied",
      results: [{ call_id: "x1", status: "denied", error: { class: "denied", message: "tool is not in the frozen profile" } }],
      next_index: 1,
    });
    assert.equal(platform.calls.toolsInvoke.length, 0);

    const calls: ToolCall[] = [
      { call_id: "w1", name: WRITE_TOOL.name, args: { review_id: "rv-7" } },
      { call_id: "r1", name: TEXT_TOOL.name, args: { id: "x" } },
    ];
    const batch = await bridge.toolBatch(setup.lease, "tb_order", "ms_o", calls);
    const approvalId = approvalIdFor(setup.runId, "tb_order", 0, "w1");
    assert.deepEqual(batch, {
      type: "tool-batch.result",
      protocol: "agentprotocol/v1",
      batch_id: "tb_order",
      decisions: [
        { call_id: "w1", status: "pending_approval", approval_id: approvalId },
        { call_id: "r1", status: "execute" },
      ],
      next_index: 0,
    });
    const paused = await bridge.toolAdvance(setup.lease, "tb_order", 0);
    assert.equal(paused.status, "pending_approval");
    assert.equal(paused.next_index, 0);
    assert.equal(platform.calls.toolsInvoke.length, 0, "the trailing read-only call waits behind the pending write");

    await decide(env, setup.runId, approvalId, "approve", "go-approval-cred-order");
    const completed = await bridge.toolAdvance(setup.lease, "tb_order", 0);
    assert.equal(completed.status, "complete");
    assert.equal(completed.next_index, 2);
    assert.equal(completed.results.length, 2);
    assert.equal(completed.results[0]?.call_id, "w1");
    assert.equal(completed.results[0]?.status, "ok");
    assert.equal(completed.results[1]?.call_id, "r1");
    assert.equal(completed.results[1]?.status, "ok");
    assert.equal(platform.calls.toolsInvoke.length, 2);
    assert.equal(platform.calls.toolsInvoke[0]?.toolName, WRITE_TOOL.name);
    assert.deepEqual(platform.calls.toolsInvoke[0]?.approval, { credential: "go-approval-cred-order" });
    assert.equal(platform.calls.toolsInvoke[1]?.toolName, TEXT_TOOL.name);
    assert.equal("approval" in (platform.calls.toolsInvoke[1] ?? {}), false);
    assert.equal((await env.store.receipts.getReceipt("alice", operationKeyFor(setup.runId, "tb_order:0"))).status, "succeeded");
    assert.equal((await env.store.receipts.getReceipt("alice", operationKeyFor(setup.runId, "tb_order:1"))).status, "succeeded");
  } finally {
    await env.close();
  }
});

test("by_policy tools also require an approval row; an expired delegation stops without invoking", async () => {
  const env = await createTestEnv();
  try {
    const platform = createFakePlatform({
      async toolsInvoke(input) {
        return toolOk(`published:${input.toolName}`);
      },
    });
    const setup = await setupToolRun(env, [POLICY_TOOL], { delegation: "deleg-policy-1" });
    const { bridge, stops } = bridgeFor(env, setup, platform.platform);
    await bridge.snapshot(setup.lease);
    const calls: ToolCall[] = [{ call_id: "p1", name: POLICY_TOOL.name, args: { episode: 3 } }];
    const batch = await bridge.toolBatch(setup.lease, "tb_policy", "ms_p", calls);
    const approvalId = approvalIdFor(setup.runId, "tb_policy", 0, "p1");
    assert.deepEqual(batch.decisions, [{ call_id: "p1", status: "pending_approval", approval_id: approvalId }]);
    assert.equal(batch.next_index, 0);
    const view = await env.store.approvals.getApprovalView("alice", approvalId);
    assert.equal(view.toolName, POLICY_TOOL.name);
    assert.equal(view.toolVersion, 2);
    assert.equal(view.targetKind, "asset");
    assert.equal(view.targetId, "asset-1");

    await decide(env, setup.runId, approvalId, "approve", "go-approval-cred-policy");
    // Shrink the stored delegation window directly; approval is approved but the
    // user-scoped execution call must fail closed.
    await env.store.delegations.saveSessionDelegation({
      sessionId: setup.sessionId,
      ownerUserId: "alice",
      delegation: "deleg-policy-1",
      expiresAt: new Date(env.clock.value.getTime() + 1_000),
    });
    env.clock.advance(2_000);
    const err = await expectError(bridge.toolAdvance(setup.lease, "tb_policy", 0), "forbidden");
    assert.equal(err.retryable, false);
    assert.ok(stops.length >= 1);
    assert.equal(platform.calls.toolsInvoke.length, 0, "expired delegation never invokes the tool");
    const run = await env.store.runs.getRun("alice", setup.runId);
    assert.equal(run.status, "running", "the run stays recoverable for a later claim");
  } finally {
    await env.close();
  }
});

test("skill.file.read: frozen version pin is sent as a top-level envelope, stays out of args, and pins receipt identity", async () => {
  const env = await createTestEnv();
  try {
    const fake = createFakePlatform({
      async toolsInvoke() {
        return toolOk("file body");
      },
    });
    const setup = await setupToolRun(env, [SKILL_READ_TOOL], {
      delegation: "deleg-skill-1",
      skillIdsJson: JSON.stringify(["skill-a"]),
      skillVersionsJson: JSON.stringify({ "skill-a": "ver-a-1" }),
    });
    const { bridge } = bridgeFor(env, setup, fake.platform);
    await bridge.snapshot(setup.lease);
    const calls: ToolCall[] = [
      { call_id: "r1", name: "skill.file.read", args: { skill_id: "skill-a", path: "references/a.md" } },
    ];
    await bridge.toolBatch(setup.lease, "tb_skill", "ms_skill", calls);
    const advance = await bridge.toolAdvance(setup.lease, "tb_skill", 0);
    assert.equal(advance.status, "complete");
    assert.equal(advance.results[0]?.status, "ok");
    assert.equal(advance.results[0]?.content?.[0]?.text, "file body");

    const invoke = fake.calls.toolsInvoke[0]!;
    assert.equal(invoke.toolName, "skill.file.read");
    assert.equal(invoke.skillVersionId, "ver-a-1");
    assert.deepEqual(invoke.args, { skill_id: "skill-a", path: "references/a.md" });
    assert.equal("skill_version_id" in invoke.args, false);
    assert.equal("skillVersionId" in invoke.args, false);

    const key = operationKeyFor(setup.runId, "tb_skill:0");
    const receipt = await env.store.receipts.getReceipt("alice", key);
    assert.equal(receipt.status, "succeeded");
    assert.equal(
      receipt.requestDigest,
      sha256Hex(
        canonicalJson({
          run_id: setup.runId,
          operation_id: "tb_skill:0",
          tool_name: "skill.file.read",
          tool_version: 1,
          args: calls[0]!.args,
          scope: { type: "asset", id: "asset-1" },
          skill_version_id: "ver-a-1",
        }),
      ),
    );
    assert.ok(receipt.intentJson.includes('"skill_version_id":"ver-a-1"'));
    const storedBatch = await env.store.runs.getToolBatch("alice", setup.runId, "tb_skill");
    assert.equal(storedBatch?.includes("skill_version_id"), false, "persisted batch args are never rewritten with the pin");
  } finally {
    await env.close();
  }
});

test("skill.file.read: missing frozen pin returns a deterministic tool error without dispatch, receipt, or budget charge", async () => {
  const env = await createTestEnv();
  try {
    const fake = createFakePlatform({
      async toolsInvoke() {
        throw new Error("must not dispatch without a pinned version");
      },
    });
    // Old/unpinned run: skill selected but no frozen skill_versions pin.
    const unpinned = await setupToolRun(env, [SKILL_READ_TOOL], {
      delegation: "deleg-skill-none",
      skillIdsJson: JSON.stringify(["skill-a"]),
      skillVersionsJson: "{}",
    });
    const { bridge } = bridgeFor(env, unpinned, fake.platform, { maxReadCallsPerRun: 1 });
    await bridge.snapshot(unpinned.lease);
    await bridge.toolBatch(unpinned.lease, "tb_unpinned", "ms_unpinned", [
      { call_id: "r1", name: "skill.file.read", args: { skill_id: "skill-a", path: "SKILL.md" } },
    ]);
    const advance = await bridge.toolAdvance(unpinned.lease, "tb_unpinned", 0);
    assert.equal(advance.status, "complete");
    assert.equal(advance.results[0]?.status, "error");
    assert.equal(advance.results[0]?.error?.class, "invalid");
    assert.match(advance.results[0]?.error?.message ?? "", /^skill version is not available for this run/);
    assert.equal(fake.calls.toolsInvoke.length, 0);
    assert.equal(await receiptOrNull(env, operationKeyFor(unpinned.runId, "tb_unpinned:0")), null);
    assert.equal((await env.store.runs.getRun("alice", unpinned.runId)).status, "running");

    // A pin exists for skill-a, but the model asks for a non-selected skill-b:
    // the frozen map is narrowed to selected skills, so this is also refused.
    const pinned = await setupToolRun(env, [SKILL_READ_TOOL], {
      delegation: "deleg-skill-other",
      skillIdsJson: JSON.stringify(["skill-a"]),
      skillVersionsJson: JSON.stringify({ "skill-a": "ver-a-1" }),
    });
    const second = bridgeFor(env, pinned, fake.platform, { maxReadCallsPerRun: 1 }).bridge;
    await second.snapshot(pinned.lease);
    await second.toolBatch(pinned.lease, "tb_other_skill", "ms_other", [
      { call_id: "r2", name: "skill.file.read", args: { skill_id: "skill-b", path: "SKILL.md" } },
    ]);
    const refused = await second.toolAdvance(pinned.lease, "tb_other_skill", 0);
    assert.equal(refused.results[0]?.status, "error");
    assert.match(refused.results[0]?.error?.message ?? "", /skill version is not available for this run/);
    assert.equal(fake.calls.toolsInvoke.length, 0);
    assert.equal(await receiptOrNull(env, operationKeyFor(pinned.runId, "tb_other_skill:0")), null);
  } finally {
    await env.close();
  }
});

test("skill.file.read budget: used/limit/remaining, non-fatal exhaustion, replay and restart preserve usage", async () => {
  const env = await createTestEnv();
  try {
    const fake = createFakePlatform({
      async toolsInvoke(input) {
        return toolOk(`body:${String(input.args["path"])}`);
      },
    });
    const setup = await setupToolRun(env, [SKILL_READ_TOOL], {
      delegation: "deleg-skill-budget",
      skillIdsJson: JSON.stringify(["skill-a"]),
      skillVersionsJson: JSON.stringify({ "skill-a": "ver-a-1" }),
    });
    const { bridge } = bridgeFor(env, setup, fake.platform, { maxReadCallsPerRun: 2 });
    await bridge.snapshot(setup.lease);

    const read = async (target: typeof bridge, batchId: string, callId: string, path: string) => {
      await target.toolBatch(setup.lease, batchId, `step_${batchId}`, [
        { call_id: callId, name: "skill.file.read", args: { skill_id: "skill-a", path } },
      ]);
      return target.toolAdvance(setup.lease, batchId, 0);
    };

    const first = await read(bridge, "tb_b1", "c1", "a.md");
    const second = await read(bridge, "tb_b2", "c2", "b.md");
    assert.equal(first.results[0]?.status, "ok");
    assert.equal(second.results[0]?.status, "ok");
    assert.equal(fake.calls.toolsInvoke.length, 2);

    // Third new read is over budget: a model-correctable tool error (not a crash),
    // with used/limit/remaining in the message; Go is never invoked.
    const third = await read(bridge, "tb_b3", "c3", "c.md");
    assert.equal(third.status, "complete", "the batch finishes; the run is not aborted");
    assert.equal(third.results[0]?.status, "error");
    assert.equal(third.results[0]?.error?.class, "invalid");
    assert.equal(third.results[0]?.error?.message, "budget exhausted");
    assert.equal(third.results[0]?.calls, "2/2");
    assert.equal(fake.calls.toolsInvoke.length, 2);
    assert.equal((await env.store.runs.getRun("alice", setup.runId)).status, "running");

    // Replaying an earlier settled read is not a second charge.
    const replay = await bridge.toolAdvance(setup.lease, "tb_b1", 0);
    assert.equal(replay.results[0]?.status, "ok");
    assert.equal(fake.calls.toolsInvoke.length, 2);
    const stillBlocked = await read(bridge, "tb_b4", "c4", "d.md");
    assert.equal(stillBlocked.results[0]?.error?.message, "budget exhausted");
    assert.equal(stillBlocked.results[0]?.calls, "2/2");
    assert.equal(fake.calls.toolsInvoke.length, 2);

    // A restarted bridge reads the same durable budget from the store.
    const restarted = bridgeFor(env, setup, fake.platform, { maxReadCallsPerRun: 2 }).bridge;
    await restarted.snapshot(setup.lease);
    const replayAfterRestart = await restarted.toolAdvance(setup.lease, "tb_b2", 0);
    assert.equal(replayAfterRestart.results[0]?.status, "ok");
    assert.equal(fake.calls.toolsInvoke.length, 2);
    await restarted.toolBatch(setup.lease, "tb_b5", "step_b5", [
      { call_id: "c5", name: "skill.file.read", args: { skill_id: "skill-a", path: "e.md" } },
    ]);
    const blockedAfterRestart = await restarted.toolAdvance(setup.lease, "tb_b5", 0);
    assert.equal(blockedAfterRestart.results[0]?.status, "error");
    assert.equal(blockedAfterRestart.results[0]?.error?.message, "budget exhausted");
    assert.equal(blockedAfterRestart.results[0]?.calls, "2/2");
    assert.equal(fake.calls.toolsInvoke.length, 2);
    assert.equal((await env.store.runs.getRun("alice", setup.runId)).status, "running");
  } finally {
    await env.close();
  }
});

test("skill.file.read budget counts only durable non-failed receipts: failed reads do not charge, unknown intents do", async () => {
  const env = await createTestEnv();
  try {
    const setup = await setupToolRun(env, [SKILL_READ_TOOL], {
      delegation: "deleg-skill-unknown",
      skillIdsJson: JSON.stringify(["skill-a"]),
      skillVersionsJson: JSON.stringify({ "skill-a": "ver-a-1" }),
    });
    // Seed a failed read receipt (e.g. provider error/denial) from an earlier operation.
    const failedKey = operationKeyFor(setup.runId, "tb_old:0");
    await env.store.receipts.beginReceipt(setup.guard, {
      operationKey: failedKey,
      ownerUserId: "alice",
      runId: setup.runId,
      callId: "old-call",
      toolName: "skill.file.read",
      toolVersion: 1,
      requestDigest: "old-digest",
    });
    await env.store.receipts.failReceipt(
      setup.guard,
      "alice",
      failedKey,
      JSON.stringify({ call_id: "old-call", status: "error", error: { class: "invalid", message: "failed read" } }),
    );

    const fake = createFakePlatform({
      async toolsInvoke() {
        throw new PlatformError("unavailable", "connection reset after request", { retryable: true, httpStatus: 0 });
      },
      async toolsResult() {
        return { found: true, status: "intent" as const };
      },
    });
    const { bridge } = bridgeFor(env, setup, fake.platform, { maxReadCallsPerRun: 1 });
    await bridge.snapshot(setup.lease);

    // The failed receipt did not consume budget: the first live read is allowed.
    await bridge.toolBatch(setup.lease, "tb_u1", "ms_u1", [
      { call_id: "u1", name: "skill.file.read", args: { skill_id: "skill-a", path: "SKILL.md" } },
    ]);
    const first = await bridge.toolAdvance(setup.lease, "tb_u1", 0);
    assert.equal(first.status, "partial");
    assert.equal(fake.calls.toolsInvoke.length, 1);
    assert.equal((await env.store.receipts.getReceipt("alice", operationKeyFor(setup.runId, "tb_u1:0"))).status, "intent");

    // Retrying/reconciling the same operation does not add a second unit.
    const again = await bridge.toolAdvance(setup.lease, "tb_u1", 0);
    assert.equal(again.status, "partial");
    assert.equal(fake.calls.toolsInvoke.length, 1);

    // The unknown intent counts: a new read is over budget.
    await bridge.toolBatch(setup.lease, "tb_u2", "ms_u2", [
      { call_id: "u2", name: "skill.file.read", args: { skill_id: "skill-a", path: "other.md" } },
    ]);
    const blocked = await bridge.toolAdvance(setup.lease, "tb_u2", 0);
    assert.equal(blocked.status, "complete");
    assert.equal(blocked.results[0]?.status, "error");
    assert.equal(blocked.results[0]?.error?.message, "budget exhausted");
    assert.equal(blocked.results[0]?.calls, "1/1");
    assert.equal(fake.calls.toolsInvoke.length, 1);
    assert.equal((await env.store.runs.getRun("alice", setup.runId)).status, "running");
  } finally {
    await env.close();
  }
});

test("skill.file.read retry with a changed frozen pin conflicts instead of replaying the old receipt", async () => {
  const env = await createTestEnv();
  try {
    const fake = createFakePlatform({
      async toolsInvoke() {
        return toolOk("v1 body");
      },
    });
    const setup = await setupToolRun(env, [SKILL_READ_TOOL], {
      delegation: "deleg-skill-pin",
      skillIdsJson: JSON.stringify(["skill-a"]),
      skillVersionsJson: JSON.stringify({ "skill-a": "ver-a-1" }),
    });
    const { bridge } = bridgeFor(env, setup, fake.platform);
    await bridge.snapshot(setup.lease);
    await bridge.toolBatch(setup.lease, "tb_pin", "ms_pin", [
      { call_id: "r1", name: "skill.file.read", args: { skill_id: "skill-a", path: "SKILL.md" } },
    ]);
    const first = await bridge.toolAdvance(setup.lease, "tb_pin", 0);
    assert.equal(first.results[0]?.status, "ok");
    assert.equal(fake.calls.toolsInvoke.length, 1);
    const before = await env.store.receipts.getReceipt("alice", operationKeyFor(setup.runId, "tb_pin:0"));

    const changed = bridgeFor(env, setup, fake.platform, { skillVersions: { "skill-a": "ver-a-2" } }).bridge;
    await changed.snapshot(setup.lease);
    const replay = await changed.toolAdvance(setup.lease, "tb_pin", 0);
    assert.equal(replay.status, "complete");
    assert.equal(replay.results[0]?.status, "error");
    assert.equal(replay.results[0]?.error?.class, "invalid");
    assert.match(replay.results[0]?.error?.message ?? "", /conflict/i);
    assert.equal(fake.calls.toolsInvoke.length, 1, "a changed pin never replays or re-dispatches the old operation");
    const after = await env.store.receipts.getReceipt("alice", operationKeyFor(setup.runId, "tb_pin:0"));
    assert.equal(after.requestDigest, before.requestDigest);
  } finally {
    await env.close();
  }
});

test("skill.file.read denied provider outcome does not consume the per-run budget", async () => {
  const env = await createTestEnv();
  try {
    let denyFirst = true;
    const fake = createFakePlatform({
      async toolsInvoke() {
        if (denyFirst) {
          denyFirst = false;
          return {
            status: "denied" as const,
            content: [],
            error: { class: "denied", message: "not allowed", retryable: false },
          };
        }
        return toolOk("allowed body");
      },
    });
    const setup = await setupToolRun(env, [SKILL_READ_TOOL], {
      delegation: "deleg-skill-denied",
      skillIdsJson: JSON.stringify(["skill-a"]),
      skillVersionsJson: JSON.stringify({ "skill-a": "ver-a-1" }),
    });
    const { bridge } = bridgeFor(env, setup, fake.platform, { maxReadCallsPerRun: 1 });
    await bridge.snapshot(setup.lease);
    await bridge.toolBatch(setup.lease, "tb_denied_read", "ms_d1", [
      { call_id: "d1", name: "skill.file.read", args: { skill_id: "skill-a", path: "a.md" } },
    ]);
    const denied = await bridge.toolAdvance(setup.lease, "tb_denied_read", 0);
    assert.equal(denied.results[0]?.status, "denied");
    const deniedReceipt = await env.store.receipts.getReceipt("alice", operationKeyFor(setup.runId, "tb_denied_read:0"));
    assert.equal(deniedReceipt.status, "failed");

    // The denied read was recorded as a failed receipt, so the single budget
    // unit is still available for the next new read.
    await bridge.toolBatch(setup.lease, "tb_allowed_read", "ms_d2", [
      { call_id: "d2", name: "skill.file.read", args: { skill_id: "skill-a", path: "b.md" } },
    ]);
    const allowed = await bridge.toolAdvance(setup.lease, "tb_allowed_read", 0);
    assert.equal(allowed.results[0]?.status, "ok");
    assert.equal(allowed.results[0]?.content?.[0]?.text, "allowed body");
    assert.equal(fake.calls.toolsInvoke.length, 2);
    assert.equal((await env.store.runs.getRun("alice", setup.runId)).status, "running");
  } finally {
    await env.close();
  }
});

test("tool runtime clips error messages once at 512 chars and omits calls when quota is not low", async () => {
  const env = await createTestEnv();
  try {
    const tooLong = `not found; ${"x".repeat(700)}`;
    const fake = createFakePlatform({
      async toolsInvoke() {
        return {
          status: "error" as const,
          content: [],
          error: { class: "invalid", message: tooLong, retryable: false },
        };
      },
    });
    const setup = await setupToolRun(env, [SKILL_READ_TOOL], {
      delegation: "deleg-skill-hint",
      skillIdsJson: JSON.stringify(["skill-a"]),
      skillVersionsJson: JSON.stringify({ "skill-a": "ver-a-1" }),
    });
    const { bridge } = bridgeFor(env, setup, fake.platform, { maxReadCallsPerRun: 20 });
    await bridge.snapshot(setup.lease);
    await bridge.toolBatch(setup.lease, "tb_hint", "ms_hint", [
      { call_id: "h1", name: "skill.file.read", args: { skill_id: "skill-a", path: "references/missing.md" } },
    ]);
    const res = await bridge.toolAdvance(setup.lease, "tb_hint", 0);
    assert.equal(res.results[0]?.status, "error");
    assert.ok((res.results[0]?.error?.message.length ?? 0) <= 512);
    assert.equal(res.results[0]?.calls, undefined);
  } finally {
    await env.close();
  }
});

test("skill.file.list shares pin gate and budget, leaving JSON body untouched and setting calls envelope when low", async () => {
  const env = await createTestEnv();
  try {
    const fake = createFakePlatform({
      async toolsInvoke(input) {
        return {
          status: "ok" as const,
          content: [
            {
              kind: "json" as const,
              text: JSON.stringify(
                input.toolName === "skill.file.list"
                  ? { skill_id: "skill-a", version_id: input.skillVersionId, total_files: 1, files: [{ path: "SKILL.md", runes: 5 }] }
                  : { skill_id: "skill-a", version_id: input.skillVersionId, path: "SKILL.md", content: "hello" },
              ),
            },
          ],
        };
      },
    });
    const setup = await setupToolRun(env, [SKILL_LIST_TOOL, SKILL_READ_TOOL], {
      delegation: "deleg-skill-list-budget",
      skillIdsJson: JSON.stringify(["skill-a"]),
      skillVersionsJson: JSON.stringify({ "skill-a": "ver-a-1" }),
    });
    const { bridge } = bridgeFor(env, setup, fake.platform, { maxReadCallsPerRun: 2 });
    await bridge.snapshot(setup.lease);

    await bridge.toolBatch(setup.lease, "tb_l1", "ms_l1", [
      { call_id: "l1", name: "skill.file.list", args: { skill_id: "skill-a", prefix: "" } },
    ]);
    const listRes = await bridge.toolAdvance(setup.lease, "tb_l1", 0);
    assert.equal(listRes.results[0]?.status, "ok");
    assert.equal(listRes.results[0]?.calls, "1/2");
    const listPayload = JSON.parse(listRes.results[0]!.content![0]!.text!) as Record<string, unknown>;
    assert.equal("read_calls_used" in listPayload, false);
    assert.equal(fake.calls.toolsInvoke[0]?.skillVersionId, "ver-a-1");

    await bridge.toolBatch(setup.lease, "tb_r1", "ms_r1", [
      { call_id: "r1", name: "skill.file.read", args: { skill_id: "skill-a", path: "SKILL.md" } },
    ]);
    const readRes = await bridge.toolAdvance(setup.lease, "tb_r1", 0);
    assert.equal(readRes.results[0]?.calls, "2/2");
    const readPayload = JSON.parse(readRes.results[0]!.content![0]!.text!) as Record<string, unknown>;
    assert.equal("read_calls_used" in readPayload, false);

    await bridge.toolBatch(setup.lease, "tb_l2", "ms_l2", [
      { call_id: "l2", name: "skill.file.list", args: { skill_id: "skill-a" } },
    ]);
    const blocked = await bridge.toolAdvance(setup.lease, "tb_l2", 0);
    assert.equal(blocked.results[0]?.status, "error");
    assert.equal(blocked.results[0]?.error?.message, "budget exhausted");
    assert.equal(blocked.results[0]?.calls, "2/2");
  } finally {
    await env.close();
  }
});

test("session wake hint fires after approval suspension/resumption (toolBatch/toolAdvance) and terminal", async () => {
  const env = await createTestEnv();
  try {
    const fake = createFakePlatform({
      async toolsInvoke() {
        return toolOk("review canceled");
      },
    });
    const setup = await setupToolRun(env, [WRITE_TOOL]);
    let wakes = 0;
    const { bridge } = bridgeFor(env, setup, fake.platform, {
      onSessionChanged: () => {
        wakes += 1;
      },
    });
    await bridge.snapshot(setup.lease);
    assert.equal(wakes, 0, "read-only setup does not wake the session");

    // Classification creates the pending approval -> projected status changes.
    const batch = await bridge.toolBatch(setup.lease, "tb_wake", "ms_wake", [
      { call_id: "w1", name: WRITE_TOOL.name, args: { review_id: "rv-1" } },
    ]);
    const approvalId = approvalIdFor(setup.runId, "tb_wake", 0, "w1");
    assert.deepEqual(batch.decisions, [{ call_id: "w1", status: "pending_approval", approval_id: approvalId }]);
    assert.equal(wakes, 1, "toolBatch wakes after creating the pending approval");

    // Paused advance keeps pending_approval (same state is only re-read, never re-pushed).
    const pending = await bridge.toolAdvance(setup.lease, "tb_wake", 0);
    assert.equal(pending.status, "pending_approval");
    assert.equal(wakes, 2, "toolAdvance wakes after re-checking the pending approval");

    // Approval decision (management write) followed by the resumed advance.
    await decide(env, setup.runId, approvalId, "approve");
    const executed = await bridge.toolAdvance(setup.lease, "tb_wake", 0);
    assert.equal(executed.status, "complete");
    assert.equal(executed.results[0]?.status, "ok");
    assert.equal(wakes, 3, "the resumed toolAdvance (approval consumed) wakes");

    // Terminal settles running -> succeeded and releases the queue binding.
    await bridge.terminal(setup.lease, { status: "succeeded", final_text: "done" });
    assert.equal(wakes, 4, "terminal wakes after the terminal + release write");
    assert.equal(fake.calls.toolsInvoke.length, 1);
  } finally {
    await env.close();
  }
});
