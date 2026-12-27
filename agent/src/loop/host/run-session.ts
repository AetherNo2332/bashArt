// Phase 0 host loop session. The host owns recovery planning, tool batches,
// checkpoint confirmation, event outbox, usage accounting and the per-run
// workspace lifecycle. The provider only sees LoopRunInput + LoopHost and
// returns one LoopOutcome.

import { mkdir, mkdtemp, rm } from "node:fs/promises";
import { join } from "node:path";
import { BridgeError } from "../../bridge.js";
import type {
  Lease,
  RecoveryContentPart,
  RecoveryEntry,
  Snapshot,
  ToolResult as WireToolResult,
} from "../../frames.js";
import { ERROR_CODES } from "../contract/generated.js";
import type {
  CompactionRequest,
  ContentPart,
  ExecuteToolInput,
  LoopOutcome,
  LoopRunInput,
  ToolResult as ContractToolResult,
  TranscriptMessage,
} from "../contract/generated.js";
import { assertLoopContract } from "../contract/validate.js";
import type { LoopHost, LoopProvider } from "../contract/ports.js";
import { RunFailure, toTerminalError } from "../../worker/run-error.js";
import type { RunOutcome, RunSession } from "../../worker/run-types.js";
import { CheckpointGate, type CheckpointCandidate } from "./checkpoint.js";
import { EventOutbox } from "./events.js";
import {
  createHostModelTurn,
  type HostModelTurn,
  type ModelStepBridge,
} from "./model-turn.js";
import {
  assistantTurnsOnBranch,
  planRecovery,
  RecoveryError,
  type RecoveryPlan,
} from "./recovery.js";
import {
  pendingBatchInfo,
  ToolTurnCoordinator,
  toolResultText,
} from "./tools.js";

