// B09 recovery ledger builders (ported from the old Go snapshot/takeover +
// workerhttp/recovery projection, adapted to the B03 Node store).
//
// Two entry points:
//  - `buildContinuationRecovery`: rebuild the confirmed prior branch of a new
//    continuation Run from earlier terminal Runs in the same session (messages,
//    confirmed worker events, durable tool batch states, receipts, checkpoints,
//    terminal facts). Capped at 200 prior Runs; a longer history fails closed.
//  - `recoverRunSnapshot` / `createRecoverySnapshotProvider`: same-Run takeover
//    view. With no durably confirmed progress the stored frozen snapshot is
//    returned unchanged; otherwise only the recovery ledger is projected
//    forward from durable store state, preserving all frozen fields.
//
// Node's B03 tool batch payload (`{batch_id, step_id, calls, decisions,
// next_index}`) does NOT carry per-call results, unlike the old Go payload.
// Tool results are therefore taken from the durable receipt journal
// (`agent_receipts.resultJson`, status succeeded/failed); an `intent` receipt is
// an unknown outcome and stays pending. Optional `done`/`result` fields on a
// persisted call are honoured for parity with the old payload if a caller
// records them. Confirmed worker events (`text_delta`, `tool_call`,
// `tool_result`, `status`) and `terminal` events drive the assistant/tool entry
// grouping; `checkpoint` rows supply the confirmed checkpoint.
//
// snapshot.history is display-only and is never read here. Every structural
// inconsistency or stale/out-of-range checkpoint fails closed.

import type {
  Recovery,
  RecoveryCheckpoint,
  RecoveryContentPart,
  RecoveryEntry,
  RecoveryToolCall,
  Snapshot,
} from "../frames.js";
import { PROTOCOL, validateFrame } from "../protocol.js";
import type { PlatformPort } from "../platform/index.js";
import type { AgentStore, Run, RunEvent } from "../store/index.js";
import type { RecoverySnapshotProvider, RecoverySnapshotRequest } from "../scheduler/types.js";
import { AgentCoreError } from "./errors.js";
import {
  PROTOCOL_ID_RE,
  isPlainObject,
  isRecord,
  recoveryBatchId,
  recoveryStepId,
  trimmed,
} from "./util.js";

export const MAX_RECOVERY_PRIOR_RUNS = 200;
export const RECOVERY_EVENT_PAGE_SIZE = 500;
export const DENIED_NOT_EXECUTED_TEXT = "Tool call was not executed because an earlier tool call was denied.";
export const PRIOR_NOT_EXECUTED_TEXT = "tool call was not executed before the prior run ended";
export const PRIOR_UNKNOWN_OUTCOME_TEXT = "tool call outcome is unknown; the prior run ended before its result was confirmed";

const TERMINAL_STATUSES = new Set(["succeeded", "failed", "canceled"]);

function inconsistent(message: string): AgentCoreError {
  return new AgentCoreError("recovery_inconsistent", `recovery failed closed: ${message}`);
}

function invalidStored(message: string): AgentCoreError {
  return new AgentCoreError("recovery_invalid_stored", `stored snapshot is invalid for recovery: ${message}`);
}

// ---------------------------------------------------------------------------
// Public shapes
// ---------------------------------------------------------------------------

export interface ContinuationRecoveryBase {
  /** Rebuilt entries of earlier terminal runs, ids `e_1..e_n` with parent links. */
  entries: RecoveryEntry[];
  /** Message ids of prior runs' user entries (all were injected). */
  injectedMessageIds: string[];
  /** Last prior checkpoint, rebased to the continuation's own confirmed_seq 0. */
  checkpoint: RecoveryCheckpoint | null;
  /** Always 0: the new run's own event sequence starts at 0. */
  confirmedSeq: number;
}

export interface BuildContinuationRecoveryInput {
  /** Run being built (excluded from the prior runs list). */
  runId: string;
  ownerUserId: string;
  sessionId: string;
  /** Accepted for API symmetry; the current input entry is appended by the builder. */
  messageId?: string;
  store: AgentStore;
  maxPriorRuns?: number;
  eventPageSize?: number;
}

export interface RecoverRunSnapshotInput {
  run: Run;
  snapshot: Snapshot;
  store: AgentStore;
  platform?: PlatformPort;
  eventPageSize?: number;
}

export interface RecoveryProviderOptions {
  platform?: PlatformPort;
  eventPageSize?: number;
}

// ---------------------------------------------------------------------------
// Internal scan types
// ---------------------------------------------------------------------------

interface ScannedCall {
  callId: string;
  name: string;
}

interface ScannedStep {
  text: string;
  hasText: boolean;
  calls: ScannedCall[];
}

interface PriorBatchCall {
  callId: string;
  name: string;
  args: Record<string, unknown>;
  done?: boolean;
  result?: Record<string, unknown>;
}

interface PriorToolBatch {
  batchId: string;
  stepId: string;
  calls: PriorBatchCall[];
}

interface TerminalFact {
  status: string;
  finalText: string;
}

interface RunScan {
  steps: ScannedStep[];
  batches: Map<string, PriorToolBatch>;
  batchOrder: string[];
  terminal: TerminalFact | null;
  sawWorker: boolean;
  sawBatch: boolean;
}

interface LoadedReceipt {
  operationKey: string;
  callId: string;
  status: string;
  resultJson: string;
}

type ProgressMode = "takeover" | "prior";

interface ProgressDesc {
  stepIndex: number;
  text: string;
  calls: ScannedCall[];
  batch: PriorToolBatch | null;
}

// ---------------------------------------------------------------------------
// Entry builders (keys follow the canonical Go recovery JSON order)
// ---------------------------------------------------------------------------

function userEntryDraft(runId: string, messageId: string, text: string): RecoveryEntry {
  return {
    id: "",
    parent_id: null,
    run_id: runId,
    role: "user",
    message_id: messageId,
    content: [{ type: "text", text }],
  };
}

function assistantEntryDraft(
  runId: string,
  content: RecoveryContentPart[],
  toolCalls: RecoveryToolCall[],
): RecoveryEntry {
  return {
    id: "",
    parent_id: null,
    run_id: runId,
    role: "assistant",
    content,
    tool_calls: toolCalls,
  };
}

function toolEntryDraft(
  runId: string,
  callId: string,
  name: string,
  content: RecoveryContentPart[],
  isError: boolean,
  receiptId: string | undefined,
): RecoveryEntry {
  const entry: RecoveryEntry = {
    id: "",
    parent_id: null,
    run_id: runId,
    role: "tool",
    content,
    tool_call_id: callId,
    name,
    is_error: isError,
  };
  if (receiptId !== undefined) entry.receipt_id = receiptId;
  return entry;
}

function recoveryText(content: readonly RecoveryContentPart[]): string {
  const texts: string[] = [];
  for (const part of content) {
    if (part.type === "text" && part.text !== "") texts.push(part.text);
  }
  return texts.join("\n");
}

