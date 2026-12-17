// Narrow seam between the R06 Pi session lifecycle and the model-step transport.
// The default implementation (bridge-model.ts) speaks ONLY the frozen
// model-step.request / model-step.result frames as they exist today (plain
// text). A richer implementation (multimodal, billing-aware streaming) can be
// injected without touching the session/lifecycle code.

import type { StreamFn } from "@earendil-works/pi-agent-core";
import type { Lease, ModelStepResult, Snapshot } from "../frames.js";
import type { TerminalErrorInfo } from "./run-error.js";

/** The model-step slice of the bridge that a Pi provider needs. */
export interface ModelStepBridge {
  modelStep(
    lease: Lease,
    stepId: string,
    stepIndex: number,
    request: import("../frames.js").ModelRequest,
    signal?: AbortSignal,
  ): Promise<ModelStepResult>;
}

export interface RunModelContext {
  bridge: ModelStepBridge;
  lease: Lease;
  snapshot: Snapshot;
  /** Aborted when local work must stop (lease lost, cancel observed, drain deadline). */
  signal: AbortSignal;
  /** Next step index after the assistant turns restored from recovery. */
  firstStepIndex: number;
}

export interface RunModelStream {
  /** Pi stream function used as the provider's custom streamSimple. */
  readonly streamSimple: StreamFn;
  /** Classified failure of the last failed stream, when the transport knows one. */
  failure(): TerminalErrorInfo | undefined;
}

export type RunModelStreamFactory = (context: RunModelContext) => RunModelStream;
