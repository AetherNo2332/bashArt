// TypeScript Pi implementation of LoopProvider. One run opens at most one
// in-memory Pi session in the host-created work_dir and owns Pi-specific
// configuration, tool definitions, restoration and compaction candidate
// generation. Workspace creation/cleanup and all authoritative state remain in
// loop/host/run-session.ts.

import { mkdir } from "node:fs/promises";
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
import { BridgeError } from "../../bridge.js";
import type { Lease, Snapshot, Usage as WireUsage } from "../../frames.js";
import type { CompactionIdentityRef, LoopOutcome, LoopRunInput } from "../contract/generated.js";
import type { LoopHost, LoopProvider } from "../contract/ports.js";
import { HostLoopSession, type HostLoopSessionOptions } from "../host/run-session.js";
import { createHostModelStream } from "./model-adapter.js";
import type { ModelStepBridge, RunModelStream } from "./model-port.js";
import { candidateFromPiCompaction, neutralCompactionCandidate } from "./pi-compaction.js";
import {
  PI_API_ID,
  PI_BRIDGE_BASE_URL,
  PI_PROVIDER_ID,
  buildPiSessionEntriesFromLoopInput,
} from "./pi-recovery.js";
import { buildPiToolDefinitions } from "./pi-tools.js";
import { RunFailure, toTerminalError } from "../../worker/run-error.js";
import type { RunSession } from "../../worker/run-types.js";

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
  contextUsage?(): PiContextUsage | null;
  compact?(): Promise<PiCompactionOutcome>;
  branchEntryIds?(): string[];
  branchEntries?(): Array<{ id: string; type: string }>;
}

export interface OpenPiSessionInput {
  model: { id: string; contextWindow: number; maxOutputTokens: number };
  reasoningLevel?: string;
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
    branchEntries(): Array<{ id: string; type: string }> {
      return session.sessionManager.getBranch().map((entry) => ({ id: entry.id, type: entry.type }));
    },
  };
}

/**
 * Production host: creates the Pi SDK session once. The model runtime is
 * isolated to the run's agentDir and has no network catalog refresh; the only
 * provider is the Go-owned model-step bridge injected by the caller.
 */
export const openRealPiSession: PiSessionHost = async (input: OpenPiSessionInput): Promise<PiSessionHandle> => {
  const { cwd, agentDir, stream } = input;
  const modelId = input.model.id;
  const reasoningLevel = input.reasoningLevel;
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
        contextWindow: input.model.contextWindow,
        maxTokens: input.model.maxOutputTokens,
      },
    ],
    streamSimple: stream.streamSimple,
  } as never);
  await runtime.setRuntimeApiKey(PI_PROVIDER_ID, "bashart-agent-bridge-internal");
  const model = runtime.getModel(PI_PROVIDER_ID, modelId);
  if (!model) throw new RunFailure("internal", "Pi model runtime did not resolve the snapshot model");

  const settingsManager = SettingsManager.create(cwd, agentDir);
  settingsManager.setRetryEnabled(false);
  const resourceLoader = new DefaultResourceLoader({
    cwd,
    agentDir,
    settingsManager,
    noExtensions: true,
    noSkills: true,
    noPromptTemplates: true,
    noThemes: true,
    noContextFiles: true,
    systemPrompt: input.systemPrompt ?? "",
  });
  await resourceLoader.reload();
  // resourceLoader.reload() reloads SettingsManager from disk, which clears
  // earlier in-memory overrides. Apply this after reload so Pi auto-compaction
  // stays disabled; threshold compaction is driven explicitly after a turn so
  // the checkpoint can be confirmed through Go before it becomes authoritative.
  settingsManager.applyOverrides({ compaction: { enabled: false } });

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

export interface PiModelStreamContext {
  readonly input: LoopRunInput;
  readonly host: LoopHost;
  readonly signal: AbortSignal;
}

export type PiModelStreamFactory = (context: PiModelStreamContext) => RunModelStream;

export interface PiLoopProviderOptions {
  host?: PiSessionHost;
  /** Explicit provider-local stream seam; receives only neutral input/host/signal. */
  createModelStream?: PiModelStreamFactory;
  compactionThresholdPercent?: number;
}

function assistantTextOf(message: Exclude<LoopRunInput["transcript"][number], { role: "user" | "tool" }> | undefined): string {
  if (!message || message.role !== "assistant") return "";
  return message.parts
    .filter((part) => part.type === "text")
    .map((part) => (part.type === "text" ? part.text : ""))
    .join("\n");
}

function isFinalAssistant(message: LoopRunInput["transcript"][number] | undefined): boolean {
  return message?.role === "assistant" && !message.parts.some((part) => part.type === "tool_call");
}

