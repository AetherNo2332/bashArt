// Classification of worker-side failures into the frozen terminal error shape.
// Messages are clipped and never include credentials or raw request frames.

import { BridgeError } from "../bridge.js";
import { FrameError, classOf, type ErrorCode } from "../protocol.js";
import { RecoveryError } from "../loop/host/recovery.js";

export interface TerminalErrorInfo {
  code: string;
  message: string;
  retryable: boolean;
}

/** A known, worker-detected stop condition (not an infrastructure crash). */
export class RunFailure extends Error {
  readonly code: string;
  readonly retryable: boolean | undefined;

  constructor(code: string, message: string, retryable?: boolean) {
    super(message);
    this.name = "RunFailure";
    this.code = code;
    this.retryable = retryable;
  }
}

export function clipMessage(message: string, max = 400): string {
  const flat = message.replace(/[\r\n\t]+/g, " ").trim();
  return flat.length <= max ? flat : `${flat.slice(0, max - 1)}…`;
}

function safeMessage(message: string, fallback: string): string {
  return clipMessage(message) || fallback;
}

export function isKnownErrorCode(code: string): code is ErrorCode {
  return classOf(code) !== "";
}

export function normalizeErrorCode(code: string): string {
  return isKnownErrorCode(code) ? code : "internal";
}

function recoveryErrorCode(code: string): string {
  switch (code) {
    case "missing_recovery":
      return "missing_field";
    case "unsupported_recovery_format":
      return "unsupported_version";
    case "broken_link":
      return "broken_link";
    case "tool_call_mismatch":
      return "tool_call_mismatch";
    default:
      return "invalid_value";
  }
}

export function toTerminalError(error: unknown): TerminalErrorInfo {
  if (error instanceof RunFailure) {
    const code = normalizeErrorCode(error.code);
    return {
      code,
      message: safeMessage(error.message, "run failed"),
      retryable: error.retryable ?? classOf(code) === "retryable",
    };
  }
  if (error instanceof RecoveryError) {
    return { code: normalizeErrorCode(recoveryErrorCode(error.code)), message: safeMessage(error.message, "recovery failed"), retryable: false };
  }
  if (error instanceof BridgeError) {
    const code = normalizeErrorCode(error.code);
    return { code, message: safeMessage(error.message, "worker bridge failed"), retryable: error.retryable };
  }
  if (error instanceof FrameError) {
    const code = normalizeErrorCode(error.code);
    return { code, message: safeMessage(error.message, "invalid frame"), retryable: classOf(code) === "retryable" };
  }
  if (error instanceof Error) {
    return { code: "internal", message: safeMessage(error.message || error.name, "worker internal error"), retryable: false };
  }
  return { code: "internal", message: "worker internal error", retryable: false };
}

/** Short log-safe summary: no stack, no tokens, no frame payloads. */
export function describeError(error: unknown): string {
  if (error instanceof BridgeError) return `${error.code}: ${clipMessage(error.message, 200)}`;
  if (error instanceof Error) return `${error.name}: ${clipMessage(error.message, 200)}`;
  return "unknown error";
}
