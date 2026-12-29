/**
 * Shared fakes/builders for B08 scheduler/runtime tests (SQLite + in-memory
 * platform). Not a test file itself.
 */
import type { Snapshot, ToolSpec } from "../src/frames.js";
import {
  PlatformError,
  type PlatformClaim,
  type PlatformClaimResponse,
  type PlatformContextFetchInput,
  type PlatformContextResponse,
  type PlatformControlClaimInput,
  type PlatformControlReleaseInput,
  type PlatformControlRenewInput,
  type PlatformControlSubmitInput,
  type PlatformModelStepInput,
  type PlatformModelStepResponse,
  type PlatformOwnerCheckInput,
  type PlatformPort,
  type PlatformProfileInput,
  type PlatformProfileResponse,
  type PlatformReleaseResponse,
  type PlatformSubmitResponse,
  type PlatformToolsInvokeInput,
  type PlatformToolsResultInput,
  type PlatformToolsResultResponse,
  type PlatformToolResult,
} from "../src/platform/index.js";
import type { BuildSnapshot } from "../src/scheduler/index.js";
import { createTestEnv, unique, type TestEnv } from "./store-helpers.js";

export { createTestEnv, unique, type TestEnv };

export interface FakePlatformCalls {
  ownerCheck: PlatformOwnerCheckInput[];
  profile: PlatformProfileInput[];
  controlSubmit: PlatformControlSubmitInput[];
  controlClaim: PlatformControlClaimInput[];
  controlRenew: PlatformControlRenewInput[];
  controlRelease: PlatformControlReleaseInput[];
  modelStep: PlatformModelStepInput[];
  toolsInvoke: PlatformToolsInvokeInput[];
  toolsResult: PlatformToolsResultInput[];
  contextFetch: PlatformContextFetchInput[];
}

export interface FakePlatform {
  platform: PlatformPort;
  calls: FakePlatformCalls;
}

export const DEFAULT_PROFILE: PlatformProfileResponse = {
  owner_active: true,
  scope_enabled: true,
  models: [{ id: "agent-text", capability: "text", context_window: 131072 }],
  limits: { max_steps: 12, max_tokens_per_step: 4096, max_cost_microcredits: 50000, context_window: 131072 },
  tools: [],
};

function emptyCalls(): FakePlatformCalls {
  return {
    ownerCheck: [],
    profile: [],
    controlSubmit: [],
    controlClaim: [],
    controlRenew: [],
    controlRelease: [],
    modelStep: [],
    toolsInvoke: [],
    toolsResult: [],
    contextFetch: [],
  };
}

/**
 * In-memory PlatformPort that records every call. Unspecified methods use
 * predictable defaults; tests override what they exercise.
 */
export function createFakePlatform(overrides: Partial<PlatformPort> = {}): FakePlatform {
  const calls = emptyCalls();
  const platform: PlatformPort = {
    async ownerCheck(input) {
      calls.ownerCheck.push(input);
      if (overrides.ownerCheck) return overrides.ownerCheck(input);
      return { active: true, status: "active" };
    },
    async profile(input) {
      calls.profile.push(input);
      if (overrides.profile) return overrides.profile(input);
      return DEFAULT_PROFILE;
    },
    async controlSubmit(input) {
      calls.controlSubmit.push(input);
      if (overrides.controlSubmit) return overrides.controlSubmit(input);
      return { task_id: `task-${input.runId}`, run_id: input.runId, owner_user_id: input.ownerUserId, scope: input.scope };
    },
    async controlClaim(input) {
      calls.controlClaim.push(input);
      if (overrides.controlClaim) return overrides.controlClaim(input);
      return { claim: null, retry_after_ms: 0 };
    },
    async controlRenew(input) {
      calls.controlRenew.push(input);
      if (overrides.controlRenew) return overrides.controlRenew(input);
      throw new PlatformError("unavailable", "controlRenew is not configured in this fake", { retryable: false });
    },
    async controlRelease(input) {
      calls.controlRelease.push(input);
      if (overrides.controlRelease) return overrides.controlRelease(input);
      return { converged: true, already: false };
    },
    async modelStep(input) {
      calls.modelStep.push(input);
      if (overrides.modelStep) return overrides.modelStep(input);
      throw new PlatformError("unavailable", "modelStep is not configured in this fake", { retryable: false });
    },
    async toolsInvoke(input) {
      calls.toolsInvoke.push(input);
      if (overrides.toolsInvoke) return overrides.toolsInvoke(input);
      throw new PlatformError("unavailable", "toolsInvoke is not configured in this fake", { retryable: false });
    },
    async toolsResult(input) {
      calls.toolsResult.push(input);
      if (overrides.toolsResult) return overrides.toolsResult(input);
      throw new PlatformError("unavailable", "toolsResult is not configured in this fake", { retryable: false });
    },
    async contextFetch(input) {
      calls.contextFetch.push(input);
      if (overrides.contextFetch) return overrides.contextFetch(input);
      return { providers: [] };
    },
  };
  return { platform, calls };
}

export function claimFor(input: {
  runId: string;
  ownerUserId?: string;
  taskId?: string;
  leaseId?: string;
  fence?: number;
  expiresAt?: string;
  cancelRequested?: boolean;
  scope?: { type: string; id: string };
}): PlatformClaim {
  const taskId = input.taskId ?? `task-${input.runId}`;
  return {
    task_id: taskId,
    lease_id: input.leaseId ?? taskId,
    fence: input.fence ?? 1,
    run_id: input.runId,
    owner_user_id: input.ownerUserId ?? "alice",
    scope: input.scope ?? { type: "asset", id: "asset-1" },
    expires_at: input.expiresAt ?? new Date(Date.now() + 120_000).toISOString(),
    cancel_requested: input.cancelRequested ?? false,
  };
}

