// Per-run Pi session lifecycle. One run gets one private workspace and at most
// one createAgentSession call. The transcript is rebuilt from the recovery
// ledger (never snapshot.history), and prompt is only called for a new input
// or to continue after already-injected messages. The Go-owned model-step
// stream is the only model path; no provider credentials are read here.

import { mkdir, mkdtemp, rm } from "node:fs/promises";
import { join } from "node:path";
import {
  DefaultResourceLoader,
  ModelRuntime,
  SessionManager,
  SettingsManager,
  createAgentSession,
  type AgentSession,
  type FileEntry,
  type SessionEntry,
  type ToolDefinition,
} from "@earendil-works/pi-coding-agent";
import type { AssistantMessage } from "@earendil-works/pi-ai";
import type { ThinkingLevel } from "@earendil-works/pi-agent-core";
import { BridgeError } from "../bridge.js";
import type { Lease, Snapshot, Usage as WireUsage } from "../frames.js";
import { CheckpointGate } from "../loop/host/checkpoint.js";
import { EventOutbox } from "../loop/host/events.js";
import { createModelStream } from "../loop/pi/model-adapter.js";
import type { ModelStepBridge, RunModelStream, RunModelStreamFactory } from "../loop/pi/model-port.js";
import {
  PI_API_ID,
  PI_BRIDGE_BASE_URL,
  PI_PROVIDER_ID,
  buildPiRestoreEntries,
  appendRecoveredToolResultEntries,
} from "../loop/pi/pi-recovery.js";
import { assistantTurnsOnBranch, planRecovery, recoveryText, type RecoveryPlan } from "../loop/host/recovery.js";
import { candidateFromPiCompaction } from "../loop/pi/pi-compaction.js";
import { buildPiToolDefinitions } from "../loop/pi/pi-tools.js";
import { RunFailure, toTerminalError } from "./run-error.js";
import type { RunOutcome, RunSession } from "./run-types.js";
import { pendingBatchInfo, ToolTurnCoordinator } from "../loop/host/tools.js";

/** Same recovery-only continuation input the earlier Pi runner used. */
export const CONTINUATION_PROMPT = "请继续（恢复上次中断的步骤）。";

export interface AssistantFinalState {
  text: string;
  stopReason: string;
  errorMessage?: string;
}

export interface PiContextUsage {
  tokens: number | null;
  contextWindow: number;
  percent: number | null;
}

export interface PiCompactionOutcome {
  summary: string;
  firstKeptEntryId: string;
  tokensBefore: number;
  estimatedTokensAfter?: number;
}

export interface PiSessionHandle {
  prompt(text: string): Promise<void>;
  abort(): Promise<void>;
  dispose(): void;
  finalAssistant(): AssistantFinalState | undefined;
  /** R10 native compaction hooks; omitted by narrow test fakes. */
  contextUsage?(): PiContextUsage | null;
  compact?(): Promise<PiCompactionOutcome>;
  branchEntryIds?(): string[];
}

export interface OpenPiSessionInput {
  snapshot: Snapshot;
  cwd: string;
  agentDir: string;
  stream: RunModelStream;
  restoreEntries: SessionEntry[];
  /** Optional runtime-only system prompt; never part of the frozen wire snapshot. */
  systemPrompt?: string;
  /** R09 frozen tool definitions registered with Pi. */
  customTools?: ToolDefinition[];
  toolNames?: string[];
}

export type PiSessionHost = (input: OpenPiSessionInput) => Promise<PiSessionHandle>;

