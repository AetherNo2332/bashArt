// Pi ↔ neutral agentloop adapter. All Pi message/type knowledge for the model
// turn lives here; canonical content, step ids, retry classification, events
// and usage accounting remain in loop/host/model-turn.ts.

import {
  createAssistantMessageEventStream,
  type AssistantMessage,
  type Message,
  type ToolCall as PiToolCall,
  type Usage,
} from "@earendil-works/pi-ai";
import type { StreamFn } from "@earendil-works/pi-agent-core";
import type { ModelMessage } from "../../frames.js";
import {
  decodeCanonicalContent,
  normalizeCanonicalPart,
  type CanonicalPart,
} from "../host/content.js";
import {
  createHostModelTurn,
  toWireMessages as neutralToWireMessages,
  type ModelTurnOptions,
} from "../host/model-turn.js";
import { RunFailure, toTerminalError, type TerminalErrorInfo } from "../../worker/run-error.js";
import type { LoopHost } from "../contract/ports.js";
import type {
  ContentPart,
  LoopRunInput,
  ModelTurnInput,
  ModelTurnResult,
  ToolCall as ContractToolCall,
  TranscriptMessage,
  TranscriptPart,
} from "../contract/generated.js";
import type { RunModelContext, RunModelStream, RunModelStreamFactory } from "./model-port.js";

export type ModelStreamOptions = ModelTurnOptions;

export function zeroPiUsage(): Usage {
  return {
    input: 0,
    output: 0,
    cacheRead: 0,
    cacheWrite: 0,
    totalTokens: 0,
    cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 },
  };
}

