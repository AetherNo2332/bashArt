// Local-process RunBridge: the adapter the host loop runner
// (worker/run.ts -> loop/host -> LoopProvider) speaks to, backed
// by the Node Agent store plus the Go platform v1 client instead of the legacy
// `/internal-agent/*` frames server.
//
// Ownership split (B02 §6):
//   - Go control/renew/claim/release own the Task lease and fence; the Node
//     store owns the local write generation (`epoch`) and the conservative
//     `write_expires_at = expires_at - skew`.
//   - Every store write goes through the registered LeaseGuard; every user-
//     scoped Go call carries `control {worker_id, lease_id, fence}` and the
//     stored opaque delegation.
//   - A lost/expired generation or revoked owner stops local work immediately
//     (onStop -> local abort signal) without writing a terminal outcome; the
//     run stays recoverable for a later claim/takeover.
//   - Terminal/cancel writes the unique terminal transition + pending release
//     locally, then attempts Go control/release and records the attempt
//     (maintenance retries failures with E2 backoff; 8 failures -> abandoned).

import { BridgeError } from "../bridge.js";
import type {
  BridgeEvent,
  CancelResult,
  CompactionResult,
  EventsResult,
  Lease,
  ModelRequest,
  ModelStepResult,
  RenewResult,
  Snapshot,
  TerminalResult,
  ToolAdvanceResult,
  ToolBatchResult,
  ToolCall,
  UsageBreakdown,
  UsagePurpose,
} from "../frames.js";
import { PROTOCOL } from "../protocol.js";
import { PlatformError } from "../platform/index.js";
import type { PlatformClaim, PlatformPort } from "../platform/index.js";
import {
  DEFAULT_MAX_READ_CALLS_PER_RUN,
  parseSkillIdsJson,
  parseSkillVersionsJson,
  selectFrozenSkillVersions,
  isHomeSession,
  shouldTitleSession,
  splitSessionTitle,
  TITLE_INSTRUCTION,
} from "../agentcore/index.js";
import {
  isAgentStoreError,
  isTerminalRunStatus,
  type AgentStore,
  type ControlReleasePort,
  type LeaseGuard,
  type Run,
  type TerminalInput,
  type TerminalRunStatus,
  type WorkerEvent,
} from "../store/index.js";
import type { RunBridge, RunRuntimePolicy } from "../worker/run.js";
import { bridgeErrorFromPlatform, bridgeErrorFromStore, isStopBridgeError } from "./error-mapping.js";
import { LocalToolRuntime, type ToolRuntime, type ToolRuntimeFactory } from "./tool-runtime.js";
import type { ModelStepEnricher, RecoverySnapshotProvider } from "./types.js";

export { bridgeErrorFromPlatform, bridgeErrorFromStore } from "./error-mapping.js";

