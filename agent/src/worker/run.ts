// Lease-bound run coordinator. A claimed control lease gets a renewing
// LeaseKeeper, one snapshot fetch, at most one session loop, and a terminal
// report only while that lease is still alive. Lease loss / cancel / drain
// abort local work immediately and always release the workspace afterwards.

import { BridgeError } from "../bridge.js";
import type { Claim, Lease, Snapshot, TerminalResult } from "../frames.js";
import { classOf } from "../protocol.js";
import type { RunnerBridge } from "./runner-contract.js";
import { LeaseKeeper, type LeaseTimers } from "./lease.js";
import type { LoopProvider } from "../loop/contract/ports.js";
import { HostLoopSession } from "../loop/host/run-session.js";
import { RunFailure, clipMessage, toTerminalError } from "./run-error.js";
import type { RunOutcome, RunSession } from "./run-types.js";

export interface RunBridge extends RunnerBridge {
  cancel(lease: Lease, reason: string, signal?: AbortSignal): Promise<import("../frames.js").CancelResult>;
  /**
   * Optional runtime-only policy sink: the runner hands the resolved policy to
   * the bridge so the tool runtime can enforce the per-run read budget and use
   * the frozen skill version pins. Never persisted in the snapshot.
   */
  setRuntimePolicy?(policy: RunRuntimePolicy): void;
}

/**
 * Runtime-only policy for one run. Neither field is part of the frozen wire
 * Snapshot schema or `snapshotJson`; both are resolved from the live platform
 * profile for this execution and passed down to the session/model turn.
 */
export interface RunRuntimePolicy {
  /** Optional runtime-only system prompt; never part of the frozen wire snapshot. */
  systemPrompt?: string;
  /** Current policy per-step tool-call ceiling; never part of the frozen snapshot. */
  maxToolCallsPerStep?: number;
  /** Frozen per-run skill.file.read call budget; never part of the frozen snapshot. */
  maxReadCallsPerRun?: number;
  /** Frozen send-time skill version pins (`skillId -> versionId`); never re-resolved. */
  skillVersions?: Readonly<Record<string, string>>;
}

export interface RunSessionFactoryInput extends RunRuntimePolicy {
  bridge: RunBridge;
  lease: Lease;
  snapshot: Snapshot;
  workRoot: string;
}

export type RunSessionFactory = (input: RunSessionFactoryInput) => RunSession;

export type RunLog = (event: string, detail?: Record<string, string | number | boolean | undefined>) => void;

export interface ExecuteClaimedRunOptions {
  bridge: RunBridge;
  claim: Claim;
  workRoot: string;
  /** Optional pre-resolved runtime-only system prompt; never part of the frozen wire snapshot. */
  systemPrompt?: string;
  /** Optional pre-resolved current-policy tool-call ceiling; never part of the frozen snapshot. */
  maxToolCallsPerStep?: number;
  /** Optional pre-resolved per-run skill.file.read budget; never part of the frozen snapshot. */
  maxReadCallsPerRun?: number;
  /** Optional pre-resolved frozen skill version pins; never part of the frozen snapshot. */
  skillVersions?: Readonly<Record<string, string>>;
  /**
   * Async runtime-policy resolver, used when no pre-resolved policy was passed
   * (e.g. worker restart / takeover / cache eviction). It reads the current
   * platform policy and validates the run's frozen skill ids. Any fields it
   * returns take precedence over pre-resolved values. Running inside
   * `executeClaimedRun` ensures non-retryable failures such as
   * `skill_not_allowed` settle cleanly to terminal `failed` instead of looping.
   */
  resolveRuntimePolicy?: (input: {
    snapshot: Snapshot;
    lease: Lease;
    signal?: AbortSignal;
  }) => Promise<RunRuntimePolicy | undefined>;
  /**
   * Hard-stop signal fired once the drain grace has elapsed. It only aborts
   * local work: the run stays recoverable (no terminal/cancel write).
   */
  stopSignal?: AbortSignal;
  /** Test seams. Production uses the injected loop provider and HostLoopSession. */
  createSession?: RunSessionFactory;
  /** Injected loop provider for the default HostLoopSession factory. */
  loopProvider?: LoopProvider;
  /** Approval poll interval for the default HostLoopSession tool coordinator. */
  approvalPollMs?: number;
  now?: () => number;
  timers?: LeaseTimers;
  renewEveryMs?: number;
  /** Bounded idempotent retry of terminal writes on retryable bridge errors. */
  terminalMaxAttempts?: number;
  terminalRetryDelayMs?: number;
  log?: RunLog;
}

type StopKind = "canceled" | "lease_lost" | "shutdown" | undefined;

