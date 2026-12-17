import { test } from "node:test";
import assert from "node:assert/strict";
import { BridgeError } from "../src/bridge.js";
import type { Lease, Snapshot } from "../src/frames.js";
import type { PlatformPort } from "../src/platform/index.js";
import { LocalToolRuntime, type ToolRuntimeContext } from "../src/scheduler/tool-runtime.js";
import { AgentStoreError, type AgentStore, type StoreErrorCode } from "../src/store/index.js";

const LEASE: Lease = { run_id: "run-1", lease_id: "lease-1", fence: 1 };

const SNAPSHOT: Snapshot = {
  run_id: "run-1",
  session_id: "sess-1",
  definition_id: "platform.agent",
  definition_version: 1,
  scope: { type: "asset", id: "asset-1" },
  owner_user_id: "alice",
  status: "running",
  model: { id: "agent-text", context_window: 131072, max_output_tokens: 4096 },
  input: { text: "hi" },
  history: [],
  tools: [],
  budget: { max_steps: 4, max_cost_microcredits: 1000 },
  cancel_requested: false,
};

function runtimeFailingBatchWith(code: StoreErrorCode): { runtime: LocalToolRuntime; stops: unknown[] } {
  const stops: unknown[] = [];
  const store = {
    runs: {
      async getToolBatch(): Promise<string | null> {
        throw new AgentStoreError(code, `store ${code} failed`);
      },
    },
  } as unknown as AgentStore;
  const context: ToolRuntimeContext = {
    store,
    platform: {} as PlatformPort,
    ownerUserId: "alice",
    runId: "run-1",
    sessionId: "sess-1",
    guard: { workerId: "worker-a", fence: 1, epoch: 1 },
    workerId: "worker-a",
    lease: LEASE,
    snapshot: SNAPSHOT,
    readDelegation: async () => "delegation",
    onStop: (reason) => stops.push(reason),
    now: () => 0,
    approvalTtlMs: 60_000,
  };
  return { runtime: new LocalToolRuntime(context), stops };
}

async function catchBridgeError(promise: Promise<unknown>): Promise<BridgeError> {
  let caught: unknown;
  try {
    await promise;
  } catch (error) {
    caught = error;
  }
  assert.ok(caught instanceof BridgeError, `expected BridgeError, got ${String(caught)}`);
  return caught as BridgeError;
}

test("tool runtime uses the single store mapping: not_found and approval codes are not internal", async () => {
  const cases: ReadonlyArray<readonly [StoreErrorCode, string]> = [
    ["not_found", "run_not_found"],
    ["approval_pending", "approval_pending"],
    ["approval_denied", "permission_denied"],
    ["approval_mismatch", "permission_denied"],
    ["approval_invalid", "permission_denied"],
    ["approval_consumed", "permission_denied"],
    ["approval_expired", "invalid_value"],
  ];
  for (const [storeCode, bridgeCode] of cases) {
    const { runtime, stops } = runtimeFailingBatchWith(storeCode);
    const error = await catchBridgeError(runtime.toolBatch(LEASE, "tb_1", "ms_1", []));
    assert.equal(error.code, bridgeCode, `${storeCode} -> ${bridgeCode}`);
    assert.notEqual(error.code, "internal", `${storeCode} must not collapse to internal`);
    assert.equal(error.retryable, false, `${storeCode} retryable`);
    assert.equal(stops.length, 0, `${storeCode} must not stop local work`);
  }
});

test("tool runtime maps store conflict/idempotency_conflict to non-retryable invalid_value, never retryable unavailable", async () => {
  for (const code of ["conflict", "idempotency_conflict"] as const) {
    const { runtime, stops } = runtimeFailingBatchWith(code);
    const error = await catchBridgeError(runtime.toolBatch(LEASE, "tb_1", "ms_1", []));
    assert.equal(error.code, "invalid_value", `${code}: bridge code`);
    assert.notEqual(error.code, "unavailable", `${code}: must not be unavailable`);
    assert.equal(error.retryable, false, `${code}: not retryable`);
    assert.equal(stops.length, 0, `${code}: does not stop local work`);
  }
});

test("tool runtime store stop errors stay lease_lost/forbidden and unavailable stays retryable", async () => {
  const lost = runtimeFailingBatchWith("lease_lost");
  const lostError = await catchBridgeError(lost.runtime.toolBatch(LEASE, "tb_1", "ms_1", []));
  assert.equal(lostError.code, "lease_lost");
  assert.equal(lostError.retryable, false);
  assert.equal(lost.stops.length, 1);

  const inactive = runtimeFailingBatchWith("owner_inactive");
  const inactiveError = await catchBridgeError(inactive.runtime.toolBatch(LEASE, "tb_1", "ms_1", []));
  assert.equal(inactiveError.code, "forbidden");
  assert.equal(inactiveError.retryable, false);
  assert.equal(inactive.stops.length, 1);

  const unavailable = runtimeFailingBatchWith("unavailable");
  const unavailableError = await catchBridgeError(unavailable.runtime.toolBatch(LEASE, "tb_1", "ms_1", []));
  assert.equal(unavailableError.code, "unavailable");
  assert.equal(unavailableError.retryable, true);
  assert.equal(unavailable.stops.length, 0);
});
