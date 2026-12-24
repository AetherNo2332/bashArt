// Stream-line writing with explicit broken-pipe / backpressure handling.

import type { Writable } from "node:stream";
import { RpcProtocolError } from "./errors.js";

export type RawLineWrite = (line: string, callback: (error?: Error | null) => void) => unknown;

export function lineWriterFromWrite(raw: RawLineWrite): (line: string) => Promise<void> {
  return async (line: string): Promise<void> => {
    await new Promise<void>((resolve, reject) => {
      let settled = false;
      const finish = (error?: unknown): void => {
        if (settled) return;
        settled = true;
        if (error !== undefined && error !== null) {
          reject(new RpcProtocolError("unavailable", `RPC write failed: ${error instanceof Error ? error.message : String(error)}`));
        } else {
          resolve();
        }
      };
      try {
        raw(line, (error) => finish(error));
      } catch (error) {
        finish(error);
      }
    });
  };
}

export function lineWriterForStream(stream: Writable): (line: string) => Promise<void> {
  const raw: RawLineWrite = (line, callback) => {
    if (stream.destroyed || !stream.writable) {
      throw new RpcProtocolError("unavailable", "RPC output stream is not writable");
    }
    return stream.write(line, "utf8", callback);
  };
  return lineWriterFromWrite(raw);
}
