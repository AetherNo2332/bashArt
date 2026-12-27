// Host-owned model-turn execution: canonical message projection, stable step
// identity, request fingerprint guard, bounded retry/stop classification,
// confirmed event emission, usage accumulation and frozen reasoning binding.
//
// This module has no Pi imports. A provider supplies neutral transcript
// messages and tool names through ModelTurnInput and receives a neutral
// ModelTurnResult. The host alone calls Go's model-step bridge.

import { createHash } from "node:crypto";
import { BridgeError } from "../../bridge.js";
import type {
  BridgeEvent,
  CompactionResult,
  EventsResult,
  Lease,
  ModelMessage,
  ModelRequest,
  ModelStepResult,
  Snapshot,
  ToolAdvanceResult,
  ToolBatchResult,
  ToolCall,
  UsageBreakdown,
  UsageBucket,
  UsagePurpose,
  Usage as WireUsage,
} from "../../frames.js";
import type { ModelTurnInput, ModelTurnResult, ContentPart, TranscriptMessage, Usage } from "../contract/generated.js";
import { REASONING_LEVELS } from "../contract/generated.js";
import { assertLoopContract } from "../contract/validate.js";
import { normalizeCanonicalPart, serializeContentParts, type CanonicalPart } from "./content.js";
import type { EventOutbox } from "./events.js";
import { stepIdFor } from "./model-stream.js";
import { RunFailure, toTerminalError, type TerminalErrorInfo } from "../../worker/run-error.js";

export interface ModelStepBridge {
  modelStep(
    lease: Lease,
    stepId: string,
    stepIndex: number,
    request: ModelRequest,
    signal?: AbortSignal,
    purpose?: UsagePurpose,
  ): Promise<ModelStepResult>;
  events?(lease: Lease, events: BridgeEvent[], signal?: AbortSignal): Promise<EventsResult>;
  compaction?(
    lease: Lease,
    compactionId: string,
    reason: "budget" | "overflow" | "manual",
    checkpoint: { summary: string; replaces_through_index: number; tokens_before: number; tokens_after: number },
    signal?: AbortSignal,
  ): Promise<CompactionResult>;
  toolBatch?(
    lease: Lease,
    batchId: string,
    stepId: string,
    calls: ToolCall[],
    signal?: AbortSignal,
  ): Promise<ToolBatchResult>;
  toolAdvance?(
    lease: Lease,
    batchId: string,
    afterIndex: number,
    signal?: AbortSignal,
  ): Promise<ToolAdvanceResult>;
}

export interface HostModelTurnContext {
  bridge: ModelStepBridge;
  lease: Lease;
  snapshot: Snapshot;
  signal: AbortSignal;
  /** Next step index after assistant turns restored from recovery. */
  firstStepIndex: number;
  systemPrompt?: string;
  events?: EventOutbox;
  onToolCalls?: (stepId: string, stepIndex: number, calls: ToolCall[]) => void;
  /**
   * Host-frozen canonical reasoning level. Presence of this property (even
   * undefined) means it is authoritative for the run; missing key is only used
   * by legacy direct model-stream unit tests that exercise callOptions.
   */
  reasoningLevel?: string;
}

export interface ModelTurnOptions {
  maxAttempts?: number;
  retryBaseDelayMs?: number;
  maxToolCallsPerStep?: number;
  sleep?: (ms: number, signal?: AbortSignal) => Promise<void>;
}

export interface HostModelTurn {
  modelTurn(input: ModelTurnInput, signal?: AbortSignal, callReasoning?: string): Promise<ModelTurnResult>;
  failure(): TerminalErrorInfo | undefined;
  usage(): WireUsage | undefined;
  lastUsage(): WireUsage | undefined;
  /** Usage of the most recent completed conversation (non-compaction) model call. */
  lastChatUsage(): WireUsage | undefined;
  /** Completed model calls and usage split by explicit purpose. */
  usageBreakdown(): UsageBreakdown | undefined;
}

