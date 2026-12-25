// RPC endpoint with strict NDJSON framing, directional frame validation,
// 1:1 rpc_id request/response matching and broken-pipe propagation.

import type { Readable } from "node:stream";
import {
  LOOP_SCHEMA_VERSION,
  type AbortFrame,
  type CompactFrame,
  type CompactionRequest,
  type ExecuteToolFrame,
  type ExecuteToolInput,
  type HelloFrame,
  type HelloOkFrame,
  type LoopCapabilities,
  type LoopOutcome,
  type LoopRunInput,
  type ModelTurnFrame,
  type ModelTurnInput,
  type ModelTurnResult,
  type RpcError,
  type RpcErrorFrame,
  type RpcFrame,
  type RpcResultFrame,
  type RunOutcomeFrame,
  type RunStartFrame,
  type ToolResult,
} from "../contract/generated.js";
import { encodeRpcFrame, NdjsonDecoder, DEFAULT_RPC_MAX_LINE_BYTES } from "./ndjson.js";
import { RpcProtocolError, RpcRemoteError, rpcErrorFromUnknown } from "./errors.js";

export type RpcRequestFrame =
  | HelloFrame
  | RunStartFrame
  | ModelTurnFrame
  | ExecuteToolFrame
  | CompactFrame;
export type RpcIncomingRequest = RpcRequestFrame | AbortFrame;
export type RpcResponseFrame = HelloOkFrame | RunOutcomeFrame | RpcResultFrame | RpcErrorFrame;
type Expectation = "hello" | "run_start" | "model_turn" | "execute_tool" | "compact";

interface PendingRequest {
  expectation: Expectation;
  resolve: (value: unknown) => void;
  reject: (error: unknown) => void;
  timer: ReturnType<typeof setTimeout> | undefined;
}

interface IncomingRequest {
  expectation: Expectation;
}

export interface RpcChannelOptions {
  input: Readable;
  writeLine: (line: string) => Promise<void>;
  /** Closed direction allow-list: a peer may only send these frame types. */
  incomingTypes: readonly RpcFrame["type"][];
  onRequest: (frame: RpcIncomingRequest, channel: RpcChannel) => void | Promise<void>;
  onFatal?: (error: RpcProtocolError) => void;
  idPrefix?: string;
  maxLineBytes?: number;
}

function isResponseFrame(frame: RpcFrame): frame is RpcResponseFrame {
  return (
    frame.type === "hello_ok" ||
    frame.type === "run_outcome" ||
    frame.type === "rpc_result" ||
    frame.type === "rpc_error"
  );
}

function isRequestFrame(frame: RpcIncomingRequest): frame is RpcRequestFrame {
  return frame.type !== "abort";
}

export class RpcChannel {
  private readonly options: RpcChannelOptions;
  private readonly decoder: NdjsonDecoder;
  private readonly allowedTypes: ReadonlySet<string>;
  private readonly pending = new Map<string, PendingRequest>();
  private readonly incoming = new Map<string, IncomingRequest>();
  private readonly seenIncomingIds = new Set<string>();
  private nextId = 0;
  private closed = false;
  private disposed = false;
  private fatalError: RpcProtocolError | undefined;
  private inputEnded = false;
  private writeChain: Promise<void> = Promise.resolve();

  private readonly onData = (chunk: Buffer | Uint8Array | string): void => {
    if (this.closed || this.disposed) return;
    try {
      for (const frame of this.decoder.push(chunk)) this.ingest(frame);
    } catch (error) {
      this.failProtocol(this.asProtocolError(error));
    }
  };

  private readonly onEnd = (): void => {
    if (this.closed || this.disposed) return;
    this.inputEnded = true;
    try {
      this.decoder.finish();
    } catch (error) {
      this.failProtocol(this.asProtocolError(error));
      return;
    }
    if (this.pending.size > 0) {
      this.failProtocol(new RpcProtocolError("unavailable", "RPC input ended before pending responses arrived"));
      return;
    }
    this.closed = true;
  };