export interface RuntimeBridgeInput {
  store: AgentStore;
  platform: PlatformPort;
  /** Run row after control-claim registration (and markRunRunning when queued). */
  run: Run;
  /** Go control claim returned by control/claim (or adoption of a bound Task). */
  claim: PlatformClaim;
  /** Registered local write generation (LeaseRegistration). */
  guard: LeaseGuard;
  workerId: string;
  /** Conservative local write deadline (registration.writeExpiresAt). */
  writeExpiresAt: string;
  /** Milliseconds clock; default Date.now. Must agree with the store clock in production. */
  now?: () => number;
  /** Optional recovery enrichment (B10); defaults to the stored frozen snapshot. */
  snapshotProvider?: RecoverySnapshotProvider;
  /** Optional per-step context/system-prompt enrichment (B09/B10). */
  modelStepEnricher?: ModelStepEnricher;
  /** Optional custom tool runtime; defaults to LocalToolRuntime (store receipts/approvals + Go tools). */
  toolRuntimeFactory?: ToolRuntimeFactory;
  /** Optional pre-resolved per-run skill.file.read budget (runtime-only). */
  maxReadCallsPerRun?: number;
  /** Optional pre-resolved frozen skill version pins (runtime-only). */
  skillVersions?: Readonly<Record<string, string>>;
  approvalTtlMs?: number;
  log?: (line: string) => void;
  /** Abort the run-local work without writing a terminal outcome. */
  onStop?: (reason: unknown) => void;
  /**
   * Session-state wake hint (Session SSE): called after a tool batch/advance or
   * terminal/cancel write commits, so approval suspension/resumption and queue
   * release are read promptly. Hints never carry state and never fail the write.
   */
  onSessionChanged?: () => void;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function clip(value: string, max = 300): string {
  const flat = value.replace(/[\r\n\t]+/g, " ").trim();
  return flat.length <= max ? flat : `${flat.slice(0, max - 1)}…`;
}

/** Parse + minimally validate the frozen snapshot persisted with the run. */
export function parseStoredSnapshot(
  raw: string,
  expected: { runId: string; sessionId: string; ownerUserId: string },
): Snapshot {
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    throw new Error("stored run snapshot is not valid JSON");
  }
  if (!isRecord(parsed)) throw new Error("stored run snapshot is not an object");
  if (parsed["run_id"] !== expected.runId || parsed["session_id"] !== expected.sessionId) {
    throw new Error("stored run snapshot does not belong to this run/session");
  }
  if (parsed["owner_user_id"] !== expected.ownerUserId) {
    throw new Error("stored run snapshot belongs to another owner");
  }
  const model = parsed["model"];
  if (
    !isRecord(model) ||
    typeof model["id"] !== "string" ||
    model["id"].trim() === "" ||
    typeof model["context_window"] !== "number" ||
    typeof model["max_output_tokens"] !== "number"
  ) {
    throw new Error("stored run snapshot has an invalid model");
  }
  const scope = parsed["scope"];
  if (!isRecord(scope) || typeof scope["type"] !== "string" || typeof scope["id"] !== "string") {
    throw new Error("stored run snapshot has an invalid scope");
  }
  const input = parsed["input"];
  if (!isRecord(input) || typeof input["text"] !== "string") {
    throw new Error("stored run snapshot has an invalid input");
  }
  if (!Array.isArray(parsed["tools"])) throw new Error("stored run snapshot has invalid tools");
  const budget = parsed["budget"];
  if (
    !isRecord(budget) ||
    typeof budget["max_steps"] !== "number" ||
    typeof budget["max_cost_microcredits"] !== "number"
  ) {
    throw new Error("stored run snapshot has an invalid budget");
  }
  return parsed as unknown as Snapshot;
}

export class LocalRuntimeBridge implements RunBridge {
  private readonly input: RuntimeBridgeInput;
  private readonly store: AgentStore;
  private readonly platform: PlatformPort;
  private readonly owner: string;
  private readonly runId: string;
  private readonly sessionId: string;
  private readonly workerId: string;
  private readonly guard: LeaseGuard;
  private readonly claim: PlatformClaim;
  private readonly now: () => number;
  private readonly log: (line: string) => void;
  private localWriteDeadline: number;
  private loadedSnapshot: Snapshot | undefined;
  private sessionTitle: string | undefined;
  private toolRuntime: ToolRuntime | undefined;
  private runtimePolicy: RunRuntimePolicy;

  constructor(input: RuntimeBridgeInput) {
    this.input = input;
    this.store = input.store;
    this.platform = input.platform;
    this.owner = input.run.ownerUserId;
    this.runId = input.run.id;
    this.sessionId = input.run.sessionId;
    this.workerId = input.workerId;
    this.guard = input.guard;
    this.claim = input.claim;
    this.now = input.now ?? Date.now;
    this.log = input.log ?? (() => {});
    this.runtimePolicy = {
      ...(input.maxReadCallsPerRun !== undefined ? { maxReadCallsPerRun: input.maxReadCallsPerRun } : {}),
      ...(input.skillVersions !== undefined ? { skillVersions: input.skillVersions } : {}),
    };
    const deadline = Date.parse(input.writeExpiresAt);
    if (!Number.isFinite(deadline)) throw new Error("runtime bridge requires a valid writeExpiresAt");
    this.localWriteDeadline = deadline;
  }

  // -- lifecycle guards ------------------------------------------------------

  private stopWithoutTerminal(reason: unknown): void {
    try {
      this.input.onStop?.(reason);
    } catch {
      // Aborting local work is best effort; the classified error still propagates.
    }
  }

  private notifySessionChanged(): void {
    try {
      this.input.onSessionChanged?.();
    } catch {
      // Wakeups are hints; readers always re-read the durable store.
    }
  }

  private assertClaimShape(lease: Lease): void {
    if (
      !isRecord(lease) ||
      lease.run_id !== this.runId ||
      lease.lease_id !== this.claim.lease_id ||
      lease.fence !== this.claim.fence
    ) {
      const error = new BridgeError("lease_lost", "worker lease does not match this run generation", false);
      this.stopWithoutTerminal(error);
      throw error;
    }
  }

