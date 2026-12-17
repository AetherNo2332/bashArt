// Default local tool runtime for the Node-owned Pi loop: B02 §3.1 tools,
// §3.2 platform operation records + B03 approvals/receipts.
//
//   toolBatch   classifies the ordered calls against the frozen snapshot; a
//               write / non-`none` approval tool gets a durable pending
//               approval row (deterministic approval/operation ids).
//   toolAdvance walks from the first unfinished call: pending approvals pause;
//               denied/expired approvals produce an honest denied result and
//               never call Go; approved calls are consumed, an intent receipt is
//               written first, then Go `tools/invoke` runs. A lost/unknown
//               outcome is reconciled through `tools/result` and never blind
//               retried: unknown results surface once as a `partial` error
//               result and the intent receipt stays for reconciliation.
//
// B10 may replace this with a custom ToolRuntime (e.g. ported agentcontext /
// cross-step policies) through `toolRuntimeFactory`; the store/platform
// boundaries stay the same.

import { createHash } from "node:crypto";
import { BridgeError } from "../bridge.js";
import { PROTOCOL } from "../protocol.js";
import type {
  Lease,
  Snapshot,
  ToolAdvanceResult,
  ToolBatchResult,
  ToolCall,
  ToolDecision,
  ToolResult,
  ToolSpec,
} from "../frames.js";
import { AgentStoreError, isAgentStoreError } from "../store/index.js";
import type {
  AgentStore,
  ApprovalView,
  CheckApprovalResult,
  LeaseGuard,
  Receipt,
} from "../store/index.js";
import { PlatformError } from "../platform/index.js";
import type {
  PlatformPort,
  PlatformToolsResultResponse,
  PlatformToolResult,
} from "../platform/index.js";

export interface ToolRuntimeContext {
  store: AgentStore;
  platform: PlatformPort;
  ownerUserId: string;
  runId: string;
  sessionId: string;
  guard: LeaseGuard;
  workerId: string;
  lease: Lease;
  snapshot: Snapshot;
  /** Current valid opaque delegation, or null when missing/expired (fail closed). */
  readDelegation: () => Promise<string | null>;
  /** Abort local work without a terminal write (lease loss, revoked authorization). */
  onStop: (reason: unknown) => void;
  now: () => number;
  approvalTtlMs: number;
  log?: (line: string) => void;
}

export interface ToolRuntime {
  toolBatch(
    lease: Lease,
    batchId: string,
    stepId: string,
    calls: ToolCall[],
    signal?: AbortSignal,
  ): Promise<ToolBatchResult>;
  toolAdvance(lease: Lease, batchId: string, afterIndex: number, signal?: AbortSignal): Promise<ToolAdvanceResult>;
}

export type ToolRuntimeFactory = (context: ToolRuntimeContext) => ToolRuntime;

