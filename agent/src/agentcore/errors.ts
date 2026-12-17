// Typed failures of the B09 agentcore. Every failure carries a stable
// machine-readable `code`; callers branch on the code, never on prose. The
// optional `bridgeCode`/`retryable` let B10 map a context failure onto the
// worker's BridgeError taxonomy without parsing messages.

export type AgentCoreErrorCode =
  | "invalid_input"
  | "invalid_profile"
  | "owner_inactive"
  | "scope_not_enabled"
  | "model_not_allowed"
  | "budget_exceeded"
  | "skill_not_allowed"
  | "invalid_message"
  | "invalid_snapshot"
  | "context_invalid_input"
  | "context_invalid_response"
  | "context_required_error"
  | "context_required_missing"
  | "context_budget_exceeded"
  | "context_invalid_fragment"
  | "recovery_invalid_input"
  | "recovery_invalid_stored"
  | "recovery_inconsistent"
  | "recovery_stale_checkpoint"
  | "recovery_limit_exceeded"
  | "recovery_unavailable";

export interface AgentCoreErrorOptions {
  /** Worker BridgeError code B10 should use when mapping this failure. */
  bridgeCode?: string;
  retryable?: boolean;
  /** Provider name / index for context failures (never business prose). */
  provider?: string;
  index?: number;
  key?: string;
  cause?: unknown;
}

export interface AgentCoreBridgeMapping {
  code: string;
  retryable: boolean;
}

const BRIDGE_CODES: Partial<Record<AgentCoreErrorCode, AgentCoreBridgeMapping>> = {
  context_required_error: { code: "unavailable", retryable: true },
  context_required_missing: { code: "unavailable", retryable: true },
  context_budget_exceeded: { code: "invalid_value", retryable: false },
  context_invalid_fragment: { code: "unavailable", retryable: true },
  context_invalid_response: { code: "internal", retryable: false },
  context_invalid_input: { code: "internal", retryable: false },
};

export class AgentCoreError extends Error {
  readonly code: AgentCoreErrorCode;
  readonly retryable: boolean;
  /** Worker BridgeError code B10 should use (always populated). */
  readonly bridgeCode: string;
  readonly provider: string | undefined;
  readonly index: number | undefined;
  readonly key: string | undefined;

  constructor(code: AgentCoreErrorCode, message: string, options: AgentCoreErrorOptions = {}) {
    super(message, options.cause !== undefined ? { cause: options.cause } : undefined);
    this.name = "AgentCoreError";
    this.code = code;
    const mapped = BRIDGE_CODES[code];
    this.retryable = options.retryable ?? mapped?.retryable ?? false;
    this.bridgeCode = options.bridgeCode ?? mapped?.code ?? "internal";
    this.provider = options.provider;
    this.index = options.index;
    this.key = options.key;
  }
}

export function isAgentCoreError(value: unknown): value is AgentCoreError {
  return value instanceof AgentCoreError;
}

import { PlatformError } from "../platform/index.js";

/**
 * Maps an AgentCoreError (or a classified PlatformError thrown while fetching
 * step context) onto the worker's `{code, message, retryable}` shape so B10
 * can `throw new BridgeError(mapped.code, mapped.message, mapped.retryable)`
 * inside the runtime bridge. Platform errors keep the same worker bridge code
 * the scheduler runtime bridge uses for them, so lease loss/revocation still
 * stops local work. Unknown values are reported as internal.
 */
export function contextErrorToBridge(error: unknown): { code: string; message: string; retryable: boolean } {
  if (error instanceof AgentCoreError) {
    return { code: error.bridgeCode, message: error.message, retryable: error.retryable };
  }
  if (error instanceof PlatformError) {
    const message = error.message;
    switch (error.code) {
      case "lease_lost":
        return { code: "lease_lost", message: message || "control lease is no longer valid", retryable: false };
      case "owner_inactive":
        return { code: "forbidden", message: "owner account is not active", retryable: false };
      case "unauthorized":
        return { code: "unauthenticated", message: "platform rejected the user delegation", retryable: false };
      case "forbidden":
        return { code: "forbidden", message, retryable: false };
      case "not_found":
        return { code: "run_not_found", message, retryable: false };
      case "invalid":
      case "conflict":
      case "idempotency_conflict":
        return { code: "invalid_value", message, retryable: false };
      case "budget_exhausted":
        return { code: "budget_exhausted", message, retryable: false };
      case "scope_not_enabled":
        return { code: "scope_not_enabled", message, retryable: false };
      case "approval_required":
        return { code: "approval_pending", message, retryable: false };
      case "approval_invalid":
        return { code: "permission_denied", message, retryable: false };
      case "approval_expired":
        return { code: "invalid_value", message, retryable: false };
      case "duplicate_step_mismatch":
        return { code: "duplicate_step_mismatch", message, retryable: false };
      case "contract_version_unsupported":
        return { code: "unsupported_version", message, retryable: false };
      case "unavailable":
      case "timeout":
      case "internal":
        return { code: error.code, message, retryable: error.retryable };
      default:
        return { code: "internal", message, retryable: false };
    }
  }
  return { code: "internal", message: "step context could not be prepared", retryable: false };
}
