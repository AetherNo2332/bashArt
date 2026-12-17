// Minimal model port over the frozen model-step frame. It deliberately speaks
// only what today's frame can express: a plain-text transcript, optional
// system text and a max output token limit. Tool calls, tool definitions in
// history, reasoning blocks and multimodal parts are rejected explicitly
// instead of being dropped; richer behaviour belongs to the later model port.

import {
  createAssistantMessageEventStream,
  type AssistantMessage,
  type Message,
  type Usage,
} from "@earendil-works/pi-ai";
import type { StreamFn } from "@earendil-works/pi-agent-core";
import { BridgeError } from "../bridge.js";
import type { ModelMessage, ModelRequest, Usage as WireUsage } from "../frames.js";
import { stepIdFor } from "./model-stream.js";
import type { RunModelContext, RunModelStream, RunModelStreamFactory } from "./model-port.js";
import { RunFailure, toTerminalError, type TerminalErrorInfo } from "./run-error.js";
import { zeroPiUsage } from "./pi-recovery.js";

function piUsage(usage: WireUsage): Usage {
  const input = usage.input_tokens;
  const output = usage.output_tokens;
  const cacheRead = usage.cached_tokens ?? 0;
  const cacheWrite = usage.cache_write_tokens ?? 0;
  return {
    input,
    output,
    cacheRead,
    cacheWrite,
    totalTokens: input + output + cacheRead + cacheWrite,
    // Cost is owned and settled by Go's model-step endpoint, never by Pi.
    cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 },
  };
}

function textOfBlocks(content: readonly { type: string; text?: string }[], what: string): string {
  const texts: string[] = [];
  for (const block of content) {
    if (block.type === "text") {
      if (typeof block.text === "string" && block.text !== "") texts.push(block.text);
    } else if (block.type === "thinking") {
      // Reasoning is not representable in the frozen model-step request.
    } else if (block.type === "toolCall") {
      throw new RunFailure(
        "invalid_value",
        `${what} contains a tool call, which the current model-step frame cannot represent`,
      );
    } else {
      throw new RunFailure("invalid_value", `${what} contains unsupported content type ${block.type}`);
    }
  }
  return texts.join("\n");
}

/** Converts Pi's LLM messages into the only message shape the frozen frame allows. */
export function toWireMessages(messages: readonly Message[]): ModelMessage[] {
  const output: ModelMessage[] = [];
  for (const message of messages) {
    if (message.role === "system") continue;
    if (message.role === "user") {
      let text: string;
      if (typeof message.content === "string") {
        text = message.content;
      } else {
        const parts: string[] = [];
        for (const part of message.content) {
          if (part.type === "image") {
            throw new RunFailure("invalid_value", "multimodal image input is not supported by the current model-step frame");
          }
          if (part.type === "text") parts.push(part.text);
        }
        text = parts.join("\n");
      }
      if (text.trim() === "") throw new RunFailure("invalid_value", "user message has no text content to send");
      output.push({ role: "user", content: text });
    } else if (message.role === "assistant") {
      const text = textOfBlocks(message.content, "assistant message");
      if (text.trim() === "") {
        throw new RunFailure("invalid_value", "assistant message has no text content the current model-step frame can send");
      }
      output.push({ role: "assistant", content: text });
    } else if (message.role === "toolResult") {
      const parts: string[] = [];
      for (const part of message.content) {
        if (part.type === "image") {
          throw new RunFailure("invalid_value", "multimodal tool result is not supported by the current model-step frame");
        }
        if (part.type === "text") parts.push(part.text);
      }
      const text = parts.join("\n");
      if (text.trim() === "") throw new RunFailure("invalid_value", "tool result has no text content to send");
      output.push({ role: "tool", content: text, tool_call_id: message.toolCallId, name: message.toolName });
    } else {
      throw new RunFailure("invalid_value", `unsupported message role in model context`);
    }
  }
  if (output.length === 0) throw new RunFailure("invalid_value", "model request has no messages");
  return output;
}

function streamFailure(error: unknown, signal: AbortSignal): TerminalErrorInfo {
  if (signal.aborted) {
    const reason = signal.reason;
    if (reason instanceof RunFailure) return toTerminalError(reason);
    return { code: "canceled", message: "run stopped", retryable: false };
  }
  const info = toTerminalError(error);
  return { ...info, retryable: info.retryable || (error instanceof BridgeError && error.retryable) };
}

/**
 * Builds a Pi provider stream backed by bridge.modelStep with a distinct,
 * stable step id per (run, step index). It never retries by itself and never
 * fabricates a completed message: every failure ends the stream with `error`.
 */
export const createBridgeTextModelStream: RunModelStreamFactory = (context: RunModelContext): RunModelStream => {
  let nextStepIndex = context.firstStepIndex;
  let lastFailure: TerminalErrorInfo | undefined;

  const streamSimple: StreamFn = (model, transcript, options) => {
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
        if (context.signal.aborted) throw new BridgeError("canceled", "run stopped", false);
        const messages = toWireMessages(transcript.messages);
        const maxTokens = Math.max(
          1,
          Math.floor(
            Math.min(
              context.snapshot.model.max_output_tokens,
              options?.maxTokens ?? context.snapshot.model.max_output_tokens,
            ),
          ),
        );
        const request: ModelRequest = { messages, max_output_tokens: maxTokens };
        // The frozen Snapshot carries no system prompt. Pi's local default
        // coding prompt must therefore not leak into the Go-owned model step;
        // a future frozen prompt field belongs to the richer model port.

        const stepIndex = nextStepIndex++;
        const stepId = stepIdFor(context.lease.run_id, stepIndex);
        const signals = options?.signal
          ? [context.signal, options.signal]
          : [context.signal];
        const result = await context.bridge.modelStep(
          context.lease,
          stepId,
          stepIndex,
          request,
          AbortSignal.any(signals),
        );
        if (result.step_id !== stepId) {
          throw new RunFailure("invalid_frame", "model-step response does not match the requested step_id");
        }
        if (result.message.tool_calls.length > 0 || result.stop_reason === "tool_use") {
          throw new RunFailure(
            "invalid_value",
            "model requested tool calls, but no tool port is wired in this worker build",
          );
        }

        partial.usage = piUsage(result.usage);
        partial.stopReason = result.stop_reason === "length" ? "length" : "stop";
        const text = result.message.text;
        if (text !== "") {
          partial.content.push({ type: "text", text });
          stream.push({ type: "text_start", contentIndex: 0, partial });
          stream.push({ type: "text_delta", contentIndex: 0, delta: text, partial });
          stream.push({ type: "text_end", contentIndex: 0, content: text, partial });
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

  return { streamSimple, failure: () => lastFailure };
};
