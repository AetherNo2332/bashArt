// Single-run provider-side RPC worker. Generic over LoopProvider and free of
// Pi imports; loop/pi/worker-entry.ts is the only Pi-specific launcher.

import type { Readable } from "node:stream";
import {
  LOOP_SCHEMA_VERSION,
  type HelloFrame,
  type RunStartFrame,
} from "../contract/generated.js";
import type { LoopHost, LoopProvider } from "../contract/ports.js";
import { RpcChannel, type RpcIncomingRequest } from "./channel.js";
import { RpcProtocolError, rpcErrorFromUnknown } from "./errors.js";

export interface ServeLoopProviderOptions {
  input: Readable;
  writeLine: (line: string) => Promise<void>;
  maxLineBytes?: number;
  idPrefix?: string;
}

export interface LoopRpcWorker {
  readonly channel: RpcChannel;
  /** Resolves after the single run's response frame has been flushed. */
  readonly done: Promise<void>;
  dispose(): void;
}

export function serveLoopProvider(
  provider: LoopProvider,
  options: ServeLoopProviderOptions,
): LoopRpcWorker {
  let helloCompleted = false;
  let runStarted = false;
  let runController: AbortController | undefined;
  let settleDone: (() => void) | undefined;
  let failDone: ((error: unknown) => void) | undefined;
  let settled = false;
  const done = new Promise<void>((resolve, reject) => {
    settleDone = () => {
      if (settled) return;
      settled = true;
      resolve();
    };
    failDone = (error) => {
      if (settled) return;
      settled = true;
      reject(error);
    };
  });

  const finishRun = (): void => {
    settleDone?.();
  };

  const channel = new RpcChannel({
    input: options.input,
    writeLine: options.writeLine,
    incomingTypes: ["hello", "run_start", "abort", "rpc_result", "rpc_error"],
    idPrefix: options.idPrefix ?? "provider",
    ...(options.maxLineBytes !== undefined ? { maxLineBytes: options.maxLineBytes } : {}),
    onRequest: (frame: RpcIncomingRequest, ch: RpcChannel) => {
      if (frame.type === "hello") {
        void handleHello(frame, ch);
      } else if (frame.type === "run_start") {
        void handleRunStart(frame, ch);
      } else if (frame.type === "abort") {
        runController?.abort(new Error(frame.reason ?? "aborted by host"));
      }
    },
    onFatal: (error) => {
      runController?.abort(error);
      failDone?.(error);
    },
  });

  async function handleHello(frame: HelloFrame, ch: RpcChannel): Promise<void> {
    if (helloCompleted) {
      await ch.respondError(frame.rpc_id, {
        code: "invalid_value",
        message: "hello was already completed for this worker",
      });
      return;
    }
    if (frame.protocol !== LOOP_SCHEMA_VERSION) {
      await ch.respondError(frame.rpc_id, {
        code: "unsupported_version",
        message: `unsupported loop RPC protocol ${JSON.stringify(frame.protocol)}`,
      });
      return;
    }
    helloCompleted = true;
    await ch.respondHelloOk(frame.rpc_id, provider.id, provider.capabilities);
  }

  async function handleRunStart(frame: RunStartFrame, ch: RpcChannel): Promise<void> {
    if (!helloCompleted) {
      await ch.respondError(frame.rpc_id, {
        code: "invalid_value",
        message: "run_start requires a completed hello handshake",
      });
      return;
    }
    if (runStarted) {
      await ch.respondError(frame.rpc_id, {
        code: "invalid_value",
        message: "this loop provider worker accepts exactly one run_start",
      });
      return;
    }
    runStarted = true;
    const controller = new AbortController();
    runController = controller;
    const compactAvailable = frame.host_compaction_available !== false;
    const host: LoopHost = {
      modelTurn: async (input, signal) => {
        if (controller.signal.aborted || signal?.aborted) {
          throw new RpcProtocolError("canceled", "run stopped");
        }
        return await ch.requestModelTurn(input);
      },
      executeTool: async (input, signal) => {
        if (controller.signal.aborted || signal?.aborted) {
          throw new RpcProtocolError("canceled", "run stopped");
        }
        return await ch.requestExecuteTool(input);
      },
      ...(compactAvailable
        ? {
            compact: async (request, signal) => {
              if (controller.signal.aborted || signal?.aborted) {
                throw new RpcProtocolError("canceled", "run stopped");
              }
              await ch.requestCompact(request);
            },
          }
        : {}),
    };
    void (async () => {
      try {
        const outcome = await provider.run(frame.input, host, controller.signal);
        await ch.respondRunOutcome(frame.rpc_id, outcome);
      } catch (error) {
        if (!ch.isClosed) {
          try {
            await ch.respondError(frame.rpc_id, rpcErrorFromUnknown(error));
          } catch {
            // The parent closed the pipe; the channel/finally path owns exit.
          }
        }
      } finally {
        finishRun();
      }
    })();
  }

  return {
    channel,
    done,
    dispose: () => channel.dispose(),
  };
}
