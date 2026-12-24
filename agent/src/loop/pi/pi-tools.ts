// Pi tool-definition adapter. typebox schemas and Pi ToolDefinition types are
// confined to this Pi module; authorization, approvals, receipts and ordering
// stay in loop/host/tools.ts.

import { Unsafe, type TSchema } from "typebox";
import type { ToolDefinition } from "@earendil-works/pi-coding-agent";
import type { Snapshot } from "../../frames.js";
import { RunFailure } from "../../worker/run-error.js";
import type { ToolTurnCoordinator } from "../host/tools.js";
import type { LoopHost } from "../contract/ports.js";
import type {
  ToolDeclaration,
  ToolResult as ContractToolResult,
} from "../contract/generated.js";

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

/**
 * Builds Pi tool definitions from the frozen snapshot. The definitions only
 * validate/route; Go revalidates schema, authorization and approval for every
 * call. All tools are sequential so the batch order equals the model order.
 */
function contractResultText(result: ContractToolResult): string {
  const texts: string[] = [];
  for (const part of result.content) {
    if (part.type === "text") {
      if (part.text !== "") texts.push(part.text);
    } else {
      texts.push(`[${part.kind} ${part.ref}]`);
    }
  }
  if (texts.length > 0) return texts.join("\n");
  return result.is_error ? "Tool call failed" : "(empty tool result)";
}

function isLoopHost(target: ToolTurnCoordinator | LoopHost): target is LoopHost {
  return typeof (target as Partial<LoopHost>).executeTool === "function";
}

export function buildPiToolDefinitions(
  snapshotOrTools: Snapshot | readonly ToolDeclaration[],
  target: ToolTurnCoordinator | LoopHost,
): ToolDefinition[] {
  const tools = Array.isArray(snapshotOrTools)
    ? snapshotOrTools
    : (snapshotOrTools as Snapshot).tools;
  const host = isLoopHost(target) ? target : undefined;
  const coordinator = host ? undefined : (target as ToolTurnCoordinator);
  const definitions: ToolDefinition[] = [];
  for (const spec of tools) {
    if (!isRecord(spec.input_schema)) {
      throw new RunFailure("invalid_value", `tool ${spec.name} has no object input_schema`);
    }
    definitions.push({
      name: spec.name,
      label: spec.name,
      description: spec.description ?? "",
      parameters: Unsafe<TSchema>(spec.input_schema as TSchema),
      executionMode: "sequential",
      execute: async (toolCallId: string, _params: unknown, signal?: AbortSignal) => {
        if (host) {
          let result: ContractToolResult;
          try {
            result = await host.executeTool(
              { call_id: toolCallId, name: spec.name, args: isRecord(_params) ? _params : {} },
              signal,
            );
          } catch (error) {
            const code = (error as { code?: unknown }).code;
            return {
              content: [{ type: "text" as const, text: error instanceof Error ? error.message : "Tool call failed" }],
              details: { status: "error", ...(typeof code === "string" ? { code } : {}) },
              terminate: true,
            };
          }
          return {
            content: [{ type: "text" as const, text: contractResultText(result) }],
            details: {
              call_id: toolCallId,
              status: result.is_error ? "error" : "ok",
              ...(result.code !== undefined ? { code: result.code } : {}),
            },
            ...(result.code !== undefined ? { terminate: true } : {}),
          };
        }
        if (!coordinator) throw new RunFailure("internal", "tool coordinator is not available");
        const execution = await coordinator.executeToolCall(toolCallId, spec.name);
        if (signal?.aborted) {
          return { content: [{ type: "text" as const, text: "Tool call was aborted." }], details: { status: "canceled" }, terminate: true };
        }
        return {
          content: [{ type: "text" as const, text: execution.text }],
          details: execution.details,
          ...(execution.terminate ? { terminate: true } : {}),
        };
      },
    } as unknown as ToolDefinition);
  }
  return definitions;
}

export { appendRecoveredToolResultEntries } from "./pi-recovery.js";
