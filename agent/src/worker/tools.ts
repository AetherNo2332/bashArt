// R09 controlled tool port. Go owns authorization, approvals, durable receipts
// and all side effects; this module only registers the frozen tool schemas with
// Pi, forwards ordered model tool calls through tool-batch/tool-advance, and
// turns the returned results/errors into Pi tool results and confirmed events.
//
// Batch ordering:
//   toolBatch      classifies every call once (execute / pending_approval / denied)
//   toolAdvance    walks the batch from the first unfinished index, executes
//                  allowed calls (idempotent receipts), and stops before a
//                  pending, denied, expired or unknown-outcome call.
// The client never invents operation ids or approval decisions.

import { createHash } from "node:crypto";
import { Unsafe, type TSchema } from "typebox";
import type { ToolResultMessage } from "@earendil-works/pi-ai";
import type {
  SessionEntry,
  SessionMessageEntry,
  ToolDefinition,
} from "@earendil-works/pi-coding-agent";
import { BridgeError } from "../bridge.js";
import type {
  Lease,
  Snapshot,
  ToolAdvanceResult,
  ToolBatchResult,
  ToolCall,
  ToolDecision,
  ToolResult,
} from "../frames.js";
import type { EventOutbox } from "../loop/host/events.js";
import { stepIdFor } from "../loop/host/model-stream.js";
import type { RecoveryPlan } from "./pi-recovery.js";
import { RecoveryError } from "../loop/host/recovery.js";
import { RunFailure, toTerminalError, type TerminalErrorInfo } from "./run-error.js";

export interface ToolBridge {
  toolBatch(lease: Lease, batchId: string, stepId: string, calls: ToolCall[], signal?: AbortSignal): Promise<ToolBatchResult>;
  toolAdvance(lease: Lease, batchId: string, afterIndex: number, signal?: AbortSignal): Promise<ToolAdvanceResult>;
}

export interface ToolCoordinatorOptions {
  bridge: ToolBridge;
  lease: Lease;
  snapshot: Snapshot;
  signal: AbortSignal;
  outbox?: EventOutbox;
  maxAttempts?: number;
  retryDelayMs?: number;
  /** Poll interval while an approval is pending; the renewed lease stays held. */
  approvalPollMs?: number;
  sleep?: (ms: number, signal?: AbortSignal) => Promise<void>;
}

export interface ToolExecution {
  /** Text handed back to Pi as the tool result content. */
  text: string;
  /** Server result status, or pending_approval / failed / denied placeholders. */
  status: string;
  /** True when Pi must stop the current agent loop (approval pause/failure). */
  terminate: boolean;
  details: Record<string, unknown>;
}

export interface PendingBatchInfo {
  batchId: string;
  stepId: string;
  stepIndex: number;
  calls: ToolCall[];
  /** Number of leading calls that already have a tool result on the branch. */
  afterIndex: number;
}

export type BatchDisposition = "complete" | "denied" | "unknown";

interface Batch {
  batchId: string;
  stepId: string;
  calls: ToolCall[];
  callIndex: Map<string, number>;
  decisions: ToolDecision[];
  results: Array<ToolResult | undefined>;
  processing?: Promise<void>;
  disposition?: BatchDisposition;
  failure?: TerminalErrorInfo;
  emittedResults: Set<number>;
  emittedStatuses: Set<string>;
}

interface ResumedBatch {
  results: Array<ToolResult | undefined>;
  disposition?: BatchDisposition;
}