function waitUnlessAborted(ms: number, signal?: AbortSignal): Promise<void> {
  if (ms <= 0 || signal?.aborted) return Promise.resolve();
  return new Promise<void>((resolve) => {
    let settled = false;
    const finish = (): void => {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      signal?.removeEventListener("abort", finish);
      resolve();
    };
    const timer = setTimeout(finish, ms);
    signal?.addEventListener("abort", finish, { once: true });
  });
}

function wireContent(parts: readonly CanonicalPart[], role: "user" | "assistant" | "tool"): string {
  if (role !== "assistant" && parts.some((part) => part.type === "tool_call")) {
    throw new RunFailure("invalid_value", "tool calls are only valid in assistant content");
  }
  const content = serializeContentParts(parts);
  if (!content.startsWith("\u0001bashart/content/v1\u0001") && content.trim() === "") {
    throw new RunFailure("invalid_value", "message has no content to send");
  }
  return content;
}

function toCanonicalParts(parts: readonly unknown[]): CanonicalPart[] {
  return parts.map((part) => normalizeCanonicalPart(part));
}

/**
 * Converts a neutral transcript into the frozen model-step message shape.
 * Tool messages carry call_id/is_error/parts; the tool name is derived from
 * the matching assistant tool_call when available (or supplied by a provider
 * adapter as an explicit lookup).
 */
export function toWireMessages(
  messages: readonly TranscriptMessage[],
  toolNames?: ReadonlyMap<string, string>,
): ModelMessage[] {
  const output: ModelMessage[] = [];
  const callNames = new Map<string, string>();
  for (const message of messages) {
    if (message.role === "user") {
      const parts = toCanonicalParts(message.parts);
      output.push({ role: "user", content: wireContent(parts, "user") });
    } else if (message.role === "assistant") {
      for (const part of message.parts) {
        if (part.type === "tool_call") callNames.set(part.call_id, part.name);
      }
      const parts = toCanonicalParts(message.parts);
      output.push({ role: "assistant", content: wireContent(parts, "assistant") });
    } else if (message.role === "tool") {
      const parts = toCanonicalParts(message.parts);
      const name = toolNames?.get(message.call_id) ?? callNames.get(message.call_id);
      output.push({
        role: "tool",
        content: wireContent(parts, "tool"),
        tool_call_id: message.call_id,
        ...(name !== undefined ? { name } : {}),
      });
    } else {
      throw new RunFailure("invalid_value", "unsupported message role in model context");
    }
  }
  if (output.length === 0) throw new RunFailure("invalid_value", "model request has no messages");
  return output;
}

/** Canonical request fingerprint bound to run + step id (local guard). */
export function requestFingerprint(runId: string, stepId: string, stepIndex: number, request: ModelRequest): string {
  return createHash("sha256")
    .update(JSON.stringify({ run_id: runId, step_id: stepId, step_index: stepIndex, request }))
    .digest("hex");
}

function isRetryableModelError(error: unknown): boolean {
  if (error instanceof BridgeError) return error.retryable;
  if (error instanceof RunFailure) return error.retryable === true;
  return false;
}

function classifyModelError(error: unknown, stepId: string): unknown {
  if (!(error instanceof BridgeError)) return error;
  if (error.code === "duplicate_step_mismatch") {
    return new RunFailure(
      "duplicate_step_mismatch",
      `model step ${stepId} was rejected by the server: the same stable step id was reused with different input`,
    );
  }
  if (error.code === "budget_exhausted") {
    return new RunFailure("budget_exhausted", `model step ${stepId} refused: budget exhausted; no retry was attempted`);
  }
  return error;
}

function streamFailure(error: unknown, signal: AbortSignal): TerminalErrorInfo {
  if (signal.aborted) {
    const reason = signal.reason;
    if (reason instanceof RunFailure) return toTerminalError(reason);
    return { code: "canceled", message: "run stopped", retryable: false };
  }
  return toTerminalError(error);
}

