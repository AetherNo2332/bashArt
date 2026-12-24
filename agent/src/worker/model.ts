// R07 model execution port: Pi's provider stream backed by Go's model-step
// frame (Task/Billing owns quote, reservation, upstream call and settlement).
//
// - One stable step id per (run, step_index); retries reuse the very same id
//   and request. The local fingerprint guard rejects rebuilding a step with
//   different input before any call is made; Go is still authoritative for
//   same-id/different-input rejection.
// - Ordered content is canonicalized into the frozen `content` string
//   (see content.ts): pinned asset references and assistant tool calls never
//   lose order or turn into guessed URLs.
// - Usage/stop_reason/tool calls are projected into Pi's assistant message.
//   Cost stays owned by Go; Pi cost values remain zero.
// - Confirmed events are flushed through the run's EventOutbox; unconfirmed
//   events fail the step instead of being silently dropped.
// - Retryable classified failures retry the same step with bounded attempts.
//   Stop-class failures (budget_exhausted, duplicate_step_mismatch,
//   lease_lost, canceled, ...) never retry.

import { createHash } from "node:crypto";
import {
  createAssistantMessageEventStream,
  type AssistantMessage,
  type Message,
  type ToolCall as PiToolCall,
  type Usage,
} from "@earendil-works/pi-ai";
import type { StreamFn } from "@earendil-works/pi-agent-core";
import { BridgeError } from "../bridge.js";
import type {
  ModelMessage,
  ModelRequest,
  ModelStepResult,
  Usage as WireUsage,
} from "../frames.js";
import {
  CANONICAL_CONTENT_PREFIX,
  decodeCanonicalContent,
  normalizeCanonicalPart,
  serializeContentParts,
  type CanonicalPart,
} from "../loop/host/content.js";
import type { EventOutbox } from "../loop/host/events.js";
import { stepIdFor } from "../loop/host/model-stream.js";
import type { RunModelContext, RunModelStream, RunModelStreamFactory } from "./model-port.js";
import { zeroPiUsage } from "./pi-recovery.js";
import { RunFailure, toTerminalError, type TerminalErrorInfo } from "./run-error.js";

export interface ModelStreamOptions {
  /** Bounded retry attempts for one step; only retryable classified errors retry. */
  maxAttempts?: number;
  retryBaseDelayMs?: number;
  /** Test seam; must resolve on timeout or abort. */
  sleep?: (ms: number, signal?: AbortSignal) => Promise<void>;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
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

function piUsage(usage: WireUsage): Usage {
  // The frozen wire usage follows the billing contract: input_tokens already
  // includes cache-read and cache-write tokens (Go prices the billable input as
  // input_tokens - cached_tokens - cache_write_tokens). Pi's Usage contract is
  // the opposite: input excludes cacheRead/cacheWrite and totalTokens is the
  // sum of all four. Convert once here so Pi never double-counts cache tokens;
  // the raw wire counters remain owned by Go and are exposed unchanged via
  // stream.usage().
  const output = usage.output_tokens;
  const cacheRead = usage.cached_tokens ?? 0;
  const cacheWrite = usage.cache_write_tokens ?? 0;
  const input = Math.max(0, usage.input_tokens - cacheRead - cacheWrite);
  return {
    input,
    output,
    cacheRead,
    cacheWrite,
    totalTokens: input + output + cacheRead + cacheWrite,
    // Billing/结算归 Go；Pi 侧成本恒为零，不能自行报账。
    cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 },
  };
}

interface PiContentBlock {
  type?: unknown;
  text?: unknown;
  id?: unknown;
  name?: unknown;
  arguments?: unknown;
}

