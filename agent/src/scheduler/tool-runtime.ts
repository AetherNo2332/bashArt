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
//
// skill.file.read is the one tool with a trusted version envelope: Node
// resolves args.skill_id against the run's send-time frozen skill version pins,
// sends the pin top-level to Go (never inside args), and includes it in the
// local requestDigest/intent identity so a changed pin conflicts instead of
// replaying. Its per-run call budget is counted from durable non-failed
// skill.file.read receipts (see `skillReadCallsUsed`).

import { BridgeError } from "../bridge.js";
import { argsDigest, canonicalJson, sha256Hex } from "../canonical-json.js";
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
import { bridgeErrorFromPlatform, bridgeErrorFromStore, isStopBridgeError } from "./error-mapping.js";
import { DEFAULT_MAX_READ_CALLS_PER_RUN, isSkillVersionTool } from "../agentcore/profile.js";

export { argsDigest, canonicalJson };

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
  /**
   * Frozen send-time skill version pins (`skillId -> versionId`), narrowed to
   * the run's frozen skill list by the runtime policy. Never from the live
   * profile. Missing pins make skill.file.read fail closed deterministically.
   */
  skillVersions?: Readonly<Record<string, string>>;
  /** Current per-run skill.file.read budget ceiling; defaults to 20. */
  maxReadCallsPerRun?: number;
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

export function approvalIdFor(runId: string, batchId: string, index: number, callId: string): string {
  return `apr_${sha256Hex(`${runId}\u0000${batchId}\u0000${index}\u0000${callId}`).slice(0, 32)}`;
}

/** Stable platform operation key for one ordered call of a batch. */
export function operationKeyFor(runId: string, operationId: string): string {
  return `op_${sha256Hex(`${runId}\u0000${operationId}`).slice(0, 32)}`;
}

const MAX_TOOL_ERROR_MESSAGE_CHARS = 512;
const SKILL_CALL_WARN_REMAINING = 5;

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

export class LocalToolRuntime implements ToolRuntime {
  private readonly ctx: ToolRuntimeContext;
  private readonly store: AgentStore;
  private readonly platform: PlatformPort;
  private readonly snapshot: Snapshot;
  private readonly skillVersions: Readonly<Record<string, string>>;
  private readonly maxReadCallsPerRun: number;