export class PiLoopProvider implements LoopProvider {
  readonly id = "pi";
  readonly capabilities = {
    tool_ordering: "sequential",
    durable_session: "none",
    resume_from_transcript: true,
    compaction: "external",
    parallel_tool_calls: false,
  } as const;
  private readonly options: PiLoopProviderOptions;

  constructor(options: PiLoopProviderOptions = {}) {
    this.options = options;
  }

  async run(input: LoopRunInput, host: LoopHost, signal: AbortSignal): Promise<LoopOutcome> {
    const cwd = join(input.work_dir, "cwd");
    const agentDir = join(input.work_dir, "agent");
    await mkdir(cwd, { recursive: true, mode: 0o700 });
    await mkdir(agentDir, { recursive: true, mode: 0o700 });
    const restoreEntries = buildPiSessionEntriesFromLoopInput(input);
    let modelStream: RunModelStream;
    if (this.options.createModelStream) {
      modelStream = this.options.createModelStream({ input, host, signal });
    } else {
      modelStream = createHostModelStream(input, host);
    }
    const customTools =
      input.tools.length > 0 ? buildPiToolDefinitions(input.tools, host) : undefined;
    const toolNames = input.tools.map((tool) => tool.name);
    const open = this.options.host ?? openRealPiSession;
    const handle = await open({
      model: { id: input.model.id, contextWindow: input.context_window, maxOutputTokens: input.max_output_tokens },
      ...(input.reasoning_level !== undefined ? { reasoningLevel: input.reasoning_level } : {}),
      cwd,
      agentDir,
      stream: modelStream,
      restoreEntries,
      ...(input.system_prompt !== undefined ? { systemPrompt: input.system_prompt } : {}),
      ...(customTools !== undefined ? { customTools } : {}),
      ...(toolNames.length > 0 ? { toolNames } : {}),
    });
    const abortListener = (): void => {
      void handle.abort().catch(() => undefined);
    };
    if (signal.aborted) {
      try {
        await handle.abort();
      } catch {
        // best effort
      }
      handle.dispose();
      return { status: "canceled" };
    }
    signal.addEventListener("abort", abortListener, { once: true });
    try {
      let outcome: LoopOutcome;
      try {
        const last = input.transcript.at(-1);
        if (input.continue && isFinalAssistant(last)) {
          return { status: "succeeded", final_text: assistantTextOf(last as Exclude<typeof last, { role: "user" | "tool" }>) };
        }
        await handle.prompt(input.continue ? CONTINUATION_PROMPT : input.input);
        if (signal.aborted) return { status: "canceled" };
        outcome = this.outcomeOf(handle, modelStream);
      } catch (error) {
        if (signal.aborted || (error instanceof BridgeError && error.code === "canceled")) {
          return { status: "canceled" };
        }
        const streamFailure = modelStream.failure();
        if (streamFailure) return { status: "failed", code: streamFailure.code as never, message: streamFailure.message };
        const failure = toTerminalError(error);
        return { status: "failed", code: failure.code as never, message: failure.message };
      }
      if (outcome.status !== "succeeded") return outcome;
      // Host compaction checks (outbox confirmation/tool failure) run inside
      // host.compact; any rejection propagates to HostLoopSession unchanged.
      return await this.maybeCompact(handle, signal, outcome, input, host, modelStream);
    } finally {
      signal.removeEventListener("abort", abortListener);
      try {
        handle.dispose();
      } catch {
        // Session disposal must not keep the host cleanup path alive.
      }
    }
  }

  private outcomeOf(handle: PiSessionHandle, modelStream: RunModelStream): LoopOutcome {
    const last = handle.finalAssistant();
    if (!last) {
      const failure = modelStream.failure();
      if (failure) return { status: "failed", code: failure.code as never, message: failure.message };
      return { status: "failed", code: "internal", message: "Pi session ended without an assistant message" };
    }
    if (last.stopReason === "aborted") return { status: "canceled" };
    if (last.stopReason === "error") {
      const failure = modelStream.failure();
      if (failure) return { status: "failed", code: failure.code as never, message: failure.message };
      return { status: "failed", code: "internal", message: last.errorMessage ?? "model call failed" };
    }
    if (last.stopReason === "toolUse") {
      return {
        status: "failed",
        code: "invalid_value",
        message: "Pi session ended on a tool-use message without a settled tool batch",
      };
    }
    if (last.stopReason === "pending" || last.stopReason === "deferred") {
      return { status: "failed", code: "internal", message: "Pi session ended without a settled assistant message" };
    }
    return { status: "succeeded", final_text: last.text };
  }