// ---------------------------------------------------------------------------
// Durable event scan
// ---------------------------------------------------------------------------

function parsePayloadObject(payloadJson: unknown, runId: string, seq: number): Record<string, unknown> {
  if (typeof payloadJson !== "string") throw inconsistent(`run ${runId} event ${seq} has no payload`);
  let parsed: unknown;
  try {
    parsed = JSON.parse(payloadJson);
  } catch {
    throw inconsistent(`run ${runId} event ${seq} payload is not valid JSON`);
  }
  if (!isPlainObject(parsed)) throw inconsistent(`run ${runId} event ${seq} payload is not a JSON object`);
  return parsed;
}

function requireOptionalString(payload: Record<string, unknown>, field: string, runId: string, seq: number): string | undefined {
  const value = payload[field];
  if (value === undefined || value === null) return undefined;
  if (typeof value !== "string") throw inconsistent(`run ${runId} event ${seq} has a non-string ${field}`);
  return value;
}

function parseToolBatch(payload: Record<string, unknown>, runId: string, seq: number): PriorToolBatch {
  const batchId = payload["batch_id"];
  const stepId = payload["step_id"];
  if (typeof batchId !== "string" || trimmed(batchId) === "") {
    throw inconsistent(`run ${runId} tool_batch event at seq ${seq} has no batch_id`);
  }
  if (typeof stepId !== "string" || trimmed(stepId) === "") {
    throw inconsistent(`run ${runId} tool_batch event ${batchId} has no step_id`);
  }
  const rawCalls = payload["calls"];
  if (!Array.isArray(rawCalls) || rawCalls.length === 0) {
    throw inconsistent(`run ${runId} tool batch ${batchId} has no calls`);
  }
  const seenCallIds = new Set<string>();
  const calls: PriorBatchCall[] = [];
  for (let index = 0; index < rawCalls.length; index++) {
    const raw = rawCalls[index];
    if (!isPlainObject(raw)) throw inconsistent(`run ${runId} tool batch ${batchId} call ${index} is not an object`);
    const callId = raw["call_id"];
    const name = raw["name"];
    if (typeof callId !== "string" || trimmed(callId) === "" || typeof name !== "string" || trimmed(name) === "") {
      throw inconsistent(`run ${runId} tool batch ${batchId} call ${index} has an invalid call id/name`);
    }
    if (seenCallIds.has(callId)) throw inconsistent(`run ${runId} tool batch ${batchId} has a duplicate call id`);
    seenCallIds.add(callId);
    let args: Record<string, unknown> = {};
    const rawArgs = raw["args"];
    if (rawArgs !== undefined && rawArgs !== null) {
      if (!isPlainObject(rawArgs)) throw inconsistent(`run ${runId} tool batch ${batchId} call ${callId} args are not an object`);
      args = rawArgs;
    }
    const call: PriorBatchCall = { callId, name, args };
    const rawDone = raw["done"];
    if (rawDone !== undefined && rawDone !== null) {
      if (typeof rawDone !== "boolean") throw inconsistent(`run ${runId} tool batch ${batchId} call ${callId} has a non-boolean done flag`);
      call.done = rawDone;
    }
    const rawResult = raw["result"];
    if (rawResult !== undefined && rawResult !== null) {
      if (!isPlainObject(rawResult)) throw inconsistent(`run ${runId} tool batch ${batchId} call ${callId} has an invalid result`);
      call.result = rawResult;
    }
    calls.push(call);
  }
  return { batchId, stepId, calls };
}

function parseTerminalFact(payload: Record<string, unknown>, runId: string, seq: number): TerminalFact {
  const status = payload["status"];
  if (typeof status !== "string" || !TERMINAL_STATUSES.has(status)) {
    throw inconsistent(`run ${runId} terminal event at seq ${seq} has an invalid status`);
  }
  const finalText = payload["final_text"];
  if (finalText !== undefined && finalText !== null && typeof finalText !== "string") {
    throw inconsistent(`run ${runId} terminal event at seq ${seq} has a non-string final_text`);
  }
  return { status, finalText: typeof finalText === "string" ? finalText : "" };
}

async function scanRunState(run: Run, store: AgentStore, pageSize: number): Promise<RunScan> {
  const scan: RunScan = {
    steps: [],
    batches: new Map(),
    batchOrder: [],
    terminal: null,
    sawWorker: false,
    sawBatch: false,
  };
  let open: ScannedStep | null = null;
  let closed = true;
  let after = 0;
  for (;;) {
    let events: RunEvent[];
    try {
      events = await store.runs.listRunEventsAfter(run.ownerUserId, run.id, after, pageSize);
    } catch (error) {
      throw error;
    }
    if (!Array.isArray(events)) throw inconsistent(`run ${run.id} event page is not an array`);
    if (events.length === 0) break;
    for (const event of events) {
      if (!isRecord(event)) throw inconsistent(`run ${run.id} returned an invalid event row`);
      if (typeof event.seq !== "number" || !Number.isSafeInteger(event.seq) || event.seq <= after) {
        throw inconsistent(`run ${run.id} event sequence is not strictly increasing at ${String(event.seq)}`);
      }
      if (typeof event.runId === "string" && event.runId !== "" && event.runId !== run.id) {
        throw inconsistent(`run ${run.id} event ${event.seq} belongs to run ${event.runId}`);
      }
      if (typeof event.kind !== "string" || event.kind === "") {
        throw inconsistent(`run ${run.id} event ${event.seq} has no kind`);
      }
      after = event.seq;
      const payload = parsePayloadObject(event.payloadJson, run.id, event.seq);
      const declaredKind = payload["kind"];
      if (declaredKind !== undefined && declaredKind !== null && typeof declaredKind !== "string") {
        throw inconsistent(`run ${run.id} event ${event.seq} has a non-string worker kind`);
      }
      switch (event.kind) {
        case "text_delta": {
          if (declaredKind !== undefined && declaredKind !== event.kind) {
            throw inconsistent(`run ${run.id} event ${event.seq} payload kind does not match text_delta`);
          }
          const text = requireOptionalString(payload, "text", run.id, event.seq) ?? "";
          scan.sawWorker = true;
          if (open === null || closed || open.hasText) {
            open = { text: "", hasText: false, calls: [] };
            scan.steps.push(open);
            closed = false;
          }
          open.text += text;
          open.hasText = open.hasText || text !== "";
          break;
        }
        case "tool_call": {
          if (declaredKind !== undefined && declaredKind !== event.kind) {
            throw inconsistent(`run ${run.id} event ${event.seq} payload kind does not match tool_call`);
          }
          const callId = requireOptionalString(payload, "call_id", run.id, event.seq) ?? "";
          const name = requireOptionalString(payload, "name", run.id, event.seq) ?? "";
          if (trimmed(callId) === "" || trimmed(name) === "") {
            throw inconsistent(`run ${run.id} tool_call event at seq ${event.seq} has no call_id/name`);
          }
          scan.sawWorker = true;
          if (open === null || closed) {
            open = { text: "", hasText: false, calls: [] };
            scan.steps.push(open);
            closed = false;
          }
          open.calls.push({ callId, name });
          break;
        }
        case "tool_result":
        case "status": {
          if (declaredKind !== undefined && declaredKind !== event.kind) {
            throw inconsistent(`run ${run.id} event ${event.seq} payload kind does not match ${event.kind}`);
          }
          requireOptionalString(payload, "text", run.id, event.seq);
          requireOptionalString(payload, "call_id", run.id, event.seq);
          requireOptionalString(payload, "name", run.id, event.seq);
          requireOptionalString(payload, "status", run.id, event.seq);
          scan.sawWorker = true;
          open = null;
          closed = true;
          break;
        }
        case "tool_batch": {
          const batch = parseToolBatch(payload, run.id, event.seq);
          if (!scan.batches.has(batch.batchId)) scan.batchOrder.push(batch.batchId);
          scan.batches.set(batch.batchId, batch);
          scan.sawBatch = true;
          open = null;
          closed = true;
          break;
        }
        case "terminal": {
          scan.terminal = parseTerminalFact(payload, run.id, event.seq);
          open = null;
          closed = true;
          break;
        }
        case "checkpoint":
        case "control_task":
        case "control_lease_release": {
          open = null;
          closed = true;
          break;
        }
        default:
          // Unknown/legacy kinds do not participate in the assistant/tool step grouping.
          break;
      }
    }
    if (events.length < pageSize) break;
  }
  return scan;
}