  private assertLocalTime(): void {
    if (
      this.guard.workerId !== this.workerId ||
      this.guard.fence !== this.claim.fence ||
      (this.guard.taskId !== undefined && this.guard.taskId !== this.claim.task_id)
    ) {
      const error = new BridgeError("lease_lost", "worker guard does not match the claimed control lease", false);
      this.stopWithoutTerminal(error);
      throw error;
    }
    if (!(this.now() < this.localWriteDeadline)) {
      const error = new BridgeError("lease_lost", "local write permission has expired", false);
      this.stopWithoutTerminal(error);
      throw error;
    }
  }

  private fail(error: unknown, context: string, signal?: AbortSignal): never {
    if (signal?.aborted) throw new BridgeError("canceled", "run stopped", false);
    if (error instanceof BridgeError) {
      if (isStopBridgeError(error)) {
        this.stopWithoutTerminal(error);
      }
      throw error;
    }
    if (error instanceof PlatformError) {
      const mapped = bridgeErrorFromPlatform(error, context);
      if (mapped.stop) this.stopWithoutTerminal(mapped.error);
      throw mapped.error;
    }
    if (isAgentStoreError(error)) {
      const mapped = bridgeErrorFromStore(error, context);
      if (mapped.stop) this.stopWithoutTerminal(mapped.error);
      throw mapped.error;
    }
    throw new BridgeError("internal", `${context} failed`, false);
  }

  private requireSnapshot(): Snapshot {
    if (!this.loadedSnapshot) throw new BridgeError("invalid_frame", "run snapshot has not been loaded", false);
    return this.loadedSnapshot;
  }

  private async readDelegationValue(): Promise<string | null> {
    try {
      const stored = await this.store.delegations.getValidSessionDelegation(this.owner, this.sessionId);
      return stored && stored.delegation !== "" ? stored.delegation : null;
    } catch {
      return null;
    }
  }

  /** Fail closed when the stored per-session delegation is missing or expired. */
  private async requireDelegation(signal?: AbortSignal): Promise<string> {
    if (signal?.aborted) throw new BridgeError("canceled", "run stopped", false);
    const delegation = await this.readDelegationValue();
    if (delegation === null) {
      const error = new BridgeError("forbidden", "user delegation is missing or expired", false);
      this.stopWithoutTerminal(error);
      throw error;
    }
    return delegation;
  }

  private control(): { worker_id: string; lease_id: string; fence: number } {
    return { worker_id: this.workerId, lease_id: this.claim.lease_id, fence: this.claim.fence };
  }

  private async getToolRuntime(): Promise<ToolRuntime> {
    const snapshot = this.requireSnapshot();
    if (!this.toolRuntime) {
      const skillVersions = this.runtimePolicy.skillVersions ?? this.frozenRunSkillVersions();
      const maxReadCallsPerRun = this.runtimePolicy.maxReadCallsPerRun ?? DEFAULT_MAX_READ_CALLS_PER_RUN;
      const context = {
        store: this.store,
        platform: this.platform,
        ownerUserId: this.owner,
        runId: this.runId,
        sessionId: this.sessionId,
        guard: this.guard,
        workerId: this.workerId,
        lease: { run_id: this.runId, lease_id: this.claim.lease_id, fence: this.claim.fence } satisfies Lease,
        snapshot,
        readDelegation: () => this.readDelegationValue(),
        onStop: (reason: unknown) => this.stopWithoutTerminal(reason),
        now: () => this.now(),
        approvalTtlMs: this.input.approvalTtlMs ?? 1_800_000,
        skillVersions,
        maxReadCallsPerRun,
        ...(this.input.log ? { log: this.input.log } : {}),
      };
      this.toolRuntime = this.input.toolRuntimeFactory
        ? this.input.toolRuntimeFactory(context)
        : new LocalToolRuntime(context);
    }
    return this.toolRuntime;
  }

  /** Runtime-only policy resolved by the runner (never persisted in the snapshot). */
  setRuntimePolicy(policy: RunRuntimePolicy): void {
    this.runtimePolicy = { ...this.runtimePolicy, ...policy };
    // The local tool runtime is stateless and caches its context; rebuild it so
    // a late-resolved limit/pin applies to the next tool call.
    this.toolRuntime = undefined;
  }

