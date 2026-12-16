import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { PROTOCOL, MAX_FRAME_BYTES, classOf, isRetryable, validateFrame, validateRawFrame } from "../src/protocol.js";

interface SharedCase {
  name: string;
  valid: boolean;
  code?: string;
  frame: unknown;
}

const here = path.dirname(fileURLToPath(import.meta.url));
// dist/test -> agent -> repo root
const casesPath = path.resolve(here, "..", "..", "..", "contracts", "agentprotocol", "examples", "cases.json");
const shared = JSON.parse(readFileSync(casesPath, "utf8")) as { protocol: string; cases: SharedCase[] };

test("shared cases use the same protocol version", () => {
  assert.equal(shared.protocol, PROTOCOL);
  assert.ok(shared.cases.length >= 20);
});

test("TS validator agrees with every shared Go/TS case", () => {
  const names = new Set<string>();
  for (const tc of shared.cases) {
    assert.ok(!names.has(tc.name), `duplicate case name ${tc.name}`);
    names.add(tc.name);
    const result = validateFrame(tc.frame);
    if (tc.valid) {
      assert.equal(result.valid, true, `${tc.name} should be valid: ${JSON.stringify(result)}`);
    } else {
      assert.equal(result.valid, false, `${tc.name} should be invalid`);
      if (!result.valid) assert.equal(result.code, tc.code, `${tc.name} code`);
    }
  }
  for (const required of [
    "claim_request_unknown_field",
    "renew_request_unsupported_version",
    "renew_request_fence_zero",
    "error_stream_interrupted_retryable_valid",
    "error_duplicate_step_mismatch_stop_valid",
    "error_lease_lost_stop_valid",
    "snapshot_recovery_valid",
    "snapshot_recovery_empty_valid",
    "snapshot_recovery_duplicate_entry",
    "snapshot_recovery_broken_parent_link",
    "snapshot_recovery_unknown_leaf",
    "snapshot_recovery_tool_result_mismatch",
    "snapshot_recovery_duplicate_call",
    "snapshot_recovery_stale_checkpoint_off_branch",
    "snapshot_recovery_stale_checkpoint_ahead_of_confirmed_seq",
    "snapshot_recovery_duplicate_injected_message",
  ]) {
    assert.ok(names.has(required), `missing shared case ${required}`);
  }
});

test("error taxonomy is identical on both sides", () => {
  for (const code of ["unavailable", "rate_limited", "timeout", "stream_interrupted"]) {
    assert.equal(classOf(code), "retryable");
    assert.equal(isRetryable(code), true);
  }
  for (const code of ["lease_lost", "canceled", "duplicate_step_mismatch", "forbidden", "budget_exhausted"]) {
    assert.equal(classOf(code), "stop");
    assert.equal(isRetryable(code), false);
  }
  assert.equal(classOf("not_a_code"), "");
});

test("raw frames are bounded and reject non-json or trailing content", () => {
  assert.equal(validateRawFrame("").valid, false);
  assert.equal(validateRawFrame("not json").valid, false);
  assert.equal(validateRawFrame("[]").valid, false);
  assert.equal(validateRawFrame(JSON.stringify({ type: "claim.request" })).valid, false);
  assert.equal(validateRawFrame("x".repeat(MAX_FRAME_BYTES + 1)).valid, false);
  const ok = validateRawFrame(
    JSON.stringify({ type: "claim.request", protocol: PROTOCOL, worker_id: "worker-1", slots_free: 1 }),
  );
  assert.equal(ok.valid, true);
});