function partsFromPiContent(
  content: string | readonly unknown[],
  role: "user" | "assistant" | "tool",
): CanonicalPart[] {
  if (typeof content === "string") {
    return decodeCanonicalContent(content) ?? [{ type: "text", text: content }];
  }
  const parts: CanonicalPart[] = [];
  for (const raw of content) {
    if (!isRecord(raw)) throw new RunFailure("invalid_value", "message content contains a non-object block");
    const block = raw as PiContentBlock;
    if (block.type === "text") {
      if (typeof block.text !== "string") throw new RunFailure("invalid_value", "text block must carry a string");
      const decoded = decodeCanonicalContent(block.text);
      if (decoded) parts.push(...decoded);
      else parts.push({ type: "text", text: block.text });
    } else if (block.type === "thinking") {
      // Frozen model-step frames cannot carry reasoning blocks; they are not
      // forwarded as plain text and never reinterpreted as content.
      continue;
    } else if (block.type === "toolCall") {
      if (role !== "assistant") throw new RunFailure("invalid_value", "tool call block is only valid in an assistant message");
      parts.push(
        normalizeCanonicalPart(
          { type: "tool_call", call_id: block.id, name: block.name, args: block.arguments },
          "assistant tool call",
        ),
      );
    } else if (block.type === "image") {
      throw new RunFailure(
        "invalid_value",
        "inline image bytes are not supported by the frozen model-step frame; use pinned asset references from recovery",
      );
    } else {
      throw new RunFailure("invalid_value", "message content contains an unsupported block type");
    }
  }
  return parts;
}

function wireContent(parts: readonly CanonicalPart[], role: "user" | "assistant" | "tool"): string {
  if (role !== "assistant" && parts.some((part) => part.type === "tool_call")) {
    throw new RunFailure("invalid_value", "tool calls are only valid in assistant content");
  }
  const content = serializeContentParts(parts);
  if (!content.startsWith(CANONICAL_CONTENT_PREFIX) && content.trim() === "") {
    throw new RunFailure("invalid_value", `message has no content to send`);
  }
  return content;
}