interface PersistedBatch {
  batch_id: string;
  step_id: string;
  calls: ToolCall[];
  decisions: ToolDecision[];
  next_index: number;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function sha256Hex(text: string): string {
  return createHash("sha256").update(text).digest("hex");
}

/**
 * Canonical compact JSON: object keys sorted recursively, array order kept.
 * Mirrors Go `agentWorkerCanonicalJSON` (`json.Marshal` with default HTML
 * escaping): compact UTF-8, sorted keys, and `\u003c`/`\u003e`/`\u0026`/
 * `\u2028`/`\u2029` escapes inside strings. Numbers follow JS JSON.stringify
 * (integer/string args — the tool-spec vocabulary — match Go json.Number).
 */
function canonicalString(value: string): string {
  return JSON.stringify(value).replace(/[<>&\u2028\u2029]/g, (ch) => `\\u${ch.charCodeAt(0).toString(16).padStart(4, "0")}`);
}

export function canonicalJson(value: unknown): string {
  if (typeof value === "string") return canonicalString(value);
  if (value === null || typeof value !== "object") return JSON.stringify(value ?? null);
  if (Array.isArray(value)) return `[${value.map((item) => canonicalJson(item)).join(",")}]`;
  const record = value as Record<string, unknown>;
  const keys = Object.keys(record).sort();
  return `{${keys.map((key) => `${canonicalString(key)}:${canonicalJson(record[key])}`).join(",")}}`;
}

/** sha256(canonical args JSON) hex: same bytes Go checks as the approval call_digest. */
export function argsDigest(args: Record<string, unknown>): string {
  return sha256Hex(canonicalJson(args ?? {}));
}

export function approvalIdFor(runId: string, batchId: string, index: number, callId: string): string {
  return `apr_${sha256Hex(`${runId}\u0000${batchId}\u0000${index}\u0000${callId}`).slice(0, 32)}`;
}

/** Stable platform operation key for one ordered call of a batch. */
export function operationKeyFor(runId: string, operationId: string): string {
  return `op_${sha256Hex(`${runId}\u0000${operationId}`).slice(0, 32)}`;
}

function clip(value: string, max = 300): string {
  const flat = value.replace(/[\r\n\t]+/g, " ").trim();
  return flat.length <= max ? flat : `${flat.slice(0, max - 1)}…`;
}

function errorClassForPlatform(code: string): string {
  switch (code) {
    case "forbidden":
    case "unauthorized":
    case "owner_inactive":
    case "scope_not_enabled":
    case "approval_required":
    case "approval_invalid":
    case "approval_expired":
      return "denied";
    case "invalid":
    case "conflict":
    case "idempotency_conflict":
      return "invalid";
    case "unavailable":
    case "timeout":
      return "unavailable";
    default:
      return "internal";
  }
}

function isStopPlatformError(error: PlatformError): boolean {
  return (
    error.code === "lease_lost" ||
    error.code === "owner_inactive" ||
    error.code === "unauthorized" ||
    error.code === "forbidden" ||
    error.code === "contract_version_unsupported"
  );
}

function mapStopPlatform(error: PlatformError): BridgeError {
  if (error.code === "lease_lost") return new BridgeError("lease_lost", clip(error.message) || "control lease is no longer valid", false);
  if (error.code === "owner_inactive") return new BridgeError("forbidden", "owner account is not active", false);
  if (error.code === "unauthorized") return new BridgeError("unauthenticated", "platform rejected the user delegation", false);
  if (error.code === "contract_version_unsupported") return new BridgeError("unsupported_version", "platform contract version is not supported", false);
  return new BridgeError("forbidden", clip(error.message) || "platform denied the request", false);
}

export class LocalToolRuntime implements ToolRuntime {
  private readonly ctx: ToolRuntimeContext;
  private readonly store: AgentStore;
  private readonly platform: PlatformPort;
  private readonly snapshot: Snapshot;

  constructor(ctx: ToolRuntimeContext) {
    this.ctx = ctx;
    this.store = ctx.store;
    this.platform = ctx.platform;
    this.snapshot = ctx.snapshot;
  }

  private get owner(): string {
    return this.ctx.ownerUserId;
  }

  private get runId(): string {
    return this.ctx.runId;
  }

  private assertLease(lease: Lease): void {
    if (lease.run_id !== this.ctx.runId || lease.fence !== this.ctx.guard.fence || lease.lease_id !== this.ctx.lease.lease_id) {
      const error = new BridgeError("lease_lost", "worker lease does not match this run generation", false);
      this.ctx.onStop(error);
      throw error;
    }
  }

  private stop(error: BridgeError): never {
    this.ctx.onStop(error);
    throw error;
  }

  private mapStoreError(error: AgentStoreError): BridgeError {
    if (error.code === "lease_lost") return new BridgeError("lease_lost", "lease is not valid: write permission expired or holder changed", false);
    if (error.code === "owner_inactive") return new BridgeError("forbidden", "owner account is not active", false);
    if (error.code === "unavailable") return new BridgeError("unavailable", "agent store is unavailable", true);
    if (error.code === "conflict" || error.code === "idempotency_conflict") {
      return new BridgeError("unavailable", "agent store state changed concurrently", true);
    }
    return new BridgeError("internal", "agent store operation failed", false);
  }

