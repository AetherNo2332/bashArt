// Host-side cross-process LoopProvider. One run spawns one Node child running
// loop/pi/worker-entry.ts over stdio NDJSON; no pool, no network listener.
// The child receives only the explicit environment whitelist and cwd=work_dir.

import { spawn as nodeSpawn, type ChildProcessWithoutNullStreams } from "node:child_process";
import { fileURLToPath } from "node:url";
import {
  LOOP_SCHEMA_VERSION,
  type HelloOkFrame,
  type LoopCapabilities,
  type LoopOutcome,
  type LoopRunInput,
} from "../contract/generated.js";
import type { LoopHost, LoopProvider } from "../contract/ports.js";
import { RpcChannel, type RpcIncomingRequest } from "../rpc/channel.js";
import { RpcProtocolError, RpcRemoteError, clipRpcMessage, rpcErrorFromUnknown } from "../rpc/errors.js";
import { lineWriterForStream } from "../rpc/transport.js";
import { toTerminalError } from "../../worker/run-error.js";

export const PI_PROCESS_PROVIDER_ID = "pi-process";
export const DEFAULT_WORKER_ENTRY = fileURLToPath(new URL("../pi/worker-entry.js", import.meta.url));

/** Explicit minimal child environment keys. Credentials/DB/platform env must not cross. */
export const CHILD_ENV_KEYS = [
  "PATH",
  "HOME",
  "USERPROFILE",
  "TMPDIR",
  "TEMP",
  "TMP",
  "LANG",
  "LC_ALL",
  "LC_CTYPE",
  "TZ",
  "SYSTEMROOT",
  "WINDIR",
  "COMSPEC",
  "PATHEXT",
] as const;

export function buildChildEnv(sourceEnv: NodeJS.ProcessEnv = process.env): NodeJS.ProcessEnv {
  const env: NodeJS.ProcessEnv = {};
  for (const key of CHILD_ENV_KEYS) {
    const value = sourceEnv[key];
    if (value !== undefined) env[key] = value;
  }
  return env;
}

export interface ProcessLoopProviderOptions {
  /** Test/alternative entry script. Production defaults to loop/pi/worker-entry.js. */
  workerEntry?: string;
  nodeExecutable?: string;
  /** Source env to filter through CHILD_ENV_KEYS; defaults to process.env. */
  sourceEnv?: NodeJS.ProcessEnv;
  abortGraceMs?: number;
  closeTimeoutMs?: number;
  helloTimeoutMs?: number;
  maxLineBytes?: number;
  /** Expected provider_id in hello_ok. Default "pi". */
  providerId?: string;
  /** Diagnostics hook; stderr is always drained and never parsed as RPC. */
  onStderr?: (chunk: string) => void;
}

const PI_CAPABILITIES: LoopCapabilities = {
  tool_ordering: "sequential",
  durable_session: "none",
  resume_from_transcript: true,
  compaction: "external",
  parallel_tool_calls: false,
};

function positiveMs(value: number | undefined, fallback: number, name: string): number {
  const resolved = value ?? fallback;
  if (!Number.isSafeInteger(resolved) || resolved < 0 || resolved > 600_000) {
    throw new Error(`${name} must be an integer in [0, 600000]`);
  }
  return resolved;
}

function waitForClose(closed: Promise<void>, timeoutMs: number): Promise<boolean> {
  if (timeoutMs <= 0) return Promise.resolve(false);
  return new Promise<boolean>((resolve) => {
    let settled = false;
    const timer = setTimeout(() => {
      if (settled) return;
      settled = true;
      resolve(false);
    }, timeoutMs);
    timer.unref?.();
    void closed.then(() => {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      resolve(true);
    });
  });
}

export class ProcessLoopProvider implements LoopProvider {
  readonly id = PI_PROCESS_PROVIDER_ID;
  readonly capabilities: LoopCapabilities = { ...PI_CAPABILITIES };
  private readonly options: ProcessLoopProviderOptions;