function wrapAgentSession(session: AgentSession): PiSessionHandle {
  return {
    async prompt(text: string): Promise<void> {
      await session.prompt(text, { expandPromptTemplates: false });
    },
    async abort(): Promise<void> {
      await session.abort();
    },
    dispose(): void {
      session.dispose();
    },
    finalAssistant(): AssistantFinalState | undefined {
      const messages = session.state.messages;
      for (let index = messages.length - 1; index >= 0; index--) {
        const message = messages[index];
        if (!message || message.role !== "assistant") continue;
        const assistant = message as AssistantMessage;
        const texts: string[] = [];
        for (const part of assistant.content) {
          if (part.type === "text") texts.push(part.text);
        }
        return {
          text: texts.join(""),
          stopReason: assistant.stopReason,
          ...(assistant.errorMessage !== undefined ? { errorMessage: assistant.errorMessage } : {}),
        };
      }
      return undefined;
    },
    contextUsage(): PiContextUsage | null {
      const usage = session.getSessionStats().contextUsage;
      if (!usage) return null;
      return { tokens: usage.tokens, contextWindow: usage.contextWindow, percent: usage.percent };
    },
    async compact(): Promise<PiCompactionOutcome> {
      const result = await session.compact();
      return {
        summary: result.summary,
        firstKeptEntryId: result.firstKeptEntryId,
        tokensBefore: result.tokensBefore,
        ...(result.estimatedTokensAfter !== undefined ? { estimatedTokensAfter: result.estimatedTokensAfter } : {}),
      };
    },
    branchEntryIds(): string[] {
      return session.sessionManager.getBranch().map((entry) => entry.id);
    },
  };
}

/**
 * Production host: creates the Pi SDK session once. The model runtime is
 * isolated to the run's agentDir and has no network catalog refresh; the only
 * provider is the Go-owned model-step bridge injected by the caller.
 */
export const openRealPiSession: PiSessionHost = async (input: OpenPiSessionInput): Promise<PiSessionHandle> => {
  const { snapshot, cwd, agentDir, stream } = input;
  const modelId = snapshot.model.id;
  const reasoningLevel = snapshot.reasoning_level;
  const runtime = await ModelRuntime.create({
    modelsPath: null,
    refreshOnCreate: false,
    allowModelNetwork: false,
    authPath: join(agentDir, "auth.json"),
  });
  runtime.registerProvider(PI_PROVIDER_ID, {
    name: "bashArt agent bridge",
    api: PI_API_ID,
    baseUrl: PI_BRIDGE_BASE_URL,
    models: [
      {
        id: modelId,
        name: modelId,
        api: PI_API_ID,
        reasoning: reasoningLevel !== undefined,
        input: ["text"],
        cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 },
        contextWindow: snapshot.model.context_window,
        maxTokens: snapshot.model.max_output_tokens,
      },
    ],
    streamSimple: stream.streamSimple,
  } as never);
  await runtime.setRuntimeApiKey(PI_PROVIDER_ID, "bashart-agent-bridge-internal");
  const model = runtime.getModel(PI_PROVIDER_ID, modelId);
  if (!model) throw new RunFailure("internal", "Pi model runtime did not resolve the snapshot model");

  const settingsManager = SettingsManager.create(cwd, agentDir);
  settingsManager.setRetryEnabled(false);
  // Keep Pi auto-compaction disabled: threshold compaction is driven
  // explicitly after a turn so the checkpoint can be confirmed through Go
  // before it becomes authoritative.
  settingsManager.applyOverrides({ compaction: { enabled: false } });
  const resourceLoader = new DefaultResourceLoader({
    cwd,
    agentDir,
    settingsManager,
    // No host/global discovery: only the caller-supplied runtime-only
    // systemPrompt (when present) may enter, so nothing leaks in from disk.
    // The model stream likewise ignores transcript system messages and only
    // forwards the explicit runtime-only `systemPrompt` as `request.system`.
    noExtensions: true,
    noSkills: true,
    noPromptTemplates: true,
    noThemes: true,
    noContextFiles: true,
    systemPrompt: input.systemPrompt ?? "",
  });
  await resourceLoader.reload();

  // Session id is generated by Pi's in-memory manager: protocol ids may use
  // characters Pi does not accept for a session id, and nothing is persisted.
  const sessionManager = SessionManager.inMemory(cwd, undefined, input.restoreEntries as FileEntry[]);
  const { session } = await createAgentSession({
    cwd,
    agentDir,
    model,
    modelRuntime: runtime,
    sessionManager,
    settingsManager,
    resourceLoader,
    noTools: "all",
    tools: input.toolNames ?? [],
    customTools: input.customTools ?? [],
    ...(reasoningLevel !== undefined ? { thinkingLevel: reasoningLevel as ThinkingLevel } : {}),
  });
  return wrapAgentSession(session);
};