  private handleError(error: unknown): never {
    if (error instanceof BridgeError) {
      if (error.code === "lease_lost" || error.code === "forbidden" || error.code === "unauthenticated") this.ctx.onStop(error);
      throw error;
    }
    if (error instanceof AgentStoreError) {
      const mapped = this.mapStoreError(error);
      if (mapped.code === "lease_lost" || mapped.code === "forbidden") this.ctx.onStop(mapped);
      throw mapped;
    }
    throw new BridgeError("internal", "tool runtime failed", false);
  }

  private needsApproval(spec: ToolSpec): boolean {
    return spec.write === true || spec.approval !== "none";
  }

  private bindingDigest(operationId: string, call: ToolCall, spec: ToolSpec): string {
    return sha256Hex(
      canonicalJson({
        run_id: this.runId,
        operation_id: operationId,
        call_id: call.call_id,
        target: this.snapshot.scope,
        definition_id: this.snapshot.definition_id,
        definition_version: this.snapshot.definition_version,
        tool_name: call.name,
        tool_version: spec.version,
        call_digest: argsDigest(call.args),
      }),
    );
  }

  private requestDigest(operationId: string, call: ToolCall, spec: ToolSpec): string {
    return sha256Hex(
      canonicalJson({
        run_id: this.runId,
        operation_id: operationId,
        tool_name: call.name,
        tool_version: spec.version,
        args: call.args,
        scope: this.snapshot.scope,
      }),
    );
  }

  async toolBatch(
    lease: Lease,
    batchId: string,
    stepId: string,
    calls: ToolCall[],
    signal?: AbortSignal,
  ): Promise<ToolBatchResult> {
    this.assertLease(lease);
    if (signal?.aborted) throw new BridgeError("canceled", "run stopped", false);
    if (!Array.isArray(calls)) throw new BridgeError("invalid_frame", "tool batch calls must be an array", false);
    for (const call of calls) {
      if (
        !isRecord(call) ||
        typeof call.call_id !== "string" ||
        call.call_id.trim() === "" ||
        typeof call.name !== "string" ||
        call.name.trim() === "" ||
        !isRecord(call.args)
      ) {
        throw new BridgeError("invalid_frame", "tool batch contains an invalid call", false);
      }
    }
    try {
      const persisted = await this.loadBatch(batchId);
      if (
        persisted &&
        persisted.step_id === stepId &&
        persisted.calls.length === calls.length &&
        persisted.calls.every((call, index) => {
          const incoming = calls[index];
          return (
            incoming !== undefined &&
            call.call_id === incoming.call_id &&
            call.name === incoming.name &&
            argsDigest(call.args) === argsDigest(incoming.args)
          );
        })
      ) {
        return {
          type: "tool-batch.result",
          protocol: PROTOCOL,
          batch_id: batchId,
          decisions: persisted.decisions,
          next_index: persisted.next_index,
        };
      }
      const decisions = await this.classify(calls, batchId);
      const nextIndex = decisions.findIndex((decision) => decision.status !== "execute");
      const persistedBatch: PersistedBatch = {
        batch_id: batchId,
        step_id: stepId,
        calls,
        decisions,
        next_index: nextIndex < 0 ? calls.length : nextIndex,
      };
      await this.store.runs.saveToolBatch(
        this.ctx.guard,
        this.owner,
        this.runId,
        batchId,
        JSON.stringify(persistedBatch),
      );
      return {
        type: "tool-batch.result",
        protocol: PROTOCOL,
        batch_id: batchId,
        decisions,
        next_index: persistedBatch.next_index,
      };
    } catch (error) {
      this.handleError(error);
    }
  }