// ---------------------------------------------------------------------------
// Receipts
// ---------------------------------------------------------------------------

async function loadRunReceipts(run: Run, store: AgentStore): Promise<Map<string, LoadedReceipt>> {
  const rows = await store.receipts.listRunReceipts(run.ownerUserId, run.id);
  if (!Array.isArray(rows)) throw inconsistent(`run ${run.id} receipts are not an array`);
  const out = new Map<string, LoadedReceipt>();
  for (const row of rows) {
    if (!isRecord(row)) throw inconsistent(`run ${run.id} returned an invalid receipt row`);
    if (typeof row.runId === "string" && row.runId !== "" && row.runId !== run.id) {
      throw inconsistent(`receipt ${String(row.operationKey)} of run ${row.runId} leaked into run ${run.id}`);
    }
    if (typeof row.callId !== "string" || trimmed(row.callId) === "") {
      throw inconsistent(`run ${run.id} receipt ${String(row.operationKey)} has no call id`);
    }
    if (out.has(row.callId)) throw inconsistent(`run ${run.id} has two receipts for call ${row.callId}`);
    if (typeof row.operationKey !== "string" || row.operationKey === "" || !PROTOCOL_ID_RE.test(row.operationKey)) {
      throw inconsistent(`run ${run.id} receipt for call ${row.callId} has an unrepresentable operation key`);
    }
    out.set(row.callId, {
      operationKey: row.operationKey,
      callId: row.callId,
      status: typeof row.status === "string" ? row.status : "",
      resultJson: typeof row.resultJson === "string" ? row.resultJson : "",
    });
  }
  return out;
}

// ---------------------------------------------------------------------------
// Tool result projection (text + pinned asset parts only)
// ---------------------------------------------------------------------------

interface RecoveryParts {
  parts: RecoveryContentPart[];
  isError: boolean;
  status: string;
}

function stringField(raw: Record<string, unknown>, field: string): string {
  const value = raw[field];
  if (value === undefined || value === null) return "";
  if (typeof value !== "string") throw inconsistent(`tool result content field ${field} is not a string`);
  return value;
}

function isAssetKind(kind: string): boolean {
  return kind === "image" || kind === "video" || kind === "audio" || kind === "file";
}

/**
 * Project one persisted tool-result content item into recovery parts. Mirrors
 * the old Go projection: text is preserved for any text-bearing kind, pinned
 * asset references become asset parts (with any leading text kept), and an
 * unpinned asset/non-text part fails closed. Empty text parts are omitted
 * because the frozen TS validator rejects empty text content.
 */
function recoveryPartsOfContentItem(raw: unknown, runId: string, callId: string): RecoveryContentPart[] {
  if (!isPlainObject(raw)) throw inconsistent(`run ${runId} call ${callId} tool result content is not an object`);
  const type = stringField(raw, "type");
  const kindRaw = stringField(raw, "kind");
  const kind = trimmed(kindRaw);
  const text = stringField(raw, "text");
  const ref = stringField(raw, "ref");
  const version = stringField(raw, "version");
  const mimeType = stringField(raw, "mime_type");
  const alt = stringField(raw, "alt");
  if (type === "asset" || trimmed(ref) !== "" || isAssetKind(kind) || version !== "" || mimeType !== "" || alt !== "") {
    if (trimmed(ref) === "") throw inconsistent(`run ${runId} call ${callId} asset reference is missing ref`);
    if (trimmed(version) === "") throw inconsistent(`run ${runId} call ${callId} asset reference ${ref} is missing its pinned version`);
    if (!isAssetKind(kind)) throw inconsistent(`run ${runId} call ${callId} asset reference ${ref} has unsupported kind ${JSON.stringify(kindRaw)}`);
    const parts: RecoveryContentPart[] = [];
    if (text !== "") parts.push({ type: "text", text });
    const asset: RecoveryContentPart = { type: "asset", ref, version, kind: kind as "image" | "video" | "audio" | "file" };
    if (mimeType !== "") asset.mime_type = mimeType;
    if (alt !== "") asset.alt = alt;
    parts.push(asset);
    return parts;
  }
  if (type !== "" && type !== "text") {
    throw inconsistent(`run ${runId} call ${callId} tool result content has unsupported type ${JSON.stringify(type)}`);
  }
  if (kind === "" || kind === "text" || kind === "json") {
    return text !== "" ? [{ type: "text", text }] : [];
  }
  throw inconsistent(`run ${runId} call ${callId} tool result content kind ${JSON.stringify(kindRaw)} has neither text nor pin metadata`);
}