  private readonly onError = (error: unknown): void => {
    if (this.closed || this.disposed) return;
    this.failProtocol(
      new RpcProtocolError(
        "unavailable",
        `RPC input failed: ${error instanceof Error ? error.message : String(error)}`,
      ),
    );
  };

  private readonly onClose = (): void => {
    if (this.closed || this.disposed || this.inputEnded) return;
    this.failProtocol(new RpcProtocolError("unavailable", "RPC input closed before the run completed"));
  };

  constructor(options: RpcChannelOptions) {
    this.options = options;
    this.allowedTypes = new Set(options.incomingTypes);
    this.decoder = new NdjsonDecoder({
      maxLineBytes: options.maxLineBytes ?? DEFAULT_RPC_MAX_LINE_BYTES,
    });
    options.input.on("data", this.onData);
    options.input.on("end", this.onEnd);
    options.input.on("error", this.onError);
    options.input.on("close", this.onClose);
  }

  get isClosed(): boolean {
    return this.closed || this.disposed;
  }

  get error(): RpcProtocolError | undefined {
    return this.fatalError;
  }

  /** External transport/spawn failure path: reject pending work and stop ingest. */
  fail(error: RpcProtocolError): void {
    this.failProtocol(error);
  }

  /** Explicit cleanup; rejects any still-pending requests. */
  dispose(): void {
    if (this.disposed) return;
    this.disposed = true;
    this.closed = true;
    this.rejectPending(new RpcProtocolError("unavailable", "RPC channel disposed"));
    this.options.input.off("data", this.onData);
    this.options.input.off("end", this.onEnd);
    this.options.input.off("error", this.onError);
    this.options.input.off("close", this.onClose);
  }

  private asProtocolError(error: unknown): RpcProtocolError {
    return error instanceof RpcProtocolError
      ? error
      : new RpcProtocolError("invalid_frame", error instanceof Error ? error.message : String(error));
  }

  private failProtocol(error: RpcProtocolError): void {
    if (this.fatalError !== undefined || this.disposed) return;
    this.fatalError = error;
    this.closed = true;
    this.rejectPending(error);
    this.options.onFatal?.(error);
  }

  private rejectPending(error: RpcProtocolError): void {
    for (const [id, pending] of this.pending) {
      if (pending.timer !== undefined) clearTimeout(pending.timer);
      this.pending.delete(id);
      pending.reject(error);
    }
  }

  private nextRpcId(): string {
    for (;;) {
      this.nextId += 1;
      const id = `${this.options.idPrefix ?? "rpc"}_${this.nextId}`;
      if (!this.pending.has(id) && !this.incoming.has(id) && !this.seenIncomingIds.has(id)) return id;
    }
  }

  private enqueueWrite(frame: RpcFrame): Promise<void> {
    const line = encodeRpcFrame(frame);
    const task = this.writeChain.then(async () => {
      if (this.closed || this.disposed) {
        throw new RpcProtocolError("unavailable", "RPC channel is closed");
      }
      await this.options.writeLine(line);
    });
    this.writeChain = task.catch(() => undefined);
    return task.catch((error: unknown) => {
      const protocolError = this.asProtocolError(error);
      this.failProtocol(protocolError);
      throw protocolError;
    });
  }

  private request<T>(
    frame: RpcRequestFrame,
    expectation: Expectation,
    resolver: (frame: RpcResponseFrame) => T,
    timeoutMs?: number,
  ): Promise<T> {
    if (this.closed || this.disposed) {
      return Promise.reject(new RpcProtocolError("unavailable", "RPC channel is closed"));
    }
    return new Promise<T>((resolve, reject) => {
      let timer: ReturnType<typeof setTimeout> | undefined;
      if (timeoutMs !== undefined) {
        timer = setTimeout(() => {
          if (this.pending.delete(frame.rpc_id)) {
            reject(new RpcProtocolError("unavailable", `RPC request ${frame.rpc_id} timed out after ${timeoutMs}ms`));
          }
        }, timeoutMs);
        timer.unref?.();
      }
      this.pending.set(frame.rpc_id, {
        expectation,
        resolve: (value) => resolve(resolver(value as RpcResponseFrame)),
        reject,
        timer,
      });
      void this.enqueueWrite(frame).catch((error: unknown) => {
        const pending = this.pending.get(frame.rpc_id);
        if (!pending) return;
        if (pending.timer !== undefined) clearTimeout(pending.timer);
        this.pending.delete(frame.rpc_id);
        pending.reject(error);
      });
    });
  }

