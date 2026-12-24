// Pi tool-definition adapter. typebox schemas and Pi ToolDefinition types are
// confined to this Pi module; authorization, approvals, receipts and ordering
// stay in loop/host/tools.ts.

import { Unsafe, type TSchema } from "typebox";
import type { ToolDefinition } from "@earendil-works/pi-coding-agent";
import type { Snapshot } from "../../frames.js";
import { RunFailure } from "../../worker/run-error.js";
import type { ToolTurnCoordinator } from "../host/tools.js";

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

/**
 * Builds Pi tool definitions from the frozen snapshot. The definitions only
 * validate/route; Go revalidates schema, authorization and approval for every
 * call. All tools are sequential so the batch order equals the model order.
 */
export function buildPiToolDefinitions(snapshot: Snapshot, coordinator: ToolTurnCoordinator): ToolDefinition[] {
  const definitions: ToolDefinition[] = [];
  for (const spec of snapshot.tools) {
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
