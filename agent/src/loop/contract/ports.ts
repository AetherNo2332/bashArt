// Phase 0 in-process LoopProvider / LoopHost ports. DTOs and closed enums come
// from generated.ts; these interfaces only describe the provider edge.

import type {
  CompactionCandidate,
  ExecuteToolInput,
  LoopCapabilities,
  LoopOutcome,
  LoopRunInput,
  ModelTurnInput,
  ModelTurnResult,
  ToolResult,
} from "./generated.js";

export interface LoopHost {
  modelTurn(input: ModelTurnInput, signal?: AbortSignal): Promise<ModelTurnResult>;
  executeTool(input: ExecuteToolInput, signal?: AbortSignal): Promise<ToolResult>;
  /** Optional provider compaction candidate submission; confirmation stays host-owned. */
  compact?(candidate: CompactionCandidate, signal?: AbortSignal): Promise<void>;
}

export interface LoopProvider {
  readonly id: string;
  readonly capabilities: LoopCapabilities;
  run(input: LoopRunInput, host: LoopHost, signal: AbortSignal): Promise<LoopOutcome>;
}
