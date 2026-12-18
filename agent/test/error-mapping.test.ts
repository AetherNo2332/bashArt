import { test } from "node:test";
import assert from "node:assert/strict";
import { PlatformError, type PlatformErrorCode } from "../src/platform/index.js";
import { AgentStoreError, toPlatformErrorCode, type StoreErrorCode } from "../src/store/index.js";
import { bridgeErrorFromPlatform, bridgeErrorFromStore } from "../src/scheduler/index.js";
import { contextErrorToBridge } from "../src/agentcore/index.js";
import { platformErrorCodeFor } from "../src/management/index.js";

const STORE_CODES: readonly StoreErrorCode[] = [
  "invalid",
  "not_found",
  "conflict",
  "idempotency_conflict",
  "queue_paused",
  "owner_inactive",
  "lease_lost",
  "lease_held",
  "terminal_conflict",
  "duplicate_event",
  "approval_pending",
  "approval_denied",
  "approval_expired",
  "approval_mismatch",
  "approval_invalid",
  "approval_consumed",
  "unavailable",
  "internal",
];

test("management platformErrorCodeFor reuses the store's single platform-code table", () => {
  for (const code of STORE_CODES) {
    assert.equal(platformErrorCodeFor(new AgentStoreError(code, "x")), toPlatformErrorCode(code), code);
  }
  assert.equal(platformErrorCodeFor(new Error("unclassified")), "internal");
  assert.equal(platformErrorCodeFor(null), "internal");
});

test("bridgeErrorFromStore follows the single store -> BridgeError table (conflict is not retryable unavailable)", () => {
  const expected: ReadonlyArray<readonly [StoreErrorCode, string, boolean, boolean]> = [
    // store code, bridge code, retryable, stop
    ["lease_lost", "lease_lost", false, true],
    ["owner_inactive", "forbidden", false, true],
    ["unavailable", "unavailable", true, false],
    ["conflict", "invalid_value", false, false],
    ["idempotency_conflict", "invalid_value", false, false],
    ["queue_paused", "invalid_value", false, false],
    ["lease_held", "invalid_value", false, false],
    ["terminal_conflict", "invalid_value", false, false],
    ["not_found", "run_not_found", false, false],
    ["invalid", "invalid_value", false, false],
    ["duplicate_event", "duplicate_id", false, false],
    ["approval_pending", "approval_pending", false, false],
    ["approval_denied", "permission_denied", false, false],
    ["approval_mismatch", "permission_denied", false, false],
    ["approval_invalid", "permission_denied", false, false],
    ["approval_consumed", "permission_denied", false, false],
    ["approval_expired", "invalid_value", false, false],
    ["internal", "internal", false, false],
  ];
  assert.deepEqual(
    expected.map(([code]) => code).sort(),
    [...STORE_CODES].sort(),
    "every store error code must be covered by the expectation table",
  );
  for (const [code, bridgeCode, retryable, stop] of expected) {
    const mapped = bridgeErrorFromStore(new AgentStoreError(code, `store ${code} failed`), "tool runtime");
    assert.equal(mapped.error.code, bridgeCode, `${code}: bridge code`);
    assert.equal(mapped.error.retryable, retryable, `${code}: retryable`);
    assert.equal(mapped.stop, stop, `${code}: stop`);
  }
});