function recoveryPartsOfResult(run: Run, call: PriorBatchCall, result: Record<string, unknown>): RecoveryParts {
  const rawCallId = result["call_id"];
  if (rawCallId !== undefined && rawCallId !== null) {
    if (typeof rawCallId !== "string") throw inconsistent(`run ${run.id} call ${call.callId} tool result call_id is not a string`);
    if (rawCallId !== "" && rawCallId !== call.callId) {
      throw inconsistent(`run ${run.id} call ${call.callId} tool result belongs to call ${rawCallId}`);
    }
  }
  const status = result["status"];
  if (status !== "ok" && status !== "error" && status !== "denied") {
    throw inconsistent(`run ${run.id} call ${call.callId} has an unconfirmed tool result status ${JSON.stringify(status)}`);
  }
  const rawContent = result["content"];
  if (rawContent !== undefined && rawContent !== null && !Array.isArray(rawContent)) {
    throw inconsistent(`run ${run.id} call ${call.callId} tool result content is not an array`);
  }
  const parts: RecoveryContentPart[] = [];
  for (const item of (rawContent as unknown[] | undefined) ?? []) {
    parts.push(...recoveryPartsOfContentItem(item, run.id, call.callId));
  }
  let errorPresent = false;
  let errorMessage = "";
  const rawError = result["error"];
  if (rawError !== undefined && rawError !== null) {
    if (!isPlainObject(rawError)) throw inconsistent(`run ${run.id} call ${call.callId} tool result error is not an object`);
    errorPresent = true;
    const msg = rawError["message"];
    if (msg !== undefined && msg !== null && typeof msg !== "string") {
      throw inconsistent(`run ${run.id} call ${call.callId} tool result error message is not a string`);
    }
    errorMessage = typeof msg === "string" ? msg : "";
  }
  if (parts.length === 0 && errorPresent && trimmed(errorMessage) !== "") {
    parts.push({ type: "text", text: errorMessage });
  }
  const isError = status !== "ok" || errorPresent;
  return { parts, isError, status };
}

interface ReconciledResult {
  completed: boolean;
  result?: Record<string, unknown>;
}

function reconciledCallResult(
  run: Run,
  call: PriorBatchCall,
  receipt: LoadedReceipt | undefined,
): ReconciledResult {
  if (call.done === true) {
    if (call.result === undefined) throw inconsistent(`run ${run.id} call ${call.callId} is marked done without a result`);
    return { completed: true, result: call.result };
  }
  if (call.result !== undefined) throw inconsistent(`run ${run.id} call ${call.callId} has a result but is not marked done`);
  if (receipt) {
    switch (receipt.status) {
      case "intent":
      case "":
        return { completed: false };
      case "succeeded":
      case "failed": {
        const raw = receipt.resultJson.trim();
        if (raw === "" || raw === "null") {
          throw inconsistent(`run ${run.id} call ${call.callId} has a terminal receipt without a stored result`);
        }
        let parsed: unknown;
        try {
          parsed = JSON.parse(raw);
        } catch {
          throw inconsistent(`run ${run.id} call ${call.callId} receipt result is not valid JSON`);
        }
        if (!isPlainObject(parsed)) throw inconsistent(`run ${run.id} call ${call.callId} receipt result is not an object`);
        return { completed: true, result: parsed };
      }
      default:
        throw inconsistent(`run ${run.id} call ${call.callId} has an unknown receipt status ${JSON.stringify(receipt.status)}`);
    }
  }
  return { completed: false };
}

// ---------------------------------------------------------------------------
// Step/batch binding and progress entry construction
// ---------------------------------------------------------------------------

function sameCalls(scanned: readonly ScannedCall[], persisted: readonly PriorBatchCall[]): boolean {
  if (scanned.length !== persisted.length) return false;
  for (let index = 0; index < scanned.length; index++) {
    const a = scanned[index]!;
    const b = persisted[index]!;
    if (a.callId !== b.callId || a.name !== b.name) return false;
  }
  return true;
}

function bindProgressSteps(run: Run, scan: RunScan, baseAssistant: number, mode: ProgressMode): ProgressDesc[] {
  const descs: ProgressDesc[] = scan.steps.map((step, index) => ({
    stepIndex: baseAssistant + index,
    text: step.text,
    calls: step.calls.map((call) => ({ ...call })),
    batch: null,
  }));
  const used = new Set<string>();
  if (mode === "takeover") {
    for (const desc of descs) {
      const stepId = recoveryStepId(run.id, desc.stepIndex);
      const batchId = recoveryBatchId(run.id, stepId);
      const batch = scan.batches.get(batchId);
      if (!batch) {
        if (desc.calls.length > 0) {
          throw inconsistent(
            `run ${run.id} model step ${desc.stepIndex} has confirmed tool calls but no durable tool batch state; arguments are not recoverable`,
          );
        }
        continue;
      }
      if (batch.stepId !== stepId || batch.calls.length !== desc.calls.length) {
        throw inconsistent(`run ${run.id} tool batch ${batch.batchId} does not match model step ${desc.stepIndex}`);
      }
      for (let index = 0; index < desc.calls.length; index++) {
        const scanned = desc.calls[index]!;
        const persisted = batch.calls[index]!;
        if (persisted.callId !== scanned.callId || persisted.name !== scanned.name) {
          throw inconsistent(`run ${run.id} tool batch ${batch.batchId} call ${index} does not match the confirmed model step events`);
        }
      }
      desc.batch = batch;
      used.add(batchId);
    }
    for (const batchId of scan.batchOrder) {
      if (used.has(batchId)) continue;
      const batch = scan.batches.get(batchId);
      if (!batch) throw inconsistent(`run ${run.id} tool batch ${batchId} is missing from the scan`);
      let found = -1;
      const upper = baseAssistant + descs.length + scan.batchOrder.length + 1;
      for (let k = baseAssistant; k < upper; k++) {
        if (recoveryBatchId(run.id, recoveryStepId(run.id, k)) === batch.batchId) {
          found = k;
          break;
        }
      }
      if (found < 0) throw inconsistent(`run ${run.id} tool batch ${batchId} does not belong to any reconstructed model step`);
      if (found - baseAssistant < descs.length) {
        throw inconsistent(`run ${run.id} tool batch ${batchId} is out of order with the confirmed model-step events`);
      }
      descs.push({
        stepIndex: found,
        text: "",
        calls: batch.calls.map((call) => ({ callId: call.callId, name: call.name })),
        batch,
      });
      used.add(batchId);
    }
    descs.sort((a, b) => a.stepIndex - b.stepIndex);
    for (let index = 0; index < descs.length; index++) {
      if (descs[index]!.stepIndex !== baseAssistant + index) {
        throw inconsistent(`run ${run.id} model-step index ${descs[index]!.stepIndex} is not contiguous from ${baseAssistant}`);
      }
    }
    return descs;
  }

  // Prior terminal Run: bind by deterministic step id first, then by call list.
  const kept: ProgressDesc[] = [];
  for (const desc of descs) {
    if (desc.calls.length > 0) {
      const wantBatch = recoveryBatchId(run.id, recoveryStepId(run.id, desc.stepIndex));
      const direct = scan.batches.get(wantBatch);
      if (direct && !used.has(wantBatch) && sameCalls(desc.calls, direct.calls)) {
        desc.batch = direct;
        used.add(wantBatch);
      }
      if (!desc.batch) {
        for (const batchId of scan.batchOrder) {
          if (used.has(batchId) || desc.batch) continue;
          const candidate = scan.batches.get(batchId);
          if (!candidate || !sameCalls(desc.calls, candidate.calls)) continue;
          desc.batch = candidate;
          used.add(batchId);
          break;
        }
      }
      if (!desc.batch) {
        if (desc.text === "") continue;
        // Confirmed tool calls without durable batch state were never
        // dispatched; drop them without fabricating arguments.
        desc.calls = [];
      }
    }
    kept.push(desc);
  }
  for (const batchId of scan.batchOrder) {
    if (used.has(batchId)) continue;
    const batch = scan.batches.get(batchId);
    if (!batch) throw inconsistent(`run ${run.id} tool batch ${batchId} is missing from the scan`);
    kept.push({
      stepIndex: 0,
      text: "",
      calls: batch.calls.map((call) => ({ callId: call.callId, name: call.name })),
      batch,
    });
  }
  for (let index = 0; index < kept.length; index++) kept[index]!.stepIndex = baseAssistant + index;
  return kept;
}