  constructor(ctx: ToolRuntimeContext) {
    this.ctx = ctx;
    this.store = ctx.store;
    this.platform = ctx.platform;
    this.snapshot = ctx.snapshot;
    this.skillVersions = ctx.skillVersions ?? {};
    const limit = ctx.maxReadCallsPerRun;
    this.maxReadCallsPerRun =
      typeof limit === "number" && Number.isSafeInteger(limit) && limit >= 1 ? limit : DEFAULT_MAX_READ_CALLS_PER_RUN;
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

  private handleError(error: unknown): never {
    if (error instanceof BridgeError) {
      if (isStopBridgeError(error)) this.ctx.onStop(error);
      throw error;
    }
    if (error instanceof AgentStoreError) {
      const mapped = bridgeErrorFromStore(error, "tool runtime");
      if (mapped.stop) this.ctx.onStop(mapped.error);
      throw mapped.error;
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

  private requestDigest(operationId: string, call: ToolCall, spec: ToolSpec, skillVersionId: string | null): string {
    return sha256Hex(
      canonicalJson({
        run_id: this.runId,
        operation_id: operationId,
        tool_name: call.name,
        tool_version: spec.version,
        args: call.args,
        scope: this.snapshot.scope,
        // The trusted pin is part of the local request identity: changing the
        // pin for an existing operation must conflict, not replay the old result.
        ...(skillVersionId !== null ? { skill_version_id: skillVersionId } : {}),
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
      const decisions = await this.classify(calls, batchId, signal);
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

  private async classify(calls: ToolCall[], batchId: string, signal?: AbortSignal): Promise<ToolDecision[]> {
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
        let callDigest = argsDigest(call.args);
        let summary = clip(`${call.name}@${spec.version} on ${this.snapshot.scope.type}:${this.snapshot.scope.id}`, 200);
        if (spec.write && this.platform.toolsPreview) {
          const delegation = await this.ctx.readDelegation();
          if (!delegation) this.stop(new BridgeError("forbidden", "user delegation is missing or expired", false));
          try {
            const preview = await this.platform.toolsPreview({
              ownerUserId: this.owner, runId: this.runId, operationId,
              idemKey: operationKeyFor(this.runId, operationId),
              control: { worker_id: this.ctx.workerId, lease_id: this.ctx.lease.lease_id, fence: this.ctx.lease.fence },
              toolName: call.name, toolVersion: spec.version, args: call.args,
              scope: this.snapshot.scope, delegation, ...(signal ? { signal } : {}),
            });
            callDigest = preview.callDigest;
            summary = preview.summary;
          } catch (error) {
            if (!(error instanceof PlatformError)) throw error;
            const mapped = bridgeErrorFromPlatform(error, "tool preview");
            if (mapped.stop) this.stop(mapped.error);
            if (signal?.aborted) throw new BridgeError("canceled", "run stopped", false);
            decisions.push({ call_id: call.call_id, status: "denied", reason: clip(error.message) });
            continue;
          }
        }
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
            callDigest,
            bindingDigest: this.bindingDigest(operationId, call, spec),
            summary,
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
    const args = call.args ?? {};
    const isSkillFileRead = isSkillVersionTool(call.name);
    const skillVersionId = isSkillFileRead ? this.frozenSkillVersion(args) : null;
    if (isSkillFileRead && skillVersionId === null) {
      // Model-correctable tool error: no crash, no dispatch, no budget charge.
      const detail =
        Object.keys(this.skillVersions).length === 0
          ? "skill version is not available for this run; no skills are attached to this run, do not call skill.file.read or skill.file.list again"
          : "skill version is not available for this run; do not retry skill.file.read or skill.file.list for this skill_id";
      return {
        kind: "result",
        result: errorResult(call, "invalid", detail),
      };
    }
    const requestDigest = this.requestDigest(operationId, call, spec, skillVersionId);

    // 1. Settled local receipt: replay it, never invoke again.
    let receipt: Receipt | null = null;
    try {
      receipt = await this.store.receipts.getReceipt(this.owner, idemKey);
    } catch (error) {
      if (!(isAgentStoreError(error) && error.code === "not_found")) throw error;
    }
    if (receipt && (receipt.status === "succeeded" || receipt.status === "failed")) {
      if (receipt.requestDigest !== requestDigest) {
        return {
          kind: "result",
          result: errorResult(call, "invalid", "tool request conflicts with an existing operation"),
        };
      }
      const result = this.receiptResult(receipt, call);
      // A settled denied result still stops its batch on replay (the calls after
      // it were never dispatched); succeeded/error results continue as before.
      return { kind: result.status === "denied" ? "denied" : "result", result };
    }

    // 2. Existing intent: reconcile through the Go operation record first.
    if (receipt && receipt.status === "intent") {
      if (receipt.requestDigest !== requestDigest) {
        return {
          kind: "result",
          result: errorResult(call, "invalid", "tool request conflicts with an existing operation"),
        };
      }
      const reconciled = await this.reconcile(call, operationId, idemKey, signal);
      if (reconciled.kind !== "not_found") return reconciled;
      // found=false: the prior attempt never reached Go's operation journal, so
      // the same stable idem_key may be submitted for the first time.
    } else {
      // Budget gate for a brand-new skill.file.read operation, before any
      // dispatch and before its durable intent exists. Only durable receipts
      // that are not `failed` consume budget (intent = possibly in flight /
      // unknown, succeeded = read returned); replays reuse their receipt.
      if (isSkillFileRead) {
        const used = await this.skillReadCallsUsed();
        if (used >= this.maxReadCallsPerRun) {
          return { kind: "result", result: readBudgetExhaustedResult(call, used, this.maxReadCallsPerRun) };
        }
      }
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
            ...(skillVersionId !== null ? { skill_version_id: skillVersionId } : {}),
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
        ...(skillVersionId !== null ? { skillVersionId } : {}),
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
      let result = platformResultToWire(call.call_id, platformResult);
      if (platformResult.status === "ok") {
        if (isSkillFileRead) {
          result = withSkillCalls(result, await this.skillReadCallsUsed(), this.maxReadCallsPerRun);
        }
        await this.store.receipts.completeReceipt(this.ctx.guard, this.owner, idemKey, JSON.stringify(result));
      } else {
        if (isSkillFileRead && result.error) {
          // The current receipt is still pending until failReceipt commits below.
          const usedExcludingCurrent = Math.max(0, (await this.skillReadCallsUsed()) - 1);
          result = withSkillCalls(result, usedExcludingCurrent, this.maxReadCallsPerRun);
        }
        await this.store.receipts.failReceipt(this.ctx.guard, this.owner, idemKey, JSON.stringify(result));
      }
      return { kind: "result", result };
    }

    const platformError = failure!;
    const mappedPlatformError = bridgeErrorFromPlatform(platformError, "tool invoke");
    if (mappedPlatformError.stop) {
      this.stop(mappedPlatformError.error);
    }

    if (isDefiniteRejection(platformError)) {
      // The platform rejected the call before any provider side effect.
      const denied = platformError.code === "approval_required" || platformError.code === "approval_invalid" || platformError.code === "approval_expired";
      const result = denied
        ? deniedResult(call, clip(platformError.message, 240) || "approval was rejected")
        : errorResult(call, errorClassForPlatform(platformError.code), platformError.message || "platform rejected the tool call");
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
        const mapped = bridgeErrorFromPlatform(error, "tool reconcile");
        if (mapped.stop) this.stop(mapped.error);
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

  /** Resolve the frozen version pin for args.skill_id; null when absent. */
  private frozenSkillVersion(args: Record<string, unknown>): string | null {
    const raw = args["skill_id"];
    if (typeof raw !== "string") return null;
    const skillId = raw.trim();
    if (skillId === "") return null;
    const pin = this.skillVersions[skillId];
    return typeof pin === "string" && pin.trim() !== "" ? pin.trim() : null;
  }

  /**
   * Durable per-run read-call usage derived from the receipt lifecycle:
   *  - `intent` (dispatched or possibly in flight / unknown) consumes one unit;
   *  - `succeeded` consumes one unit;
   *  - `failed` (local denial, platform definite rejection, provider error or
   *    denied result) does not consume budget.
   * Replays/reconciliations reuse the same receipt and therefore never add a
   * unit. Over-budget rejections create no receipt and consume nothing.
   */
  private async skillReadCallsUsed(): Promise<number> {
    const receipts = await this.store.receipts.listRunReceipts(this.owner, this.runId);
    let used = 0;
    for (const receipt of receipts) {
      if (isSkillVersionTool(receipt.toolName) && receipt.status !== "failed") used += 1;
    }
    return used;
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
  return { call_id: call.call_id, status: "denied", error: { class: "denied", message: clip(message, MAX_TOOL_ERROR_MESSAGE_CHARS) || "tool call was denied" } };
}

function errorResult(call: ToolCall, errorClass: string, message: string, retryable = false): ToolResult {
  return {
    call_id: call.call_id,
    status: "error",
    error: { class: errorClass, message: clip(message, MAX_TOOL_ERROR_MESSAGE_CHARS) || "tool call failed", ...(retryable ? { retryable: true } : {}) },
  };
}

function withSkillCalls(result: ToolResult, used: number, limit: number, force = false): ToolResult {
  const remaining = Math.max(0, limit - used);
  if (!force && remaining > SKILL_CALL_WARN_REMAINING) return result;
  return { ...result, calls: `${used}/${limit}` };
}

function readBudgetExhaustedResult(call: ToolCall, used: number, limit: number): ToolResult {
  return withSkillCalls(errorResult(call, "invalid", "budget exhausted"), used, limit, true);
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
    ...(result.error ? { error: { class: result.error.class, message: clip(result.error.message, MAX_TOOL_ERROR_MESSAGE_CHARS), retryable: result.error.retryable } } : {}),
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