  requestHello(timeoutMs?: number): Promise<HelloOkFrame> {
    const frame: HelloFrame = {
      type: "hello",
      rpc_id: this.nextRpcId(),
      protocol: LOOP_SCHEMA_VERSION,
    };
    return this.request(frame, "hello", (response) => {
      if (response.type !== "hello_ok") throw new RpcProtocolError("invalid_frame", "hello must answer hello_ok");
      return response;
    }, timeoutMs);
  }

  requestRunStart(
    input: LoopRunInput,
    hostCompactionAvailable: boolean,
    timeoutMs?: number,
  ): Promise<RunOutcomeFrame> {
    const frame: RunStartFrame = {
      type: "run_start",
      rpc_id: this.nextRpcId(),
      host_compaction_available: hostCompactionAvailable,
      input,
    };
    return this.request(frame, "run_start", (response) => {
      if (response.type !== "run_outcome") throw new RpcProtocolError("invalid_frame", "run_start must answer run_outcome");
      return response;
    }, timeoutMs);
  }

  requestModelTurn(input: ModelTurnInput): Promise<ModelTurnResult> {
    const frame: ModelTurnFrame = { type: "model_turn", rpc_id: this.nextRpcId(), input };
    return this.request(frame, "model_turn", (response) => {
      if (response.type !== "rpc_result" || response.result.kind !== "model_turn") {
        throw new RpcProtocolError("invalid_frame", "model_turn response has the wrong result kind");
      }
      return response.result.value;
    });
  }

  requestExecuteTool(input: ExecuteToolInput): Promise<ToolResult> {
    const frame: ExecuteToolFrame = { type: "execute_tool", rpc_id: this.nextRpcId(), input };
    return this.request(frame, "execute_tool", (response) => {
      if (response.type !== "rpc_result" || response.result.kind !== "execute_tool") {
        throw new RpcProtocolError("invalid_frame", "execute_tool response has the wrong result kind");
      }
      return response.result.value;
    });
  }

  requestCompact(request: CompactionRequest): Promise<void> {
    const frame: CompactFrame = { type: "compact", rpc_id: this.nextRpcId(), request };
    return this.request(frame, "compact", (response) => {
      if (
        response.type !== "rpc_result" ||
        response.result.kind !== "compact" ||
        response.result.ok !== true
      ) {
        throw new RpcProtocolError("invalid_frame", "compact response has the wrong result shape");
      }
    });
  }

  async notifyAbort(reason?: string): Promise<void> {
    const frame: AbortFrame = {
      type: "abort",
      rpc_id: this.nextRpcId(),
      ...(reason !== undefined ? { reason } : {}),
    };
    await this.enqueueWrite(frame);
  }

  private ingest(frame: RpcFrame): void {
    if (!this.allowedTypes.has(frame.type)) {
      throw new RpcProtocolError("invalid_frame", `unexpected incoming frame type ${frame.type}`);
    }
    if (isResponseFrame(frame)) {
      this.settleResponse(frame);
      return;
    }
    if (this.seenIncomingIds.has(frame.rpc_id) || this.incoming.has(frame.rpc_id) || this.pending.has(frame.rpc_id)) {
      throw new RpcProtocolError("invalid_frame", `duplicate or in-use rpc_id ${frame.rpc_id}`);
    }
    this.seenIncomingIds.add(frame.rpc_id);
    if (isRequestFrame(frame)) {
      this.incoming.set(frame.rpc_id, { expectation: frame.type as Expectation });
    }
    void Promise.resolve()
      .then(() => this.options.onRequest(frame, this))
      .catch((error: unknown) => {
        if (this.closed || this.disposed) return;
        if (isRequestFrame(frame) && this.incoming.has(frame.rpc_id)) {
          void this.respondError(frame.rpc_id, rpcErrorFromUnknown(error)).catch(() => undefined);
        } else {
          this.failProtocol(this.asProtocolError(error));
        }
      });
  }

