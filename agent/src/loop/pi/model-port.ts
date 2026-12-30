// Pi-provider internal model port. Only loop/pi may use Pi's StreamFn shapes;
// the host model-turn port in loop/host/model-turn.ts is provider-neutral.

import type { StreamFn } from "@earendil-works/pi-agent-core";
import type { Usage } from "../../frames.js";
import type { HostModelTurnContext } from "../host/model-turn.js";
import type { TerminalErrorInfo } from "../../worker/run-error.js";

export type { ModelStepBridge } from "../host/model-turn.js";

export type RunModelContext = HostModelTurnContext;

export interface RunModelStream {
  /** Pi stream function used as the provider's custom streamSimple. */
  readonly streamSimple: StreamFn;
  /** Classified failure of the last failed stream, when the transport knows one. */
  failure(): TerminalErrorInfo | undefined;
  /** Sum of wire usage across all completed model steps of this run. */
  usage?(): Usage | undefined;
  /**
   * Explicitly mark the following model calls as one Pi compaction attempt
   * (a single candidate may issue more than one summary call). The returned
   * restore function must be called on completion, failure and cancellation.
   */
  beginCompaction?(): () => void;
}

export type RunModelStreamFactory = (context: RunModelContext) => RunModelStream;