  /**
   * Fallback pins for direct bridge use (tests / custom callers that did not go
   * through the runner): the run row's persisted frozen pins, narrowed to the
   * frozen skill list. Malformed persisted values yield no pins (fail closed).
   */
  private frozenRunSkillVersions(): Readonly<Record<string, string>> {
    try {
      const frozenSkillIds = parseSkillIdsJson(this.input.run.skillIdsJson);
      return selectFrozenSkillVersions(frozenSkillIds, parseSkillVersionsJson(this.input.run.skillVersionsJson));
    } catch {
      return {};
    }
  }

  // -- renewal ---------------------------------------------------------------

  async renew(lease: Lease, signal?: AbortSignal): Promise<RenewResult> {
    this.assertClaimShape(lease);
    this.assertLocalTime();
    if (signal?.aborted) throw new BridgeError("canceled", "run stopped", false);

    let renewed: PlatformClaim;
    try {
      renewed = await this.platform.controlRenew({
        workerId: this.workerId,
        runId: this.runId,
        scope: this.claim.scope,
        leaseId: lease.lease_id,
        fence: lease.fence,
        ...(signal ? { signal } : {}),
      });
    } catch (error) {
      this.fail(error, "control renew", signal);
    }
    if (
      renewed.task_id !== this.claim.task_id ||
      renewed.lease_id !== this.claim.lease_id ||
      renewed.fence !== this.claim.fence ||
      renewed.run_id !== this.runId ||
      renewed.owner_user_id !== this.owner ||
      renewed.scope.type !== this.claim.scope.type || renewed.scope.id !== this.claim.scope.id
    ) {
      const error = new BridgeError("lease_lost", "renewed control lease does not match this run generation", false);
      this.stopWithoutTerminal(error);
      throw error;
    }
    // A run that became terminal locally (owner cancelRun) must not extend its
    // local write generation: report cancel_requested so the keeper stops and
    // the cancel path records/attempts the pending Task release.
    let current: Run;
    try {
      current = await this.store.runs.getRun(this.owner, this.runId);
    } catch (error) {
      if (isAgentStoreError(error) && error.code === "not_found") {
        const lost = new BridgeError("lease_lost", "run no longer exists", false);
        this.stopWithoutTerminal(lost);
        throw lost;
      }
      this.log(`run ${this.runId} renew could not read local run state`);
      current = this.input.run;
    }
    if (isTerminalRunStatus(current.status)) {
      return {
        type: "renew.result",
        protocol: PROTOCOL,
        lease_expires_at: new Date(this.localWriteDeadline).toISOString(),
        cancel_requested: true,
      };
    }
    let writeExpiresAt: string;
    try {
      // Store enforces: only before the old write deadline, and the new
      // deadline is exactly expires_at - skew (never later than the Task lease).
      const registration = await this.store.leases.renewControlClaim({
        ownerUserId: this.owner,
        runId: this.runId,
        workerId: this.workerId,
        fence: lease.fence,
        epoch: this.guard.epoch,
        taskId: this.claim.task_id,
        leaseId: this.claim.lease_id,
        expiresAt: renewed.expires_at,
      });
      writeExpiresAt = registration.writeExpiresAt;
    } catch (error) {
      this.fail(error, "renew control claim", signal);
    }
    const deadline = Date.parse(writeExpiresAt);
    if (!Number.isFinite(deadline)) {
      const error = new BridgeError("lease_lost", "renewal produced an invalid write deadline", false);
      this.stopWithoutTerminal(error);
      throw error;
    }
    this.localWriteDeadline = deadline;

    // A Node-side cancel intent (requestCancel) is reported as cancel_requested
    // so the keeper stops local work promptly and the cancel path runs.
    let cancelRequested = renewed.cancel_requested || current.control.cancelRequested;
    try {
      const run = await this.store.runs.getRun(this.owner, this.runId);
      if (run.control.cancelRequested || isTerminalRunStatus(run.status)) cancelRequested = true;
    } catch (error) {
      if (isAgentStoreError(error) && error.code === "not_found") {
        const lost = new BridgeError("lease_lost", "run no longer exists", false);
        this.stopWithoutTerminal(lost);
        throw lost;
      }
      this.log(`run ${this.runId} renew could not read local cancel state`);
    }
    return {
      type: "renew.result",
      protocol: PROTOCOL,
      // Worker tracks the conservative local write deadline, not the full Task TTL.
      lease_expires_at: writeExpiresAt,
      cancel_requested: cancelRequested,
    };
  }