function batchArgs(batch: PriorToolBatch | null, callId: string): Record<string, unknown> {
  if (!batch) return {};
  const call = batch.calls.find((candidate) => candidate.callId === callId);
  return call ? call.args : {};
}

function buildProgressEntries(run: Run, scan: RunScan, receipts: Map<string, LoadedReceipt>, baseAssistant: number, mode: ProgressMode): {
  entries: RecoveryEntry[];
  assistantCount: number;
} {
  const descs = bindProgressSteps(run, scan, baseAssistant, mode);
  const entries: RecoveryEntry[] = [];

  for (const desc of descs) {
    const assistantContent: RecoveryContentPart[] = desc.text !== "" ? [{ type: "text", text: desc.text }] : [];
    const calls: ScannedCall[] = desc.batch
      ? desc.batch.calls.map((call) => ({ callId: call.callId, name: call.name }))
      : desc.calls;
    const toolCalls: RecoveryToolCall[] = calls.map((call) => {
      const receipt = receipts.get(call.callId);
      const entry: RecoveryToolCall = {
        call_id: call.callId,
        name: call.name,
        args: batchArgs(desc.batch, call.callId),
      };
      if (receipt) entry.receipt_id = receipt.operationKey;
      return entry;
    });
    entries.push(assistantEntryDraft(run.id, assistantContent, toolCalls));
    if (!desc.batch) continue;

    let unresolvedSeen = false;
    let deniedStop = false;
    for (const call of desc.batch.calls) {
      const receipt = receipts.get(call.callId);
      const receiptId = receipt ? receipt.operationKey : undefined;
      const outcome = reconciledCallResult(run, call, receipt);
      if (!outcome.completed) {
        unresolvedSeen = true;
        if (deniedStop) {
          entries.push(
            toolEntryDraft(run.id, call.callId, call.name, [{ type: "text", text: DENIED_NOT_EXECUTED_TEXT }], true, receiptId),
          );
        } else if (mode === "prior") {
          const message = receipt && receipt.status === "intent" ? PRIOR_UNKNOWN_OUTCOME_TEXT : PRIOR_NOT_EXECUTED_TEXT;
          entries.push(toolEntryDraft(run.id, call.callId, call.name, [{ type: "text", text: message }], true, receiptId));
        }
        // Takeover without a denied stop leaves the call pending so the same
        // run resumes its durable batch; an intent receipt is never a result.
        continue;
      }
      if (unresolvedSeen) {
        throw inconsistent(`run ${run.id} has a completed tool result after an uncompleted call in batch ${desc.batch.batchId}`);
      }
      const projected = recoveryPartsOfResult(run, call, outcome.result!);
      entries.push(
        toolEntryDraft(run.id, call.callId, call.name, projected.parts, projected.isError, receiptId),
      );
      if (projected.status === "denied") deniedStop = true;
    }
  }

  if (mode === "prior" && run.status === "succeeded" && scan.terminal) {
    const finalText = scan.terminal.finalText;
    if (trimmed(finalText) !== "") {
      const last = entries.length > 0 ? entries[entries.length - 1] : undefined;
      const duplicate =
        last !== undefined &&
        last.role === "assistant" &&
        (last.tool_calls?.length ?? 0) === 0 &&
        recoveryText(last.content) === finalText;
      if (!duplicate) {
        entries.push(assistantEntryDraft(run.id, [{ type: "text", text: finalText }], []));
      }
    }
  }
  return { entries, assistantCount: baseAssistant + descs.length };
}

async function buildRunProgress(
  run: Run,
  baseAssistant: number,
  mode: ProgressMode,
  store: AgentStore,
  pageSize: number,
): Promise<{ entries: RecoveryEntry[]; assistantCount: number }> {
  const scan = await scanRunState(run, store, pageSize);
  if (mode === "takeover" && scan.terminal !== null) {
    throw inconsistent(`non-terminal run ${run.id} has a durable terminal event`);
  }
  if (mode === "prior" && scan.terminal !== null && scan.terminal.status !== run.status) {
    throw inconsistent(`prior run ${run.id} terminal event status ${scan.terminal.status} does not match run status ${run.status}`);
  }
  const receipts = await loadRunReceipts(run, store);
  return buildProgressEntries(run, scan, receipts, baseAssistant, mode);
}

// ---------------------------------------------------------------------------
// Continuation recovery (new run after earlier terminal runs)
// ---------------------------------------------------------------------------

function parseIndexToken(through: string): number | null {
  if (!through.startsWith("index:")) return null;
  const raw = through.slice("index:".length);
  if (!/^\d+$/.test(raw)) return -1;
  const value = Number(raw);
  return Number.isSafeInteger(value) && value >= 0 ? value : -1;
}

function resolvePriorCheckpoint(
  cp: { checkpointId: string; summary: string; throughEntryId: string; confirmedSeq: number },
  run: Run,
  entries: readonly RecoveryEntry[],
): string {
  if (trimmed(cp.checkpointId) === "" || trimmed(cp.summary) === "") {
    throw inconsistent(`prior run ${run.id} checkpoint has no id or summary`);
  }
  if (
    typeof cp.confirmedSeq !== "number" ||
    !Number.isSafeInteger(cp.confirmedSeq) ||
    cp.confirmedSeq < 0 ||
    cp.confirmedSeq > run.confirmedSeq
  ) {
    throw inconsistent(`prior run ${run.id} checkpoint confirmed seq is not bound to the run's confirmed position`);
  }
  const throughRaw = trimmed(cp.throughEntryId);
  if (throughRaw === "") throw inconsistent(`prior run ${run.id} checkpoint has no through entry`);
  let through = cp.throughEntryId;
  const index = parseIndexToken(through);
  if (index !== null) {
    if (index < 0 || index >= entries.length) {
      throw inconsistent(`prior run ${run.id} checkpoint through ${JSON.stringify(through)} is outside the rebuilt recovery ledger`);
    }
    through = entries[index]!.id;
  }
  if (!entries.some((entry) => entry.id === through)) {
    throw inconsistent(`prior run ${run.id} checkpoint through entry ${JSON.stringify(through)} is not on the active branch`);
  }
  return through;
}

/**
 * Rebuild the confirmed prior branch of a continuation run from durable store
 * state. Returns null when the session has no earlier runs (fresh session).
 * Every earlier run must already be terminal; more than `maxPriorRuns` earlier
 * runs (default 200) fails closed without silent truncation.
 */