  private async classify(calls: ToolCall[], batchId: string): Promise<ToolDecision[]> {
    const decisions: ToolDecision[] = [];
    for (let index = 0; index < calls.length; index++) {
      const call = calls[index]!;
      const spec = this.snapshot.tools.find((tool) => tool.name === call.name);
      if (!spec) {
        decisions.push({ call_id: call.call_id, status: "denied", reason: "tool is not in the frozen profile" });
        continue;
      }
      if (!this.needsApproval(spec)) {
        decisions.push({ call_id: call.call_id, status: "execute" });
        continue;
      }
      const operationId = `${batchId}:${index}`;
      const approvalId = approvalIdFor(this.runId, batchId, index, call.call_id);
      let view: ApprovalView | null = null;
      try {
        view = await this.store.approvals.getApprovalView(this.owner, approvalId);
      } catch (error) {
        if (!(isAgentStoreError(error) && error.code === "not_found")) throw error;
      }
      if (!view) {
        try {
          view = await this.store.approvals.createApproval(this.ctx.guard, {
            id: approvalId,
            ownerUserId: this.owner,
            runId: this.runId,
            operationId,
            targetKind: this.snapshot.scope.type,
            targetId: this.snapshot.scope.id,
            definitionId: this.snapshot.definition_id,
            definitionVersion: this.snapshot.definition_version,
            toolName: call.name,
            toolVersion: spec.version,
            callDigest: argsDigest(call.args),
            bindingDigest: this.bindingDigest(operationId, call, spec),
            summary: clip(`${call.name}@${spec.version} on ${this.snapshot.scope.type}:${this.snapshot.scope.id}`, 200),
            expiresAt: new Date(this.ctx.now() + this.ctx.approvalTtlMs),
          });
        } catch (error) {
          if (isAgentStoreError(error) && (error.code === "conflict" || error.code === "idempotency_conflict")) {
            try {
              view = await this.store.approvals.getApprovalView(this.owner, approvalId);
            } catch {
              view = null;
            }
          } else {
            throw error;
          }
        }
      }
      if (!view) {
        decisions.push({ call_id: call.call_id, status: "denied", approval_id: approvalId, reason: "approval could not be established" });
        continue;
      }
      if (view.status === "pending") {
        decisions.push({ call_id: call.call_id, status: "pending_approval", approval_id: approvalId });
      } else if (view.status === "approved") {
        // The advance gate re-checks status, TTL and credential before invoking.
        decisions.push({ call_id: call.call_id, status: "execute", approval_id: approvalId });
      } else {
        decisions.push({
          call_id: call.call_id,
          status: "denied",
          approval_id: approvalId,
          reason: view.status === "expired" ? "approval has expired" : "approval was denied",
        });
      }
    }
    return decisions;
  }

  /** Returns the persisted batch only when it is the latest state and well-formed. */
  private async loadBatch(batchId: string): Promise<PersistedBatch | null> {
    const raw = await this.store.runs.getToolBatch(this.owner, this.runId, batchId);
    if (raw === null) return null;
    let parsed: unknown;
    try {
      parsed = JSON.parse(raw);
    } catch {
      return null;
    }
    if (!isRecord(parsed) || parsed["batch_id"] !== batchId) return null;
    const calls = parsed["calls"];
    const decisions = parsed["decisions"];
    const stepId = parsed["step_id"];
    const nextIndex = parsed["next_index"];
    if (typeof stepId !== "string" || !Array.isArray(calls) || !Array.isArray(decisions)) return null;
    if (typeof nextIndex !== "number" || !Number.isSafeInteger(nextIndex) || nextIndex < 0 || nextIndex > calls.length) return null;
    if (decisions.length !== calls.length) return null;
    for (const call of calls) {
      if (!isRecord(call) || typeof call.call_id !== "string" || typeof call.name !== "string" || !isRecord(call.args)) return null;
    }
    for (const decision of decisions) {
      if (!isRecord(decision) || typeof decision.call_id !== "string") return null;
      if (decision.status !== "execute" && decision.status !== "pending_approval" && decision.status !== "denied") return null;
    }
    return parsed as unknown as PersistedBatch;
  }