function defaultSessionFactory(
  input: RunSessionFactoryInput,
  provider: LoopProvider | undefined,
  approvalPollMs: number | undefined,
): RunSession {
  if (!provider) throw new RunFailure("internal", "loop provider is not configured");
  return new HostLoopSession({
    snapshot: input.snapshot,
    bridge: input.bridge,
    lease: input.lease,
    workRoot: input.workRoot,
    provider,
    ...(approvalPollMs !== undefined ? { approvalPollMs } : {}),
    ...(input.systemPrompt !== undefined ? { systemPrompt: input.systemPrompt } : {}),
    ...(input.maxToolCallsPerStep !== undefined ? { maxToolCallsPerStep: input.maxToolCallsPerStep } : {}),
  });
}

/**
 * Executes one claimed lease to completion and reports exactly one outcome.
 * The caller (runLeaseSessions) owns the scheduling slot; this function owns
 * the lease keeper and the per-run workspace.
 */
export async function executeClaimedRun(options: ExecuteClaimedRunOptions): Promise<void> {
  const { bridge, claim, workRoot } = options;
  const log: RunLog = options.log ?? (() => {});
  const now = options.now ?? Date.now;
  const lease: Lease = { run_id: claim.run_id, lease_id: claim.lease_id, fence: claim.fence };
  const expiry = Date.parse(claim.lease_expires_at);
  const ttlMs = Number.isFinite(expiry) ? expiry - now() : Number.NaN;
  if (!Number.isFinite(ttlMs) || ttlMs <= 0) {
    log("lease expired before start", { run_id: claim.run_id });
    return;
  }

  const keeper = new LeaseKeeper({
    bridge,
    lease,
    ttlMs,
    ...(options.timers ? { timers: options.timers } : {}),
    ...(options.renewEveryMs !== undefined ? { renewEveryMs: options.renewEveryMs } : {}),
  });
  const stopSignal = options.stopSignal;
  const requestSignal = stopSignal ? AbortSignal.any([keeper.signal, stopSignal]) : keeper.signal;
  const terminalRetry = {
    stopSignal,
    maxAttempts: Math.max(1, Math.min(10, Math.floor(options.terminalMaxAttempts ?? 3))),
    delayMs: Math.max(0, Math.floor(options.terminalRetryDelayMs ?? 100)),
  };

  const stopKind = (): StopKind => {
    if (stopSignal?.aborted) return "shutdown";
    if (!keeper.signal.aborted) return undefined;
    const reason = keeper.signal.reason;
    if (reason instanceof BridgeError && reason.code === "canceled") return "canceled";
    return "lease_lost";
  };

  let session: RunSession | undefined;
  let snapshot: Snapshot | undefined;
  let outcome: RunOutcome | undefined;
  let runError: unknown;

  keeper.start();
  try {
    snapshot = await bridge.snapshot(lease, requestSignal);
    if (snapshot.run_id !== claim.run_id) {
      throw new RunFailure("invalid_frame", "snapshot run_id does not match the claimed run");
    }
    if (stopKind() !== undefined) return;
    if (snapshot.cancel_requested) return;

    let runtimePolicy: RunRuntimePolicy = {
      ...(options.systemPrompt !== undefined ? { systemPrompt: options.systemPrompt } : {}),
      ...(options.maxToolCallsPerStep !== undefined ? { maxToolCallsPerStep: options.maxToolCallsPerStep } : {}),
      ...(options.maxReadCallsPerRun !== undefined ? { maxReadCallsPerRun: options.maxReadCallsPerRun } : {}),
      ...(options.skillVersions !== undefined ? { skillVersions: options.skillVersions } : {}),
    };
    if (options.resolveRuntimePolicy) {
      const resolved = await options.resolveRuntimePolicy({ snapshot, lease, signal: requestSignal });
      if (stopKind() !== undefined) return;
      if (resolved !== undefined) runtimePolicy = { ...runtimePolicy, ...resolved };
    }
    bridge.setRuntimePolicy?.(runtimePolicy);

    const factory =
      options.createSession ??
      ((input: RunSessionFactoryInput) => defaultSessionFactory(input, options.loopProvider, options.approvalPollMs));
    session = factory({
      bridge,
      lease,
      snapshot,
      workRoot,
      ...(runtimePolicy.systemPrompt !== undefined ? { systemPrompt: runtimePolicy.systemPrompt } : {}),
      ...(runtimePolicy.maxToolCallsPerStep !== undefined
        ? { maxToolCallsPerStep: runtimePolicy.maxToolCallsPerStep }
        : {}),
      ...(runtimePolicy.maxReadCallsPerRun !== undefined
        ? { maxReadCallsPerRun: runtimePolicy.maxReadCallsPerRun }
        : {}),
      ...(runtimePolicy.skillVersions !== undefined ? { skillVersions: runtimePolicy.skillVersions } : {}),
    });
    outcome = await session.execute(requestSignal);
  } catch (error) {
    runError = error;
  } finally {
    try {
      const kind = stopKind();
      let cancelRequested = snapshot?.cancel_requested === true;
      if (kind === "canceled") cancelRequested = true;
      const usage = session?.usage?.();
      const lastUsage = session?.lastUsage?.();
      const lastChatUsage = session?.lastChatUsage?.();
      const usageBreakdown = session?.usageBreakdown?.();
      const usageField = {
        ...(usage ? { usage } : {}),
        ...(lastUsage ? { last_usage: lastUsage } : {}),
        ...(lastChatUsage ? { last_chat_usage: lastChatUsage } : {}),
        ...(usageBreakdown ? { usage_breakdown: usageBreakdown } : {}),
      };

      if (cancelRequested) {
        try {
          await bridge.cancel(lease, "canceled");
        } catch (error) {
          log("cancel report failed", { run_id: lease.run_id, error: clipMessage(String(error instanceof Error ? error.message : error)) });
        }
      } else if (kind !== undefined) {
        log("run stopped without terminal report", { run_id: lease.run_id, reason: kind });
      } else if (runError !== undefined) {
        const failure = toTerminalError(runError);
        await reportTerminal(bridge, lease, {
          status: "failed",
          error: { code: failure.code, message: failure.message || "run failed", retryable: failure.retryable },
          ...usageField,
        }, log, terminalRetry);
      } else if (outcome?.status === "succeeded") {
        // The wire frame rejects an empty final_text; success with no text is
        // still a valid terminal status (final_text is optional).
        const terminalInput =
          outcome.finalText === ""
            ? { status: "succeeded" as const, ...usageField }
            : { status: "succeeded" as const, final_text: outcome.finalText, ...usageField };
        await reportTerminal(bridge, lease, terminalInput, log, terminalRetry);
      } else if (outcome?.status === "failed") {
        const code = toTerminalError(new RunFailure(outcome.error.code, outcome.error.message)).code;
        await reportTerminal(bridge, lease, {
          status: "failed",
          error: {
            code,
            message: clipMessage(outcome.error.message) || "run failed",
            retryable: classOf(code) === "retryable",
          },
          ...usageField,
        }, log, terminalRetry);
      } else if (outcome?.status === "canceled") {
        try {
          await bridge.cancel(lease, "canceled");
        } catch (error) {
          log("cancel report failed", { run_id: lease.run_id, error: clipMessage(String(error instanceof Error ? error.message : error)) });
        }
      } else {
        await reportTerminal(bridge, lease, {
          status: "failed",
          error: { code: "internal", message: "run ended without an outcome", retryable: false },
          ...usageField,
        }, log, terminalRetry);
      }
    } finally {
      if (session) {
        try {
          await session.dispose();
        } catch (error) {
          log("session cleanup failed", { run_id: lease.run_id, error: clipMessage(String(error instanceof Error ? error.message : error)) });
        }
      }
      keeper.stop();
    }
  }
}