export async function buildContinuationRecovery(input: BuildContinuationRecoveryInput): Promise<ContinuationRecoveryBase | null> {
  if (!isRecord(input)) throw new AgentCoreError("recovery_invalid_input", "continuation recovery input must be an object");
  const runId = trimmed(input.runId);
  const ownerUserId = trimmed(input.ownerUserId);
  const sessionId = trimmed(input.sessionId);
  if (runId === "" || ownerUserId === "" || sessionId === "") {
    throw new AgentCoreError("recovery_invalid_input", "continuation recovery requires run, owner and session ids");
  }
  if (!isRecord(input.store) || !isRecord(input.store.runs) || typeof input.store.runs.listSessionRunsForRecovery !== "function") {
    throw new AgentCoreError("recovery_invalid_input", "continuation recovery requires the agent store");
  }
  const store = input.store;
  const maxPriorRuns = input.maxPriorRuns ?? MAX_RECOVERY_PRIOR_RUNS;
  const pageSize = input.eventPageSize ?? RECOVERY_EVENT_PAGE_SIZE;
  if (!Number.isSafeInteger(maxPriorRuns) || maxPriorRuns < 1) {
    throw new AgentCoreError("recovery_invalid_input", "maxPriorRuns must be a positive integer");
  }
  if (!Number.isSafeInteger(pageSize) || pageSize < 1 || pageSize > 500) {
    throw new AgentCoreError("recovery_invalid_input", "eventPageSize must be an integer in 1..500");
  }

  let rows: Run[];
  try {
    rows = await store.runs.listSessionRunsForRecovery(ownerUserId, sessionId, maxPriorRuns + 2);
  } catch (error) {
    throw error;
  }
  if (!Array.isArray(rows)) throw inconsistent("session runs response is not an array");
  // Store returns newest first; rebuild chronologically and exclude the run
  // currently being created (a queued continuation may already be persisted).
  const ordered: Run[] = [];
  for (let index = rows.length - 1; index >= 0; index--) {
    const prior = rows[index]!;
    if (!isRecord(prior)) throw inconsistent("session runs contain an invalid row");
    if (prior.id === runId) continue;
    ordered.push(prior);
  }
  if (ordered.length === 0) return null;
  if (ordered.length > maxPriorRuns) {
    throw new AgentCoreError(
      "recovery_limit_exceeded",
      `session has more than ${maxPriorRuns} prior runs; continuation history cannot be truncated`,
    );
  }

  const entries: RecoveryEntry[] = [];
  const injected: string[] = [];
  let checkpoint: RecoveryCheckpoint | null = null;
  let assistantCount = 0;
  let nextId = 0;
  let lastId: string | null = null;
  const pushEntry = (draft: RecoveryEntry): void => {
    nextId += 1;
    draft.id = `e_${nextId}`;
    draft.parent_id = lastId;
    lastId = draft.id;
    entries.push(draft);
  };

  for (const prior of ordered) {
    if (typeof prior.id !== "string" || trimmed(prior.id) === "") throw inconsistent("prior run has no id");
    if (prior.ownerUserId !== ownerUserId) throw inconsistent(`prior run ${prior.id} belongs to another owner`);
    if (prior.sessionId !== sessionId) throw inconsistent(`prior run ${prior.id} belongs to another session`);
    if (!TERMINAL_STATUSES.has(prior.status)) {
      throw inconsistent(`prior run ${prior.id} is not terminal (${prior.status})`);
    }
    if (typeof prior.messageId !== "string" || trimmed(prior.messageId) === "") {
      throw inconsistent(`prior run ${prior.id} has no message id`);
    }
    if (typeof prior.confirmedSeq !== "number" || !Number.isSafeInteger(prior.confirmedSeq) || prior.confirmedSeq < 0) {
      throw inconsistent(`prior run ${prior.id} has an invalid confirmed position`);
    }
    const message = await store.sessions.getMessage(prior.ownerUserId, prior.messageId);
    if (!isRecord(message)) throw inconsistent(`prior run ${prior.id} message is invalid`);
    if (message.ownerUserId !== prior.ownerUserId || message.sessionId !== prior.sessionId) {
      throw inconsistent(`prior run ${prior.id} message does not belong to the run`);
    }
    if (typeof message.id !== "string" || message.id === "" || typeof message.text !== "string" || trimmed(message.text) === "") {
      throw inconsistent(`prior run ${prior.id} has an empty user message`);
    }
    pushEntry(userEntryDraft(prior.id, message.id, message.text));
    injected.push(message.id);

    let progress: { entries: RecoveryEntry[]; assistantCount: number };
    try {
      progress = await buildRunProgress(prior, assistantCount, "prior", store, pageSize);
    } catch (error) {
      throw error;
    }
    for (const draft of progress.entries) pushEntry(draft);
    assistantCount = progress.assistantCount;

    const cp = await store.runs.getRunCheckpoint(prior.ownerUserId, prior.id);
    if (cp !== null && cp !== undefined) {
      if (!isRecord(cp)) throw inconsistent(`prior run ${prior.id} checkpoint is invalid`);
      const through = resolvePriorCheckpoint(cp, prior, entries);
      // Cross-run rebase: the continuation's own confirmed_seq starts at 0.
      checkpoint = { id: cp.checkpointId, summary: cp.summary, through_entry_id: through, confirmed_seq: 0 };
    }
  }

  return { entries, injectedMessageIds: injected, checkpoint, confirmedSeq: 0 };
}

// ---------------------------------------------------------------------------
// Same-run takeover recovery
// ---------------------------------------------------------------------------

interface StoredCheckpoint {
  id: string;
  summary: string;
  through_entry_id: string;
  confirmed_seq: number;
}

function readStoredRecovery(snapshot: Snapshot): Recovery {
  const recovery = (snapshot as { recovery?: unknown }).recovery;
  if (!isPlainObject(recovery)) throw invalidStored("stored snapshot has no recovery ledger");
  if (recovery["format"] !== "agent-recovery/v1") {
    throw invalidStored("stored recovery format is unsupported");
  }
  if (!Array.isArray(recovery["entries"])) throw invalidStored("stored recovery entries are not an array");
  if (recovery["leaf_id"] !== null && typeof recovery["leaf_id"] !== "string") {
    throw invalidStored("stored recovery leaf_id is invalid");
  }
  if (!Array.isArray(recovery["injected_message_ids"])) throw invalidStored("stored injected_message_ids are not an array");
  if (typeof recovery["confirmed_seq"] !== "number" || !Number.isSafeInteger(recovery["confirmed_seq"]) || recovery["confirmed_seq"] < 0) {
    throw invalidStored("stored recovery confirmed_seq is invalid");
  }
  return recovery as unknown as Recovery;
}