  // -- snapshot --------------------------------------------------------------

  async snapshot(lease: Lease, _signal?: AbortSignal): Promise<Snapshot> {
    this.assertClaimShape(lease);
    this.assertLocalTime();
    let raw: string;
    let run: Run;
    try {
      raw = await this.store.runs.getRunSnapshot(this.owner, this.runId);
      run = await this.store.runs.getRun(this.owner, this.runId);
    } catch (error) {
      this.fail(error, "read run snapshot");
    }
    let snapshot: Snapshot;
    try {
      snapshot = parseStoredSnapshot(raw, { runId: this.runId, sessionId: this.sessionId, ownerUserId: this.owner });
    } catch (error) {
      throw new BridgeError("invalid_frame", error instanceof Error ? error.message : "stored snapshot is invalid", false);
    }
    const localCancel = run.control.cancelRequested || isTerminalRunStatus(run.status) || this.claim.cancel_requested;
    snapshot = { ...snapshot, cancel_requested: snapshot.cancel_requested === true || localCancel };
    if (this.input.snapshotProvider) {
      let enriched: Snapshot;
      try {
        enriched = await this.input.snapshotProvider({
          run,
          snapshot,
          guard: this.guard,
          store: this.store,
          platform: this.platform,
        });
      } catch (error) {
        this.fail(error, "recovery snapshot");
      }
      if (!isRecord(enriched) || enriched.run_id !== this.runId) {
        throw new BridgeError("invalid_frame", "recovery snapshot provider returned a mismatched run_id", false);
      }
      snapshot = {
        ...enriched,
        cancel_requested: enriched.cancel_requested === true || snapshot.cancel_requested,
      };
    }
    this.loadedSnapshot = snapshot;
    return snapshot;
  }

  // -- model step ------------------------------------------------------------

  async modelStep(
    lease: Lease,
    stepId: string,
    stepIndex: number,
    request: ModelRequest,
    signal?: AbortSignal,
    purpose: UsagePurpose = "chat",
  ): Promise<ModelStepResult> {
    this.assertClaimShape(lease);
    this.assertLocalTime();
    const snapshot = this.requireSnapshot();
    const delegation = await this.requireDelegation(signal);
    let effectiveRequest = request;
    if (purpose !== "compaction" && this.input.modelStepEnricher) {
      try {
        effectiveRequest = await this.input.modelStepEnricher({
          snapshot,
          stepId,
          stepIndex,
          request,
          delegation,
          ...(signal ? { signal } : {}),
        });
      } catch (error) {
        this.fail(error, "step context", signal);
      }
    }
    // The Home title instruction is a normal-answer instruction only. A Pi
    // compaction summary is an internal provider call: it must not receive the
    // title instruction and its text must not be parsed for title metadata.
    const homeSession = purpose !== "compaction" && isHomeSession(snapshot);
    // Every Home round (including tool rounds, retries and recoveries) carries
    // the same title instruction so the system prefix stays stable; only the
    // first formal answer is allowed to persist a title (shouldTitleSession).
    const canWriteTitle = homeSession && shouldTitleSession(snapshot);
    if (homeSession) {
      effectiveRequest = {
        ...effectiveRequest,
        system: [effectiveRequest.system, TITLE_INSTRUCTION].filter(Boolean).join("\n\n"),
      };
    }
    try {
      const result = await this.platform.modelStep({
        ownerUserId: this.owner,
        runId: this.runId,
        stepId,
        stepIndex,
        modelId: snapshot.model.id,
        maxOutputTokens: snapshot.model.max_output_tokens,
        control: this.control(),
        request: effectiveRequest,
        delegation,
        ...(signal ? { signal } : {}),
      });
      // Strip metadata before host events, transcript replay or final text can see it.
      if (homeSession && result.message.text) {
        const { title, text } = splitSessionTitle(result.message.text);
        if (canWriteTitle && title && result.stop_reason === "stop" && text) this.sessionTitle = title;
        return { type: "model-step.result", protocol: PROTOCOL, ...result, message: { ...result.message, text } };
      }
      return { type: "model-step.result", protocol: PROTOCOL, ...result };
    } catch (error) {
      this.fail(error, "model step", signal);
    }
  }

  // -- worker events (idempotent outbox) -------------------------------------

