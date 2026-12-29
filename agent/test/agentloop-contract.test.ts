import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { readFileSync } from "node:fs";
import test from "node:test";
import { fileURLToPath } from "node:url";
import {
  ERROR_CODES,
  LOOP_SCHEMA_VERSION,
  LOOP_TYPES,
  type LoopTypeName,
} from "../src/loop/contract/generated.js";
import {
  assertLoopContract,
  LoopContractError,
  validateLoopContract,
} from "../src/loop/contract/validate.js";

interface Vector {
  name: string;
  type: string;
  value: unknown;
  reason?: string;
}

function isLoopType(value: string): value is LoopTypeName {
  return (LOOP_TYPES as readonly string[]).includes(value);
}

const cases = JSON.parse(
  readFileSync(new URL("../../../contracts/agentloop/v1/cases.json", import.meta.url), "utf8"),
) as { contract: string; valid: Vector[]; invalid: Vector[] };

test("agentloop contract cases cover every generated type", () => {
  assert.equal(LOOP_SCHEMA_VERSION, "agentloop/v1");
  assert.equal(cases.contract, LOOP_SCHEMA_VERSION);
  const covered = new Set(cases.valid.map((vector) => vector.type));
  for (const typeName of LOOP_TYPES) {
    assert.equal(isLoopType(typeName), true, `generated type ${typeName} must be known`);
    assert.equal(covered.has(typeName), true, `valid cases must cover ${typeName}`);
  }
});

test("agentloop validator accepts every valid vector", () => {
  for (const vector of cases.valid) {
    assert.equal(isLoopType(vector.type), true, `unknown case type ${vector.type}`);
    assert.equal(
      validateLoopContract(vector.type as LoopTypeName, vector.value).valid,
      true,
      `valid case failed: ${vector.name}`,
    );
    assert.doesNotThrow(() => assertLoopContract(vector.type as LoopTypeName, vector.value));
  }
});

test("agentloop validator rejects every invalid vector strictly", () => {
  for (const vector of cases.invalid) {
    assert.equal(isLoopType(vector.type), true, `unknown case type ${vector.type}`);
    const result = validateLoopContract(vector.type as LoopTypeName, vector.value);
    assert.equal(result.valid, false, `invalid case unexpectedly passed: ${vector.name}`);
    assert.throws(
      () => assertLoopContract(vector.type as LoopTypeName, vector.value),
      (error: unknown) => error instanceof LoopContractError && error.code === (result as { code: string }).code,
    );
  }
});

test("agentloop closed vocabularies align with host error and reasoning boundaries", () => {
  assert.deepEqual(ERROR_CODES, [
    "unavailable",
    "rate_limited",
    "timeout",
    "stream_interrupted",
    "invalid_frame",
    "unknown_field",
    "unsupported_version",
    "unauthenticated",
    "forbidden",
    "run_not_found",
    "lease_lost",
    "canceled",
    "duplicate_step_mismatch",
    "approval_pending",
    "budget_exhausted",
    "scope_not_enabled",
    "definition_mismatch",
    "permission_denied",
    "internal",
    "missing_field",
    "invalid_type",
    "invalid_value",
    "invalid_error_class",
    "duplicate_id",
    "broken_link",
    "tool_call_mismatch",
    "stale_checkpoint",
  ]);
});

test("agentloop generated artifact is byte-current with its schema source", () => {
  const script = fileURLToPath(new URL("../../scripts/gen-agentloop-contract.mjs", import.meta.url));
  assert.doesNotThrow(() =>
    execFileSync(process.execPath, [script, "--check"], { encoding: "utf8", stdio: "pipe" }),
  );
});