function activeBranchOf(entries: readonly RecoveryEntry[], leafId: string | null): RecoveryEntry[] {
  if (leafId === null) throw invalidStored("stored recovery ledger has no active leaf");
  const byId = new Map<string, RecoveryEntry>();
  for (const entry of entries) {
    if (!isRecord(entry) || typeof entry.id !== "string" || entry.id.trim() === "") {
      throw invalidStored("stored recovery entry has an invalid id");
    }
    if (byId.has(entry.id)) throw invalidStored(`stored recovery entry id ${entry.id} is duplicated`);
    byId.set(entry.id, entry);
  }
  const seen = new Set<string>();
  const reversed: RecoveryEntry[] = [];
  let current: string | null = leafId;
  while (current !== null) {
    if (seen.has(current)) throw invalidStored("stored recovery parent cycle");
    const entry = byId.get(current);
    if (!entry) throw invalidStored(`stored recovery link ${current} does not exist`);
    seen.add(current);
    reversed.push(entry);
    if (entry.parent_id === null) break;
    if (typeof entry.parent_id !== "string") throw invalidStored("stored recovery parent_id is invalid");
    current = entry.parent_id;
  }
  return reversed.reverse();
}

function maxEntryIndex(entries: readonly RecoveryEntry[]): number {
  let max = 0;
  for (const entry of entries) {
    if (typeof entry.id === "string" && entry.id.startsWith("e_")) {
      const raw = entry.id.slice(2);
      if (/^\d+$/.test(raw)) {
        const value = Number(raw);
        if (Number.isSafeInteger(value) && value > max) max = value;
      }
    }
  }
  return max;
}

function resolveTakeoverCheckpoint(
  throughRaw: string,
  seq: number,
  watermark: number,
  onBranch: ReadonlySet<string>,
  branchIds: readonly string[],
): string {
  if (trimmed(throughRaw) === "") throw inconsistent("checkpoint has no through entry");
  if (typeof seq !== "number" || !Number.isSafeInteger(seq) || seq < 0 || seq > watermark) {
    throw new AgentCoreError("recovery_stale_checkpoint", "checkpoint confirmed_seq is ahead of the run's confirmed position");
  }
  const index = parseIndexToken(throughRaw);
  if (index !== null) {
    if (index < 0 || index >= branchIds.length) {
      throw inconsistent(`checkpoint through ${JSON.stringify(throughRaw)} is outside the active branch`);
    }
    return branchIds[index]!;
  }
  if (!onBranch.has(throughRaw)) {
    throw inconsistent(`checkpoint through entry ${JSON.stringify(throughRaw)} is not on the active branch`);
  }
  return throughRaw;
}

function validateFinalSnapshot(snapshot: Snapshot): void {
  const result = validateFrame({ type: "snapshot.result", protocol: PROTOCOL, snapshot });
  if (!result.valid) {
    throw inconsistent(`recovery snapshot violates agentprotocol (${result.code}): ${result.message}`);
  }
}

/**
 * Same-Run takeover recovery. Returns the stored snapshot unchanged (same
 * reference) when the run has no durably confirmed progress; otherwise
 * projects the frozen fields forward with a rebuilt recovery ledger. All
 * frozen fields (definition, model, tools, budget, scope, owner, input,
 * history, status) are preserved verbatim.
 */