  async events(lease: Lease, events: BridgeEvent[], signal?: AbortSignal): Promise<EventsResult> {
    this.assertClaimShape(lease);
    this.assertLocalTime();
    if (signal?.aborted) throw new BridgeError("canceled", "run stopped", false);
    if (!Array.isArray(events)) throw new BridgeError("invalid_frame", "events must be an array", false);
    const mapped: WorkerEvent[] = [];
    for (const event of events) {
      if (!isRecord(event) || typeof event.event_id !== "string" || event.event_id.trim() === "" || typeof event.kind !== "string" || event.kind.trim() === "") {
        throw new BridgeError("invalid_frame", "event is missing its id or kind", false);
      }
      mapped.push({
        eventId: event.event_id,
        kind: event.kind,
        ...(typeof event.text === "string" ? { text: event.text } : {}),
        ...(typeof event.call_id === "string" ? { callId: event.call_id } : {}),
        ...(typeof event.name === "string" ? { name: event.name } : {}),
        ...(typeof event.status === "string" ? { status: event.status } : {}),
      });
    }
    try {
      const result = await this.store.runs.appendWorkerEvents(this.guard, this.owner, this.runId, mapped);
      return { type: "events.result", protocol: PROTOCOL, accepted: result.accepted, latest_seq: result.latestSeq };
    } catch (error) {
      this.fail(error, "append worker events", signal);
    }
  }

  // -- confirmed checkpoint --------------------------------------------------

  async compaction(
    lease: Lease,
    compactionId: string,
    _reason: "budget" | "overflow" | "manual",
    checkpoint: { summary: string; replaces_through_index: number; tokens_before: number; tokens_after: number },
    signal?: AbortSignal,
  ): Promise<CompactionResult> {
    this.assertClaimShape(lease);
    this.assertLocalTime();
    try {
      const saved = await this.store.runs.saveRunCheckpoint(this.guard, this.owner, this.runId, {
        compactionId,
        summary: checkpoint.summary,
        replacesThroughIndex: checkpoint.replaces_through_index,
        tokensBefore: checkpoint.tokens_before,
        tokensAfter: checkpoint.tokens_after,
      });
      return {
        type: "compaction.result",
        protocol: PROTOCOL,
        compaction_id: compactionId,
        status: saved.status,
        ...(saved.status === "accepted" ? { checkpoint_id: saved.checkpointId } : {}),
      };
    } catch (error) {
      this.fail(error, "save run checkpoint", signal);
    }
  }

  // -- ordered tool batches --------------------------------------------------

  async toolBatch(
    lease: Lease,
    batchId: string,
    stepId: string,
    calls: ToolCall[],
    signal?: AbortSignal,
  ): Promise<ToolBatchResult> {
    this.assertClaimShape(lease);
    this.assertLocalTime();
    const runtime = await this.getToolRuntime();
    let result: ToolBatchResult;
    try {
      result = await runtime.toolBatch(lease, batchId, stepId, calls, signal);
    } catch (error) {
      this.fail(error, "tool batch", signal);
    }
    // Classification may have created pending approval rows; the projected
    // active-run status (running -> pending_approval) changed.
    this.notifySessionChanged();
    return result;
  }

  async toolAdvance(lease: Lease, batchId: string, afterIndex: number, signal?: AbortSignal): Promise<ToolAdvanceResult> {
    this.assertClaimShape(lease);
    this.assertLocalTime();
    const runtime = await this.getToolRuntime();
    let result: ToolAdvanceResult;
    try {
      result = await runtime.toolAdvance(lease, batchId, afterIndex, signal);
    } catch (error) {
      this.fail(error, "tool advance", signal);
    }
    // A resumed advance may have consumed an approval or settled tool results.
    this.notifySessionChanged();
    return result;
  }

  // -- terminal + release ----------------------------------------------------

