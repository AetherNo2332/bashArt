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
  compact?(
    candidate: CompactionCandidate,
    refOrSignal?: LoopCompactionRef | AbortSignal,
    signal?: AbortSignal,
  ): Promise<void>;
}

/**
 * Provider-supplied opaque compaction identity. The host records both values
 * without interpreting provider-private continuity data; Pi entry ids never
 * appear in the public CompactionCandidate DTO.
 */
export interface LoopCompactionRef {
  readonly compaction_id: string;
  readonly continuity_ref: string;
}

export interface LoopProvider {
  readonly id: string;
  readonly capabilities: LoopCapabilities;
  run(input: LoopRunInput, host: LoopHost, signal: AbortSignal): Promise<LoopOutcome>;
}