export async function recoverRunSnapshot(input: RecoverRunSnapshotInput): Promise<Snapshot> {
  if (!isRecord(input)) throw new AgentCoreError("recovery_invalid_input", "recoverRunSnapshot input must be an object");
  const { run, snapshot, store } = input;
  if (!isRecord(run) || typeof run.id !== "string" || trimmed(run.id) === "") {
    throw new AgentCoreError("recovery_invalid_input", "run id is required");
  }
  if (typeof run.ownerUserId !== "string" || trimmed(run.ownerUserId) === "") {
    throw new AgentCoreError("recovery_invalid_input", "run owner is required");
  }
  if (typeof run.sessionId !== "string" || trimmed(run.sessionId) === "") {
    throw new AgentCoreError("recovery_invalid_input", "run session is required");
  }
  if (!isPlainObject(snapshot)) throw new AgentCoreError("recovery_invalid_input", "snapshot must be an object");
  if (!isRecord(store) || !isRecord(store.runs) || typeof store.runs.listRunEventsAfter !== "function") {
    throw new AgentCoreError("recovery_invalid_input", "same-run recovery requires the agent store");
  }
  const pageSize = input.eventPageSize ?? RECOVERY_EVENT_PAGE_SIZE;
  if (!Number.isSafeInteger(pageSize) || pageSize < 1 || pageSize > 500) {
    throw new AgentCoreError("recovery_invalid_input", "eventPageSize must be an integer in 1..500");
  }
  if (typeof run.confirmedSeq !== "number" || !Number.isSafeInteger(run.confirmedSeq) || run.confirmedSeq < 0) {
    throw inconsistent(`run ${run.id} has an invalid confirmed position`);
  }

  const scan = await scanRunState(run, store, pageSize);
  if (scan.terminal !== null) {
    throw inconsistent(`non-terminal run ${run.id} has a durable terminal event`);
  }
  const cp = await store.runs.getRunCheckpoint(run.ownerUserId, run.id);
  const cpOk = cp !== null && cp !== undefined;
  const evidence = scan.sawWorker || scan.sawBatch || scan.batches.size > 0 || cpOk;
  if (!evidence) return snapshot;
  if (TERMINAL_STATUSES.has(run.status)) {
    throw inconsistent(`run ${run.id} is already terminal (${run.status})`);
  }
  if (typeof run.messageId !== "string" || trimmed(run.messageId) === "") {
    throw inconsistent(`run ${run.id} has no message id for takeover`);
  }

  // Stored frozen snapshot identity + input must match the run.
  if (snapshot.run_id !== run.id || snapshot.session_id !== run.sessionId || snapshot.owner_user_id !== run.ownerUserId) {
    throw invalidStored("stored snapshot run/session/owner does not match the run");
  }
  if (!isRecord(snapshot.input) || typeof snapshot.input.text !== "string" || snapshot.input.text === "") {
    throw invalidStored("stored snapshot has no valid input");
  }

  const baseRecovery = readStoredRecovery(snapshot);
  const branch = activeBranchOf(baseRecovery.entries, baseRecovery.leaf_id);
  if (branch.length === 0) throw invalidStored("stored recovery ledger has an empty active branch");
  // The stored frozen ledger ends at this run's user input entry. If a prior
  // takeover view was persisted, entries after it are recomputed from durable
  // state so the projection is idempotent.
  let currentUserIndex = -1;
  for (let index = branch.length - 1; index >= 0; index--) {
    const entry = branch[index]!;
    if (entry.role === "user" && entry.run_id === run.id && entry.message_id === run.messageId) {
      currentUserIndex = index;
      break;
    }
  }
  if (currentUserIndex < 0) throw invalidStored("stored recovery ledger does not end at this run's user message");
  for (let index = currentUserIndex + 1; index < branch.length; index++) {
    if (branch[index]!.run_id !== run.id) {
      throw invalidStored("stored recovery ledger has another run's entry after this run's input");
    }
  }
  const baseBranch = branch.slice(0, currentUserIndex + 1);
  const currentUserEntry = baseBranch[baseBranch.length - 1]!;
  const leafText = recoveryText(currentUserEntry.content ?? []);
  if (leafText !== snapshot.input.text) {
    throw invalidStored("stored recovery leaf does not match the frozen input text");
  }
  if (snapshot.recovery && baseRecovery.confirmed_seq > run.confirmedSeq) {
    throw inconsistent("snapshot confirmation watermark cannot move backwards");
  }

  // Validate base injected markers against the kept branch.
  const baseMessages = new Set<string>();
  for (const entry of baseBranch) {
    if ((entry.role === "user" || entry.role === "injected") && typeof entry.message_id === "string" && entry.message_id !== "") {
      baseMessages.add(entry.message_id);
    }
  }
  const injected: string[] = [];
  const injectedSet = new Set<string>();
  for (const id of baseRecovery.injected_message_ids) {
    if (typeof id !== "string" || id === "") throw invalidStored("stored injected message id is invalid");
    if (injectedSet.has(id)) throw invalidStored(`stored injected message id ${id} is duplicated`);
    if (!baseMessages.has(id)) throw invalidStored(`stored injected message id ${id} is not on the active branch`);
    injectedSet.add(id);
    injected.push(id);
  }

  // Base checkpoint (carried from a continuation) and durable progress.
  let baseCheckpoint: StoredCheckpoint | null = null;
  if (baseRecovery.checkpoint !== undefined && baseRecovery.checkpoint !== null) {
    const raw = baseRecovery.checkpoint as unknown;
    if (!isPlainObject(raw)) throw invalidStored("stored checkpoint is invalid");
    if (
      typeof raw["id"] !== "string" ||
      typeof raw["summary"] !== "string" ||
      typeof raw["through_entry_id"] !== "string" ||
      typeof raw["confirmed_seq"] !== "number" ||
      !Number.isSafeInteger(raw["confirmed_seq"]) ||
      raw["confirmed_seq"] < 0
    ) {
      throw invalidStored("stored checkpoint fields are invalid");
    }
    baseCheckpoint = {
      id: raw["id"],
      summary: raw["summary"],
      through_entry_id: raw["through_entry_id"],
      confirmed_seq: raw["confirmed_seq"],
    };
  }

  const baseAssistant = baseBranch.reduce((count, entry) => count + (entry.role === "assistant" ? 1 : 0), 0);
  const progress = await buildRunProgress(run, baseAssistant, "takeover", store, pageSize);

  // Assign fresh ids after the frozen branch and chain parents to the leaf.
  let nextId = maxEntryIndex(baseBranch);
  let parent = currentUserEntry.id;
  const progressEntries: RecoveryEntry[] = [];
  for (const draft of progress.entries) {
    nextId += 1;
    draft.id = `e_${nextId}`;
    draft.parent_id = parent;
    parent = draft.id;
    progressEntries.push(draft);
  }
  const entries: RecoveryEntry[] = [...baseBranch, ...progressEntries];
  const branchIds: string[] = [...baseBranch.map((entry) => entry.id), ...progressEntries.map((entry) => entry.id)];
  const onBranch = new Set(branchIds);
  const branchMessages = new Set(baseMessages);
  for (const entry of progressEntries) {
    if ((entry.role === "user" || entry.role === "injected") && typeof entry.message_id === "string" && entry.message_id !== "") {
      branchMessages.add(entry.message_id);
    }
  }

  // Progress was durably confirmed: this run's own input message is injected
  // exactly once (never duplicated if the base snapshot already carried it).
  if (!branchMessages.has(run.messageId)) {
    throw inconsistent(`run ${run.id} input message is not on the active branch`);
  }
  if (!injectedSet.has(run.messageId)) {
    injected.push(run.messageId);
    injectedSet.add(run.messageId);
  }

  const watermark = run.confirmedSeq;
  let checkpoint: RecoveryCheckpoint | null = null;
  if (cpOk) {
    if (!isPlainObject(cp)) throw inconsistent(`run ${run.id} checkpoint is invalid`);
    const cpId = cp.checkpointId;
    const cpSummary = cp.summary;
    const cpThrough = cp.throughEntryId;
    const cpSeq = cp.confirmedSeq;
    if (typeof cpId !== "string" || trimmed(cpId) === "" || typeof cpSummary !== "string" || trimmed(cpSummary) === "") {
      throw inconsistent(`run ${run.id} checkpoint has no id or summary`);
    }
    if (typeof cpThrough !== "string" || trimmed(cpThrough) === "") {
      throw inconsistent(`run ${run.id} checkpoint has no through entry`);
    }
    if (typeof cpSeq !== "number" || !Number.isSafeInteger(cpSeq) || cpSeq < 0 || cpSeq > watermark) {
      throw new AgentCoreError("recovery_stale_checkpoint", `run ${run.id} checkpoint confirmed_seq is ahead of the run's confirmed position`);
    }
    const through = resolveTakeoverCheckpoint(cpThrough, cpSeq, watermark, onBranch, branchIds);
    checkpoint = { id: cpId, summary: cpSummary, through_entry_id: through, confirmed_seq: cpSeq };
  } else if (baseCheckpoint !== null) {
    if (trimmed(baseCheckpoint.id) === "" || trimmed(baseCheckpoint.summary) === "") {
      throw invalidStored("stored checkpoint has no id or summary");
    }
    const through = resolveTakeoverCheckpoint(
      baseCheckpoint.through_entry_id,
      baseCheckpoint.confirmed_seq,
      watermark,
      onBranch,
      branchIds,
    );
    checkpoint = {
      id: baseCheckpoint.id,
      summary: baseCheckpoint.summary,
      through_entry_id: through,
      confirmed_seq: baseCheckpoint.confirmed_seq,
    };
  }

  const recovery: Recovery = {
    format: "agent-recovery/v1",
    entries,
    leaf_id: parent,
    injected_message_ids: injected,
    confirmed_seq: watermark,
    ...(checkpoint !== null ? { checkpoint } : {}),
  };
  const projected: Snapshot = { ...snapshot, recovery };
  validateFinalSnapshot(projected);
  return projected;
}

/**
 * Provider for B08's `recoverySnapshot` hook. Delegates to
 * `recoverRunSnapshot` using the request's run/snapshot/store.
 */
export function createRecoverySnapshotProvider(options: RecoveryProviderOptions = {}): RecoverySnapshotProvider {
  return async (input: RecoverySnapshotRequest): Promise<Snapshot> => {
    return recoverRunSnapshot({
      run: input.run,
      snapshot: input.snapshot,
      store: input.store,
      platform: options.platform ?? input.platform,
      ...(options.eventPageSize !== undefined ? { eventPageSize: options.eventPageSize } : {}),
    });
  };
}
