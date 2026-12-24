// Strict NDJSON framing for the local stdio RPC. This module has no Pi imports.

import type { RpcFrame } from "../contract/generated.js";
import { assertLoopContract, LoopContractError } from "../contract/validate.js";
import { RpcProtocolError } from "./errors.js";

export const DEFAULT_RPC_MAX_LINE_BYTES = 4 << 20;

/**
 * Splits a byte stream into complete NDJSON frames. Incomplete trailing lines
 * are rejected at the byte limit until a newline arrives; finish() rejects a
 * half-written line at EOF, and empty/malformed lines fail closed.
 */
export class NdjsonDecoder {
  private readonly maxLineBytes: number;
  private buffer = Buffer.alloc(0);
  private finished = false;

  constructor(options: { maxLineBytes?: number } = {}) {
    const limit = options.maxLineBytes ?? DEFAULT_RPC_MAX_LINE_BYTES;
    if (!Number.isSafeInteger(limit) || limit < 1) throw new Error("NDJSON line limit must be a positive integer");
    this.maxLineBytes = limit;
  }

  push(chunk: Buffer | Uint8Array | string): RpcFrame[] {
    if (this.finished) throw new RpcProtocolError("invalid_frame", "NDJSON decoder is already finished");
    const bytes = typeof chunk === "string" ? Buffer.from(chunk, "utf8") : Buffer.from(chunk);
    const combined = this.buffer.length === 0 ? bytes : Buffer.concat([this.buffer, bytes]);
    const frames: RpcFrame[] = [];
    let start = 0;
    for (;;) {
      const newline = combined.indexOf(0x0a, start);
      if (newline < 0) break;
      const rawLine = combined.subarray(start, newline);
      if (rawLine.length === 0) {
        throw new RpcProtocolError("invalid_frame", "empty NDJSON frame line");
      }
      if (rawLine.length > this.maxLineBytes) {
        throw new RpcProtocolError("invalid_frame", `NDJSON frame exceeds ${this.maxLineBytes} bytes`);
      }
      const lineBytes = rawLine.at(-1) === 0x0d ? rawLine.subarray(0, rawLine.length - 1) : rawLine;
      let line: string;
      try {
        line = new TextDecoder("utf-8", { fatal: true }).decode(lineBytes);
      } catch {
        throw new RpcProtocolError("invalid_frame", "NDJSON frame is not valid UTF-8");
      }
      frames.push(decodeRpcFrameLine(line));
      start = newline + 1;
    }
    const remaining = combined.subarray(start);
    if (remaining.length > this.maxLineBytes) {
      throw new RpcProtocolError("invalid_frame", `NDJSON frame exceeds ${this.maxLineBytes} bytes`);
    }
    this.buffer = remaining.length === 0 ? Buffer.alloc(0) : Buffer.from(remaining);
    return frames;
  }

  finish(): void {
    if (this.finished) return;
    this.finished = true;
    if (this.buffer.length > 0) {
      throw new RpcProtocolError("invalid_frame", "NDJSON stream ended with an incomplete frame");
    }
  }
}

export function encodeRpcFrame(frame: RpcFrame): string {
  try {
    assertLoopContract("RpcFrame", frame);
  } catch (error) {
    throw new RpcProtocolError("invalid_frame", error instanceof Error ? error.message : "invalid RPC frame");
  }
  return `${JSON.stringify(frame)}\n`;
}

export function decodeRpcFrameLine(line: string): RpcFrame {
  if (line.includes("\n") || line.includes("\r")) {
    throw new RpcProtocolError("invalid_frame", "RPC line must contain exactly one JSON value");
  }
  let value: unknown;
  try {
    value = JSON.parse(line);
  } catch {
    throw new RpcProtocolError("invalid_frame", "RPC line is not valid JSON");
  }
  if (typeof value !== "object" || value === null || Array.isArray(value)) {
    throw new RpcProtocolError("invalid_frame", "RPC frame must be a JSON object");
  }
  try {
    assertLoopContract("RpcFrame", value);
  } catch (error) {
    if (error instanceof LoopContractError) {
      throw new RpcProtocolError("invalid_frame", `invalid RPC frame: ${error.message}`);
    }
    throw error;
  }
  return value as RpcFrame;
}
