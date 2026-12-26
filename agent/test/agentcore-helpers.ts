// Shared test fixtures/fakes for the B09 agentcore unit tests. Pure in-memory
// fakes only: no database, no platform network, no VM3.

import type {
  PlatformContextProvider,
  PlatformProfileResponse,
  PlatformPort,
} from "../src/platform/index.js";
import type {
  AgentStore,
  Message,
  Receipt,
  Run,
  RunCheckpoint,
  RunEvent,
  Session,
} from "../src/store/index.js";
import type { Snapshot } from "../src/frames.js";

export const OWNER = "user_abc";
export const SESSION = "sess_abc";
export const MESSAGE = "msg_abc";
export const RUN = "run_abc";
export const DEFINITION = "platform.agent";

export function makeProfile(overrides: Partial<PlatformProfileResponse> = {}): PlatformProfileResponse {
  return {
    owner_active: true,
    scope_enabled: true,
    models: [
      { id: "agent-text", capability: "text", context_window: 131072 },
      { id: "agent-alt", capability: "text", context_window: 65536 },
    ],
    limits: {
      max_steps: 12,
      max_tokens_per_step: 4096,
      max_cost_microcredits: 50000,
      context_window: 131072,
    },
    tools: [
      {
        name: "critique.report.read",
        version: 1,
        description: "read a critique report",
        input_schema: { type: "object", properties: {} },
        output_schema: null,
        write: false,
        approval: "none",
        cost: { unit: "none", per_call: 0 },
        surfaces: ["agent"],
        scopes: ["asset"],
      },
      {
        name: "critique.review.start",
        version: 2,
        description: "start a critique review",
        input_schema: { type: "object", properties: {} },
        output_schema: { type: "object" },
        write: true,
        approval: "by_policy",
        cost: { unit: "none", per_call: 0 },
        surfaces: ["agent"],
        scopes: ["asset"],
      },
      {
        name: "drama.episode.read",
        version: 1,
        description: "read an episode",
        input_schema: { type: "object", properties: {} },
        output_schema: null,
        write: false,
        approval: "none",
        cost: { unit: "none", per_call: 0 },
        surfaces: ["agent"],
        scopes: ["drama"],
      },
    ],
    ...overrides,
  };
}

export function makePlatform(profile: PlatformProfileResponse = makeProfile()): {
  platform: PlatformPort;
  profileCalls: Array<{ ownerUserId: string; scope: { type: string; id: string }; delegation: string }>;
  setProfile(next: PlatformProfileResponse): void;
  setContextFetch(fn: PlatformPort["contextFetch"]): void;
} {
  const state = {
    profile,
    profileCalls: [] as Array<{ ownerUserId: string; scope: { type: string; id: string }; delegation: string }>,
    contextFetch: (async () => ({ providers: [] as PlatformContextProvider[] })) as PlatformPort["contextFetch"],
  };
  const platform = {
    async profile(input: { ownerUserId: string; scope: { type: string; id: string }; delegation: string }) {
      state.profileCalls.push({ ownerUserId: input.ownerUserId, scope: input.scope, delegation: input.delegation });
      return state.profile;
    },
    async contextFetch(input: Parameters<PlatformPort["contextFetch"]>[0]) {
      return state.contextFetch(input);
    },
  } as unknown as PlatformPort;
  return {
    platform,
    profileCalls: state.profileCalls,
    setProfile(next: PlatformProfileResponse) {
      state.profile = next;
    },
    setContextFetch(fn: PlatformPort["contextFetch"]) {
      state.contextFetch = fn;
    },
  };
}

export function makeSession(overrides: Partial<Session> = {}): Session {
  return {
    id: SESSION,
    ownerUserId: OWNER,
    scopeType: "asset",
    scopeId: "asset_abc",
    definitionId: DEFINITION,
    definitionVersion: 1,
    title: "test session",
    status: "active",
    createdAt: "2026-12-17T00:00:00.000000000Z",
    updatedAt: "2026-12-17T00:00:00.000000000Z",
    archivedAt: null,
    deletedAt: null,
    ...overrides,
  };
}

export function makeMessage(overrides: Partial<Message> = {}): Message {
  return {
    id: MESSAGE,
    sessionId: SESSION,
    ownerUserId: OWNER,
    text: "please review the selected asset",
    selectionsJson: "[]",
    modelId: "",
    reasoningLevel: "",
    skillIdsJson: "[]",
    skillVersionsJson: "{}",
    budgetMicrocredits: 0,
    status: "claimed",
    mode: "queue",
    revision: 1,
    promoted: false,
    createdAt: "2026-12-17T00:00:00.000000000Z",
    updatedAt: "2026-12-17T00:00:00.000000000Z",
    claimedAt: null,
    completedAt: null,
    withdrawnAt: null,
    ...overrides,
  };
}