function copyUsage(usage: WireUsage): Usage {
  const output: Usage = { input_tokens: usage.input_tokens, output_tokens: usage.output_tokens };
  if (usage.cached_tokens !== undefined) output.cached_tokens = usage.cached_tokens;
  if (usage.cache_write_tokens !== undefined) output.cache_write_tokens = usage.cache_write_tokens;
  return output;
}

function normalizeReasoning(raw: unknown): string | undefined {
  if (typeof raw !== "string") return undefined;
  const value = raw.trim();
  if (value === "" || value === "off") return undefined;
  if (!(REASONING_LEVELS as readonly string[]).includes(value)) {
    throw new RunFailure("invalid_value", `reasoning level ${JSON.stringify(raw)} is not in the canonical vocabulary`);
  }
  return value;
}

interface EmitOptions {
  maxAttempts: number;
  retryBaseDelayMs: number;
  sleep: (ms: number, signal?: AbortSignal) => Promise<void>;
}

async function flushStepEvents(
  outbox: EventOutbox | undefined,
  result: ModelStepResult,
  stepId: string,
  signal: AbortSignal,
  options: EmitOptions,
): Promise<void> {
  if (!outbox) return;
  const scope = `step:${stepId}`;
  let ordinal = 0;
  if (result.message.text !== "") {
    outbox.add(scope, ordinal++, { kind: "text_delta", text: result.message.text });
  }
  for (const call of result.message.tool_calls) {
    outbox.add(scope, ordinal++, { kind: "tool_call", call_id: call.call_id, name: call.name });
  }
  if (ordinal === 0) return;
  for (let attempt = 1; ; attempt++) {
    try {
      await outbox.flush(signal);
    } catch (error) {
      if (signal.aborted || !isRetryableModelError(error) || attempt >= options.maxAttempts) throw error;
      await options.sleep(Math.min(5000, options.retryBaseDelayMs * attempt), signal);
      if (signal.aborted) throw new BridgeError("canceled", "run stopped", false);
      continue;
    }
    if (outbox.pendingCount === 0) return;
    if (attempt >= options.maxAttempts) {
      throw new RunFailure("unavailable", "model step events were not confirmed by the server", true);
    }
    await options.sleep(Math.min(5000, options.retryBaseDelayMs * attempt), signal);
    if (signal.aborted) throw new BridgeError("canceled", "run stopped", false);
  }
}

/**
 * Builds the host-side model-turn service for one run. Step ids, request
 * fingerprints, retries, event confirmation and usage all stay here; providers
 * only parse their own transcript into neutral messages and map the returned
 * neutral turn back into their runtime shape.
 */