export function piUsage(usage: ModelTurnResult["usage"]): Usage {
  // Wire input_tokens includes cache-read/cache-write tokens; Pi's input bucket
  // excludes them. Convert once here; cost remains host/Go-owned (zero on Pi).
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

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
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
      // Frozen model-step frames cannot carry reasoning blocks; thinking is
      // dropped and never reinterpreted as neutral text.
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

function canonicalToNeutral(part: CanonicalPart): TranscriptPart {
  if (part.type === "text") return { type: "text", text: part.text };
  if (part.type === "asset") {
    return {
      type: "asset",
      ref: part.ref,
      version: part.version,
      kind: part.kind,
      ...(part.mime_type !== undefined ? { mime_type: part.mime_type } : {}),
      ...(part.alt !== undefined ? { alt: part.alt } : {}),
    };
  }
  return { type: "tool_call", call_id: part.call_id, name: part.name, args: part.args };
}

function contentOnly(parts: readonly CanonicalPart[]): ContentPart[] {
  return parts.map((part) => {
    const neutral = canonicalToNeutral(part);
    if (neutral.type === "tool_call") {
      throw new RunFailure("invalid_value", "tool calls are only valid in assistant content");
    }
    return neutral;
  });
}

interface PiToNeutral {
  message: TranscriptMessage;
  toolName?: string;
}

function piMessageToNeutral(message: Message): PiToNeutral | undefined {
  if (message.role === "system") return undefined;
  if (message.role === "user") {
    const parts = partsFromPiContent(message.content, "user");
    return { message: { role: "user", parts: contentOnly(parts) } };
  }
  if (message.role === "assistant") {
    const parts = partsFromPiContent(message.content, "assistant").map(canonicalToNeutral);
    return { message: { role: "assistant", parts } };
  }
  if (message.role === "toolResult") {
    const parts = partsFromPiContent(message.content, "tool");
    return {
      message: {
        role: "tool",
        call_id: message.toolCallId,
        is_error: message.isError,
        parts: contentOnly(parts),
      },
      ...(typeof message.toolName === "string" && message.toolName !== "" ? { toolName: message.toolName } : {}),
    };
  }
  throw new RunFailure("invalid_value", "unsupported message role in model context");
}

function piMessagesToNeutral(messages: readonly Message[]): {
  messages: TranscriptMessage[];
  toolNames: Map<string, string>;
} {
  const neutral: TranscriptMessage[] = [];
  const toolNames = new Map<string, string>();
  for (const message of messages) {
    const converted = piMessageToNeutral(message);
    if (!converted) continue;
    neutral.push(converted.message);
    if (converted.toolName && converted.message.role === "tool") {
      toolNames.set(converted.message.call_id, converted.toolName);
    }
  }
  return { messages: neutral, toolNames };
}

/**
 * Pi's normalized transcript carries the system prompt as leading `system`
 * messages. Normal turns keep the run-scoped host system prompt; a compaction
 * summary needs the provider's own summarization instruction verbatim.
 */
function piSystemPrompt(messages: readonly Message[]): string | undefined {
  const texts: string[] = [];
  for (const message of messages) {
    if (message.role !== "system") continue;
    if (typeof message.content === "string") {
      if (message.content.trim() !== "") texts.push(message.content);
      continue;
    }
    for (const part of message.content) {
      if (part.type === "text" && part.text.trim() !== "") texts.push(part.text);
    }
  }
  const joined = texts.join("\n\n");
  return joined.trim() === "" ? undefined : joined;
}

/** Legacy Pi-message projection retained for existing model contract tests. */
export function toWireMessages(messages: readonly Message[]): ModelMessage[] {
  const { messages: neutral, toolNames } = piMessagesToNeutral(messages);
  return neutralToWireMessages(neutral, toolNames);
}

function mapStopReason(reason: ModelTurnResult["stop_reason"]): "stop" | "length" | "toolUse" {
  if (reason === "tool_use") return "toolUse";
  if (reason === "length") return "length";
  return "stop";
}

function proposedMaxTokens(raw: unknown): number | undefined {
  if (typeof raw !== "number" || !Number.isFinite(raw)) return undefined;
  return Math.max(1, Math.floor(raw));
}

/**
 * Pi-facing model stream. It is the only module that knows Pi StreamFn /
 * AssistantMessage field names; all actual model-step work is delegated to the
 * provider-neutral host model turn service.
 */
export function createModelStream(
  context: RunModelContext,
  streamOptions: ModelStreamOptions = {},
): RunModelStream {
  const hostTurn = createHostModelTurn(context, streamOptions);
  const tools = context.snapshot.tools.map((tool) => tool.name);
  let purpose: "chat" | "compaction" = "chat";
  const allowLegacyCallReasoning =
    !Object.prototype.hasOwnProperty.call(context, "reasoningLevel") &&
    context.snapshot.reasoning_level === undefined;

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
      try {
        const compaction = purpose === "compaction";
        const { messages } = piMessagesToNeutral(transcript.messages);
        const summarySystemPrompt = compaction ? piSystemPrompt(transcript.messages) : undefined;
        const maxTokens = proposedMaxTokens(callOptions?.maxTokens);
        const input: ModelTurnInput = {
          messages,
          tools: compaction ? [] : tools,
          ...(maxTokens !== undefined ? { max_output_tokens: maxTokens } : {}),
          ...(compaction ? { purpose: "compaction" as const } : {}),
          ...(summarySystemPrompt !== undefined ? { system_prompt: summarySystemPrompt } : {}),
        };
        const result = await hostTurn.modelTurn(
          input,
          callOptions?.signal,
          allowLegacyCallReasoning && typeof callOptions?.reasoning === "string"
            ? callOptions.reasoning
            : undefined,
        );
        partial.usage = piUsage(result.usage);
        partial.stopReason = mapStopReason(result.stop_reason);
        const text = result.text;
        if (text !== "") {
          partial.content.push({ type: "text", text });
          stream.push({ type: "text_start", contentIndex: 0, partial });
          stream.push({ type: "text_delta", contentIndex: 0, delta: text, partial });
          stream.push({ type: "text_end", contentIndex: 0, content: text, partial });
        }
        let contentIndex = partial.content.length;
        for (const call of result.tool_calls as readonly ContractToolCall[]) {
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
        const failure = hostTurn.failure();
        const resolved =
          failure ??
          {
            code: context.signal.aborted ? "canceled" : "internal",
            message: error instanceof Error ? error.message : "model turn failed",
            retryable: false,
          };
        partial.stopReason = resolved.code === "canceled" ? "aborted" : "error";
        partial.errorMessage = resolved.message;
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
    failure: () => hostTurn.failure(),
    usage: () => hostTurn.usage(),
    beginCompaction: () => {
      const previous = purpose;
      purpose = "compaction";
      return () => {
        purpose = previous;
      };
    },
  };
}

export const createPiModelStream: RunModelStreamFactory = (context) => createModelStream(context);

/**
 * Phase 0 provider-side Pi StreamFn over the neutral LoopHost.modelTurn port.
 * Unlike the legacy helper above it never reads callOptions.reasoning; the
 * host binds the run-frozen reasoning level itself.
 */
export function createHostModelStream(input: LoopRunInput, host: LoopHost): RunModelStream {
  let lastFailure: TerminalErrorInfo | undefined;
  const tools = input.tools.map((tool) => tool.name);
  let purpose: "chat" | "compaction" = "chat";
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
        const compaction = purpose === "compaction";
        const { messages } = piMessagesToNeutral(transcript.messages);
        const summarySystemPrompt = compaction ? piSystemPrompt(transcript.messages) : undefined;
        const maxTokens = proposedMaxTokens(callOptions?.maxTokens);
        const result = await host.modelTurn(
          {
            messages,
            tools: compaction ? [] : tools,
            ...(maxTokens !== undefined ? { max_output_tokens: maxTokens } : {}),
            ...(compaction ? { purpose: "compaction" as const } : {}),
            ...(summarySystemPrompt !== undefined ? { system_prompt: summarySystemPrompt } : {}),
          },
          callOptions?.signal,
        );
        partial.usage = piUsage(result.usage);
        partial.stopReason = mapStopReason(result.stop_reason);
        const text = result.text;
        if (text !== "") {
          partial.content.push({ type: "text", text });
          stream.push({ type: "text_start", contentIndex: 0, partial });
          stream.push({ type: "text_delta", contentIndex: 0, delta: text, partial });
          stream.push({ type: "text_end", contentIndex: 0, content: text, partial });
        }
        let contentIndex = partial.content.length;
        for (const call of result.tool_calls as readonly ContractToolCall[]) {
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
        const failure = toTerminalError(error);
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
    beginCompaction: () => {
      const previous = purpose;
      purpose = "compaction";
      return () => {
        purpose = previous;
      };
    },
  };
}
