// Node scheduler: claims queued messages into queued Runs, submits the Go
// control Task (idempotent key `agent.run:<runId>`), claims at most one control
// lease per free local slot, registers the local write generation BEFORE any
// execution, runs the Pi loop through the local runtime bridge, and records
// terminal releases. Maintenance (E2: startup sweep, pending releases, cleanup)
// runs through B03's store maintenance with the Go release port.
//
// Multi-replica admission is entirely durable: each replica has its own
// `workerId`, the Go Task issues non-reusable fences, and the Agent store's
// registration accepts a new writer only after the previous write permission
// has expired or been sealed. A claim that cannot be registered (`lease_held`)
// is never executed; it is left to expire and retried on a later claim.

import { isTerminalRunStatus } from "../store/index.js";
import {
  AgentStoreError,
  isAgentStoreError,
  startMaintenanceLoop,
  type AgentStore,
  type ControlReleasePort,
  type DispatchableMessage,
  type LeaseGuard,
  type MaintenanceLoop,
  type MaintenanceReport,
  type Run,
  type TerminalRunStatus,
} from "../store/index.js";
import { BridgeError } from "../bridge.js";
import { PlatformError } from "../platform/index.js";
import type { PlatformClaim, PlatformPort } from "../platform/index.js";
import type { Claim } from "../frames.js";
import {
  buildSkillsSystemPrompt,
  isAgentCoreError,
  normalizeProfile,
  parseSkillIdsJson,
  parseSkillVersionsJson,
  selectFrozenSkillVersions,
} from "../agentcore/index.js";
import {
  executeClaimedRun,
  type ExecuteClaimedRunOptions,
  type RunRuntimePolicy,
  type RunSessionFactory,
} from "../worker/run.js";
import type { RunEvents } from "../worker/event-scheduler.js";
import type { LoopProvider } from "../loop/contract/ports.js";
import { bridgeErrorFromPlatform, createControlReleasePort, createRuntimeBridge } from "./runtime-bridge.js";
import type { ToolRuntimeFactory } from "./tool-runtime.js";
import type {
  BuildSnapshot,
  BuiltSnapshot,
  ExecuteRun,
  ModelStepEnricher,
  RecoverySnapshotProvider,
} from "./types.js";

export interface NodeSchedulerOptions {
  store: AgentStore;
  platform: PlatformPort;
  workerId: string;
  /** Maximum concurrently executing runs on this replica (also reported as slots_free). */
  concurrency: number;
  workRoot: string;
  /** Required frozen-snapshot builder (B09/B10). Missing/broken -> fail closed, message stays queued. */
  buildSnapshot: BuildSnapshot;
  recoverySnapshot?: RecoverySnapshotProvider;
  modelStepEnricher?: ModelStepEnricher;
  toolRuntimeFactory?: ToolRuntimeFactory;
  /** Test/integration seam; default worker/run.ts executeClaimedRun (HostLoopSession). */
  executeRun?: ExecuteRun;
  createSession?: RunSessionFactory;
  /** Injected loop provider; run.ts default factory builds HostLoopSession. */
  loopProvider?: LoopProvider;
  pollIntervalMs?: number;
  claimRetryMs?: number;
  maintenanceIntervalMs?: number;
  leaseRenewMs?: number;
  approvalTtlMs?: number;
  approvalPollMs?: number;
  drainGraceMs?: number;
  /** Milliseconds clock for the bridge/store; default Date.now. */
  now?: () => number;
  log?: (line: string) => void;
  /**
   * Session-state wake hub shared with the management handler. Wakes are only
   * hints for Session SSE (`GET /agent/sessions/{sid}/events`); readers always
   * re-read the store and still converge on their fallback poll without it.
   */
  sessionEvents?: RunEvents;
}

interface ActiveRun {
  runId: string;
  claim: PlatformClaim;
  guard: LeaseGuard;
  stop: AbortController;
  promise: Promise<void>;
}

const MAX_LIMIT = 50;
const MAX_LOGGED_KEYS = 512;
const MAX_RUN_RUNTIME_POLICIES = 1024;

/**
 * Resolve the runtime-only policy for a run from the live platform profile and
 * the run's frozen `skillIdsJson`:
 *  - `systemPrompt`: frozen skill ids only, validated fail-closed; an empty
 *    list means NO skills and never re-expands the current defaults;
 *  - `maxToolCallsPerStep`: current policy ceiling, read even when the frozen
 *    skill list is empty so a recovered run never loses the limit.
 *  - `maxReadCallsPerRun`: current per-run skill.file.read budget ceiling
 *    (default 20), read even when the frozen skill list is empty;
 *  - `skillVersions`: the persisted send-time pins narrowed to the frozen skill
 *    list; the live profile's current `version_id` is never consulted. Missing
 *    pins stay missing (skill.file.read then fails closed deterministically),
 *    malformed persisted pins fail the resolution closed.
 *
 * Invariant: default skills are expanded and frozen into `skillIdsJson` at send
 * time (copied verbatim to `run.skillIdsJson`) by the send-time resolver. First
 * execute and recovery share this exact-list resolver; neither field is ever
 * written into the frozen snapshot.
 */