export function createHostModelTurn(
  context: HostModelTurnContext,
  options: ModelTurnOptions = {},
): HostModelTurn {
  const maxAttempts = Math.max(1, Math.min(10, Math.floor(options.maxAttempts ?? 3)));
  const retryBaseDelayMs = Math.max(0, Math.floor(options.retryBaseDelayMs ?? 250));
  const sleep = options.sleep ?? waitUnlessAborted;
  const emitOptions: EmitOptions = { maxAttempts, retryBaseDelayMs, sleep };
  const systemPrompt =
    typeof context.systemPrompt === "string" && context.systemPrompt.trim() !== ""
      ? context.systemPrompt
      : undefined;
  const fingerprints = new Map<string, string>();
  const allowedToolNames = new Set(context.snapshot.tools.map((tool) => tool.name));
  let nextStepIndex = context.firstStepIndex;
  let lastFailure: TerminalErrorInfo | undefined;
  let totalUsage: WireUsage | undefined;
  let lastUsage: WireUsage | undefined;
  let lastChatUsage: WireUsage | undefined;
  const buckets: Record<
    UsagePurpose,
    {
      steps: number;
      input: number;
      output: number;
      cached: number;
      cacheWrite: number;
      cachedReported: boolean;
      cacheWriteReported: boolean;
      countableInput: number;
    }
  > = {
    chat: { steps: 0, input: 0, output: 0, cached: 0, cacheWrite: 0, cachedReported: false, cacheWriteReported: false, countableInput: 0 },
    compaction: { steps: 0, input: 0, output: 0, cached: 0, cacheWrite: 0, cachedReported: false, cacheWriteReported: false, countableInput: 0 },
  };

  function bucketSnapshot(bucket: (typeof buckets)[UsagePurpose]): UsageBucket {
    return {
      steps: bucket.steps,
      input_tokens: bucket.input,
      output_tokens: bucket.output,
      ...(bucket.cachedReported ? { cached_tokens: bucket.cached } : {}),
      ...(bucket.cacheWriteReported ? { cache_write_tokens: bucket.cacheWrite } : {}),
      cache_countable_input_tokens: bucket.countableInput,
    };
  }

  async function modelTurn(
    input: ModelTurnInput,
    callSignal?: AbortSignal,
    callReasoning?: string,
  ): Promise<ModelTurnResult> {
    lastFailure = undefined;
    const requestSignal = callSignal
      ? AbortSignal.any([context.signal, callSignal])
      : context.signal;
    try {
      assertLoopContract("ModelTurnInput", input);
      if (context.signal.aborted) throw new BridgeError("canceled", "run stopped", false);
      const purpose: UsagePurpose = input.purpose ?? "chat";
      if (purpose === "compaction" && input.tools.length > 0) {
        throw new RunFailure("invalid_value", "compaction model turn must not carry business tools");
      }
      const messages = toWireMessages(input.messages);
      const seenTools = new Set<string>();
      for (const name of input.tools) {
        if (seenTools.has(name)) throw new RunFailure("invalid_value", `duplicate tool name ${name} in model turn`);
        seenTools.add(name);
        if (!allowedToolNames.has(name)) {
          throw new RunFailure("invalid_value", `model turn requested undeclared tool ${name}`);
        }
      }
      const hasFrozenReasoning =
        Object.prototype.hasOwnProperty.call(context, "reasoningLevel") ||
        context.snapshot.reasoning_level !== undefined;
      const reasoning = normalizeReasoning(
        hasFrozenReasoning
          ? (Object.prototype.hasOwnProperty.call(context, "reasoningLevel")
              ? context.reasoningLevel
              : context.snapshot.reasoning_level)
          : callReasoning,
      );
      const proposedMaxTokens = input.max_output_tokens ?? context.snapshot.model.max_output_tokens;
      const maxTokens = Math.max(
        1,
        Math.floor(Math.min(context.snapshot.model.max_output_tokens, proposedMaxTokens)),
      );
      const request: ModelRequest = {
        messages,
        max_output_tokens: maxTokens,
        ...(reasoning !== undefined ? { reasoning } : {}),
      };
      if (input.tools.length > 0) request.tools = [...input.tools];
      const callSystemPrompt = input.system_prompt ?? systemPrompt;
      if (callSystemPrompt !== undefined) request.system = callSystemPrompt;

      const stepIndex = nextStepIndex++;
      const stepId = stepIdFor(context.lease.run_id, stepIndex);
      const fingerprint = requestFingerprint(context.lease.run_id, stepId, stepIndex, request);
      const previousFingerprint = fingerprints.get(stepId);
      if (previousFingerprint !== undefined && previousFingerprint !== fingerprint) {
        throw new RunFailure("duplicate_step_mismatch", `model step ${stepId} was rebuilt with different input`);
      }
      fingerprints.set(stepId, fingerprint);

      let result: ModelStepResult | undefined;
      for (let attempt = 1; ; attempt++) {
        try {
          result = await context.bridge.modelStep(
            context.lease,
            stepId,
            stepIndex,
            request,
            requestSignal,
            purpose,
          );
          break;
        } catch (error) {
          if (context.signal.aborted) throw error;
          if (
            error instanceof BridgeError &&
            error.code === "stream_interrupted" &&
            error.stepId !== undefined &&
            error.stepId !== stepId
          ) {
            throw new RunFailure("invalid_frame", `stream_interrupted refers to step ${error.stepId}, not ${stepId}`);
          }
          if (!isRetryableModelError(error) || attempt >= maxAttempts) throw classifyModelError(error, stepId);
          const retryAfter = error instanceof BridgeError ? error.retryAfterMs : undefined;
          const delay = Math.min(5000, Math.max(0, retryAfter ?? retryBaseDelayMs * attempt));
          await sleep(delay, context.signal);
          if (context.signal.aborted) throw new BridgeError("canceled", "run stopped", false);
        }
      }
      if (!result || result.step_id !== stepId) {
        throw new RunFailure("invalid_frame", "model-step response does not match the requested step_id");
      }
      if (
        options.maxToolCallsPerStep !== undefined &&
        options.maxToolCallsPerStep > 0 &&
        result.message.tool_calls.length > options.maxToolCallsPerStep
      ) {
        throw new RunFailure(
          "invalid_value",
          `model step ${stepId} emitted ${result.message.tool_calls.length} tool calls (limit ${options.maxToolCallsPerStep})`,
        );
      }

      // Compaction summaries never become public events or tool registrations:
      // the purpose is carried explicitly by the caller, not guessed from tools
      // or message shape. Billing, usage and step idempotency stay unchanged.
      if (purpose !== "compaction") {
        await flushStepEvents(context.events, result, stepId, context.signal, emitOptions);
        if (result.message.tool_calls.length > 0) {
          context.onToolCalls?.(stepId, stepIndex, result.message.tool_calls);
        }
      }

      const accumulated = totalUsage ?? { input_tokens: 0, output_tokens: 0 };
      accumulated.input_tokens += result.usage.input_tokens;
      accumulated.output_tokens += result.usage.output_tokens;
      if (result.usage.cached_tokens !== undefined) {
        accumulated.cached_tokens = (accumulated.cached_tokens ?? 0) + result.usage.cached_tokens;
      }
      if (result.usage.cache_write_tokens !== undefined) {
        accumulated.cache_write_tokens = (accumulated.cache_write_tokens ?? 0) + result.usage.cache_write_tokens;
      }
      totalUsage = accumulated;
      lastUsage = { ...result.usage };
      if (purpose === "chat") lastChatUsage = { ...result.usage };
      const bucket = buckets[purpose];
      bucket.steps += 1;
      bucket.input += result.usage.input_tokens;
      bucket.output += result.usage.output_tokens;
      if (result.usage.cached_tokens !== undefined) {
        bucket.cachedReported = true;
        bucket.cached += result.usage.cached_tokens;
        bucket.countableInput += result.usage.input_tokens;
      }
      if (result.usage.cache_write_tokens !== undefined) {
        bucket.cacheWriteReported = true;
        bucket.cacheWrite += result.usage.cache_write_tokens;
      }

      const text = result.message.text;
      const parts: ContentPart[] = text !== "" ? [{ type: "text", text }] : [];
      const toolCalls = result.message.tool_calls.map((call) => ({
        call_id: call.call_id,
        name: call.name,
        args: call.args,
      }));
      const turn: ModelTurnResult = {
        text,
        parts,
        tool_calls: toolCalls,
        stop_reason: result.stop_reason,
        usage: copyUsage(result.usage),
      };
      assertLoopContract("ModelTurnResult", turn);
      return turn;
    } catch (error) {
      lastFailure = streamFailure(error, requestSignal);
      throw error;
    }
  }

  return {
    modelTurn,
    failure: () => lastFailure,
    usage: () => (totalUsage ? { ...totalUsage } : undefined),
    lastUsage: () => (lastUsage ? { ...lastUsage } : undefined),
    lastChatUsage: () => (lastChatUsage ? { ...lastChatUsage } : undefined),
    usageBreakdown: () =>
      buckets.chat.steps === 0 && buckets.compaction.steps === 0
        ? undefined
        : { chat: bucketSnapshot(buckets.chat), compaction: bucketSnapshot(buckets.compaction) },
  };
}