async function reportTerminal(
  bridge: RunBridge,
  lease: Lease,
  input: Parameters<RunBridge["terminal"]>[1],
  log: RunLog,
  retry: { stopSignal?: AbortSignal; maxAttempts: number; delayMs: number },
): Promise<TerminalResult | undefined> {
  for (let attempt = 1; ; attempt++) {
    try {
      const result = await bridge.terminal(lease, input);
      if (result.status !== input.status) {
        log("terminal already settled with a different status", {
          run_id: lease.run_id,
          requested: input.status,
          settled: result.status,
        });
      }
      return result;
    } catch (error) {
      const retryable = error instanceof BridgeError && error.retryable;
      if (!retryable || attempt >= retry.maxAttempts || retry.stopSignal?.aborted) {
        log("terminal report failed", { run_id: lease.run_id, error: clipMessage(String(error instanceof Error ? error.message : error)) });
        return undefined;
      }
      const delay = retry.delayMs * attempt;
      log("terminal report retry scheduled", { run_id: lease.run_id, attempt, retry_after_ms: delay });
      if (delay > 0) await waitForRetry(delay, retry.stopSignal);
      if (retry.stopSignal?.aborted) {
        log("terminal report failed", { run_id: lease.run_id, error: "worker stopped during terminal retry" });
        return undefined;
      }
    }
  }
}

function waitForRetry(ms: number, signal?: AbortSignal): Promise<void> {
  if (ms <= 0 || signal?.aborted) return Promise.resolve();
  return new Promise<void>((resolve) => {
    let done = false;
    const finish = (): void => {
      if (done) return;
      done = true;
      clearTimeout(timer);
      signal?.removeEventListener("abort", finish);
      resolve();
    };
    const timer = setTimeout(finish, ms);
    signal?.addEventListener("abort", finish, { once: true });
  });
}