  async toolAdvance(
    lease: Lease,
    batchId: string,
    afterIndex: number,
    signal?: AbortSignal,
  ): Promise<ToolAdvanceResult> {
    this.assertLease(lease);
    if (signal?.aborted) throw new BridgeError("canceled", "run stopped", false);
    if (!Number.isSafeInteger(afterIndex) || afterIndex < 0) {
      throw new BridgeError("invalid_frame", "tool advance afterIndex is invalid", false);
    }
    try {
      const batch = await this.loadBatch(batchId);
      if (!batch) throw new BridgeError("conflict", "tool batch has not been classified", false);
      if (afterIndex > batch.calls.length) throw new BridgeError("invalid_frame", "tool advance afterIndex is out of range", false);
      const results: ToolResult[] = [];
      let cursor = afterIndex;
      while (cursor < batch.calls.length) {
        if (signal?.aborted) throw new BridgeError("canceled", "run stopped", false);
        const call = batch.calls[cursor]!;
        const decision = batch.decisions[cursor]!;
        const spec = this.snapshot.tools.find((tool) => tool.name === call.name);
        if (decision.status === "denied" || !spec) {
          results.push(deniedResult(call, decision.reason ?? "tool call was denied"));
          return advanceResult(batchId, "denied", results, cursor + 1);
        }
        if (decision.status === "pending_approval") {
          const approvalId = decision.approval_id;
          if (!approvalId) {
            results.push(deniedResult(call, "approval is missing for this tool call"));
            return advanceResult(batchId, "denied", results, cursor + 1);
          }
          const approvalState = await this.approvalState(approvalId, call, spec, batchId, cursor);
          if (approvalState.kind === "pending") {
            results.push({ call_id: call.call_id, status: "pending_approval" });
            return {
              type: "tool-advance.result",
              protocol: PROTOCOL,
              batch_id: batchId,
              status: "pending_approval",
              results,
              next_index: cursor,
              approval: { approval_id: approvalId, status: "pending" },
            };
          }
          if (approvalState.kind === "denied") {
            results.push(deniedResult(call, approvalState.reason));
            return advanceResult(batchId, "denied", results, cursor + 1);
          }
          const outcome = await this.executeCall(call, spec, batchId, cursor, approvalId, signal);
          if (outcome.kind === "unknown") {
            results.push(outcome.result);
            return advanceResult(batchId, "partial", results, cursor);
          }
          if (outcome.kind === "denied") {
            results.push(outcome.result);
            return advanceResult(batchId, "denied", results, cursor + 1);
          }
          results.push(outcome.result);
          cursor += 1;
          continue;
        }
        // execute
        const outcome = await this.executeCall(call, spec, batchId, cursor, decision.approval_id ?? null, signal);
        if (outcome.kind === "unknown") {
          results.push(outcome.result);
          return advanceResult(batchId, "partial", results, cursor);
        }
        if (outcome.kind === "denied") {
          results.push(outcome.result);
          return advanceResult(batchId, "denied", results, cursor + 1);
        }
        results.push(outcome.result);
        cursor += 1;
      }
      return advanceResult(batchId, "complete", results, batch.calls.length);
    } catch (error) {
      this.handleError(error);
    }
  }

  private async approvalState(
    approvalId: string,
    call: ToolCall,
    spec: ToolSpec,
    batchId: string,
    index: number,
  ): Promise<{ kind: "pending" } | { kind: "denied"; reason: string } | { kind: "approved" }> {
    const operationId = `${batchId}:${index}`;
    const binding = this.bindingDigest(operationId, call, spec);
    let checked: CheckApprovalResult;
    try {
      checked = await this.store.approvals.checkApproval(this.owner, approvalId, binding);
    } catch (error) {
      if (isAgentStoreError(error)) {
        if (error.code === "approval_pending") {
          // A pending row past its TTL is expired for execution even before the
          // maintenance sweep flips its status: never wait forever, never invoke.
          try {
            const view = await this.store.approvals.getApprovalView(this.owner, approvalId);
            if (!(this.ctx.now() < Date.parse(view.expiresAt))) return { kind: "denied", reason: "approval has expired" };
          } catch {
            return { kind: "pending" };
          }
          return { kind: "pending" };
        }
        if (error.code === "approval_denied") return { kind: "denied", reason: "approval was denied" };
        if (error.code === "approval_expired") return { kind: "denied", reason: "approval has expired" };
        if (error.code === "approval_invalid" || error.code === "approval_mismatch" || error.code === "approval_consumed") {
          return { kind: "denied", reason: clip(error.message, 200) || "approval is not valid" };
        }
      }
      throw error;
    }
    if (!checked.credential) return { kind: "denied", reason: "approval has no stored credential" };
    return { kind: "approved" };
  }

