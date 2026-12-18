// Single classification source from the classified platform / store error
// vocabularies onto the worker's `BridgeError` vocabulary (including stop and
// retry semantics, message clipping and retryAfterMs).
//
// The mapping belongs to the scheduler runtime bridge; it lives in this pure
// submodule so `tool-runtime.ts` and `agentcore/errors.ts` can reuse the exact
// same table without importing `runtime-bridge.ts` (which imports the tool
// runtime and would create a module cycle). `runtime-bridge.ts` re-exports the
// public functions.

import { BridgeError } from "../bridge.js";
import { PlatformError } from "../platform/index.js";
import { AgentStoreError } from "../store/errors.js";

function clip(value: string, max = 300): string {
  const flat = value.replace(/[\r\n\t]+/g, " ").trim();
  return flat.length <= max ? flat : `${flat.slice(0, max - 1)}…`;
}

/** BridgeError codes that abort local work without writing a terminal outcome. */
const STOP_BRIDGE_CODES: ReadonlySet<string> = new Set(["lease_lost", "forbidden", "unauthenticated"]);

/** True when a classified worker error must stop local work (no terminal write). */
export function isStopBridgeError(error: BridgeError): boolean {
  return STOP_BRIDGE_CODES.has(error.code);
}

/**
 * Map a classified platform error into the worker's protocol error vocabulary.
 * `stop` is true for lease loss, revoked/absent authorization and an
 * unsupported contract version; `retryAfterMs` is preserved for retryable
 * transport-class failures.
 */
export function bridgeErrorFromPlatform(
  error: PlatformError,
  context: string,
): { error: BridgeError; stop: boolean } {
  const message = clip(error.message) || `${context} failed`;
  switch (error.code) {
    case "lease_lost":
      return { error: new BridgeError("lease_lost", message || "control lease is no longer valid", false), stop: true };
    case "owner_inactive":
      return { error: new BridgeError("forbidden", "owner account is not active", false), stop: true };
    case "unauthorized":
      return { error: new BridgeError("unauthenticated", "platform rejected the user delegation", false), stop: true };
    case "forbidden":
      return { error: new BridgeError("forbidden", message, false), stop: true };
    case "not_found":
      return { error: new BridgeError("run_not_found", message, false), stop: false };
    case "invalid":
    case "conflict":
    case "idempotency_conflict":
      return { error: new BridgeError("invalid_value", message, false), stop: false };
    case "budget_exhausted":
      return { error: new BridgeError("budget_exhausted", message, false), stop: false };
    case "scope_not_enabled":
      return { error: new BridgeError("scope_not_enabled", message, false), stop: false };
    case "approval_required":
      return { error: new BridgeError("approval_pending", message, false), stop: false };
    case "approval_invalid":
      return { error: new BridgeError("permission_denied", message, false), stop: false };
    case "approval_expired":
      return { error: new BridgeError("invalid_value", message, false), stop: false };
    case "duplicate_step_mismatch":
      return { error: new BridgeError("duplicate_step_mismatch", message, false), stop: false };
    case "contract_version_unsupported":
      return { error: new BridgeError("unsupported_version", message, false), stop: true };
    case "unavailable":
    case "timeout":
    case "internal":
      return { error: new BridgeError(error.code, message, error.retryable, error.retryAfterMs), stop: false };
    default:
      return { error: new BridgeError("internal", message, false), stop: false };
  }
}

/**
 * Map a classified Agent store error into the worker's protocol error
 * vocabulary. Lease loss and an inactive owner stop local work; a concurrent
 * conflict is a non-retryable `invalid_value` (never `unavailable`).
 */
export function bridgeErrorFromStore(
  error: AgentStoreError,
  context: string,
): { error: BridgeError; stop: boolean } {
  const message = clip(error.message) || `${context} failed`;
  switch (error.code) {
    case "lease_lost":
      return { error: new BridgeError("lease_lost", "lease is not valid: write permission expired or holder changed", false), stop: true };
    case "owner_inactive":
      return { error: new BridgeError("forbidden", "owner account is not active", false), stop: true };
    case "unavailable":
      return { error: new BridgeError("unavailable", "agent store is unavailable", true), stop: false };
    case "duplicate_event":
      return { error: new BridgeError("duplicate_id", message, false), stop: false };
    case "not_found":
      return { error: new BridgeError("run_not_found", message, false), stop: false };
    case "approval_pending":
      return { error: new BridgeError("approval_pending", message, false), stop: false };
    case "approval_denied":
    case "approval_mismatch":
    case "approval_invalid":
    case "approval_consumed":
      return { error: new BridgeError("permission_denied", message, false), stop: false };
    case "approval_expired":
      return { error: new BridgeError("invalid_value", message, false), stop: false };
    case "internal":
      return { error: new BridgeError("internal", message, false), stop: false };
    default:
      return { error: new BridgeError("invalid_value", message, false), stop: false };
  }
}
