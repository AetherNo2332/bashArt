// T18 model-step contracts. Pure stepping helpers used by the eventual stream
// adapter: stable step identity and ordered text delta reassembly.

import { createHash } from "node:crypto";

/**
 * Stable step id for one (run, step index). A stream interruption retries the
 * SAME step id; a new index gets a new id. The id satisfies the protocol id
 * pattern regardless of the input run id length.
 */
export function stepIdFor(runId: string, stepIndex: number): string {
  if (!Number.isInteger(stepIndex) || stepIndex < 0) throw new RangeError("step index must be a non-negative integer");
  const digest = createHash("sha256").update(`${runId}\u0000${stepIndex}`).digest("hex").slice(0, 32);
  return `ms_${digest}`;
}

export interface CompletedText {
  /** Authoritative full text of the completed step. */
  text: string;
  /** Tail that was not yet emitted as a delta; empty when deltas covered it. */
  remaining: string;
}

/**
 * Reassembles streamed text deltas and reconciles them with the final step
 * result. If the final text extends the streamed prefix, only the missing tail
 * is emitted; if it does not extend it, the final text wins and nothing stale
 * is re-emitted.
 */
export class TextDeltaAccumulator {
  private streamed = "";

  get partial(): string {
    return this.streamed;
  }

  get length(): number {
    return this.streamed.length;
  }

  append(delta: string): void {
    if (delta !== "") this.streamed += delta;
  }

  complete(finalText: string): CompletedText {
    if (finalText.startsWith(this.streamed)) {
      return { text: finalText, remaining: finalText.slice(this.streamed.length) };
    }
    return { text: finalText, remaining: "" };
  }

  reset(): void {
    this.streamed = "";
  }
}
