// Worker service entrypoint. Reads the authoritative worker configuration,
// refuses to claim without it, and runs one lease scheduler whose claim loops
// reserve capacity before claiming. Shutdown stops new claims, lets active runs
// finish for the configured grace, then aborts local work without reporting a
// terminal outcome (the lease stays recoverable for another worker).

import { pathToFileURL } from "node:url";
import { resolve } from "node:path";
import { AgentBridge } from "./bridge.js";
import type { ClaimResult } from "./frames.js";
import { readWorkerConfig, type WorkerConfig } from "./worker/config.js";
import { RunEvents } from "./worker/event-scheduler.js";
import { describeError } from "./worker/run-error.js";
import { executeClaimedRun, type ExecuteClaimedRunOptions, type RunBridge } from "./worker/run.js";
import { runLeaseSessions, type ClaimBridge } from "./worker/session.js";
import { SchedulerConfigError, isNodeRuntimeConfigured, runNodeRuntime, type NodeRuntimeWiring } from "./scheduler/index.js";

export type { NodeRuntimeWiring };

export interface WorkerBridge extends RunBridge, ClaimBridge {
  claim(slotsFree: number, signal?: AbortSignal): Promise<ClaimResult>;
}

export interface WorkerRuntimeOptions {
  /** Test seams; production builds AgentBridge instances. */
  createBridge?: (config: WorkerConfig, index: number) => WorkerBridge;
  executeRun?: (options: ExecuteClaimedRunOptions) => Promise<void>;
  installSignals?: boolean;
  signal?: AbortSignal;
  log?: (line: string) => void;
  now?: () => number;
}

function detailSuffix(detail: Record<string, string | number | boolean | undefined> | undefined): string {
  if (!detail) return "";
  const parts: string[] = [];
  for (const [key, value] of Object.entries(detail)) {
    if (value === undefined) continue;
    parts.push(`${key}=${String(value).replace(/\s+/g, "_")}`);
  }
  return parts.length > 0 ? ` ${parts.join(" ")}` : "";
}

/**
 * Runs the worker until the scheduling signal aborts and all active runs have
 * settled. Returns "unconfigured" without creating a bridge when required
 * connection variables are absent; malformed configuration throws.
 */
export async function runWorker(
  env: Record<string, string | undefined>,
  options: WorkerRuntimeOptions = {},
): Promise<"unconfigured" | "drained"> {
  const config = readWorkerConfig(env);
  const log = options.log ?? ((line: string) => console.error(line));
  if (!config) {
    log("agent worker is not configured; no claim will be made");
    return "unconfigured";
  }

  const events = new RunEvents();
  const shutdown = new AbortController();
  const hardStop = new AbortController();
  let drainTimer: ReturnType<typeof setTimeout> | undefined;
  let stopping = false;

  const beginDrain = (reason: string): void => {
    if (stopping) {
      hardStop.abort(new Error("second shutdown signal"));
      return;
    }
    stopping = true;
    log(`agent worker draining: ${reason}`);
    shutdown.abort(new Error(reason));
    if (config.drainGraceMs <= 0) {
      hardStop.abort(new Error("drain grace is zero"));
      return;
    }
    drainTimer = setTimeout(() => {
      hardStop.abort(new Error("drain grace elapsed"));
    }, config.drainGraceMs);
  };

  const onSigint = (): void => beginDrain("SIGINT");
  const onSigterm = (): void => beginDrain("SIGTERM");
  const onExternalAbort = (): void => beginDrain("external stop");
  if (options.signal?.aborted) beginDrain("external stop");
  else options.signal?.addEventListener("abort", onExternalAbort, { once: true });
  if (options.installSignals !== false) {
    process.on("SIGINT", onSigint);
    process.on("SIGTERM", onSigterm);
  }

  const createBridge =
    options.createBridge ??
    ((cfg: WorkerConfig, _index: number): WorkerBridge =>
      new AgentBridge({
        baseUrl: cfg.endpoint,
        token: cfg.token,
        workerId: cfg.workerId,
        timeoutMs: cfg.requestTimeoutMs,
      }));
  const executeRun = options.executeRun ?? executeClaimedRun;

  try {
    await runLeaseSessions<WorkerBridge>({
      concurrency: config.concurrency,
      maxSessions: config.maxSessions,
      maxSessionsPerGroup: config.maxSessionsPerGroup,
      signal: shutdown.signal,
      createBridge: (index) => createBridge(config, index),
      run: (bridge, claim) =>
        executeRun({
          bridge,
          claim,
          workRoot: config.workRoot,
          stopSignal: hardStop.signal,
          ...(options.now ? { now: options.now } : {}),
          log: (event, detail) => log(`run ${claim.run_id} ${event}${detailSuffix(detail)}`),
        }),
      onError: (runId, error) => log(`agent worker error run=${runId} ${describeError(error)}`),
      events,
      pollIntervalMs: config.pollIntervalMs,
    });
  } finally {
    if (drainTimer !== undefined) clearTimeout(drainTimer);
    options.signal?.removeEventListener("abort", onExternalAbort);
    if (options.installSignals !== false) {
      process.off("SIGINT", onSigint);
      process.off("SIGTERM", onSigterm);
    }
  }
  log("agent worker drained");
  return "drained";
}

/**
 * Process entry: 0 = clean exit/unconfigured, 1 = runtime failure, 2 = bad config.
 *
 * When any Node-runtime (B02) environment variable is present the Node-owned
 * runtime is selected: private management handler (B07) + scheduler + Pi loop +
 * maintenance. B10 supplies the snapshot builder / management wiring through
 * `wiring` (the bare CLI entry fails closed with exit 2 until wired). Legacy
 * `BASHART_AGENT_ENDPOINT/TOKEN/WORKER_ID` configurations still use the old
 * `/internal-agent` worker loop until B13 removes it.
 */
export async function main(
  env: Record<string, string | undefined> = process.env,
  wiring: NodeRuntimeWiring = {},
): Promise<number> {
  if (isNodeRuntimeConfigured(env)) {
    try {
      await runNodeRuntime(env, wiring);
      return 0;
    } catch (error) {
      if (error instanceof SchedulerConfigError) {
        console.error(`agent node runtime configuration error: ${error.message}`);
        return 2;
      }
      console.error(`agent node runtime stopped: ${describeError(error)}`);
      return 1;
    }
  }
  let config: WorkerConfig | null;
  try {
    config = readWorkerConfig(env);
  } catch (error) {
    console.error(`agent worker configuration error: ${error instanceof Error ? error.message : "invalid configuration"}`);
    return 2;
  }
  if (!config) {
    console.error(
      "agent worker is not configured (BASHART_AGENT_ENDPOINT, BASHART_AGENT_TOKEN, BASHART_AGENT_WORKER_ID); refusing to claim",
    );
    return 0;
  }
  try {
    await runWorker(env);
    return 0;
  } catch (error) {
    console.error(`agent worker stopped: ${describeError(error)}`);
    return 1;
  }
}

function isMainModule(): boolean {
  const entry = process.argv[1];
  if (!entry) return false;
  try {
    return pathToFileURL(resolve(entry)).href === import.meta.url;
  } catch {
    return false;
  }
}

if (isMainModule()) {
  main().then(
    (code) => {
      process.exitCode = code;
    },
    (error: unknown) => {
      console.error(`agent worker fatal: ${describeError(error)}`);
      process.exitCode = 1;
    },
  );
}