export interface HostLoopSessionOptions {
  snapshot: Snapshot;
  bridge: ModelStepBridge;
  lease: Lease;
  workRoot: string;
  provider: LoopProvider;
  /** Optional runtime-only system prompt; never part of the frozen snapshot. */
  systemPrompt?: string;
  /** Optional runtime-only current-policy tool-call ceiling; never part of the frozen snapshot. */
  maxToolCallsPerStep?: number;
  approvalPollMs?: number;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function recoveryContentToNeutral(content: readonly RecoveryContentPart[]): ContentPart[] {
  const parts: ContentPart[] = [];
  for (const part of content) {
    if (part.type === "text") {
      parts.push({ type: "text", text: part.text });
    } else {
      parts.push({
        type: "asset",
        ref: part.ref,
        version: part.version,
        kind: part.kind,
        ...(part.mime_type !== undefined ? { mime_type: part.mime_type } : {}),
        ...(part.alt !== undefined ? { alt: part.alt } : {}),
      });
    }
  }
  return parts;
}

function recoveryEntryToNeutral(entry: RecoveryEntry): TranscriptMessage {
  if (entry.role === "user") {
    return { role: "user", entry_id: entry.id, parts: recoveryContentToNeutral(entry.content) };
  }
  if (entry.role === "injected") {
    return {
      role: "injected",
      entry_id: entry.id,
      ...(entry.message_id !== undefined ? { message_id: entry.message_id } : {}),
      parts: recoveryContentToNeutral(entry.content),
    };
  }
  if (entry.role === "assistant") {
    return {
      role: "assistant",
      entry_id: entry.id,
      parts: [
        ...recoveryContentToNeutral(entry.content),
        ...(entry.tool_calls ?? []).map((call) => ({
          type: "tool_call" as const,
          call_id: call.call_id,
          name: call.name,
          args: call.args,
        })),
      ],
    };
  }
  if (!entry.tool_call_id) throw new RecoveryError("tool_call_mismatch", "tool recovery entry has no call_id");
  return {
    role: "tool",
    entry_id: entry.id,
    call_id: entry.tool_call_id,
    is_error: entry.is_error === true,
    parts: recoveryContentToNeutral(entry.content),
  };
}

/**
 * Projects the recovery plan into the neutral transcript. A usable checkpoint
 * is applied on the host side (summary first, replaced entries removed); the
 * provider only receives the resulting neutral messages.
 */
function buildNeutralTranscript(plan: RecoveryPlan): TranscriptMessage[] {
  let restored = plan.restored;
  const transcript: TranscriptMessage[] = [];
  if (plan.checkpoint) {
    const throughIndex = plan.branch.findIndex((entry) => entry.id === plan.checkpoint?.through_entry_id);
    if (throughIndex < 0) throw new RecoveryError("stale_checkpoint", "checkpoint through_entry_id is not on the active branch");
    const after = new Set(plan.branch.slice(throughIndex + 1).map((entry) => entry.id));
    restored = plan.restored.filter((entry) => after.has(entry.id));
  }
  for (const entry of restored) transcript.push(recoveryEntryToNeutral(entry));
  return transcript;
}

function wireToolResultToNeutral(result: WireToolResult): ContractToolResult {
  return {
    content: [{ type: "text", text: toolResultText(result) }],
    is_error: result.status !== "ok",
  };
}

function buildLoopRunInput(
  snapshot: Snapshot,
  plan: RecoveryPlan,
  transcript: TranscriptMessage[],
  workDir: string,
  systemPrompt: string | undefined,
  recoveredBatch: LoopRunInput["recovered_tool_batch"] | undefined,
): LoopRunInput {
  const input: LoopRunInput = {
    run_id: snapshot.run_id,
    transcript,
    input: snapshot.input.text,
    continue: plan.alreadyInjectedInput,
    tools: snapshot.tools.map((tool) => {
      if (!isRecord(tool.input_schema)) {
        throw new RunFailure("invalid_value", `tool ${tool.name} has no object input_schema`);
      }
      return {
        name: tool.name,
        description: tool.description ?? "",
        input_schema: tool.input_schema,
      };
    }),
    max_steps: snapshot.budget.max_steps,
    max_output_tokens: snapshot.model.max_output_tokens,
    context_window: snapshot.model.context_window,
    model: { id: snapshot.model.id },
    work_dir: workDir,
    ...(snapshot.reasoning_level !== undefined ? { reasoning_level: snapshot.reasoning_level as LoopRunInput["reasoning_level"] } : {}),
    ...(systemPrompt !== undefined ? { system_prompt: systemPrompt } : {}),
    ...(plan.checkpoint
      ? {
          recovery_checkpoint: {
            id: plan.checkpoint.id,
            summary: plan.checkpoint.summary,
            through_entry_id: plan.checkpoint.through_entry_id,
            confirmed_seq: plan.checkpoint.confirmed_seq,
          },
        }
      : {}),
    ...(recoveredBatch !== undefined ? { recovered_tool_batch: recoveredBatch } : {}),
  };
  try {
    assertLoopContract("LoopRunInput", input);
  } catch (error) {
    throw new RunFailure("invalid_value", error instanceof Error ? error.message : "invalid loop run input");
  }
  return input;
}

function outcomeOfProvider(outcome: LoopOutcome): RunOutcome {
  if (outcome.status === "succeeded") return { status: "succeeded", finalText: outcome.final_text };
  if (outcome.status === "canceled") return { status: "canceled" };
  return { status: "failed", error: { code: outcome.code, message: outcome.message } };
}

function failedOutcome(error: unknown): RunOutcome {
  const failure = toTerminalError(error);
  return { status: "failed", error: { code: failure.code, message: failure.message } };
}

export class HostLoopSession implements RunSession {
  private readonly options: HostLoopSessionOptions;
  private started = false;
  private disposed = false;
  private workDir: string | undefined;
  private outbox: EventOutbox | undefined;
  private checkpointGate: CheckpointGate | undefined;
  private tools: ToolTurnCoordinator | undefined;
  private modelTurnHost: HostModelTurn | undefined;
  private sessionSignal: AbortSignal | undefined;
  private compactionPhase: "idle" | "running" | "confirmed" | "failed" = "idle";
  private compactionAttempt = 0;

