// Narrow seam between the Pi session lifecycle and the model-step transport.
// The default implementation is worker/model.ts. Larger billing or protocol
// changes stay behind this interface so the session/lifecycle code is stable.

import type { StreamFn } from "@earendil-works/pi-agent-core";
import type {
  BridgeEvent,
  CompactionResult,
  EventsResult,
  Lease,
  ModelRequest,
  ModelStepResult,
  Snapshot,
  ToolAdvanceResult,
  ToolBatchResult,
  ToolCall,
  Usage,
} from "../frames.js";
import type { EventOutbox } from "../loop/host/events.js";
import type { TerminalErrorInfo } from "./run-error.js";

/** The model-step slice plus the optional R10 event/checkpoint writes. */
export interface ModelStepBridge {
  modelStep(
    lease: Lease,
    stepId: string,
    stepIndex: number,
    request: ModelRequest,
    signal?: AbortSignal,
  ): Promise<ModelStepResult>;
  events?(lease: Lease, events: BridgeEvent[], signal?: AbortSignal): Promise<EventsResult>;
  compaction?(
    lease: Lease,
    compactionId: string,
    reason: "budget" | "overflow" | "manual",
    checkpoint: { summary: string; replaces_through_index: number; tokens_before: number; tokens_after: number },
    signal?: AbortSignal,
  ): Promise<CompactionResult>;
  /** R09 ordered tool batch (classification + execution bridge). */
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

export interface RunModelContext {
  bridge: ModelStepBridge;
  lease: Lease;
  snapshot: Snapshot;
  /** Aborted when local work must stop (lease lost, cancel observed, drain deadline). */
  signal: AbortSignal;
  /** Next step index after the assistant turns restored from recovery. */
  firstStepIndex: number;
  /** Optional runtime-only system prompt sent as `request.system` (never from Pi's local default prompt). */
  systemPrompt?: string;
  /** Confirmed event outbox for this run (omitted by narrow fakes). */
  events?: EventOutbox;
  /** R09: registers the ordered tool calls of one completed model step. */
  onToolCalls?: (stepId: string, stepIndex: number, calls: ToolCall[]) => void;
}

export interface RunModelStream {
  /** Pi stream function used as the provider's custom streamSimple. */
  readonly streamSimple: StreamFn;
  /** Classified failure of the last failed stream, when the transport knows one. */
  failure(): TerminalErrorInfo | undefined;
  /** Sum of wire usage across all completed model steps of this run. */
  usage?(): Usage | undefined;
}

export type RunModelStreamFactory = (context: RunModelContext) => RunModelStream;