export function toolBatchIdFor(runId: string, stepId: string): string {
  const digest = createHash("sha256").update(`${runId}\u0000${stepId}\u0000tool-batch`).digest("hex").slice(0, 32);
  return `tb_${digest}`;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function waitUnlessAborted(ms: number, signal?: AbortSignal): Promise<void> {
  if (ms <= 0 || signal?.aborted) return Promise.resolve();
  return new Promise<void>((resolve) => {
    let settled = false;
    const finish = (): void => {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      signal?.removeEventListener("abort", finish);
      resolve();
    };
    const timer = setTimeout(finish, ms);
    signal?.addEventListener("abort", finish, { once: true });
  });
}

/** Plain text handed to the model / Pi for one structured ToolResult. */
export function toolResultText(result: ToolResult): string {
  const texts: string[] = [];
  for (const part of result.content ?? []) {
    if (part.text !== undefined && part.text !== "") {
      texts.push(part.text);
    } else if (part.ref !== undefined) {
      texts.push(`[${part.kind} ${part.ref}]`);
    } else {
      texts.push(JSON.stringify(part));
    }
  }
  if (texts.length > 0) return texts.join("\n");
  if (result.error) return result.error.message || "tool call failed";
  if (result.status === "pending_approval") return "Tool call is awaiting approval.";
  return "(empty tool result)";
}

/** Reason text for a call that was never dispatched because the batch stopped early. */
export function notExecutedText(status: string | undefined): string {
  if (status === "denied") return "Tool call was not executed because an earlier tool call was denied.";
  if (status === "unknown" || status === "partial") {
    return "Tool call was not executed because an earlier tool call has an unknown outcome.";
  }
  return "Tool call was not executed.";
}

function placeholderResult(call: ToolCall, message: string, status: "denied" | "error" = "error"): ToolResult {
  return {
    call_id: call.call_id,
    status,
    error: { class: status === "denied" ? "denied" : "internal", message },
  };
}

/**
 * Computes the pending tool batch from a recovery plan. The assistant entry
 * that produced the pending calls determines its stable model step id, and
 * therefore the deterministic batch id used before a crash.
 */
export function pendingBatchInfo(runId: string, plan: RecoveryPlan): PendingBatchInfo | undefined {
  if (plan.pendingToolCalls.length === 0) return undefined;
  const pendingIds = new Set(plan.pendingToolCalls.map((call) => call.call_id));
  const assistants = plan.restored.filter((entry) => entry.role === "assistant");
  let ownerIndex = -1;
  for (let index = assistants.length - 1; index >= 0; index--) {
    const calls = assistants[index]?.tool_calls ?? [];
    if (calls.some((call) => pendingIds.has(call.call_id))) {
      ownerIndex = index;
      break;
    }
  }
  if (ownerIndex < 0) throw new RecoveryError("tool_call_mismatch", "pending tool calls have no owning assistant entry");
  if (ownerIndex !== assistants.length - 1) {
    throw new RecoveryError("tool_call_mismatch", "pending tool calls are not on the last assistant entry");
  }
  const owner = assistants[ownerIndex];
  if (!owner) throw new RecoveryError("tool_call_mismatch", "pending tool call owner is missing");
  const calls = owner.tool_calls ?? [];
  for (const call of calls) {
    if (!pendingIds.has(call.call_id) && !plan.restored.some((entry) => entry.role === "tool" && entry.tool_call_id === call.call_id)) {
      throw new RecoveryError("tool_call_mismatch", `tool call ${call.call_id} has neither a result nor a pending decision`);
    }
  }
  for (const pending of pendingIds) {
    if (!calls.some((call) => call.call_id === pending)) {
      throw new RecoveryError("tool_call_mismatch", `pending tool call ${pending} belongs to another assistant entry`);
    }
  }
  const ownerPosition = plan.restored.indexOf(owner);
  for (const later of plan.restored.slice(ownerPosition + 1)) {
    if (later.role !== "tool") {
      throw new RecoveryError("tool_call_mismatch", "pending tool calls are followed by a non-tool entry");
    }
    if (!calls.some((call) => call.call_id === later.tool_call_id)) {
      throw new RecoveryError("tool_call_mismatch", "a tool result after the pending batch does not belong to it");
    }
  }
  const completedIds = new Set<string>();
  for (const entry of plan.restored) {
    if (entry.role === "tool" && entry.tool_call_id) completedIds.add(entry.tool_call_id);
  }
  let afterIndex = 0;
  let missingSeen = false;
  for (const call of calls) {
    if (completedIds.has(call.call_id)) {
      if (missingSeen) {
        throw new RecoveryError("tool_call_mismatch", "completed tool results are not a prefix of the pending batch");
      }
      afterIndex += 1;
    } else {
      missingSeen = true;
    }
  }
  if (!missingSeen || afterIndex >= calls.length) {
    throw new RecoveryError("tool_call_mismatch", "pending tool calls have no unresolved call at the end of the batch");
  }
  const stepId = stepIdFor(runId, ownerIndex);
  return { batchId: toolBatchIdFor(runId, stepId), stepId, stepIndex: ownerIndex, calls, afterIndex };
}

export class ToolTurnCoordinator {
  private readonly bridge: ToolBridge;
  private readonly lease: Lease;
  private readonly snapshot: Snapshot;
  private readonly signal: AbortSignal;
  private readonly outbox: EventOutbox | undefined;
  private readonly maxAttempts: number;
  private readonly retryDelayMs: number;
  private readonly approvalPollMs: number;
  private readonly sleep: (ms: number, signal?: AbortSignal) => Promise<void>;
  private readonly byCall = new Map<string, Batch>();
  private lastBatch: Batch | undefined;
  private abortHandler: (() => void) | undefined;
  private currentFailure: TerminalErrorInfo | undefined;

  constructor(options: ToolCoordinatorOptions) {
    this.bridge = options.bridge;
    this.lease = options.lease;
    this.snapshot = options.snapshot;
    this.signal = options.signal;
    this.outbox = options.outbox;
    this.maxAttempts = Math.max(1, Math.min(10, Math.floor(options.maxAttempts ?? 3)));
    this.retryDelayMs = Math.max(0, Math.floor(options.retryDelayMs ?? 200));
    this.approvalPollMs = Math.max(0, Math.floor(options.approvalPollMs ?? 500));
    this.sleep = options.sleep ?? waitUnlessAborted;
  }

  get failure(): TerminalErrorInfo | undefined {
    return this.currentFailure;
  }

  setAbortHandler(handler: () => void): void {
    this.abortHandler = handler;
  }

  /** Called by the model port after one completed model step returned tool calls. */
  registerModelToolCalls(stepId: string, _stepIndex: number, calls: ToolCall[]): void {
    if (calls.length === 0) return;
    const batch = this.createBatch(stepId, calls);
    this.lastBatch = batch;
  }

  private createBatch(stepId: string, calls: ToolCall[]): Batch {
    const batchId = toolBatchIdFor(this.lease.run_id, stepId);
    const callIndex = new Map<string, number>();
    for (let index = 0; index < calls.length; index++) {
      const call = calls[index];
      if (!call) continue;
      if (callIndex.has(call.call_id)) {
        throw new RunFailure("duplicate_id", `duplicate tool call id ${call.call_id} in one model step`);
      }
      callIndex.set(call.call_id, index);
    }
    const batch: Batch = {
      batchId,
      stepId,
      calls,
      callIndex,
      decisions: [],
      results: new Array<ToolResult | undefined>(calls.length).fill(undefined),
      emittedResults: new Set<number>(),
      emittedStatuses: new Set<string>(),
    };
    for (const call of calls) this.byCall.set(call.call_id, batch);
    return batch;
  }

  /**
   * Executes one Pi tool call by joining the batch registered for its model
   * step. The first call drives the whole ordered batch; later calls reuse the
   * already stored results/placeholders.
   */
  async executeToolCall(callId: string, name: string): Promise<ToolExecution> {
    const batch = this.byCall.get(callId);
    if (!batch) {
      return this.failExecution(new RunFailure("invalid_value", `tool call ${callId} has no registered model batch`));
    }
    const index = batch.callIndex.get(callId);
    if (index === undefined || batch.calls[index]?.name !== name) {
      return this.failExecution(new RunFailure("invalid_value", `tool call ${callId} does not match its registered batch entry`));
    }
    if (!batch.processing) {
      batch.processing = (async () => {
        try {
          const result = await this.retry(() => this.bridge.toolBatch(this.lease, batch.batchId, batch.stepId, batch.calls, this.signal));
          this.validateBatchResult(batch, result);
          await this.advanceLoop(batch, 0);
        } catch (error) {
          this.recordFailure(batch, error);
        }
      })();
    }
    await batch.processing;
    if (this.signal.aborted) {
      return { text: "Tool call was aborted.", status: "canceled", terminate: true, details: { call_id: callId, code: "canceled" } };
    }
    if (batch.failure) {
      return {
        text: `Tool call ${name} failed: ${batch.failure.message}`,
        status: "error",
        terminate: true,
        details: { call_id: callId, code: batch.failure.code },
      };
    }
    const result = batch.results[index];
    if (result) {
      return {
        text: toolResultText(result),
        status: result.status,
        terminate: false,
        details: {
          call_id: callId,
          status: result.status,
          ...(result.cost ? { cost: result.cost } : {}),
        },
      };
    }
    const message = notExecutedText(batch.disposition);
    return {
      text: message,
      status: batch.disposition === "denied" ? "denied" : "error",
      terminate: false,
      details: { call_id: callId, status: batch.disposition ?? "error" },
    };
  }

  /**
   * Resumes a recovered batch from the first unfinished index. Calls
   * toolBatch once with the same deterministic id (idempotent; recreates the
   * batch/approvals if the previous worker died before saving it), then
   * advances through toolAdvance.
   */
  async resumeBatch(info: PendingBatchInfo): Promise<ResumedBatch> {
    const batch = this.createBatch(info.stepId, info.calls);
    if (batch.batchId !== info.batchId) throw new RunFailure("invalid_frame", "pending batch id does not match its stable step id");
    this.lastBatch = batch;
    batch.processing = (async () => {
      try {
        const result = await this.retry(() => this.bridge.toolBatch(this.lease, batch.batchId, batch.stepId, batch.calls, this.signal));
        this.validateBatchResult(batch, result);
        await this.advanceLoop(batch, info.afterIndex);
      } catch (error) {
        this.recordFailure(batch, error);
      }
    })();
    await batch.processing;
    if (batch.failure) {
      throw new RunFailure(batch.failure.code, batch.failure.message, batch.failure.retryable);
    }
    return { results: batch.results.slice(), disposition: batch.disposition };
  }

  private validateBatchResult(batch: Batch, result: ToolBatchResult): void {
    if (result.batch_id !== batch.batchId) throw new RunFailure("invalid_frame", "tool-batch.result batch_id mismatch");
    if (!Array.isArray(result.decisions) || result.decisions.length !== batch.calls.length) {
      throw new RunFailure("invalid_frame", "tool-batch.result decisions do not cover the ordered calls");
    }
    for (let index = 0; index < batch.calls.length; index++) {
      const decision = result.decisions[index];
      if (!decision || decision.call_id !== batch.calls[index]?.call_id) {
        throw new RunFailure("invalid_frame", "tool-batch.result decisions are out of order");
      }
    }
    if (!Number.isSafeInteger(result.next_index) || result.next_index < 0 || result.next_index > batch.calls.length) {
      throw new RunFailure("invalid_frame", "tool-batch.result next_index is out of range");
    }
    batch.decisions = result.decisions;
  }

  private async advanceLoop(batch: Batch, startCursor: number): Promise<void> {
    let cursor = startCursor;
    while (cursor < batch.calls.length) {
      if (this.signal.aborted) throw new BridgeError("canceled", "run stopped", false);
      const advance = await this.retry(() => this.bridge.toolAdvance(this.lease, batch.batchId, cursor, this.signal));
      if (advance.batch_id !== batch.batchId) throw new RunFailure("invalid_frame", "tool-advance.result batch_id mismatch");
      if (!Number.isSafeInteger(advance.next_index) || advance.next_index < cursor || advance.next_index > batch.calls.length) {
        throw new RunFailure("invalid_frame", "tool-advance.result next_index is out of range");
      }
      if (!Array.isArray(advance.results) || advance.results.length > batch.calls.length - cursor) {
        throw new RunFailure("invalid_frame", "tool-advance.result results are out of range");
      }
      for (let offset = 0; offset < advance.results.length; offset++) {
        const result = advance.results[offset];
        if (!result || result.call_id !== batch.calls[cursor + offset]?.call_id) {
          throw new RunFailure("invalid_frame", "tool-advance.result results are out of call order");
        }
      }
      const completed = advance.next_index - cursor;
      if (advance.results.length < completed) {
        throw new RunFailure("invalid_frame", "tool-advance.result is missing completed results");
      }
      if (advance.status === "complete" || advance.status === "denied") {
        if (advance.results.length !== completed) {
          throw new RunFailure("invalid_frame", "tool-advance.result has unexpected trailing results");
        }
      } else if (advance.results.length > completed + 1) {
        throw new RunFailure("invalid_frame", "tool-advance.result has too many trailing results");
      }
      for (let offset = 0; offset < completed; offset++) {
        const result = advance.results[offset];
        if (!result || result.status === "pending_approval") {
          throw new RunFailure("invalid_frame", "tool-advance.result mixed a pending placeholder into completed results");
        }
        await this.recordResult(batch, cursor + offset, result);
      }

      if (advance.status === "pending_approval") {
        if (advance.next_index >= batch.calls.length) {
          throw new RunFailure("invalid_frame", "tool-advance.result pending status has no pending call");
        }
        const trailing = advance.results[completed];
        if (trailing && (trailing.status !== "pending_approval" || trailing.call_id !== batch.calls[advance.next_index]?.call_id)) {
          throw new RunFailure("invalid_frame", "tool-advance.result pending placeholder does not match the next call");
        }
        await this.emitStatus(batch, "pending_approval");
        // Go has no push channel for approval decisions. Pause here instead of
        // executing the pending call: keep renewing the lease and poll
        // tool-advance from the same first unfinished index until the approval
        // is approved, denied or expired (or the run signal aborts).
        cursor = advance.next_index;
        await this.sleep(this.approvalPollMs, this.signal);
        if (this.signal.aborted) throw new BridgeError("canceled", "run stopped", false);
        continue;
      }
      if (advance.status === "complete") {
        if (advance.next_index !== batch.calls.length) {
          throw new RunFailure("invalid_frame", "tool-advance.result complete before every call has a result");
        }
        batch.disposition = "complete";
        await this.emitStatus(batch, "complete");
        return;
      }
      if (advance.status === "denied") {
        if (completed === 0) throw new RunFailure("invalid_frame", "tool-advance.result denied made no progress");
        batch.disposition = "denied";
        await this.emitStatus(batch, "denied");
        return;
      }
      // status === "partial"
      const trailing = advance.results[completed];
      if (trailing && advance.next_index < batch.calls.length) {
        if (trailing.call_id !== batch.calls[advance.next_index]?.call_id) {
          throw new RunFailure("invalid_frame", "tool-advance.result partial error does not match the unknown-outcome call");
        }
        // Go reports an intent whose outcome is unknown as an error result for
        // the call at next_index, without marking it done. Surface that error
        // once, stop advancing the remainder of the batch, and never retry the
        // side effect locally.
        await this.recordResult(batch, advance.next_index, trailing);
        batch.disposition = "unknown";
        await this.emitStatus(batch, "partial");
        return;
      }
      if (advance.next_index > cursor) {
        cursor = advance.next_index;
        continue;
      }
      throw new RunFailure("invalid_frame", "tool-advance.result partial made no progress");
    }
    batch.disposition = "complete";
    await this.emitStatus(batch, "complete");
  }

  private async recordResult(batch: Batch, index: number, result: ToolResult): Promise<void> {
    const call = batch.calls[index];
    if (!call || result.call_id !== call.call_id) {
      throw new RunFailure("invalid_frame", "tool result does not match its call_id at the batch index");
    }
    if (batch.emittedResults.has(index)) return;
    batch.results[index] = result;
    batch.emittedResults.add(index);
    if (this.outbox) {
      const text = toolResultText(result);
      this.outbox.add(`tool:${batch.batchId}`, index, {
        kind: "tool_result",
        call_id: call.call_id,
        name: call.name,
        status: result.status,
        ...(text !== "" ? { text } : {}),
      });
      await this.flushConfirmed();
    }
  }

  private async emitStatus(batch: Batch, status: string): Promise<void> {
    if (batch.emittedStatuses.has(status)) return;
    batch.emittedStatuses.add(status);
    if (!this.outbox) return;
    this.outbox.add(`toolstatus:${batch.batchId}:${status}`, 0, { kind: "status", status });
    await this.flushConfirmed();
  }

  private async flushConfirmed(): Promise<void> {
    const outbox = this.outbox;
    if (!outbox) return;
    for (let attempt = 1; ; attempt++) {
      await outbox.flush(this.signal);
      if (outbox.pendingCount === 0) return;
      if (attempt >= this.maxAttempts) {
        throw new RunFailure("unavailable", "tool events were not confirmed by the server", true);
      }
      await this.sleep(this.retryDelayMs * attempt, this.signal);
      if (this.signal.aborted) throw new BridgeError("canceled", "run stopped", false);
    }
  }

  private async retry<T>(operation: () => Promise<T>): Promise<T> {
    for (let attempt = 1; ; attempt++) {
      try {
        return await operation();
      } catch (error) {
        if (this.signal.aborted) throw error;
        const retryable = error instanceof BridgeError && error.retryable;
        if (!retryable || attempt >= this.maxAttempts) throw error;
        const delay = Math.min(5000, Math.max(0, error.retryAfterMs ?? this.retryDelayMs * attempt));
        await this.sleep(delay, this.signal);
        if (this.signal.aborted) throw new BridgeError("canceled", "run stopped", false);
      }
    }
  }

  private recordFailure(batch: Batch, error: unknown): void {
    if (this.signal.aborted) return;
    const info = toTerminalError(error);
    if (!batch.failure) batch.failure = info;
    if (!this.currentFailure) this.currentFailure = info;
    try {
      this.abortHandler?.();
    } catch {
      // Aborting the local Pi loop is best effort; the classified failure is retained.
    }
  }

  private failExecution(error: unknown): ToolExecution {
    if (!this.signal.aborted) {
      const info = toTerminalError(error);
      if (!this.currentFailure) this.currentFailure = info;
      try {
        this.abortHandler?.();
      } catch {
        // Ignore local abort failures; the failure code remains authoritative.
      }
      return { text: `Tool call failed: ${info.message}`, status: "error", terminate: true, details: { code: info.code } };
    }
    return { text: "Tool call was aborted.", status: "canceled", terminate: true, details: { code: "canceled" } };
  }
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

function toolResultEntryId(batchId: string, callId: string): string {
  const digest = createHash("sha256").update(`tool-result\u0000${batchId}\u0000${callId}`).digest("hex").slice(0, 32);
  return `tr_${digest}`;
}

/**
 * Appends Pi toolResult session entries for a resumed batch, starting at
 * fromIndex. Already-completed prefix results are left untouched. Calls Go did
 * not execute (denied/unknown stop) receive an honest error result, not fake
 * success.
 */
export function appendRecoveredToolResultEntries(
  entries: SessionEntry[],
  batchId: string,
  calls: readonly ToolCall[],
  results: ReadonlyArray<ToolResult | undefined>,
  fromIndex: number,
  disposition: BatchDisposition | undefined,
): void {
  let previousId: string | null = entries.at(-1)?.id ?? null;
  const lastTimestamp = entries.at(-1)?.timestamp;
  const parsedLast = lastTimestamp ? Date.parse(lastTimestamp) : Number.NaN;
  let timestampMs = Number.isFinite(parsedLast) ? parsedLast + 1000 : Date.UTC(2026, 0, 1);
  for (let index = fromIndex; index < calls.length; index++) {
    const call = calls[index];
    if (!call) continue;
    const result =
      results[index] ??
      placeholderResult(call, notExecutedText(disposition), disposition === "denied" ? "denied" : "error");
    const text = toolResultText(result);
    const id = toolResultEntryId(batchId, call.call_id);
    const message = {
      role: "toolResult",
      toolCallId: call.call_id,
      toolName: call.name,
      content: [{ type: "text", text }],
      isError: result.status !== "ok",
      timestamp: timestampMs,
    } as unknown as ToolResultMessage;
    const entry: SessionMessageEntry = {
      type: "message",
      id,
      parentId: previousId,
      timestamp: new Date(timestampMs).toISOString(),
      message,
    };
    entries.push(entry);
    previousId = id;
    timestampMs += 1000;
  }
}