  private async executeCall(
    call: ToolCall,
    spec: ToolSpec,
    batchId: string,
    index: number,
    approvalId: string | null,
    signal?: AbortSignal,
  ): Promise<{ kind: "result" | "denied" | "unknown"; result: ToolResult }> {
    const operationId = `${batchId}:${index}`;
    const idemKey = operationKeyFor(this.runId, operationId);
    const requestDigest = this.requestDigest(operationId, call, spec);
    const args = call.args ?? {};

    // 1. Settled local receipt: replay it, never invoke again.
    let receipt: Receipt | null = null;
    try {
      receipt = await this.store.receipts.getReceipt(this.owner, idemKey);
    } catch (error) {
      if (!(isAgentStoreError(error) && error.code === "not_found")) throw error;
    }
    if (receipt && (receipt.status === "succeeded" || receipt.status === "failed")) {
      const result = this.receiptResult(receipt, call);
      // A settled denied result still stops its batch on replay (the calls after
      // it were never dispatched); succeeded/error results continue as before.
      return { kind: result.status === "denied" ? "denied" : "result", result };
    }

    // 2. Existing intent: reconcile through the Go operation record first.
    if (receipt && receipt.status === "intent") {
      const reconciled = await this.reconcile(call, operationId, idemKey, signal);
      if (reconciled.kind !== "not_found") return reconciled;
      // found=false: the prior attempt never reached Go's operation journal, so
      // the same stable idem_key may be submitted for the first time.
    } else {
      // 3. Durable local intent before any side effect.
      try {
        await this.store.receipts.beginReceipt(this.ctx.guard, {
          operationKey: idemKey,
          ownerUserId: this.owner,
          runId: this.runId,
          callId: call.call_id,
          toolName: call.name,
          toolVersion: spec.version,
          requestDigest,
          intentJson: canonicalJson({
            operation_id: operationId,
            idem_key: idemKey,
            tool_name: call.name,
            tool_version: spec.version,
            args_digest: argsDigest(args),
            scope: this.snapshot.scope,
          }),
        });
      } catch (error) {
        if (isAgentStoreError(error) && error.code === "conflict") {
          // A concurrent advance created a different request under this key.
          const result = errorResult(call, "invalid", "tool request conflicts with an existing operation");
          return { kind: "result", result };
        }
        throw error;
      }
    }

    // 4. Delegation is required for the user-scoped invoke; fail closed when expired.
    const delegation = await this.ctx.readDelegation();
    if (delegation === null || delegation === "") {
      this.stop(new BridgeError("forbidden", "user delegation is missing or expired", false));
    }

    // 5. Approved write calls consume the Go-signed credential (idempotent for
    //    the same approval) after the intent exists.
    let credential: string | undefined;
    if (approvalId !== null) {
      try {
        const consumed = await this.store.approvals.consumeApproval({
          guard: this.ctx.guard,
          ownerUserId: this.owner,
          approvalId,
          bindingDigest: this.bindingDigest(operationId, call, spec),
        });
        if (!consumed.credential) {
          const result = deniedResult(call, "approval has no stored credential");
          await this.failReceiptQuietly(idemKey, result);
          return { kind: "denied", result };
        }
        credential = consumed.credential;
      } catch (error) {
        if (isAgentStoreError(error) && error.code.startsWith("approval_")) {
          const result = deniedResult(call, error.code === "approval_pending" ? "approval is still pending" : clip(error.message, 200) || "approval is not valid");
          await this.failReceiptQuietly(idemKey, result);
          return { kind: "denied", result };
        }
        throw error;
      }
    }

    // 6. Invoke exactly once with a stable operation id + idem_key.
    let platformResult: PlatformToolResult | null = null;
    let failure: PlatformError | null = null;
    try {
      platformResult = await this.platform.toolsInvoke({
        ownerUserId: this.owner,
        runId: this.runId,
        operationId,
        idemKey,
        control: { worker_id: this.ctx.workerId, lease_id: this.ctx.lease.lease_id, fence: this.ctx.lease.fence },
        toolName: call.name,
        toolVersion: spec.version,
        args,
        scope: this.snapshot.scope,
        ...(credential !== undefined ? { approval: { credential } } : {}),
        delegation,
        ...(signal ? { signal } : {}),
      });
    } catch (error) {
      if (error instanceof PlatformError) failure = error;
      else throw error;
    }

    if (platformResult !== null) {
      const result = platformResultToWire(call.call_id, platformResult);
      if (platformResult.status === "ok") {
        await this.store.receipts.completeReceipt(this.ctx.guard, this.owner, idemKey, JSON.stringify(result));
      } else {
        await this.store.receipts.failReceipt(this.ctx.guard, this.owner, idemKey, JSON.stringify(result));
      }
      return { kind: "result", result };
    }

    const platformError = failure!;
    if (isStopPlatformError(platformError)) {
      this.stop(mapStopPlatform(platformError));
    }

    if (isDefiniteRejection(platformError)) {
      // The platform rejected the call before any provider side effect.
      const denied = platformError.code === "approval_required" || platformError.code === "approval_invalid" || platformError.code === "approval_expired";
      const result = denied
        ? deniedResult(call, clip(platformError.message, 240) || "approval was rejected")
        : errorResult(call, errorClassForPlatform(platformError.code), clip(platformError.message, 240) || "platform rejected the tool call");
      await this.failReceiptQuietly(idemKey, result);
      return { kind: denied ? "denied" : "result", result };
    }

    // 7. Unknown outcome (network/timeout/unavailable/internal): reconcile once
    //    through tools/result, then stop dispatching with the intent retained.
    const reconciled = await this.reconcile(call, operationId, idemKey, signal);
    if (reconciled.kind !== "not_found") return reconciled;
    return {
      kind: "unknown",
      result: errorResult(call, "unavailable", "tool outcome is unknown; reconcile through tools/result before retrying"),
    };
  }