export interface PiRunSessionOptions {
  snapshot: Snapshot;
  bridge: ModelStepBridge;
  lease: Lease;
  workRoot: string;
  /** Optional runtime-only system prompt; never part of the frozen wire snapshot. */
  systemPrompt?: string;
  createModelStream?: RunModelStreamFactory;
  host?: PiSessionHost;
  /** Context usage percentage that triggers one confirmed native compaction. */
  compactionThresholdPercent?: number;
  /** Approval poll interval while a tool call waits; the lease is kept renewed. */
  approvalPollMs?: number;
}

export class PiRunSession implements RunSession {
  private readonly options: PiRunSessionOptions;
  private started = false;
  private disposed = false;
  private workDir: string | undefined;
  private handle: PiSessionHandle | undefined;
  private modelStream: RunModelStream | undefined;
  private outbox: EventOutbox | undefined;
  private checkpointGate: CheckpointGate | undefined;
  private tools: ToolTurnCoordinator | undefined;

  constructor(options: PiRunSessionOptions) {
    this.options = options;
  }

  async execute(signal: AbortSignal): Promise<RunOutcome> {
    if (this.disposed) throw new Error("PiRunSession is disposed");
    if (this.started) throw new Error("PiRunSession.execute may be called only once per run");
    this.started = true;
    if (signal.aborted) return { status: "canceled" };

    const snapshot = this.options.snapshot;
    let plan: RecoveryPlan;
    let restoreEntries: SessionEntry[];
    let customTools: ToolDefinition[] | undefined;
    try {
      plan = planRecovery(snapshot);
      restoreEntries = buildPiRestoreEntries(snapshot, plan);
      this.checkpointGate = new CheckpointGate(plan.checkpoint);

      const eventMethod = this.options.bridge.events;
      if (eventMethod) {
        this.outbox = new EventOutbox({
          bridge: {
            events: (lease, events, sig) => eventMethod.call(this.options.bridge, lease, events, sig),
          },
          lease: this.options.lease,
          runId: this.options.lease.run_id,
          initialConfirmedSeq: snapshot.recovery?.confirmed_seq ?? 0,
        });
      }

      if (snapshot.tools.length > 0) {
        const toolBatchMethod = this.options.bridge.toolBatch;
        const toolAdvanceMethod = this.options.bridge.toolAdvance;
        if (!toolBatchMethod || !toolAdvanceMethod) {
          throw new RunFailure("internal", "run declares tools, but the tool port is not wired in this worker build");
        }
        const bridge = this.options.bridge;
        this.tools = new ToolTurnCoordinator({
          bridge: {
            toolBatch: (lease, batchId, stepId, calls, sig) =>
              toolBatchMethod.call(bridge, lease, batchId, stepId, calls, sig),
            toolAdvance: (lease, batchId, afterIndex, sig) =>
              toolAdvanceMethod.call(bridge, lease, batchId, afterIndex, sig),
          },
          lease: this.options.lease,
          snapshot,
          signal,
          ...(this.outbox ? { outbox: this.outbox } : {}),
          ...(this.options.approvalPollMs !== undefined ? { approvalPollMs: this.options.approvalPollMs } : {}),
        });
        customTools = buildPiToolDefinitions(snapshot, this.tools);
      }

      if (plan.pendingToolCalls.length > 0) {
        if (!this.tools) {
          throw new RunFailure("tool_call_mismatch", "recovered run has tool calls without results; no tool port is wired");
        }
        const info = pendingBatchInfo(snapshot.run_id, plan);
        if (!info) throw new RunFailure("tool_call_mismatch", "pending tool calls have no resumable batch");
        const resumed = await this.tools.resumeBatch(info);
        if (this.tools.failure) {
          const failure = this.tools.failure;
          throw new RunFailure(failure.code, failure.message, failure.retryable);
        }
        appendRecoveredToolResultEntries(
          restoreEntries,
          info.batchId,
          info.calls,
          resumed.results,
          info.afterIndex,
          resumed.disposition,
        );
      }
    } catch (error) {
      const failure = toTerminalError(error);
      return { status: "failed", error: { code: failure.code, message: failure.message } };
    }

    try {
      await mkdir(this.options.workRoot, { recursive: true, mode: 0o700 });
      this.workDir = await mkdtemp(join(this.options.workRoot, "run-"));
      const cwd = join(this.workDir, "cwd");
      const agentDir = join(this.workDir, "agent");
      await mkdir(cwd, { recursive: true, mode: 0o700 });
      await mkdir(agentDir, { recursive: true, mode: 0o700 });
      const systemPrompt =
        typeof this.options.systemPrompt === "string" && this.options.systemPrompt.trim() !== ""
          ? this.options.systemPrompt
          : undefined;
      const createStream = this.options.createModelStream ?? createModelStream;
      const modelStream = createStream({
        bridge: this.options.bridge,
        lease: this.options.lease,
        snapshot,
        signal,
        firstStepIndex: assistantTurnsOnBranch(plan),
        ...(systemPrompt !== undefined ? { systemPrompt } : {}),
        ...(this.outbox ? { events: this.outbox } : {}),
        ...(this.tools
          ? {
              onToolCalls: (stepId: string, stepIndex: number, calls: import("../frames.js").ToolCall[]) =>
                this.tools?.registerModelToolCalls(stepId, stepIndex, calls),
            }
          : {}),
      });
      this.modelStream = modelStream;
      const host = this.options.host ?? openRealPiSession;
      this.handle = await host({
        snapshot,
        cwd,
        agentDir,
        stream: modelStream,
        restoreEntries,
        ...(systemPrompt !== undefined ? { systemPrompt } : {}),
        ...(customTools ? { customTools } : {}),
        ...(snapshot.tools.length > 0 ? { toolNames: snapshot.tools.map((tool) => tool.name) } : {}),
      });
    } catch (error) {
      const failure = toTerminalError(error);
      return { status: "failed", error: { code: failure.code, message: failure.message } };
    }

    const handle = this.handle;
    this.tools?.setAbortHandler(() => {
      void handle.abort().catch(() => undefined);
    });
    const abortListener = (): void => {
      void handle.abort().catch(() => undefined);
    };
    if (signal.aborted) {
      await this.abortQuietly();
      return { status: "canceled" };
    }
    signal.addEventListener("abort", abortListener, { once: true });
    try {
      if (plan.alreadyInjectedInput) {
        const last = plan.restored.at(-1);
        if (last && last.role === "assistant" && (last.tool_calls?.length ?? 0) === 0) {
          // The run already received its final assistant answer before the
          // previous worker died. Do not inject the user message a second time.
          return { status: "succeeded", finalText: recoveryText(last.content) };
        }
        await handle.prompt(CONTINUATION_PROMPT);
      } else {
        await handle.prompt(snapshot.input.text);
      }
      if (signal.aborted) return { status: "canceled" };
      if (this.outbox) {
        await this.outbox.flush(signal);
        if (this.outbox.pendingCount > 0) {
          throw new RunFailure("unavailable", "events were not confirmed by the server", true);
        }
      }
      if (signal.aborted) return { status: "canceled" };
      if (this.tools?.failure) {
        return { status: "failed", error: { code: this.tools.failure.code, message: this.tools.failure.message } };
      }
      const outcome = this.outcomeOf(handle);
      if (outcome.status !== "succeeded") return outcome;
      return await this.maybeCompact(handle, signal, outcome);
    } catch (error) {
      if (signal.aborted || (error instanceof BridgeError && error.code === "canceled")) {
        return { status: "canceled" };
      }
      if (this.tools?.failure) {
        return { status: "failed", error: { code: this.tools.failure.code, message: this.tools.failure.message } };
      }
      const streamFailure = this.modelStream?.failure();
      if (streamFailure) return { status: "failed", error: { code: streamFailure.code, message: streamFailure.message } };
      const failure = toTerminalError(error);
      return { status: "failed", error: { code: failure.code, message: failure.message } };
    } finally {
      signal.removeEventListener("abort", abortListener);
    }
  }

