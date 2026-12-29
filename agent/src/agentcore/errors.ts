// Typed failures of the B09 agentcore. Every failure carries a stable
// machine-readable `code`; callers branch on the code, never on prose. The
// optional `bridgeCode`/`retryable` let B10 map a context failure onto the
// worker's BridgeError taxonomy without parsing messages.

import { PlatformError } from "../platform/index.js";
import { bridgeErrorFromPlatform } from "../scheduler/error-mapping.js";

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
  skill_not_allowed: { code: "invalid_value", retryable: false },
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

/**
 * Maps an AgentCoreError (or a classified PlatformError thrown while fetching
 * step context) onto the worker's `{code, message, retryable, retryAfterMs?}`
 * shape so B10 can `throw new BridgeError(...)` inside the runtime bridge.
 * Platform errors keep the same worker bridge classification the scheduler
 * runtime bridge uses for them, so lease loss/revocation still stops local
 * work. Unknown values are reported as internal.
 */
export function contextErrorToBridge(
  error: unknown,
): { code: string; message: string; retryable: boolean; retryAfterMs?: number } {
  if (error instanceof AgentCoreError) {
    return { code: error.bridgeCode, message: error.message, retryable: error.retryable };
  }
  if (error instanceof PlatformError) {
    // The runtime bridge owns the PlatformError -> BridgeError table (clip,
    // retryAfterMs, stop semantics). Reuse it so step-context failures keep the
    // exact same code/retryable classification as every other platform call.
    const mapped = bridgeErrorFromPlatform(error, "step context");
    return {
      code: mapped.error.code,
      message: mapped.error.message,
      retryable: mapped.error.retryable,
      ...(mapped.error.retryAfterMs !== undefined ? { retryAfterMs: mapped.error.retryAfterMs } : {}),
    };
  }
  return { code: "internal", message: "step context could not be prepared", retryable: false };
}