  async terminal(
    lease: Lease,
    input: {
      status: "succeeded" | "failed" | "canceled";
      final_text?: string;
      error?: { code: string; message: string; retryable?: boolean };
      usage?: {
        input_tokens: number;
        output_tokens: number;
        cached_tokens?: number;
        cache_write_tokens?: number;
      };
      last_usage?: {
        input_tokens: number;
        output_tokens: number;
        cached_tokens?: number;
        cache_write_tokens?: number;
      };
      last_chat_usage?: {
        input_tokens: number;
        output_tokens: number;
        cached_tokens?: number;
        cache_write_tokens?: number;
      };
      usage_breakdown?: UsageBreakdown;
    },
    signal?: AbortSignal,
  ): Promise<TerminalResult> {
    this.assertClaimShape(lease);
    this.assertLocalTime();
    const terminalInput: TerminalInput = {
      ...(this.sessionTitle && this.loadedSnapshot && input.status === "succeeded"
        ? { suggestedTitle: { title: this.sessionTitle, firstText: this.loadedSnapshot.input.text } }
        : {}),
      status: input.status,
      ...(input.final_text !== undefined ? { finalText: input.final_text } : {}),
      ...(input.error
        ? {
            errorCode: input.error.code,
            errorMessage: input.error.message,
            ...(input.error.retryable !== undefined ? { errorRetryable: input.error.retryable } : {}),
          }
        : {}),
      ...(input.usage
        ? {
            usage: {
              inputTokens: input.usage.input_tokens,
              outputTokens: input.usage.output_tokens,
              ...(input.usage.cached_tokens !== undefined ? { cachedTokens: input.usage.cached_tokens } : {}),
              ...(input.usage.cache_write_tokens !== undefined ? { cacheWriteTokens: input.usage.cache_write_tokens } : {}),
            },
          }
        : {}),
      ...(input.last_usage
        ? {
            lastUsage: {
              inputTokens: input.last_usage.input_tokens,
              outputTokens: input.last_usage.output_tokens,
              ...(input.last_usage.cached_tokens !== undefined ? { cachedTokens: input.last_usage.cached_tokens } : {}),
              ...(input.last_usage.cache_write_tokens !== undefined ? { cacheWriteTokens: input.last_usage.cache_write_tokens } : {}),
            },
          }
        : {}),
      ...(input.last_chat_usage
        ? {
            lastChatUsage: {
              inputTokens: input.last_chat_usage.input_tokens,
              outputTokens: input.last_chat_usage.output_tokens,
              ...(input.last_chat_usage.cached_tokens !== undefined
                ? { cachedTokens: input.last_chat_usage.cached_tokens }
                : {}),
              ...(input.last_chat_usage.cache_write_tokens !== undefined
                ? { cacheWriteTokens: input.last_chat_usage.cache_write_tokens }
                : {}),
            },
          }
        : {}),
      ...(input.usage_breakdown
        ? {
            usageBreakdown: {
              chat: {
                steps: input.usage_breakdown.chat.steps,
                inputTokens: input.usage_breakdown.chat.input_tokens,
                outputTokens: input.usage_breakdown.chat.output_tokens,
                ...(input.usage_breakdown.chat.cached_tokens !== undefined
                  ? { cachedTokens: input.usage_breakdown.chat.cached_tokens }
                  : {}),
                ...(input.usage_breakdown.chat.cache_write_tokens !== undefined
                  ? { cacheWriteTokens: input.usage_breakdown.chat.cache_write_tokens }
                  : {}),
                cacheCountableInputTokens: input.usage_breakdown.chat.cache_countable_input_tokens,
              },
              compaction: {
                steps: input.usage_breakdown.compaction.steps,
                inputTokens: input.usage_breakdown.compaction.input_tokens,
                outputTokens: input.usage_breakdown.compaction.output_tokens,
                ...(input.usage_breakdown.compaction.cached_tokens !== undefined
                  ? { cachedTokens: input.usage_breakdown.compaction.cached_tokens }
                  : {}),
                ...(input.usage_breakdown.compaction.cache_write_tokens !== undefined
                  ? { cacheWriteTokens: input.usage_breakdown.compaction.cache_write_tokens }
                  : {}),
                cacheCountableInputTokens:
                  input.usage_breakdown.compaction.cache_countable_input_tokens,
              },
            },
          }
        : {}),
    };
    const reason = terminalReason(terminalInput);
    let result: Awaited<ReturnType<AgentStore["runs"]["finishRunTerminal"]>>;
    try {
      result = await this.store.runs.finishRunTerminal(this.guard, this.owner, this.runId, terminalInput);
    } catch (error) {
      this.fail(error, "finish run terminal", signal);
    }
    await this.attemptRelease(result.run, input.status, reason);
    // Terminal state and queue/message release are now durable.
    this.notifySessionChanged();
    return {
      type: "terminal.result",
      protocol: PROTOCOL,
      status: isTerminalRunStatus(result.run.status) ? result.run.status : input.status,
      duplicate: result.duplicate,
    };
  }