export function makeRun(overrides: Partial<Run> = {}): Run {
  return {
    id: RUN,
    sessionId: SESSION,
    ownerUserId: OWNER,
    scopeType: "asset",
    scopeId: "asset_abc",
    messageId: MESSAGE,
    status: "running",
    model: "agent-text",
    skillIdsJson: "[]",
    skillVersionsJson: "{}",
    budgetMicrocredits: 0,
    definitionId: DEFINITION,
    definitionVersion: 1,
    latestSeq: 0,
    eventCount: 0,
    confirmedSeq: 0,
    cleanupPending: false,
    errorCode: "",
    errorMessage: "",
    errorRetryable: false,
    createdAt: "2026-12-17T00:00:00.000000000Z",
    updatedAt: "2026-12-17T00:00:00.000000000Z",
    startedAt: null,
    completedAt: null,
    control: {
      taskId: "",
      leaseId: "",
      workerId: "",
      fence: 0,
      epoch: 0,
      leaseExpiresAt: null,
      writeExpiresAt: null,
      state: "none",
      sealedAt: null,
      renewedAt: null,
      releaseState: "",
      releaseAttempt: 0,
      releaseError: "",
      releaseStatus: "",
      releaseReason: "",
      releaseLastAttemptAt: null,
      releaseNextAttemptAt: null,
      releaseAt: null,
      cancelRequested: false,
      cancelReason: "",
      cancelRequestedAt: null,
    },
    ...overrides,
  };
}

export interface FakeStoreSeed {
  priorRuns?: Run[];
  messages?: Record<string, Message>;
  events?: Record<string, RunEvent[]>;
  receipts?: Record<string, Receipt[]>;
  checkpoints?: Record<string, RunCheckpoint | null>;
}

export interface FakeStore {
  store: AgentStore;
  seed: FakeStoreSeed;
}

export function makeStore(seed: FakeStoreSeed = {}): FakeStore {
  const data: Required<FakeStoreSeed> = {
    priorRuns: seed.priorRuns ?? [],
    messages: { ...(seed.messages ?? {}) },
    events: { ...(seed.events ?? {}) },
    receipts: { ...(seed.receipts ?? {}) },
    checkpoints: { ...(seed.checkpoints ?? {}) },
  };
  const store = {
    runs: {
      async listSessionRunsForRecovery(_owner: string, sessionId: string, limit: number): Promise<Run[]> {
        return data.priorRuns.filter((run) => run.sessionId === sessionId).slice(0, limit);
      },
      async listRunEventsAfter(_owner: string, runId: string, afterSeq: number, limit = 100): Promise<RunEvent[]> {
        const rows = data.events[runId] ?? [];
        return rows.filter((event) => event.seq > afterSeq).sort((a, b) => a.seq - b.seq).slice(0, limit);
      },
      async getRunCheckpoint(_owner: string, runId: string): Promise<RunCheckpoint | null> {
        return data.checkpoints[runId] ?? null;
      },
    },
    sessions: {
      async getMessage(_owner: string, messageId: string): Promise<Message> {
        const message = data.messages[messageId];
        if (!message) throw new Error(`missing fixture message ${messageId}`);
        return message;
      },
    },
    receipts: {
      async listRunReceipts(_owner: string, runId: string): Promise<Receipt[]> {
        return data.receipts[runId] ?? [];
      },
    },
  } as unknown as AgentStore;
  return { store, seed: data };
}

export function workerEvent(
  seq: number,
  kind: "text_delta" | "tool_call" | "tool_result" | "status",
  extra: Record<string, unknown> = {},
  runId = RUN,
): RunEvent {
  const eventId = `ev_${kind}_${seq}`;
  const payload: Record<string, unknown> = { event_id: eventId, kind, ...extra };
  return {
    seq,
    runId,
    kind,
    payloadJson: JSON.stringify(payload),
    eventId,
    createdAt: "2026-12-17T00:00:00.000000000Z",
  };
}

export function rawEvent(
  seq: number,
  kind: string,
  payload: Record<string, unknown>,
  runId = RUN,
): RunEvent {
  return {
    seq,
    runId,
    kind,
    payloadJson: JSON.stringify(payload),
    eventId: null,
    createdAt: "2026-12-17T00:00:00.000000000Z",
  };
}

export function receiptFixture(input: {
  operationKey: string;
  callId: string;
  toolName?: string;
  status?: "intent" | "succeeded" | "failed";
  result?: Record<string, unknown> | null;
  runId?: string;
  owner?: string;
}): Receipt {
  return {
    operationKey: input.operationKey,
    ownerUserId: input.owner ?? OWNER,
    runId: input.runId ?? RUN,
    callId: input.callId,
    toolName: input.toolName ?? "critique.report.read",
    toolVersion: 1,
    requestDigest: "digest",
    status: input.status ?? "succeeded",
    intentJson: "{}",
    resultJson: input.result === null || input.result === undefined ? "" : JSON.stringify(input.result),
    createdAt: "2026-12-17T00:00:00.000000000Z",
    updatedAt: "2026-12-17T00:00:00.000000000Z",
  };
}

export function makeSnapshot(overrides: Partial<Snapshot> = {}): Snapshot {
  return {
    run_id: RUN,
    session_id: SESSION,
    definition_id: DEFINITION,
    definition_version: 1,
    scope: { type: "asset", id: "asset_abc" },
    owner_user_id: OWNER,
    status: "running",
    model: { id: "agent-text", context_window: 131072, max_output_tokens: 4096 },
    input: { text: "please review the selected asset" },
    history: [],
    tools: [],
    budget: { max_steps: 12, max_cost_microcredits: 50000 },
    cancel_requested: false,
    ...overrides,
  };
}