async function resolveFrozenRuntimePolicy(input: {
  platform: PlatformPort;
  ownerUserId: string;
  scope: { type: string; id: string };
  skillIdsJson: string;
  skillVersionsJson: string;
  getDelegation: () => Promise<string>;
  signal?: AbortSignal;
}): Promise<RunRuntimePolicy> {
  const frozenSkillIds = parseSkillIdsJson(input.skillIdsJson);
  const frozenSkillVersions = selectFrozenSkillVersions(frozenSkillIds, parseSkillVersionsJson(input.skillVersionsJson));
  const delegation = await input.getDelegation();
  const profile = await input.platform.profile({
    ownerUserId: input.ownerUserId,
    scope: { type: input.scope.type, id: input.scope.id },
    delegation,
    ...(input.signal ? { signal: input.signal } : {}),
  });
  const normalized = normalizeProfile(profile);
  const systemPrompt = buildSkillsSystemPrompt(profile, frozenSkillIds);
  return {
    ...(systemPrompt !== undefined ? { systemPrompt } : {}),
    ...(normalized.limits.maxToolCallsPerStep !== undefined
      ? { maxToolCallsPerStep: normalized.limits.maxToolCallsPerStep }
      : {}),
    maxReadCallsPerRun: normalized.limits.maxReadCallsPerRun,
    skillVersions: frozenSkillVersions,
  };
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function errorLabel(error: unknown): string {
  if (error instanceof PlatformError) return `platform:${error.code}${error.httpStatus > 0 ? `(http=${error.httpStatus})` : ""}`;
  if (error instanceof AgentStoreError) return `store:${error.code}`;
  if (error instanceof Error) {
    const code = (error as { code?: unknown }).code;
    if (typeof code === "string" && code !== "") return `${error.name}:${code}`;
    return error.name;
  }
  return "unknown";
}

export class NodeScheduler {
  readonly store: AgentStore;
  readonly platform: PlatformPort;
  readonly workerId: string;
  readonly concurrency: number;
  readonly workRoot: string;
  readonly releasePort: ControlReleasePort;
  readonly maintenance: MaintenanceLoop;

  private readonly buildSnapshot: BuildSnapshot;
  private readonly recoverySnapshot: RecoverySnapshotProvider | undefined;
  private readonly modelStepEnricher: ModelStepEnricher | undefined;
  private readonly toolRuntimeFactory: ToolRuntimeFactory | undefined;
  private readonly executeRun: ExecuteRun;
  private readonly createSession: RunSessionFactory | undefined;
  private readonly loopProvider: LoopProvider | undefined;
  private readonly approvalPollMs: number | undefined;
  private readonly pollIntervalMs: number;
  private readonly claimRetryMs: number;
  private readonly maintenanceIntervalMs: number;
  private readonly leaseRenewMs: number | undefined;
  private readonly approvalTtlMs: number;
  private readonly drainGraceMs: number;
  private readonly now: () => number;
  private readonly log: (line: string) => void;
  private readonly sessionEvents: RunEvents | undefined;
  private readonly active = new Map<string, ActiveRun>();
  private readonly submitted = new Map<string, string>();
  private readonly runRuntimePolicies = new Map<string, RunRuntimePolicy>();
  private readonly lastLogAt = new Map<string, number>();
  private readonly hardStop = new AbortController();
  private started = false;
  private stopping = false;
  private stoppingPromise: Promise<void> | undefined;
  private loopTimer: ReturnType<typeof setTimeout> | undefined;
  private inFlightTick: Promise<void> | undefined;

  constructor(options: NodeSchedulerOptions) {
    if (typeof options.buildSnapshot !== "function") {
      throw new Error("NodeScheduler requires a buildSnapshot implementation (fail closed)");
    }
    if (!options.workerId || options.workerId.trim() === "") throw new Error("NodeScheduler requires a workerId");
    if (!Number.isSafeInteger(options.concurrency) || options.concurrency < 1 || options.concurrency > 64) {
      throw new Error("NodeScheduler concurrency must be an integer in [1, 64]");
    }
    if (!options.workRoot || options.workRoot.trim() === "") throw new Error("NodeScheduler requires a workRoot");
    this.store = options.store;
    this.platform = options.platform;
    this.workerId = options.workerId;
    this.concurrency = options.concurrency;
    this.workRoot = options.workRoot;
    this.buildSnapshot = options.buildSnapshot;
    this.recoverySnapshot = options.recoverySnapshot;
    this.modelStepEnricher = options.modelStepEnricher;
    this.toolRuntimeFactory = options.toolRuntimeFactory;
    this.executeRun = options.executeRun ?? executeClaimedRun;
    this.createSession = options.createSession;
    this.loopProvider = options.loopProvider;
    this.approvalPollMs = options.approvalPollMs;
    this.pollIntervalMs = options.pollIntervalMs ?? 2000;
    this.claimRetryMs = options.claimRetryMs ?? 1000;
    this.maintenanceIntervalMs = options.maintenanceIntervalMs ?? 30_000;
    this.leaseRenewMs = options.leaseRenewMs;
    this.approvalTtlMs = options.approvalTtlMs ?? 1_800_000;
    this.drainGraceMs = options.drainGraceMs ?? 30_000;
    this.now = options.now ?? Date.now;
    this.log = options.log ?? (() => {});
    this.sessionEvents = options.sessionEvents;
    this.releasePort = createControlReleasePort(this.platform);
    // E2: the first sweep runs immediately (zero delay) at startup.
    this.maintenance = startMaintenanceLoop(this.store.maintenance, {
      intervalMs: this.maintenanceIntervalMs,
      releaseControl: this.releasePort,
      onReport: (report: MaintenanceReport) => {
        this.logMaintenance(report);
        // Approval expiry reverts the projected active-run status; session
        // cleanup removes rows. Both can change what open streams should show.
        if (report.expiredApprovals > 0 || report.cleanedSessions > 0) this.notifyAllSessions();
      },
      onError: (error: unknown) => this.log(`maintenance sweep failed: ${errorLabel(error)}`),
      now: () => new Date(this.now()),
    });
  }

  get activeCount(): number {
    return this.active.size;
  }

  get activeRunIds(): string[] {
    return [...this.active.keys()];
  }

  /** Wake one session's stream readers (hint only; errors never affect work). */
  private notifySessionChanged(sessionId: string): void {
    if (sessionId === "") return;
    try {
      this.sessionEvents?.wake(sessionId);
    } catch {
      // Notifications are hints; durable state is always read from the store.
    }
  }

  private notifyAllSessions(): void {
    try {
      this.sessionEvents?.wakeAll();
    } catch {
      // Notifications are hints; durable state is always read from the store.
    }
  }

  /** Start (or restart after a wake) the dispatch loop. Maintenance already ran its first sweep in the constructor. */
  start(): void {
    if (this.started || this.stopping) return;
    this.started = true;
    this.wake(0);
  }

  /** Wake the dispatch loop now (B07 calls this after a send/queue change or resume). */
  wake(delayMs = 0): void {
    if (this.stopping || !this.started) return;
    if (this.loopTimer !== undefined) {
      clearTimeout(this.loopTimer);
      this.loopTimer = undefined;
    }
    const delay = Number.isFinite(delayMs) && delayMs > 0 ? Math.floor(delayMs) : 0;
    this.loopTimer = setTimeout(() => {
      this.loopTimer = undefined;
      void this.loopOnce();
    }, delay);
    if (typeof this.loopTimer === "object" && this.loopTimer !== null && "unref" in this.loopTimer) this.loopTimer.unref();
  }

  /**
   * One bounded dispatch pass, serialized with the loop. Tests call this
   * directly with an injected clock/platform and a fake executeRun.
   */
  async tick(): Promise<void> {
    if (this.stopping) return;
    if (this.inFlightTick) {
      await this.inFlightTick;
      return;
    }
    const pass = this.runPass().then(() => undefined);
    this.inFlightTick = pass;
    try {
      await pass;
    } finally {
      if (this.inFlightTick === pass) this.inFlightTick = undefined;
    }
  }

  /** Wait for currently active run executions to settle. */
  async whenIdle(): Promise<void> {
    await Promise.allSettled([...this.active.values()].map((entry) => entry.promise));
    // A finishing run may have woken a new pass; wait for the in-flight pass too.
    if (this.inFlightTick) await this.inFlightTick.catch(() => undefined);
    await Promise.allSettled([...this.active.values()].map((entry) => entry.promise));
  }

  /**
   * Stop admitting new work, let active runs run for the drain grace, then
   * abort local work without a terminal write (the lease stays recoverable).
   */
  async stop(): Promise<void> {
    if (this.stoppingPromise) return this.stoppingPromise;
    this.stopping = true;
    if (this.loopTimer !== undefined) {
      clearTimeout(this.loopTimer);
      this.loopTimer = undefined;
    }
    this.maintenance.stop();
    this.stoppingPromise = (async () => {
      await this.maintenance.firstSweep.catch(() => undefined);
      if (this.inFlightTick) await this.inFlightTick.catch(() => undefined);
      // Runs launched by the in-flight pass are included after it settles.
      let activePromises = [...this.active.values()].map((entry) => entry.promise);
      if (activePromises.length > 0) {
        if (this.drainGraceMs <= 0) {
          this.abortLocalWork(new Error("drain grace is zero"));
        } else {
          let graceTimer: ReturnType<typeof setTimeout> | undefined;
          const graceElapsed = new Promise<void>((resolve) => {
            graceTimer = setTimeout(() => {
              this.abortLocalWork(new Error("drain grace elapsed"));
              resolve();
            }, this.drainGraceMs);
            if (typeof graceTimer === "object" && graceTimer !== null && "unref" in graceTimer) graceTimer.unref();
          });
          await Promise.race([Promise.allSettled(activePromises), graceElapsed]);
          if (graceTimer !== undefined) clearTimeout(graceTimer);
        }
        await Promise.allSettled(activePromises);
      }
      // A run that settled right at the boundary may have woken another pass
      // before `stopping` was observed; wait for any remaining active entries.
      while (this.active.size > 0) {
        activePromises = [...this.active.values()].map((entry) => entry.promise);
        await Promise.allSettled(activePromises);
      }
    })();
    return this.stoppingPromise;
  }

  private abortLocalWork(reason: Error): void {
    if (!this.hardStop.signal.aborted) this.hardStop.abort(reason);
  }

  // -- dispatch loop ---------------------------------------------------------

  private async loopOnce(): Promise<void> {
    if (this.stopping) return;
    let hint = 0;
    try {
      hint = await this.runPass();
    } catch (error) {
      this.log(`scheduler pass failed: ${errorLabel(error)}`);
    }
    if (this.stopping) return;
    const full = this.active.size >= this.concurrency;
    let delay = this.pollIntervalMs;
    if (!full && hint > 0) delay = Math.max(this.claimRetryMs, Math.min(this.pollIntervalMs, Math.max(50, hint)));
    this.wake(delay);
  }

  private async runPass(): Promise<number> {
    await this.dispatchMessages();
    if (this.stopping) return 0;
    await this.submitQueuedRuns();
    if (this.stopping) return 0;

    let hint = 0;
    let attempts = 0;
    const maxAttempts = this.concurrency * 2 + 2;
    while (!this.stopping && this.active.size < this.concurrency && attempts < maxAttempts) {
      attempts += 1;
      const slotsFree = Math.max(1, this.concurrency - this.active.size);
      let response;
      try {
        response = await this.platform.controlClaim({ workerId: this.workerId, slotsFree });
      } catch (error) {
        this.logLimited(`claim request failed: ${errorLabel(error)}`, `claim-error:${errorLabel(error)}`);
        break;
      }
      hint = Number.isSafeInteger(response.retry_after_ms) && response.retry_after_ms > 0 ? response.retry_after_ms : 0;
      if (!response.claim) break;
      const outcome = await this.handleClaim(response.claim);
      if (outcome === "skip") break;
      if (outcome === "launched") continue;
      // released / terminal claims: keep claiming while slots and attempts remain
    }
    return hint;
  }

  private async dispatchMessages(): Promise<void> {
    let dispatchable: DispatchableMessage[];
    try {
      dispatchable = await this.store.sessions.nextDispatchableMessages(MAX_LIMIT);
    } catch (error) {
      this.log(`dispatch scan failed: ${errorLabel(error)}`);
      return;
    }
    for (const item of dispatchable) {
      if (this.stopping) return;
      await this.startRunFromMessage(item, true);
    }
    let orphaned: DispatchableMessage[];
    try {
      orphaned = await this.store.sessions.nextClaimedMessagesWithoutRun(MAX_LIMIT);
    } catch (error) {
      this.log(`claimed-message recovery scan failed: ${errorLabel(error)}`);
      return;
    }
    for (const item of orphaned) {
      if (this.stopping) return;
      await this.startRunFromMessage(item, false);
    }
  }

  /**
   * Claim one queued message (or adopt one already claimed without a run) and
   * atomically bind a queued Run + frozen snapshot. The snapshot is built
   * before claiming so a missing/failed profile leaves the message queued.
   */
  private async startRunFromMessage(item: DispatchableMessage, mustClaim: boolean): Promise<void> {
    try {
      const delegation = await this.store.delegations.getValidSessionDelegation(item.ownerUserId, item.sessionId);
      if (!delegation || delegation.delegation === "") {
        this.logLimited("dispatch deferred: no valid session delegation", `no-delegation:${item.sessionId}`);
        return;
      }
      let message;
      let session;
      try {
        message = await this.store.sessions.getMessage(item.ownerUserId, item.messageId);
        session = await this.store.sessions.getSession(item.ownerUserId, item.sessionId);
      } catch (error) {
        this.logLimited(`dispatch skipped: session/message not readable (${errorLabel(error)})`, `dispatch-read:${item.messageId}`);
        return;
      }
      if (mustClaim && message.status !== "queued") return;
      if (!mustClaim && message.status !== "claimed") return;
      if (session.deletedAt !== null || session.archivedAt !== null) return;

      const runId = `run_${this.store.ctx.newId()}`;
      let built: BuiltSnapshot;
      try {
        built = await this.buildSnapshot({
          runId,
          ownerUserId: item.ownerUserId,
          sessionId: item.sessionId,
          messageId: item.messageId,
          session,
          message,
          delegation: delegation.delegation,
          store: this.store,
          platform: this.platform,
        });
      } catch (error) {
        if (isAgentCoreError(error) && error.code === "skill_not_allowed") {
          await this.failRejectedDispatchMessage(item, error);
          return;
        }
        this.logLimited(`snapshot build skipped message ${item.messageId}: ${errorLabel(error)}`, `snapshot:${item.messageId}`);
        return;
      }
      if (!isRecord(built) || typeof built.snapshotJson !== "string" || !isRecord(built.snapshot)) {
        this.logLimited(`snapshot build returned an invalid result for message ${item.messageId}`, `snapshot-shape:${item.messageId}`);
        return;
      }
      if (
        built.snapshot.run_id !== runId ||
        built.snapshot.session_id !== item.sessionId ||
        built.snapshot.owner_user_id !== item.ownerUserId
      ) {
        this.logLimited(`snapshot build returned a mismatched run/session for message ${item.messageId}`, `snapshot-mismatch:${item.messageId}`);
        return;
      }
      let parsedJson: unknown;
      try {
        parsedJson = JSON.parse(built.snapshotJson);
      } catch {
        this.logLimited(`snapshot build returned non-JSON snapshot for message ${item.messageId}`, `snapshot-json:${item.messageId}`);
        return;
      }
      if (
        !isRecord(parsedJson) ||
        parsedJson["run_id"] !== runId ||
        parsedJson["session_id"] !== item.sessionId ||
        parsedJson["owner_user_id"] !== item.ownerUserId
      ) {
        this.logLimited(`snapshot JSON does not belong to run/session/owner for message ${item.messageId}`, `snapshot-owner:${item.messageId}`);
        return;
      }
      const snapshotModel =
        isRecord(parsedJson["model"]) && typeof parsedJson["model"]["id"] === "string"
          ? (parsedJson["model"]["id"] as string)
          : "";
      let runtimePolicy: RunRuntimePolicy;
      try {
        runtimePolicy = await resolveFrozenRuntimePolicy({
          platform: this.platform,
          ownerUserId: item.ownerUserId,
          scope: { type: built.snapshot.scope.type, id: built.snapshot.scope.id },
          skillIdsJson: message.skillIdsJson,
          skillVersionsJson: message.skillVersionsJson,
          getDelegation: async () => delegation.delegation,
        });
      } catch (error) {
        if (isAgentCoreError(error) && error.code === "skill_not_allowed") {
          await this.failRejectedDispatchMessage(item, error);
          return;
        }
        this.logLimited(`runtime policy resolution skipped message ${item.messageId}: ${errorLabel(error)}`, `policy:${item.messageId}`);
        return;
      }

      if (mustClaim) {
        try {
          await this.store.sessions.claimQueuedMessage(item.ownerUserId, item.sessionId, item.messageId, item.queueRevision);
          // Queue revision + message revision changed (claimed).
          this.notifySessionChanged(item.sessionId);
        } catch (error) {
          if (isAgentStoreError(error)) {
            if (error.code === "owner_inactive") this.logLimited("dispatch skipped: owner is not active", `owner-inactive:${item.ownerUserId}`);
            else if (error.code !== "conflict" && error.code !== "queue_paused") {
              this.logLimited(`message claim skipped: store:${error.code}`, `claim-msg:${item.messageId}`);
            }
          } else {
            this.logLimited(`message claim failed: ${errorLabel(error)}`, `claim-msg:${item.messageId}`);
          }
          return;
        }
      }

      try {
        await this.store.runs.startRunForMessage({
          runId,
          ownerUserId: item.ownerUserId,
          sessionId: item.sessionId,
          messageId: item.messageId,
          snapshotJson: built.snapshotJson,
          ...(snapshotModel !== "" ? { model: snapshotModel } : {}),
        });
      } catch (error) {
        // The message stays claimed without a run; nextClaimedMessagesWithoutRun
        // picks it up durably on a later pass.
        this.logLimited(`run start skipped: ${errorLabel(error)}`, `start-run:${item.messageId}`);
        return;
      }
      this.setRunRuntimePolicy(runId, runtimePolicy);
      // The active run binding is now durable on the queue.
      this.notifySessionChanged(item.sessionId);
      this.wake(0);
    } catch (error) {
      this.logLimited(`dispatch failed: ${errorLabel(error)}`, `dispatch:${item.messageId}`);
    }
  }

  /** Submit the Go control Task for every queued run that has no Task binding yet (idempotent key). */
  private async submitQueuedRuns(): Promise<void> {
    let runs: Run[];
    try {
      runs = await this.store.runs.nextQueuedRunsWithoutControlTask(MAX_LIMIT);
    } catch (error) {
      this.log(`queued-run scan failed: ${errorLabel(error)}`);
      return;
    }
    for (const run of runs) {
      if (this.stopping) return;
      if (this.submitted.has(run.id)) continue;
      const delegation = await this.store.delegations.getValidSessionDelegation(run.ownerUserId, run.sessionId);
      if (!delegation || delegation.delegation === "") {
        this.logLimited("control submit deferred: no valid session delegation", `submit-delegation:${run.sessionId}`);
        continue;
      }
      try {
        const response = await this.platform.controlSubmit({
          ownerUserId: run.ownerUserId,
          runId: run.id,
          idempotencyKey: `agent.run:${run.id}`,
          scope: { type: run.scopeType, id: run.scopeId },
          delegation: delegation.delegation,
        });
        if (
          response.run_id !== run.id ||
          response.owner_user_id !== run.ownerUserId ||
          response.scope.type !== run.scopeType || response.scope.id !== run.scopeId ||
          typeof response.task_id !== "string" ||
          response.task_id.trim() === ""
        ) {
          this.logLimited(`control submit returned a mismatched response for run ${run.id}`, `submit-shape:${run.id}`);
          continue;
        }
        // Submitted Task id is only an in-memory hint: the Task binding is made
        // durable by registerControlClaim after control/claim; a lost response
        // or restart resubmits the same idempotency key and gets the same Task.
        if (this.submitted.size > 1024) this.submitted.clear();
        this.submitted.set(run.id, response.task_id);
      } catch (error) {
        if (error instanceof PlatformError && error.code === "owner_inactive") {
          this.logLimited(`control submit skipped for run ${run.id}: owner is not active`, `submit-owner:${run.ownerUserId}`);
        } else {
          this.logLimited(`control submit deferred for run ${run.id}: ${errorLabel(error)}`, `submit:${run.id}`);
        }
      }
    }
  }

  /** Handle one claimed control lease; registration always precedes execution. */
  private async handleClaim(claim: PlatformClaim): Promise<"launched" | "released" | "skip"> {
    if (this.stopping) return "skip";
    let run: Run | null;
    try {
      run = await this.store.runs.getRun(claim.owner_user_id, claim.run_id);
    } catch (error) {
      if (isAgentStoreError(error) && error.code === "not_found") {
        await this.releaseUnownedClaim(claim);
        return "released";
      }
      this.log(`claim skipped: run read failed (${errorLabel(error)})`);
      return "skip";
    }

    if (claim.scope.type !== run.scopeType || claim.scope.id !== run.scopeId) {
      this.logLimited(`claim scope does not match run ${run.id}`, `scope-mismatch:${run.id}`);
      await this.releaseUnownedClaim(claim);
      return "released";
    }
    if (isTerminalRunStatus(run.status)) {
      // A claim for an already-terminal run is only released; it never executes.
      await this.releaseTerminalClaim(claim, run);
      return "released";
    }
    if (this.active.has(run.id)) {
      this.logLimited(`claim skipped: run ${run.id} is already active on this replica`, `active:${run.id}`);
      return "skip";
    }
    if (run.control.taskId !== "" && run.control.taskId !== claim.task_id) {
      // A different Task than the one durably bound to this run: never execute.
      this.logLimited(`claim skipped: run ${run.id} is bound to another control task`, `task-mismatch:${run.id}`);
      return "skip";
    }
    if (run.control.taskId === "" && run.status !== "queued") {
      this.logLimited(`claim skipped: unbound run ${run.id} is not queued`, `unbound:${run.id}`);
      return "skip";
    }

    let registration;
    try {
      registration = await this.store.leases.registerControlClaim({
        ownerUserId: claim.owner_user_id,
        runId: claim.run_id,
        taskId: claim.task_id,
        leaseId: claim.lease_id,
        fence: claim.fence,
        workerId: this.workerId,
        expiresAt: claim.expires_at,
      });
    } catch (error) {
      if (isAgentStoreError(error)) {
        if (error.code === "terminal_conflict") {
          const fresh = await this.getRunOrNull(claim.owner_user_id, claim.run_id);
          if (fresh && isTerminalRunStatus(fresh.status)) {
            await this.releaseTerminalClaim(claim, fresh);
            return "released";
          }
          return "skip";
        }
        if (error.code === "lease_held") {
          // An old writer's local write permission is still unexpired: never
          // bypass; let the claimed lease expire and retry on a later claim.
          this.logLimited(`claim registration deferred: previous write permission is still active for run ${claim.run_id}`, `lease-held:${claim.run_id}`);
          return "skip";
        }
        if (error.code === "lease_lost") {
          this.logLimited(`claim registration deferred: lease expires within the skew window for run ${claim.run_id}`, `lease-skew:${claim.run_id}`);
          return "skip";
        }
        if (error.code === "owner_inactive") {
          this.logLimited(`claim skipped: owner is not active for run ${claim.run_id}`, `claim-owner:${claim.owner_user_id}`);
          return "skip";
        }
        this.log(`claim registration failed for run ${claim.run_id}: store:${error.code}`);
        return "skip";
      }
      this.log(`claim registration failed for run ${claim.run_id}: ${errorLabel(error)}`);
      return "skip";
    }

    const guard: LeaseGuard = {
      workerId: this.workerId,
      fence: claim.fence,
      epoch: registration.epoch,
      taskId: registration.taskId,
      leaseId: registration.leaseId,
    };

    let fresh: Run;
    try {
      fresh = await this.store.runs.getRun(claim.owner_user_id, claim.run_id);
    } catch (error) {
      this.log(`run start skipped: could not re-read run ${claim.run_id} (${errorLabel(error)})`);
      return "skip";
    }
    if (isTerminalRunStatus(fresh.status)) {
      await this.releaseTerminalClaim(claim, fresh);
      return "released";
    }
    if (fresh.status === "queued") {
      try {
        fresh = await this.store.runs.markRunRunning(guard, fresh.ownerUserId, fresh.id);
      } catch (error) {
        if (isAgentStoreError(error) && error.code === "owner_inactive") {
          this.logLimited(`run ${claim.run_id} not started: owner became inactive`, `mark-owner:${claim.owner_user_id}`);
          return "skip";
        }
        const latest = await this.getRunOrNull(claim.owner_user_id, claim.run_id);
        if (latest && isTerminalRunStatus(latest.status)) {
          await this.releaseTerminalClaim(claim, latest);
          return "released";
        }
        this.log(`run ${claim.run_id} not started: ${errorLabel(error)}`);
        return "skip";
      }
    }
    if (fresh.status !== "running") {
      this.logLimited(`run ${claim.run_id} not started: status is ${fresh.status}`, `run-status:${claim.run_id}`);
      return "skip";
    }
    // The run is durably running (or adopted already-running) before launch.
    this.notifySessionChanged(fresh.sessionId);
    this.launch(fresh, claim, guard, registration.writeExpiresAt);
    return "launched";
  }

  private async getRunOrNull(ownerUserId: string, runId: string): Promise<Run | null> {
    try {
      return await this.store.runs.getRun(ownerUserId, runId);
    } catch {
      return null;
    }
  }

  /** Launch one registered, running generation. Never called before registration. */
  private launch(run: Run, claim: PlatformClaim, guard: LeaseGuard, writeExpiresAt: string): void {
    const stop = new AbortController();
    const stopSignal = AbortSignal.any([this.hardStop.signal, stop.signal]);
    const cachedPolicy = this.runRuntimePolicies.get(run.id);
    const bridge = createRuntimeBridge({
      store: this.store,
      platform: this.platform,
      run,
      claim,
      guard,
      workerId: this.workerId,
      writeExpiresAt,
      now: this.now,
      approvalTtlMs: this.approvalTtlMs,
      ...(this.recoverySnapshot ? { snapshotProvider: this.recoverySnapshot } : {}),
      ...(this.modelStepEnricher ? { modelStepEnricher: this.modelStepEnricher } : {}),
      ...(this.toolRuntimeFactory ? { toolRuntimeFactory: this.toolRuntimeFactory } : {}),
      ...(cachedPolicy?.maxReadCallsPerRun !== undefined
        ? { maxReadCallsPerRun: cachedPolicy.maxReadCallsPerRun }
        : {}),
      ...(cachedPolicy?.skillVersions !== undefined ? { skillVersions: cachedPolicy.skillVersions } : {}),
      log: (line: string) => this.log(`run ${run.id} ${line}`),
      onStop: (reason: unknown) => {
        if (!stop.signal.aborted) stop.abort(reason);
      },
      // toolBatch/toolAdvance/terminal/cancel wake Session SSE readers.
      onSessionChanged: () => this.notifySessionChanged(run.sessionId),
    });
    const claimFrames: Claim = {
      run_id: run.id,
      lease_id: claim.lease_id,
      fence: claim.fence,
      lease_expires_at: writeExpiresAt,
    };
    const resolveRuntimePolicy: ExecuteClaimedRunOptions["resolveRuntimePolicy"] =
      cachedPolicy !== undefined
        ? undefined
        : async ({ snapshot, signal }) => {
            try {
              const resolved = await resolveFrozenRuntimePolicy({
                platform: this.platform,
                ownerUserId: run.ownerUserId,
                scope: { type: snapshot.scope.type, id: snapshot.scope.id },
                skillIdsJson: run.skillIdsJson,
                skillVersionsJson: run.skillVersionsJson,
                getDelegation: async () => {
                  const delegation = await this.store.delegations.getValidSessionDelegation(run.ownerUserId, run.sessionId);
                  if (!delegation || delegation.delegation === "") {
                    const error = new BridgeError("forbidden", "user delegation is missing or expired", false);
                    if (!stop.signal.aborted) stop.abort(error);
                    throw error;
                  }
                  return delegation.delegation;
                },
                ...(signal ? { signal } : {}),
              });
              this.setRunRuntimePolicy(run.id, resolved);
              return resolved;
            } catch (error) {
              if (error instanceof BridgeError) throw error;
              if (isAgentCoreError(error)) {
                throw new BridgeError(error.bridgeCode, error.message, error.retryable);
              }
              if (error instanceof PlatformError) {
                const mapped = bridgeErrorFromPlatform(error, "recovery profile");
                if (mapped.stop && !stop.signal.aborted) stop.abort(mapped.error);
                throw mapped.error;
              }
              throw error;
            }
          };
    const options: ExecuteClaimedRunOptions = {
      bridge,
      claim: claimFrames,
      workRoot: this.workRoot,
      stopSignal,
      now: this.now,
      ...(cachedPolicy?.systemPrompt !== undefined ? { systemPrompt: cachedPolicy.systemPrompt } : {}),
      ...(cachedPolicy?.maxToolCallsPerStep !== undefined
        ? { maxToolCallsPerStep: cachedPolicy.maxToolCallsPerStep }
        : {}),
      ...(cachedPolicy?.maxReadCallsPerRun !== undefined
        ? { maxReadCallsPerRun: cachedPolicy.maxReadCallsPerRun }
        : {}),
      ...(cachedPolicy?.skillVersions !== undefined ? { skillVersions: cachedPolicy.skillVersions } : {}),
      ...(resolveRuntimePolicy !== undefined ? { resolveRuntimePolicy } : {}),
      ...(this.leaseRenewMs !== undefined ? { renewEveryMs: this.leaseRenewMs } : {}),
      ...(this.createSession ? { createSession: this.createSession } : {}),
      ...(this.loopProvider ? { loopProvider: this.loopProvider } : {}),
      ...(this.approvalPollMs !== undefined ? { approvalPollMs: this.approvalPollMs } : {}),
      log: (event: string, detail?: Record<string, string | number | boolean | undefined>) => {
        const suffix =
          detail === undefined
            ? ""
            : Object.entries(detail)
                .filter(([, value]) => value !== undefined)
                .map(([key, value]) => `${key}=${String(value)}`)
                .join(" ");
        this.log(`run ${run.id} ${event}${suffix === "" ? "" : ` ${suffix}`}`);
      },
    };
    this.submitted.delete(run.id);
    const promise = Promise.resolve()
      .then(() => this.executeRun(options))
      .catch((error: unknown) => {
        if (!this.stopping) this.log(`run ${run.id} execution stopped: ${errorLabel(error)}`);
      })
      .finally(() => {
        this.active.delete(run.id);
        // Always re-resolve policy on a later claim/takeover: the ceiling must
        // reflect the current platform policy, not the value cached at launch.
        this.runRuntimePolicies.delete(run.id);
        // The execution promise has settled; wake readers once more so a
        // terminal/release write done by an injected runner is observed.
        this.notifySessionChanged(run.sessionId);
        if (!this.stopping) this.wake(0);
      });
    this.active.set(run.id, { runId: run.id, claim, guard, stop, promise });
  }

  /** Release a claim for a run that does not exist locally (never executes). */
  private async releaseUnownedClaim(claim: PlatformClaim): Promise<void> {
    try {
      await this.platform.controlRelease({
        workerId: this.workerId,
        runId: claim.run_id,
        scope: claim.scope,
        leaseId: claim.lease_id,
        fence: claim.fence,
        status: "failed",
        reason: "run_not_found",
      });
    } catch (error) {
      this.logLimited(`release of unowned claim for run ${claim.run_id} failed: ${errorLabel(error)}`, `release-unowned:${claim.run_id}`);
    }
  }

  /**
   * A claim for an already-terminal run: release it and record the outcome on
   * the run (B03 adopts a first observed claim on a terminal run as a pending
   * release trace so maintenance keeps retrying). Never executes.
   */
  private async releaseTerminalClaim(claim: PlatformClaim, run: Run): Promise<void> {
    this.runRuntimePolicies.delete(claim.run_id);
    const status: TerminalRunStatus = isTerminalRunStatus(run.status) ? run.status : "failed";
    const reason = run.control.releaseReason.trim() !== "" ? run.control.releaseReason : run.errorMessage.trim() !== "" ? run.errorMessage : status;
    let converged = false;
    let already = false;
    let errorCode = "";
    try {
      const response = await this.platform.controlRelease({
        workerId: this.workerId,
        runId: claim.run_id,
        scope: claim.scope,
        leaseId: claim.lease_id,
        fence: claim.fence,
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
        ownerUserId: claim.owner_user_id,
        runId: claim.run_id,
        taskId: claim.task_id,
        leaseId: claim.lease_id,
        workerId: this.workerId,
        fence: claim.fence,
        status,
        reason,
        converged,
        already,
        ...(errorCode !== "" ? { errorCode } : {}),
      });
    } catch (error) {
      this.logLimited(`terminal claim release for run ${claim.run_id} could not be recorded: ${errorLabel(error)}`, `release-record:${claim.run_id}`);
    }
    this.notifySessionChanged(run.sessionId);
  }

  private logMaintenance(report: MaintenanceReport): void {
    if (
      report.cleanedSessions === 0 &&
      report.pendingReleasesConverged === 0 &&
      report.pendingReleasesFailed === 0 &&
      report.pendingReleasesAbandoned === 0 &&
      report.expiredApprovals === 0 &&
      report.errors.length === 0
    ) {
      return;
    }
    this.log(
      `maintenance cleaned=${report.cleanedSessions} releases_converged=${report.pendingReleasesConverged} releases_failed=${report.pendingReleasesFailed} releases_abandoned=${report.pendingReleasesAbandoned} approvals_expired=${report.expiredApprovals} errors=${report.errors.length}`,
    );
  }

  private async failRejectedDispatchMessage(item: DispatchableMessage, error: unknown): Promise<void> {
    try {
      const failed = await this.store.sessions.failDispatchMessage(
        item.ownerUserId,
        item.sessionId,
        item.messageId,
        item.queueRevision,
      );
      if (!failed) {
        this.logLimited(
          `skipped failing rejected message ${item.messageId}: queue state changed concurrently`,
          `fail-msg-conflict:${item.messageId}`,
        );
      } else {
        // The rejected message failed and the queue revision advanced.
        this.notifySessionChanged(item.sessionId);
      }
    } catch (failErr) {
      this.logLimited(
        `failed to terminate rejected message ${item.messageId}: ${errorLabel(failErr)}`,
        `fail-msg:${item.messageId}`,
      );
    }
    this.logLimited(
      `snapshot build rejected message ${item.messageId} (skill_not_allowed): ${errorLabel(error)}`,
      `snapshot:${item.messageId}`,
    );
  }

  private setRunRuntimePolicy(runId: string, policy: RunRuntimePolicy): void {
    this.runRuntimePolicies.delete(runId);
    while (this.runRuntimePolicies.size >= MAX_RUN_RUNTIME_POLICIES) {
      const oldest = this.runRuntimePolicies.keys().next().value;
      if (oldest === undefined) break;
      this.runRuntimePolicies.delete(oldest);
    }
    this.runRuntimePolicies.set(runId, policy);
  }

  private logLimited(line: string, key: string, intervalMs = 30_000): void {
    const now = this.now();
    const previous = this.lastLogAt.get(key);
    if (previous !== undefined && now - previous < intervalMs) return;
    if (this.lastLogAt.size > MAX_LOGGED_KEYS) this.lastLogAt.clear();
    this.lastLogAt.set(key, now);
    this.log(line);
  }
}

export function createNodeScheduler(options: NodeSchedulerOptions): NodeScheduler {
  return new NodeScheduler(options);
}