  async cancel(lease: Lease, reason: string): Promise<CancelResult> {
    this.assertClaimShape(lease);
    let run: Run;
    try {
      run = await this.store.runs.getRun(this.owner, this.runId);
    } catch (error) {
      this.fail(error, "read run for cancel");
    }
    let status: "canceled" | "terminal" = "canceled";
    if (isTerminalRunStatus(run.status)) {
      status = run.status === "canceled" ? "canceled" : "terminal";
    } else {
      const reasonText = reason.trim() !== "" ? clip(reason) : "canceled";
      try {
        const result = await this.store.runs.finishRunTerminal(this.guard, this.owner, this.runId, {
          status: "canceled",
          errorCode: "canceled",
          errorMessage: reasonText,
          reason: reasonText,
        });
        run = result.run;
      } catch (error) {
        // An owner-authorised cancelRun may have settled the run concurrently.
        let fresh: Run | null = null;
        try {
          fresh = await this.store.runs.getRun(this.owner, this.runId);
        } catch {
          fresh = null;
        }
        if (fresh && isTerminalRunStatus(fresh.status)) {
          run = fresh;
          status = fresh.status === "canceled" ? "canceled" : "terminal";
        } else {
          this.fail(error, "cancel run");
        }
      }
    }
    await this.attemptRelease(run, "canceled", run.control.cancelReason || reason || "canceled");
    // Cancel settled the terminal transition and released the queue binding.
    this.notifySessionChanged();
    return { type: "cancel.result", protocol: PROTOCOL, status };
  }

  /**
   * Attempt one immediate Go control/release for our terminal generation and
   * record the outcome (B03 owns backoff/8-attempt/abandoned; maintenance retries
   * anything left `pending`). Release failure never rolls back the terminal
   * state. Only the holder generation that wrote the terminal attempts it.
   */
  private async attemptRelease(run: Run, fallbackStatus: TerminalRunStatus, fallbackReason: string): Promise<void> {
    const control = run.control;
    if (control.taskId === "") return;
    if (control.workerId !== this.workerId || control.fence !== this.claim.fence) return;
    if (control.releaseState !== "pending") return;
    if (!Number.isSafeInteger(control.fence) || control.fence < 1) return;
    const leaseId = control.leaseId !== "" ? control.leaseId : control.taskId;
    const status: TerminalRunStatus = isTerminalRunStatus(control.releaseStatus) ? control.releaseStatus : fallbackStatus;
    const reason =
      control.releaseReason.trim() !== ""
        ? control.releaseReason
        : fallbackReason.trim() !== ""
          ? fallbackReason
          : status;
    let converged = false;
    let already = false;
    let errorCode = "";
    try {
      const response = await this.platform.controlRelease({
        workerId: this.workerId,
        runId: this.runId,
        scope: { type: this.input.run.scopeType, id: this.input.run.scopeId },
        leaseId,
        fence: control.fence,
        status,
        reason,
      });
      converged = response.converged === true;
      already = response.already === true;
      if (!converged) errorCode = "release_not_converged";
    } catch (error) {
      errorCode = error instanceof PlatformError ? error.code : "release_failed";
    }
    try {
      await this.store.leases.recordReleaseAttempt({
        ownerUserId: this.owner,
        runId: this.runId,
        taskId: control.taskId,
        leaseId,
        workerId: this.workerId,
        fence: control.fence,
        status,
        reason,
        converged,
        already,
        ...(errorCode !== "" ? { errorCode } : {}),
      });
    } catch {
      // The pending release trace written by finishRunTerminal remains for
      // maintenance; never fail the terminal report because of this bookkeeping.
      this.log(`run ${this.runId} release attempt could not be recorded`);
    }
  }
}

function terminalReason(input: TerminalInput): string {
  if (input.reason !== undefined && input.reason.trim() !== "") return input.reason;
  if (input.errorMessage !== undefined && input.errorMessage.trim() !== "") return input.errorMessage;
  return input.status;
}

export function createRuntimeBridge(input: RuntimeBridgeInput): LocalRuntimeBridge {
  return new LocalRuntimeBridge(input);
}

/** Default release port for B03 maintenance: service-token control/release (E2). */
export function createControlReleasePort(platform: PlatformPort): ControlReleasePort {
  return {
    async release(input) {
      const response = await platform.controlRelease({
        workerId: input.workerId,
        runId: input.runId,
        scope: input.scope,
        leaseId: input.leaseId,
        fence: input.fence,
        status: input.status,
        reason: input.reason,
      });
      return { converged: response.converged === true, already: response.already === true };
    },
  };
}