  /**
   * Query the Go operation record for an intent receipt. Returns a settled
   * result when the operation was recorded, `unknown` when its outcome is still
   * open (or the lookup itself failed), and `not_found` only when Go explicitly
   * reports no operation for this idem_key.
   */
  private async reconcile(
    call: ToolCall,
    operationId: string,
    idemKey: string,
    signal?: AbortSignal,
  ): Promise<{ kind: "result" | "denied" | "unknown"; result: ToolResult } | { kind: "not_found" }> {
    const delegation = await this.ctx.readDelegation();
    if (delegation === null || delegation === "") {
      this.stop(new BridgeError("forbidden", "user delegation is missing or expired", false));
    }
    let lookup: PlatformToolsResultResponse;
    try {
      lookup = await this.platform.toolsResult({
        ownerUserId: this.owner,
        runId: this.runId,
        operationId,
        idemKey,
        delegation,
        ...(signal ? { signal } : {}),
      });
    } catch (error) {
      if (error instanceof PlatformError) {
        if (isStopPlatformError(error)) this.stop(mapStopPlatform(error));
        return {
          kind: "unknown",
          result: errorResult(call, "unavailable", "tool outcome could not be verified; reconcile through tools/result before retrying"),
        };
      }
      throw error;
    }
    if (!lookup.found) return { kind: "not_found" };
    if (lookup.status === "intent" || !lookup.result) {
      return {
        kind: "unknown",
        result: errorResult(call, "unavailable", "tool outcome is not yet known; reconcile through tools/result before retrying"),
      };
    }
    const result = platformResultToWire(call.call_id, lookup.result);
    if (lookup.status === "succeeded") {
      await this.store.receipts.completeReceipt(this.ctx.guard, this.owner, idemKey, JSON.stringify(result));
    } else {
      await this.store.receipts.failReceipt(this.ctx.guard, this.owner, idemKey, JSON.stringify(result));
    }
    return { kind: lookup.result.status === "denied" ? "denied" : "result", result };
  }