  /**
   * Post-turn native Pi compaction, confirmed through compaction.request. Only
   * after the server accepts the candidate does the checkpoint advance; a
   * rejected/stale answer fails the run and leaves the previous checkpoint
   * untouched. No compaction is attempted without a server-side bridge.
   */
  private async maybeCompact(
    handle: PiSessionHandle,
    signal: AbortSignal,
    outcome: Extract<RunOutcome, { status: "succeeded" }>,
  ): Promise<RunOutcome> {
    if (!handle.contextUsage || !handle.compact || !handle.branchEntryIds) return outcome;
    const compactionMethod = this.options.bridge.compaction;
    if (!compactionMethod || !this.checkpointGate) return outcome;
    const usage = handle.contextUsage();
    if (!usage || usage.tokens === null || usage.contextWindow <= 0) return outcome;
    const percent = usage.percent ?? (usage.tokens / usage.contextWindow) * 100;
    const threshold = this.options.compactionThresholdPercent ?? 85;
    if (!(percent >= threshold)) return outcome;

    const branchEntryIds = handle.branchEntryIds();
    let result: PiCompactionOutcome;
    try {
      result = await handle.compact();
    } catch (error) {
      if (signal.aborted) return { status: "canceled" };
      if (error instanceof Error && /nothing to compact|already compacted/i.test(error.message)) return outcome;
      const streamFailure = this.modelStream?.failure();
      if (streamFailure) return { status: "failed", error: { code: streamFailure.code, message: streamFailure.message } };
      const failure = toTerminalError(error);
      return { status: "failed", error: { code: failure.code, message: failure.message } };
    }
    if (signal.aborted) return { status: "canceled" };
    const candidate = candidateFromPiCompaction({
      runId: this.options.lease.run_id,
      summary: result.summary,
      firstKeptEntryId: result.firstKeptEntryId,
      tokensBefore: result.tokensBefore,
      ...(result.estimatedTokensAfter !== undefined ? { tokensAfter: result.estimatedTokensAfter } : {}),
      branchEntryIds,
    });
    const confirmedSeq = this.outbox?.confirmedSeq ?? 0;
    await this.checkpointGate.submit(
      { compaction: (lease, id, reason, checkpoint, sig) => compactionMethod.call(this.options.bridge, lease, id, reason, checkpoint, sig) },
      this.options.lease,
      candidate,
      confirmedSeq,
      signal,
    );
    return outcome;
  }