export const TEXT_TOOL: ToolSpec = {
  name: "critique.report.read",
  version: 1,
  description: "Read a report",
  input_schema: { type: "object", properties: {} },
  output_schema: null,
  write: false,
  approval: "none",
};

/** Minimal executable snapshot (owner_user_id/session/run/recovery included). */
export function makeSnapshot(
  runId: string,
  sessionId: string,
  ownerUserId: string,
  inputText: string,
  overrides: Partial<Snapshot> = {},
): Snapshot {
  return {
    run_id: runId,
    session_id: sessionId,
    definition_id: "platform.agent",
    definition_version: 1,
    scope: { type: "asset", id: "asset-1" },
    owner_user_id: ownerUserId,
    status: "running",
    model: { id: "agent-text", context_window: 131072, max_output_tokens: 4096 },
    input: { text: inputText },
    history: [],
    tools: [],
    budget: { max_steps: 12, max_cost_microcredits: 50000 },
    cancel_requested: false,
    recovery: {
      format: "agent-recovery/v1",
      entries: [],
      leaf_id: null,
      injected_message_ids: [],
      confirmed_seq: 0,
    },
    ...overrides,
  };
}

export interface SnapshotBuilderProbe {
  buildSnapshot: BuildSnapshot;
  requests: Array<{ runId: string; sessionId: string; messageId: string; delegation: string }>;
}

export function createSnapshotBuilder(overrides: Partial<Snapshot> = {}): SnapshotBuilderProbe {
  const requests: SnapshotBuilderProbe["requests"] = [];
  const buildSnapshot: BuildSnapshot = async (input) => {
    requests.push({
      runId: input.runId,
      sessionId: input.sessionId,
      messageId: input.messageId,
      delegation: input.delegation,
    });
    const snapshot = makeSnapshot(input.runId, input.sessionId, input.ownerUserId, input.message.text, overrides);
    return { snapshot, snapshotJson: JSON.stringify(snapshot) };
  };
  return { buildSnapshot, requests };
}

/** First send with a stored per-session delegation (B07 stores it on gateway traffic). */
export async function seedQueuedMessage(
  env: TestEnv,
  ownerUserId = "alice",
  text = "hello agent",
  options: {
    delegation?: string | null;
    delegationTtlMs?: number;
    skillIdsJson?: string;
    skillVersionsJson?: string;
  } = {},
): Promise<{ sessionId: string; messageId: string; revision: number }> {
  const send = await env.store.sessions.sendFirst({
    ownerUserId,
    idempotencyKey: unique("send-key"),
    fingerprint: unique("fingerprint"),
    text,
    scopeType: "asset",
    scopeId: "asset-1",
    definitionId: "platform.agent",
    definitionVersion: 1,
    ...(options.skillIdsJson !== undefined ? { skillIdsJson: options.skillIdsJson } : {}),
    ...(options.skillVersionsJson !== undefined ? { skillVersionsJson: options.skillVersionsJson } : {}),
  });
  if (options.delegation !== null) {
    await env.store.delegations.saveSessionDelegation({
      sessionId: send.sessionId,
      ownerUserId,
      delegation: options.delegation ?? unique("delegation"),
      expiresAt: new Date(env.clock.value.getTime() + (options.delegationTtlMs ?? 86_400_000)),
    });
  }
  return { sessionId: send.sessionId, messageId: send.messageId, revision: send.revision };
}

export async function listRuns(env: TestEnv, ownerUserId = "alice", sessionId?: string) {
  if (sessionId) return env.store.runs.listSessionRuns(ownerUserId, sessionId, 50);
  // All sessions for the owner: list via store sessions page then runs.
  const page = await env.store.sessions.listSessionsPage(ownerUserId, { limit: 100 });
  const runs = [];
  for (const session of page.sessions) {
    runs.push(...(await env.store.runs.listSessionRuns(ownerUserId, session.id, 50)));
  }
  return runs;
}

export const unusedClaimResponse: PlatformClaimResponse = { claim: null, retry_after_ms: 0 };
export const convergedRelease: PlatformReleaseResponse = { converged: true, already: false };
export const submitOk = (runId: string, ownerUserId = "alice", scope = { type: "asset", id: "asset-1" }): PlatformSubmitResponse => ({
  task_id: `task-${runId}`,
  run_id: runId,
  owner_user_id: ownerUserId,
  scope,
});

export const modelStepOk = (stepId: string, text = "hi"): PlatformModelStepResponse => ({
  step_id: stepId,
  status: "completed",
  message: { text, tool_calls: [] },
  usage: { input_tokens: 10, output_tokens: 4, cached_tokens: 0, cache_write_tokens: 0 },
  stop_reason: "stop",
  cost_microcredits: 17,
});

export const toolOk = (text = "ok"): PlatformToolResult => ({
  status: "ok",
  content: [{ kind: "text", text }],
  cost: [{ unit: "none", amount: 0, ledger: "" }],
});

export function foundToolResult(result: PlatformToolResult, status: "succeeded" | "failed" = "succeeded"): PlatformToolsResultResponse {
  return { found: true, status, result };
}

export const emptyContext: PlatformContextResponse = { providers: [] };