test("bridgeErrorFromPlatform follows the single platform -> BridgeError table including retryAfterMs", () => {
  const expected: ReadonlyArray<readonly [PlatformErrorCode, string, boolean, boolean]> = [
    // platform code, bridge code, retryable, stop
    ["lease_lost", "lease_lost", false, true],
    ["owner_inactive", "forbidden", false, true],
    ["unauthorized", "unauthenticated", false, true],
    ["forbidden", "forbidden", false, true],
    ["not_found", "run_not_found", false, false],
    ["invalid", "invalid_value", false, false],
    ["conflict", "invalid_value", false, false],
    ["idempotency_conflict", "invalid_value", false, false],
    ["budget_exhausted", "budget_exhausted", false, false],
    ["scope_not_enabled", "scope_not_enabled", false, false],
    ["approval_required", "approval_pending", false, false],
    ["approval_invalid", "permission_denied", false, false],
    ["approval_expired", "invalid_value", false, false],
    ["duplicate_step_mismatch", "duplicate_step_mismatch", false, false],
    ["contract_version_unsupported", "unsupported_version", false, true],
    ["unavailable", "unavailable", true, false],
    ["timeout", "timeout", true, false],
    ["internal", "internal", false, false],
  ];
  const allPlatformCodes: readonly PlatformErrorCode[] = [
    "invalid",
    "unauthorized",
    "forbidden",
    "not_found",
    "conflict",
    "idempotency_conflict",
    "budget_exhausted",
    "lease_lost",
    "owner_inactive",
    "scope_not_enabled",
    "approval_required",
    "approval_invalid",
    "approval_expired",
    "unavailable",
    "timeout",
    "duplicate_step_mismatch",
    "contract_version_unsupported",
    "internal",
  ];
  assert.deepEqual(
    expected.map(([code]) => code).sort(),
    [...allPlatformCodes].sort(),
    "every platform error code must be covered by the expectation table",
  );
  for (const [code, bridgeCode, retryable, stop] of expected) {
    const mapped = bridgeErrorFromPlatform(new PlatformError(code, `platform ${code} failed`), "model step");
    assert.equal(mapped.error.code, bridgeCode, `${code}: bridge code`);
    assert.equal(mapped.error.retryable, retryable, `${code}: retryable`);
    assert.equal(mapped.stop, stop, `${code}: stop`);
  }
  const retryable = bridgeErrorFromPlatform(
    new PlatformError("unavailable", "platform is down", { retryable: true, retryAfterMs: 750 }),
    "model step",
  );
  assert.equal(retryable.error.code, "unavailable");
  assert.equal(retryable.error.retryable, true);
  assert.equal(retryable.error.retryAfterMs, 750);
});

test("bridge error mapping clips messages and falls back to the context", () => {
  const long = "x".repeat(350);
  const clipped = bridgeErrorFromStore(new AgentStoreError("not_found", long), "tool runtime");
  assert.equal(clipped.error.message.length, 300);
  assert.ok(clipped.error.message.endsWith("…"));
  const clippedPlatform = bridgeErrorFromPlatform(new PlatformError("conflict", long), "tool invoke");
  assert.equal(clippedPlatform.error.message.length, 300);
  assert.ok(clippedPlatform.error.message.endsWith("…"));
  const fallback = bridgeErrorFromStore(new AgentStoreError("not_found", ""), "tool runtime");
  assert.equal(fallback.error.message, "tool runtime failed");
  const flattened = bridgeErrorFromPlatform(new PlatformError("not_found", "a\nb\tc"), "model step");
  assert.equal(flattened.error.message, "a b c");
});

test("agentcore contextErrorToBridge reuses the scheduler platform mapping", () => {
  assert.deepEqual(contextErrorToBridge(new PlatformError("not_found", "gone")), {
    code: "run_not_found",
    message: "gone",
    retryable: false,
  });
  assert.deepEqual(contextErrorToBridge(new PlatformError("conflict", "busy")), {
    code: "invalid_value",
    message: "busy",
    retryable: false,
  });
  assert.deepEqual(contextErrorToBridge(new PlatformError("approval_required", "needs approval")), {
    code: "approval_pending",
    message: "needs approval",
    retryable: false,
  });
  assert.deepEqual(contextErrorToBridge(new PlatformError("approval_invalid", "bad credential")), {
    code: "permission_denied",
    message: "bad credential",
    retryable: false,
  });
  assert.deepEqual(contextErrorToBridge(new PlatformError("approval_expired", "too late")), {
    code: "invalid_value",
    message: "too late",
    retryable: false,
  });
  assert.deepEqual(contextErrorToBridge(new PlatformError("forbidden", "x".repeat(350))), {
    code: "forbidden",
    message: `${"x".repeat(299)}…`,
    retryable: false,
  });
  assert.deepEqual(
    contextErrorToBridge(new PlatformError("unavailable", "platform is down", { retryable: true, retryAfterMs: 400 })),
    { code: "unavailable", message: "platform is down", retryable: true, retryAfterMs: 400 },
  );
});