  private outcomeOf(handle: PiSessionHandle): RunOutcome {
    const last = handle.finalAssistant();
    if (!last) {
      const streamFailure = this.modelStream?.failure();
      if (streamFailure) return { status: "failed", error: { code: streamFailure.code, message: streamFailure.message } };
      return { status: "failed", error: { code: "internal", message: "Pi session ended without an assistant message" } };
    }
    if (last.stopReason === "aborted") return { status: "canceled" };
    if (last.stopReason === "error") {
      const streamFailure = this.modelStream?.failure();
      if (streamFailure) return { status: "failed", error: { code: streamFailure.code, message: streamFailure.message } };
      return {
        status: "failed",
        error: { code: "internal", message: last.errorMessage ?? "model call failed" },
      };
    }
    if (last.stopReason === "toolUse") {
      return {
        status: "failed",
        error: { code: "invalid_value", message: "Pi session ended on a tool-use message without a settled tool batch" },
      };
    }
    if (last.stopReason === "pending" || last.stopReason === "deferred") {
      return { status: "failed", error: { code: "internal", message: "Pi session ended without a settled assistant message" } };
    }
    return { status: "succeeded", finalText: last.text };
  }

  private async abortQuietly(): Promise<void> {
    try {
      await this.handle?.abort();
    } catch {
      // Local abort is best effort; the lease layer owns the failure reason.
    }
  }

  usage(): WireUsage | undefined {
    return this.modelStream?.usage?.();
  }

  async dispose(): Promise<void> {
    if (this.disposed) return;
    this.disposed = true;
    const handle = this.handle;
    this.handle = undefined;
    try {
      handle?.dispose();
    } catch {
      // Session disposal must not keep the temporary workspace alive.
    }
    const dir = this.workDir;
    this.workDir = undefined;
    if (dir) {
      try {
        await rm(dir, { recursive: true, force: true });
      } catch {
        // The workspace lives under the run root; cleanup failures are not terminal.
      }
    }
  }
}

export function createPiRunSession(options: PiRunSessionOptions): RunSession {
  return new PiRunSession(options);
}