/** Converts Pi's LLM transcript into the frozen model-step message shape. */
export function toWireMessages(messages: readonly Message[]): ModelMessage[] {
  const output: ModelMessage[] = [];
  for (const message of messages) {
    if (message.role === "system") continue;
    if (message.role === "user") {
      output.push({ role: "user", content: wireContent(partsFromPiContent(message.content, "user"), "user") });
    } else if (message.role === "assistant") {
      output.push({ role: "assistant", content: wireContent(partsFromPiContent(message.content, "assistant"), "assistant") });
    } else if (message.role === "toolResult") {
      output.push({
        role: "tool",
        content: wireContent(partsFromPiContent(message.content, "tool"), "tool"),
        tool_call_id: message.toolCallId,
        name: message.toolName,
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

function mapStopReason(reason: ModelStepResult["stop_reason"]): "stop" | "length" | "toolUse" {
  if (reason === "tool_use") return "toolUse";
  if (reason === "length") return "length";
  return "stop";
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
 * Builds the R07 Pi provider stream. Generates the exact same step id and
 * canonical request for every retry within one run; a different request under
 * an already-seen step id is rejected locally before touching the bridge.
 */
export function createModelStream(
  context: RunModelContext,
  streamOptions: ModelStreamOptions = {},
): RunModelStream {
  const maxAttempts = Math.max(1, Math.min(10, Math.floor(streamOptions.maxAttempts ?? 3)));
  const retryBaseDelayMs = Math.max(0, Math.floor(streamOptions.retryBaseDelayMs ?? 250));
  const sleep = streamOptions.sleep ?? waitUnlessAborted;
  const emitOptions: EmitOptions = { maxAttempts, retryBaseDelayMs, sleep };
  const systemPrompt =
    typeof context.systemPrompt === "string" && context.systemPrompt.trim() !== ""
      ? context.systemPrompt
      : undefined;
  const fingerprints = new Map<string, string>();
  let nextStepIndex = context.firstStepIndex;
  let lastFailure: TerminalErrorInfo | undefined;
  let totalUsage: WireUsage | undefined;

  const streamSimple: StreamFn = (model, transcript, callOptions) => {
    const stream = createAssistantMessageEventStream();
    const partial: AssistantMessage = {
      role: "assistant",
      content: [],
      api: model.api,
      provider: model.provider,
      model: model.id,
      usage: zeroPiUsage(),
      stopReason: "pending",
      timestamp: Date.now(),
    };
    void (async () => {
      stream.push({ type: "start", partial });
      lastFailure = undefined;
      try {
        if (context.signal.aborted) throw new BridgeError("canceled", "run stopped", false);
        const messages = toWireMessages(transcript.messages);
        const maxTokens = Math.max(
          1,
          Math.floor(
            Math.min(
              context.snapshot.model.max_output_tokens,
              callOptions?.maxTokens ?? context.snapshot.model.max_output_tokens,
            ),
          ),
        );
        const stepIndex = nextStepIndex++;
        const stepId = stepIdFor(context.lease.run_id, stepIndex);
        const reasoning = typeof callOptions?.reasoning === "string" ? callOptions.reasoning.trim() : "";
        const request: ModelRequest = {
          messages,
          max_output_tokens: maxTokens,
          ...(reasoning !== "" && reasoning !== "off" ? { reasoning } : {}),
        };
        const toolNames = context.snapshot.tools.map((tool) => tool.name);
        if (toolNames.length > 0) request.tools = toolNames;
        if (systemPrompt !== undefined) request.system = systemPrompt;

        // Never leak Pi's local default coding prompt (transcript system
        // messages) into the Go-owned model step; only the explicit
        // runtime-only `context.systemPrompt` is sent as `request.system`.
        const fingerprint = requestFingerprint(context.lease.run_id, stepId, stepIndex, request);
        const previousFingerprint = fingerprints.get(stepId);
        if (previousFingerprint !== undefined && previousFingerprint !== fingerprint) {
          throw new RunFailure("duplicate_step_mismatch", `model step ${stepId} was rebuilt with different input`);
        }
        fingerprints.set(stepId, fingerprint);

        const signals = callOptions?.signal ? [context.signal, callOptions.signal] : [context.signal];
        const requestSignal = AbortSignal.any(signals);

        let result: ModelStepResult | undefined;
        for (let attempt = 1; ; attempt++) {
          try {
            result = await context.bridge.modelStep(context.lease, stepId, stepIndex, request, requestSignal);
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

        await flushStepEvents(context.events, result, stepId, context.signal, emitOptions);
        if (result.message.tool_calls.length > 0) {
          context.onToolCalls?.(stepId, stepIndex, result.message.tool_calls);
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

        partial.usage = piUsage(result.usage);
        partial.stopReason = mapStopReason(result.stop_reason);
        const text = result.message.text;
        if (text !== "") {
          partial.content.push({ type: "text", text });
          stream.push({ type: "text_start", contentIndex: 0, partial });
          stream.push({ type: "text_delta", contentIndex: 0, delta: text, partial });
          stream.push({ type: "text_end", contentIndex: 0, content: text, partial });
        }
        let contentIndex = partial.content.length;
        for (const call of result.message.tool_calls) {
          const toolCall: PiToolCall = {
            type: "toolCall",
            id: call.call_id,
            name: call.name,
            arguments: call.args as PiToolCall["arguments"],
          };
          partial.content.push({ ...toolCall, arguments: {} });
          stream.push({ type: "toolcall_start", contentIndex, partial });
          stream.push({ type: "toolcall_delta", contentIndex, delta: JSON.stringify(call.args), partial });
          partial.content[contentIndex] = toolCall;
          stream.push({ type: "toolcall_end", contentIndex, toolCall, partial });
          contentIndex += 1;
        }
        stream.push({ type: "done", reason: partial.stopReason, message: partial });
        stream.end(partial);
      } catch (error) {
        const failure = streamFailure(error, context.signal);
        lastFailure = failure;
        partial.stopReason = failure.code === "canceled" ? "aborted" : "error";
        partial.errorMessage = failure.message;
        stream.push({
          type: "error",
          reason: partial.stopReason === "aborted" ? "aborted" : "error",
          error: partial,
        });
        stream.end(partial);
      }
    })();
    return stream;
  };

  return {
    streamSimple,
    failure: () => lastFailure,
    usage: () => (totalUsage ? { ...totalUsage } : undefined),
  };
}

/** Default R07 factory used by the Pi session lifecycle. */
export const createPiModelStream: RunModelStreamFactory = (context) => createModelStream(context);
