// Closed RPC errors. The wire error shape is the generated RpcError DTO; these
// classes only carry it through host/provider control flow without Pi types.

import type { ErrorCode, RpcError } from "../contract/generated.js";
import { toTerminalError } from "../../worker/run-error.js";

export class RpcProtocolError extends Error {
  readonly code: ErrorCode;

  constructor(code: ErrorCode, message: string) {
    super(message);
    this.name = "RpcProtocolError";
    this.code = code;
  }
}

export class RpcRemoteError extends Error {
  readonly code: ErrorCode;
  readonly retryable: boolean | undefined;
  readonly rpcError: RpcError;

  constructor(error: RpcError) {
    super(error.message);
    this.name = "RpcRemoteError";
    this.code = error.code;
    this.retryable = error.retryable;
    this.rpcError = { ...error };
  }
}

export function clipRpcMessage(message: string, max = 400): string {
  const flat = message.replace(/[\r\n\t]+/g, " ").trim();
  if (flat === "") return "RPC failure";
  return flat.length <= max ? flat : `${flat.slice(0, max - 1)}…`;
}

export function rpcErrorFromUnknown(error: unknown): RpcError {
  if (error instanceof RpcRemoteError) return { ...error.rpcError };
  if (error instanceof RpcProtocolError) {
    return { code: error.code, message: clipRpcMessage(error.message) };
  }
  const terminal = toTerminalError(error);
  return {
    code: terminal.code as ErrorCode,
    message: clipRpcMessage(terminal.message),
    ...(terminal.retryable ? { retryable: true } : {}),
  };
}