  private async maybeCompact(
    handle: PiSessionHandle,
    signal: AbortSignal,
    outcome: Extract<LoopOutcome, { status: "succeeded" }>,
    input: LoopRunInput,
    host: LoopHost,
    modelStream: RunModelStream,
  ): Promise<LoopOutcome> {
    if (!host.compact || !handle.contextUsage || !handle.compact || !handle.branchEntryIds) return outcome;
    const usage = handle.contextUsage();
    if (!usage || usage.tokens === null || usage.contextWindow <= 0) return outcome;
    const percent = usage.percent ?? (usage.tokens / usage.contextWindow) * 100;
    const threshold = this.options.compactionThresholdPercent ?? 85;
    if (!(percent >= threshold)) return outcome;

    const branchEntryIds = handle.branchEntryIds();
    const branchEntries = handle.branchEntries?.();
    let result: PiCompactionOutcome;
    // The purpose is attached to the call itself and restored on every exit
    // path (success, provider failure, cancellation and host rejection). One
    // Pi compaction may issue multiple summary calls (history + turn prefix);
    // every one of them remains inside this explicit compaction scope.
    const restorePurpose = modelStream.beginCompaction?.();
    try {
      result = await handle.compact();
    } catch (error) {
      if (signal.aborted) return { status: "canceled" };
      if (error instanceof Error && /nothing to compact|already compacted/i.test(error.message)) return outcome;
      const failure = modelStream.failure();
      if (failure) return { status: "failed", code: failure.code as never, message: failure.message };
      const mapped = toTerminalError(error);
      return { status: "failed", code: mapped.code as never, message: mapped.message };
    } finally {
      restorePurpose?.();
    }
    if (signal.aborted) return { status: "canceled" };
    const candidate = candidateFromPiCompaction({
      runId: input.run_id,
      summary: result.summary,
      firstKeptEntryId: result.firstKeptEntryId,
      tokensBefore: result.tokensBefore,
      ...(result.estimatedTokensAfter !== undefined ? { tokensAfter: result.estimatedTokensAfter } : {}),
      branchEntryIds,
      ...(branchEntries !== undefined ? { branchEntries } : {}),
    });
    const ref: CompactionIdentityRef = {
      compaction_id: candidate.compactionId,
      continuity_ref: candidate.throughEntryId,
    };
    await host.compact({ candidate: neutralCompactionCandidate(candidate), ref }, signal);
    return outcome;
  }
}

export function createPiLoopProvider(options: PiLoopProviderOptions = {}): PiLoopProvider {
  return new PiLoopProvider(options);
}

export interface PiRunSessionOptions {
  snapshot: Snapshot;
  bridge: ModelStepBridge;
  lease: Lease;
  workRoot: string;
  /** Optional runtime-only system prompt; never part of the frozen wire snapshot. */
  systemPrompt?: string;
  /** Optional runtime-only current-policy tool-call ceiling; never part of the frozen snapshot. */
  maxToolCallsPerStep?: number;
  createModelStream?: PiModelStreamFactory;
  host?: PiSessionHost;
  /** Context usage percentage that triggers one confirmed native compaction. */
  compactionThresholdPercent?: number;
  /** Approval poll interval while a tool call waits; the lease is kept renewed. */
  approvalPollMs?: number;
}

/**
 * Compatibility composition used by existing Pi-session tests and direct
 * callers: HostLoopSession owns lifecycle, PiLoopProvider is the provider.
 */
export class PiRunSession implements RunSession {
  private readonly inner: HostLoopSession;

  constructor(options: PiRunSessionOptions) {
    const provider = new PiLoopProvider({
      ...(options.host ? { host: options.host } : {}),
      ...(options.createModelStream ? { createModelStream: options.createModelStream } : {}),
      ...(options.compactionThresholdPercent !== undefined
        ? { compactionThresholdPercent: options.compactionThresholdPercent }
        : {}),
    });
    const hostOptions: HostLoopSessionOptions = {
      snapshot: options.snapshot,
      bridge: options.bridge,
      lease: options.lease,
      workRoot: options.workRoot,
      provider,
      ...(options.systemPrompt !== undefined ? { systemPrompt: options.systemPrompt } : {}),
      ...(options.maxToolCallsPerStep !== undefined ? { maxToolCallsPerStep: options.maxToolCallsPerStep } : {}),
      ...(options.approvalPollMs !== undefined ? { approvalPollMs: options.approvalPollMs } : {}),
    };
    this.inner = new HostLoopSession(hostOptions);
  }

  execute(signal: AbortSignal) {
    return this.inner.execute(signal);
  }

  dispose(): Promise<void> {
    return this.inner.dispose();
  }

  usage(): WireUsage | undefined {
    return this.inner.usage();
  }

  lastUsage(): WireUsage | undefined {
    return this.inner.lastUsage();
  }

  lastChatUsage(): WireUsage | undefined {
    return this.inner.lastChatUsage();
  }

  usageBreakdown(): ReturnType<HostLoopSession["usageBreakdown"]> {
    return this.inner.usageBreakdown();
  }
}

export function createPiRunSession(options: PiRunSessionOptions): PiRunSession {
  return new PiRunSession(options);
}