  private receiptResult(receipt: Receipt, call: ToolCall): ToolResult {
    let parsed: unknown;
    try {
      parsed = JSON.parse(receipt.resultJson);
    } catch {
      throw new BridgeError("internal", "stored tool receipt result is not valid JSON", false);
    }
    if (!isRecord(parsed) || parsed["call_id"] !== call.call_id) {
      throw new BridgeError("internal", "stored tool receipt does not match the tool call", false);
    }
    const status = parsed["status"];
    if (status !== "ok" && status !== "error" && status !== "denied" && status !== "pending_approval") {
      throw new BridgeError("internal", "stored tool receipt has an invalid status", false);
    }
    return parsed as unknown as ToolResult;
  }

  private async failReceiptQuietly(idemKey: string, result: ToolResult): Promise<void> {
    try {
      const current = await this.store.receipts.getReceipt(this.owner, idemKey).catch(() => null);
      if (current && current.status === "intent") {
        await this.store.receipts.failReceipt(this.ctx.guard, this.owner, idemKey, JSON.stringify(result));
      }
    } catch (error) {
      if (error instanceof AgentStoreError && error.code === "lease_lost") throw error;
      // A failed bookkeeping write leaves the intent for reconciliation; the
      // caller still receives the definite non-execution result.
      this.ctx.log?.(`tool receipt failure record skipped run=${this.runId}`);
    }
  }
}

function advanceResult(
  batchId: string,
  status: ToolAdvanceResult["status"],
  results: ToolResult[],
  nextIndex: number,
): ToolAdvanceResult {
  return {
    type: "tool-advance.result",
    protocol: PROTOCOL,
    batch_id: batchId,
    status,
    results,
    next_index: nextIndex,
  };
}

function deniedResult(call: ToolCall, message: string): ToolResult {
  return { call_id: call.call_id, status: "denied", error: { class: "denied", message: clip(message, 300) || "tool call was denied" } };
}

function errorResult(call: ToolCall, errorClass: string, message: string, retryable = false): ToolResult {
  return { call_id: call.call_id, status: "error", error: { class: errorClass, message: clip(message, 300) || "tool call failed", ...(retryable ? { retryable: true } : {}) } };
}

function platformResultToWire(callId: string, result: PlatformToolResult): ToolResult {
  const content = result.content
    .map((part) => ({
      kind: typeof part.kind === "string" ? part.kind : "text",
      ...(typeof part.text === "string" ? { text: part.text } : {}),
      ...(typeof part.ref === "string" ? { ref: part.ref } : {}),
    }))
    .filter((part) => part.kind !== "");
  const wire: ToolResult = {
    call_id: callId,
    status: result.status,
    ...(content.length > 0 ? { content } : {}),
    ...(result.error ? { error: { class: result.error.class, message: clip(result.error.message, 300), retryable: result.error.retryable } } : {}),
    ...(result.cost && result.cost.length > 0
      ? { cost: result.cost.map((cost) => ({ unit: cost.unit, amount: cost.amount, ledger: cost.ledger })) }
      : {}),
  };
  return wire;
}

function isDefiniteRejection(error: PlatformError): boolean {
  return (
    error.code === "invalid" ||
    error.code === "conflict" ||
    error.code === "idempotency_conflict" ||
    error.code === "approval_required" ||
    error.code === "approval_invalid" ||
    error.code === "approval_expired" ||
    error.code === "scope_not_enabled"
  );
}