  private settleResponse(frame: RpcResponseFrame): void {
    const pending = this.pending.get(frame.rpc_id);
    if (!pending) {
      throw new RpcProtocolError("invalid_frame", `unexpected RPC response rpc_id ${frame.rpc_id}`);
    }
    if (frame.type === "rpc_error") {
      this.retirePending(frame.rpc_id, pending);
      pending.reject(new RpcRemoteError(frame.error));
      return;
    }
    let value: unknown;
    if (pending.expectation === "hello") {
      if (frame.type !== "hello_ok") {
        throw new RpcProtocolError("invalid_frame", `hello was answered by ${frame.type}`);
      }
      value = frame;
    } else if (pending.expectation === "run_start") {
      if (frame.type !== "run_outcome") {
        throw new RpcProtocolError("invalid_frame", `run_start was answered by ${frame.type}`);
      }
      value = frame;
    } else {
      if (frame.type !== "rpc_result" || frame.result.kind !== pending.expectation) {
        throw new RpcProtocolError(
          "invalid_frame",
          `RPC response kind does not match pending ${pending.expectation}`,
        );
      }
      value = frame;
    }
    this.retirePending(frame.rpc_id, pending);
    pending.resolve(value);
  }

  private retirePending(id: string, pending: PendingRequest): void {
    if (pending.timer !== undefined) clearTimeout(pending.timer);
    this.pending.delete(id);
  }

  private assertIncoming(rpcId: string, expectation?: Expectation): IncomingRequest {
    const incoming = this.incoming.get(rpcId);
    if (!incoming) throw new RpcProtocolError("invalid_frame", `no pending incoming RPC request ${rpcId}`);
    if (expectation !== undefined && incoming.expectation !== expectation) {
      throw new RpcProtocolError(
        "invalid_frame",
        `incoming ${incoming.expectation} request ${rpcId} cannot be answered as ${expectation}`,
      );
    }
    return incoming;
  }

  async respondHelloOk(rpcId: string, providerId: string, capabilities: LoopCapabilities): Promise<void> {
    this.assertIncoming(rpcId, "hello");
    this.incoming.delete(rpcId);
    await this.enqueueWrite({
      type: "hello_ok",
      rpc_id: rpcId,
      protocol: LOOP_SCHEMA_VERSION,
      provider_id: providerId,
      capabilities,
    });
  }

  async respondRunOutcome(rpcId: string, outcome: LoopOutcome): Promise<void> {
    this.assertIncoming(rpcId, "run_start");
    this.incoming.delete(rpcId);
    await this.enqueueWrite({ type: "run_outcome", rpc_id: rpcId, outcome });
  }

  async respondModelTurn(rpcId: string, value: ModelTurnResult): Promise<void> {
    await this.respondResult(rpcId, { kind: "model_turn", value });
  }

  async respondExecuteTool(rpcId: string, value: ToolResult): Promise<void> {
    await this.respondResult(rpcId, { kind: "execute_tool", value });
  }

  async respondCompact(rpcId: string): Promise<void> {
    await this.respondResult(rpcId, { kind: "compact", ok: true });
  }

  private async respondResult(rpcId: string, result: RpcResultFrame["result"]): Promise<void> {
    this.assertIncoming(rpcId, result.kind);
    this.incoming.delete(rpcId);
    await this.enqueueWrite({ type: "rpc_result", rpc_id: rpcId, result });
  }

  async respondError(rpcId: string, error: RpcError): Promise<void> {
    this.assertIncoming(rpcId);
    this.incoming.delete(rpcId);
    await this.enqueueWrite({ type: "rpc_error", rpc_id: rpcId, error: { ...error } });
  }
}