  constructor(options: ProcessLoopProviderOptions = {}) {
    this.options = options;
    positiveMs(options.abortGraceMs, 1000, "abortGraceMs");
    positiveMs(options.closeTimeoutMs, 1000, "closeTimeoutMs");
    positiveMs(options.helloTimeoutMs, 30_000, "helloTimeoutMs");
  }

  async run(input: LoopRunInput, host: LoopHost, signal: AbortSignal): Promise<LoopOutcome> {
    if (signal.aborted) return { status: "canceled" };
    const entry = this.options.workerEntry ?? DEFAULT_WORKER_ENTRY;
    let child: ChildProcessWithoutNullStreams;
    try {
      child = nodeSpawn(this.options.nodeExecutable ?? process.execPath, [entry], {
        cwd: input.work_dir,
        env: buildChildEnv(this.options.sourceEnv ?? process.env),
        stdio: ["pipe", "pipe", "pipe"],
        windowsHide: true,
        shell: false,
      }) as ChildProcessWithoutNullStreams;
    } catch (error) {
      const failure = rpcErrorFromUnknown(error);
      return { status: "failed", code: failure.code, message: failure.message };
    }

    let closed = false;
    let exitCode: number | null = null;
    let exitSignal: NodeJS.Signals | null = null;
    let spawnError: Error | undefined;
    let aborted = false;
    let abortTimer: ReturnType<typeof setTimeout> | undefined;
    let stderrTail = "";
    let channel: RpcChannel | undefined;
    let resolveClosed: (() => void) | undefined;
    const closedPromise = new Promise<void>((resolve) => {
      resolveClosed = resolve;
    });
    const clearAbortTimer = (): void => {
      if (abortTimer !== undefined) {
        clearTimeout(abortTimer);
        abortTimer = undefined;
      }
    };
    child.once("close", (code, exit) => {
      closed = true;
      exitCode = code;
      exitSignal = exit;
      clearAbortTimer();
      resolveClosed?.();
    });
    child.stderr.setEncoding("utf8");
    child.stderr.on("data", (chunk: string) => {
      stderrTail = (stderrTail + chunk).slice(-2048);
      this.options.onStderr?.(chunk);
    });
    child.stderr.on("error", () => undefined);
    child.once("error", (error: Error) => {
      spawnError = error;
      channel?.fail(
        new RpcProtocolError("unavailable", `loop provider process error: ${error.message}`),
      );
    });

    const abortGraceMs = positiveMs(this.options.abortGraceMs, 1000, "abortGraceMs");
    const closeTimeoutMs = positiveMs(this.options.closeTimeoutMs, 1000, "closeTimeoutMs");
    const helloTimeoutMs = positiveMs(this.options.helloTimeoutMs, 30_000, "helloTimeoutMs");
    const scheduleAbortKill = (): void => {
      if (abortTimer !== undefined || closed) return;
      abortTimer = setTimeout(() => {
        abortTimer = undefined;
        if (!closed) child.kill("SIGKILL");
      }, abortGraceMs);
      abortTimer.unref?.();
    };
    const onAbort = (): void => {
      aborted = true;
      const reason = signal.reason instanceof Error ? signal.reason.message : "aborted by host";
      void channel?.notifyAbort(reason).catch(() => undefined);
      scheduleAbortKill();
    };

    const handleChildRequest = async (frame: RpcIncomingRequest): Promise<void> => {
      if (!channel) throw new RpcProtocolError("internal", "RPC channel is not ready");
      switch (frame.type) {
        case "model_turn": {
          const result = await host.modelTurn(frame.input, signal);
          await channel.respondModelTurn(frame.rpc_id, result);
          return;
        }
        case "execute_tool": {
          const result = await host.executeTool(frame.input, signal);
          await channel.respondExecuteTool(frame.rpc_id, result);
          return;
        }
        case "compact": {
          if (!host.compact) {
            await channel.respondError(frame.rpc_id, {
              code: "invalid_value",
              message: "host compaction port is unavailable",
            });
            return;
          }
          await host.compact(frame.request, signal);
          await channel.respondCompact(frame.rpc_id);
          return;
        }
        default:
          throw new RpcProtocolError("invalid_frame", `unexpected child request ${frame.type}`);
      }
    };

    channel = new RpcChannel({
      input: child.stdout,
      writeLine: lineWriterForStream(child.stdin),
      incomingTypes: [
        "hello_ok",
        "run_outcome",
        "rpc_result",
        "rpc_error",
        "model_turn",
        "execute_tool",
        "compact",
      ],
      idPrefix: "host",
      ...(this.options.maxLineBytes !== undefined ? { maxLineBytes: this.options.maxLineBytes } : {}),
      onRequest: (frame) => handleChildRequest(frame),
      onFatal: () => {
        if (!closed) child.kill("SIGKILL");
      },
    });
    child.stdin.on("error", (error: Error) => {
      channel?.fail(
        new RpcProtocolError("unavailable", `loop provider stdin error: ${error.message}`),
      );
    });

    signal.addEventListener("abort", onAbort, { once: true });
    if (signal.aborted) onAbort();
    try {
      const hello = await channel.requestHello(helloTimeoutMs);
      this.validateHello(hello);
      if (aborted || signal.aborted) {
        throw new RpcProtocolError("canceled", "run aborted before run_start");
      }
      const outcomeFrame = await channel.requestRunStart(
        input,
        typeof host.compact === "function",
      );
      const outcome = outcomeFrame.outcome;
      if (!closed) {
        const exited = await waitForClose(closedPromise, closeTimeoutMs);
        if (!exited && !closed) child.kill("SIGKILL");
        if (!closed) await closedPromise;
      }
      if (aborted || signal.aborted) return { status: "canceled" };
      if (exitSignal !== null || exitCode !== 0) {
        return {
          status: "failed",
          code: "internal",
          message: clipRpcMessage(
            `loop provider exited after run_outcome (exit code=${exitCode ?? "none"} signal=${exitSignal ?? "none"})`,
          ),
        };
      }
      return outcome;
    } catch (error) {
      if (aborted || signal.aborted) {
        if (!closed) {
          scheduleAbortKill();
          await closedPromise;
        }
        return { status: "canceled" };
      }
      if (!closed) {
        child.kill("SIGKILL");
        await closedPromise;
      }
      const mapped = rpcErrorFromUnknown(error);
      const exit = `exit code=${exitCode ?? "none"} signal=${exitSignal ?? "none"}`;
      const stderr = stderrTail.trim();
      return {
        status: "failed",
        code: mapped.code,
        message: clipRpcMessage(
          `${mapped.message} (provider ${exit}${spawnError ? `; spawn=${spawnError.message}` : ""}${stderr ? `; stderr=${stderr}` : ""})`,
        ),
      };
    } finally {
      signal.removeEventListener("abort", onAbort);
      clearAbortTimer();
      channel.dispose();
      if (!closed) {
        child.kill("SIGKILL");
        await closedPromise;
      }
    }
  }

  private validateHello(hello: HelloOkFrame): void {
    if (hello.protocol !== LOOP_SCHEMA_VERSION) {
      throw new RpcProtocolError(
        "unsupported_version",
        `provider answered with protocol ${JSON.stringify(hello.protocol)}`,
      );
    }
    const expectedProviderId = this.options.providerId ?? "pi";
    if (hello.provider_id !== expectedProviderId) {
      throw new RpcProtocolError(
        "invalid_frame",
        `provider_id ${JSON.stringify(hello.provider_id)} does not match expected ${JSON.stringify(expectedProviderId)}`,
      );
    }
    for (const key of Object.keys(this.capabilities) as Array<keyof LoopCapabilities>) {
      if (hello.capabilities[key] !== this.capabilities[key]) {
        throw new RpcProtocolError(
          "invalid_frame",
          `provider capability ${key}=${JSON.stringify(hello.capabilities[key])} does not match required ${JSON.stringify(this.capabilities[key])}`,
        );
      }
    }
  }
}

export function createProcessLoopProvider(options: ProcessLoopProviderOptions = {}): ProcessLoopProvider {
  return new ProcessLoopProvider(options);
}