  constructor(options: HostLoopSessionOptions) {
    if (!options.provider || typeof options.provider.run !== "function" || typeof options.provider.id !== "string") {
      throw new Error("HostLoopSession requires a loop provider");
    }
    assertLoopContract("LoopCapabilities", options.provider.capabilities);
    this.options = options;
  }

  async execute(signal: AbortSignal): Promise<RunOutcome> {
    if (this.disposed) throw new Error("HostLoopSession is disposed");
    if (this.started) throw new Error("HostLoopSession.execute may be called only once per run");
    this.started = true;
    if (signal.aborted) return { status: "canceled" };

    const { snapshot, bridge, lease } = this.options;
    let plan: RecoveryPlan;
    let transcript: TranscriptMessage[];
    let recoveredBatch: LoopRunInput["recovered_tool_batch"] | undefined;
    try {
      plan = planRecovery(snapshot);
      transcript = buildNeutralTranscript(plan);
      this.checkpointGate = new CheckpointGate(plan.checkpoint);

      const eventMethod = bridge.events;
      if (eventMethod) {
        this.outbox = new EventOutbox({
          bridge: { events: (l, events, sig) => eventMethod.call(bridge, l, events, sig) },
          lease,
          runId: lease.run_id,
          initialConfirmedSeq: snapshot.recovery?.confirmed_seq ?? 0,
        });
      }

      const localAbort = new AbortController();
      const sessionSignal = AbortSignal.any([signal, localAbort.signal]);
      this.sessionSignal = sessionSignal;

      if (snapshot.tools.length > 0) {
        const toolBatchMethod = bridge.toolBatch;
        const toolAdvanceMethod = bridge.toolAdvance;
        if (!toolBatchMethod || !toolAdvanceMethod) {
          throw new RunFailure("internal", "run declares tools, but the tool port is not wired in this worker build");
        }
        this.tools = new ToolTurnCoordinator({
          bridge: {
            toolBatch: (l, batchId, stepId, calls, sig) =>
              toolBatchMethod.call(bridge, l, batchId, stepId, calls, sig),
            toolAdvance: (l, batchId, afterIndex, sig) =>
              toolAdvanceMethod.call(bridge, l, batchId, afterIndex, sig),
          },
          lease,
          snapshot,
          signal: sessionSignal,
          ...(this.outbox ? { outbox: this.outbox } : {}),
          ...(this.options.approvalPollMs !== undefined ? { approvalPollMs: this.options.approvalPollMs } : {}),
        });
        this.tools.setAbortHandler(() => {
          localAbort.abort(new Error("tool coordinator stopped local work"));
        });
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
        const results: NonNullable<NonNullable<LoopRunInput["recovered_tool_batch"]>["results"]> = [];
        for (let index = info.afterIndex; index < info.calls.length; index++) {
          const call = info.calls[index];
          if (!call) continue;
          const result = resumed.results[index];
          if (result) {
            results.push({ index, result: wireToolResultToNeutral(result) });
          }
        }
        recoveredBatch = {
          batch_id: info.batchId,
          calls: info.calls.map((call) => ({ call_id: call.call_id, name: call.name, args: call.args })),
          results,
          from_index: info.afterIndex,
          disposition: resumed.disposition ?? "unknown",
        };
      }
    } catch (error) {
      return failedOutcome(error);
    }

    const systemPrompt =
      typeof this.options.systemPrompt === "string" && this.options.systemPrompt.trim() !== ""
        ? this.options.systemPrompt
        : undefined;
    let loopInput: LoopRunInput;
    try {
      await mkdir(this.options.workRoot, { recursive: true, mode: 0o700 });
      this.workDir = await mkdtemp(join(this.options.workRoot, "run-"));
      loopInput = buildLoopRunInput(snapshot, plan, transcript, this.workDir, systemPrompt, recoveredBatch);
    } catch (error) {
      return failedOutcome(error);
    }

    const modelTurnHost = createHostModelTurn(
      {
        bridge,
        lease,
        snapshot,
        signal: this.sessionSignal!,
        firstStepIndex: assistantTurnsOnBranch(plan),
        ...(systemPrompt !== undefined ? { systemPrompt } : {}),
        ...(this.outbox ? { events: this.outbox } : {}),
        ...(this.tools
          ? {
              onToolCalls: (stepId: string, stepIndex: number, calls: import("../../frames.js").ToolCall[]) =>
                this.tools?.registerModelToolCalls(stepId, stepIndex, calls),
            }
          : {}),
        reasoningLevel: snapshot.reasoning_level,
      },
      {
        ...(this.options.maxToolCallsPerStep !== undefined
          ? { maxToolCallsPerStep: this.options.maxToolCallsPerStep }
          : {}),
      },
    );
    this.modelTurnHost = modelTurnHost;

    const host: LoopHost = {
      modelTurn: async (input, requestSignal) => {
        if (input.purpose === "compaction") await this.beginCompaction(requestSignal);
        return modelTurnHost.modelTurn(input, requestSignal);
      },
      executeTool: (input, requestSignal) => this.executeTool(input, requestSignal),
      ...(bridge.compaction
        ? {
            compact: (request: CompactionRequest, requestSignal?: AbortSignal) =>
              this.compact(request, requestSignal),
          }
        : {}),
    };

    try {
      const outcome = await this.options.provider.run(loopInput, host, this.sessionSignal!);
      await this.finishUnconfirmedCompaction(signal);
      try {
        assertLoopContract("LoopOutcome", outcome);
      } catch (error) {
        throw new RunFailure("invalid_value", error instanceof Error ? error.message : "invalid loop outcome");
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
      return outcomeOfProvider(outcome);
    } catch (error) {
      await this.finishUnconfirmedCompaction(signal);
      if (signal.aborted) return { status: "canceled" };
      if (this.tools?.failure) {
        return { status: "failed", error: { code: this.tools.failure.code, message: this.tools.failure.message } };
      }
      if (error instanceof BridgeError && error.code === "canceled") return { status: "canceled" };
      const streamFailure = this.modelTurnHost?.failure();
      if (streamFailure) return { status: "failed", error: { code: streamFailure.code, message: streamFailure.message } };
      return failedOutcome(error);
    }
  }

  private async executeTool(input: ExecuteToolInput, _signal?: AbortSignal): Promise<ContractToolResult> {
    try {
      assertLoopContract("ExecuteToolInput", input);
    } catch (error) {
      return {
        content: [{ type: "text", text: error instanceof Error ? error.message : "invalid tool input" }],
        is_error: true,
        code: "invalid_value",
      };
    }
    if (!this.tools) {
      return { content: [{ type: "text", text: "tool port is not available" }], is_error: true, code: "internal" };
    }
    const execution = await this.tools.executeToolCall(input.call_id, input.name);
    const isError = execution.status !== "ok";
    let code: ContractToolResult["code"];
    if (execution.terminate && typeof execution.details.code === "string") {
      const candidate = execution.details.code;
      if ((ERROR_CODES as readonly string[]).includes(candidate)) code = candidate as ContractToolResult["code"];
      else code = "internal";
    } else if (execution.status === "canceled") {
      code = "canceled";
    }
    return {
      content: [{ type: "text", text: execution.text }],
      is_error: isError,
      ...(code !== undefined ? { code } : {}),
    };
  }

  /**
   * Public, provider-neutral compaction status. Only three progress facts are
   * published on the existing `status` event: started, confirmed, failed exit.
   * The summary text and internal prompts never enter the event payload.
   */
  private async enqueueCompactionStatus(
    status: "compacting" | "compacted" | "compaction_failed",
    ordinal: number,
    signal?: AbortSignal,
  ): Promise<void> {
    if (!this.outbox) return;
    this.outbox.add("compaction", ordinal, { kind: "status", status });
    await this.outbox.flush(signal ?? this.sessionSignal);
  }

  private async beginCompaction(signal?: AbortSignal): Promise<void> {
    if (!this.outbox || this.compactionPhase === "running") return;
    this.compactionAttempt += 1;
    this.compactionPhase = "running";
    await this.enqueueCompactionStatus("compacting", (this.compactionAttempt - 1) * 2, signal);
  }

  /** A started compaction that never reached host confirmation must not spin. */
  private async finishUnconfirmedCompaction(signal: AbortSignal): Promise<void> {
    if (!this.outbox || this.compactionPhase !== "running" || signal.aborted) return;
    this.compactionPhase = "failed";
    try {
      await this.enqueueCompactionStatus(
        "compaction_failed",
        (this.compactionAttempt - 1) * 2 + 1,
        signal,
      );
    } catch {
      // The terminal outcome remains authoritative; a best-effort public
      // status failure must not rewrite the run result.
    }
  }

  private async compact(request: CompactionRequest, signal?: AbortSignal): Promise<void> {
    assertLoopContract("CompactionRequest", request);
    const { candidate, ref } = request;
    if (ref.compaction_id.trim() === "" || ref.continuity_ref.trim() === "") {
      throw new RunFailure("invalid_value", "compaction identity reference is invalid");
    }
    const gate = this.checkpointGate;
    const compactionMethod = this.options.bridge.compaction;
    if (!gate || !compactionMethod) throw new RunFailure("internal", "compaction port is not available");

    // Phase 0 ordering: host confirms pending events and checks tool failure
    // before submitting a checkpoint candidate. Provider-side compaction must
    // never outrun these authoritative checks.
    if (this.outbox) {
      await this.outbox.flush(signal ?? this.sessionSignal);
      if (this.outbox.pendingCount > 0) {
        throw new RunFailure("unavailable", "events were not confirmed by the server", true);
      }
    }
    if (this.tools?.failure) {
      const failure = this.tools.failure;
      throw new RunFailure(failure.code, failure.message, failure.retryable);
    }

    const legacy: CheckpointCandidate = {
      // Provider is the single compaction identity source. Its opaque
      // continuity_ref is recorded by the gate without host interpretation.
      compactionId: ref.compaction_id,
      reason: candidate.reason,
      summary: candidate.summary,
      replacesThroughIndex: candidate.replaces_through_index,
      tokensBefore: candidate.tokens_before,
      tokensAfter: candidate.tokens_after,
      throughEntryId: ref.continuity_ref,
    };
    if (this.compactionPhase !== "running") {
      // Direct host.compact calls (e.g. tests / providers submitting a
      // candidate without a model turn) still get one complete notice.
      this.compactionAttempt += 1;
      this.compactionPhase = "running";
    }
    try {
      await gate.submit(
        {
          compaction: (lease, id, reason, checkpoint, sig) =>
            compactionMethod.call(this.options.bridge, lease, id, reason, checkpoint, sig),
        },
        this.options.lease,
        legacy,
        this.outbox?.confirmedSeq ?? 0,
        signal ?? this.sessionSignal,
      );
    } catch (error) {
      this.compactionPhase = "failed";
      try {
        await this.enqueueCompactionStatus(
          "compaction_failed",
          (this.compactionAttempt - 1) * 2 + 1,
          signal ?? this.sessionSignal,
        );
      } catch {
        // Preserve the authoritative compaction error below.
      }
      throw error;
    }
    this.compactionPhase = "confirmed";
    await this.enqueueCompactionStatus(
      "compacted",
      (this.compactionAttempt - 1) * 2 + 1,
      signal ?? this.sessionSignal,
    );
  }

  usage(): import("../../frames.js").Usage | undefined {
    return this.modelTurnHost?.usage();
  }

  lastUsage(): import("../../frames.js").Usage | undefined {
    return this.modelTurnHost?.lastUsage();
  }

  lastChatUsage(): import("../../frames.js").Usage | undefined {
    return this.modelTurnHost?.lastChatUsage();
  }

  usageBreakdown(): import("../../frames.js").UsageBreakdown | undefined {
    return this.modelTurnHost?.usageBreakdown();
  }

  async dispose(): Promise<void> {
    if (this.disposed) return;
    this.disposed = true;
    const dir = this.workDir;
    this.workDir = undefined;
    if (!dir) return;
    try {
      await rm(dir, { recursive: true, force: true });
    } catch {
      // Workspace cleanup must not override the terminal result.
    }
  }
}
