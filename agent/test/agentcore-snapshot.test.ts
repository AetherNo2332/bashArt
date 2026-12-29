import { test } from "node:test";
import assert from "node:assert/strict";
import {
  AgentCoreError,
  DEFAULT_AGENT_SYSTEM_PROMPT,
  DEFAULT_STATIC_PROFILE,
  buildInitialSnapshot,
  createSnapshotBuilder,
  resolveSendDefaults,
  resolveSendWireDefaults,
  type AgentCoreErrorCode,
} from "../src/agentcore/index.js";
import { PROTOCOL, validateFrame, validateRawFrame } from "../src/protocol.js";
import type { SnapshotBuildRequest } from "../src/scheduler/types.js";
import {
  MESSAGE,
  OWNER,
  RUN,
  SESSION,
  makeMessage,
  makePlatform,
  makeProfile,
  makeSession,
  makeStore,
} from "./agentcore-helpers.js";

function expectCode(fn: () => unknown, code: AgentCoreErrorCode): void {
  assert.throws(fn, (error: unknown) => error instanceof AgentCoreError && error.code === code);
}

async function expectCodeAsync(fn: () => Promise<unknown>, code: AgentCoreErrorCode): Promise<void> {
  await assert.rejects(fn, (error: unknown) => error instanceof AgentCoreError && error.code === code);
}

function buildInput(
  platform: SnapshotBuildRequest["platform"],
  overrides: { message?: Partial<ReturnType<typeof makeMessage>>; session?: Partial<ReturnType<typeof makeSession>> } = {},
): SnapshotBuildRequest {
  return {
    runId: RUN,
    ownerUserId: OWNER,
    sessionId: SESSION,
    messageId: MESSAGE,
    session: makeSession(overrides.session),
    message: makeMessage(overrides.message),
    delegation: "delegation.token",
    store: makeStore().store,
    platform,
  };
}

test("snapshot: valid frozen snapshot with canonical keys, defaults and no extra profile fields", async () => {
  const fake = makePlatform(makeProfile());
  const built = await buildInitialSnapshot(buildInput(fake.platform));

  assert.deepEqual(Object.keys(built.snapshot), [
    "run_id",
    "session_id",
    "definition_id",
    "definition_version",
    "scope",
    "owner_user_id",
    "status",
    "model",
    "input",
    "history",
    "tools",
    "budget",
    "cancel_requested",
    "recovery",
  ]);
  assert.equal(built.snapshot.definition_id, "platform.agent");
  assert.equal(built.snapshot.definition_version, 1);
  assert.deepEqual(built.snapshot.model, { id: "agent-text", context_window: 131072, max_output_tokens: 4096 });
  assert.deepEqual(built.snapshot.budget, { max_steps: 12, max_cost_microcredits: 50000 });
  assert.equal(built.snapshot.status, "running");
  assert.equal(built.snapshot.cancel_requested, false);
  assert.deepEqual(built.snapshot.history, []);
  // Asset scope: critique tools only; profile order is normalized to name order.
  assert.deepEqual(
    built.snapshot.tools.map((tool) => tool.name),
    ["critique.report.read", "critique.review.start"],
  );
  // Preserve provider instructions, without exposing catalog-only metadata.
  assert.deepEqual(Object.keys(built.snapshot.tools[0]!), ["name", "version", "description", "input_schema", "write", "approval"]);
  assert.deepEqual(Object.keys(built.snapshot.tools[1]!), [
    "name",
    "version",
    "description",
    "input_schema",
    "output_schema",
    "write",
    "approval",
  ]);
  assert.equal(built.snapshot.tools[0]!.description, "read a critique report");

  const recovery = built.snapshot.recovery!;
  assert.deepEqual(Object.keys(recovery), [
    "format",
    "entries",
    "leaf_id",
    "injected_message_ids",
    "confirmed_seq",
  ]);
  assert.equal(recovery.format, "agent-recovery/v1");
  assert.equal(recovery.leaf_id, "e_1");
  assert.deepEqual(recovery.injected_message_ids, []);
  assert.equal(recovery.confirmed_seq, 0);
  assert.equal("checkpoint" in recovery, false);
  assert.deepEqual(recovery.entries, [
    {
      id: "e_1",
      parent_id: null,
      run_id: RUN,
      role: "user",
      message_id: MESSAGE,
      content: [{ type: "text", text: "please review the selected asset" }],
    },
  ]);

  assert.deepEqual(JSON.parse(built.snapshotJson), built.snapshot);
  const frameValidation = validateFrame({ type: "snapshot.result", protocol: PROTOCOL, snapshot: built.snapshot });
  assert.deepEqual(frameValidation, { valid: true });
  const rawValidation = validateRawFrame(JSON.stringify({ type: "snapshot.result", protocol: PROTOCOL, snapshot: built.snapshot }));
  assert.deepEqual(rawValidation, { valid: true });
  // No omitted optional keys leaked as null/undefined in the exact JSON.
  assert.equal(built.snapshotJson.includes("checkpoint"), false);
  assert.equal(built.snapshotJson.includes("selections"), false);
  assert.equal(built.snapshotJson.includes("read a critique report"), true);
});

test("snapshot: profile is called with the trusted owner/scope and session delegation", async () => {
  const fake = makePlatform();
  await buildInitialSnapshot(buildInput(fake.platform));
  assert.deepEqual(fake.profileCalls, [
    { ownerUserId: OWNER, scope: { type: "asset", id: "asset_abc" }, delegation: "delegation.token" },
  ]);
});

test("snapshot: requested allowed model and a lowered budget are frozen", async () => {
  const fake = makePlatform();
  const built = await buildInitialSnapshot(
    buildInput(fake.platform, { message: { modelId: "agent-alt", budgetMicrocredits: 1234 } }),
  );
  assert.deepEqual(built.snapshot.model, { id: "agent-alt", context_window: 65536, max_output_tokens: 4096 });
  assert.equal(built.snapshot.budget.max_cost_microcredits, 1234);
  assert.equal(validateFrame({ type: "snapshot.result", protocol: PROTOCOL, snapshot: built.snapshot }).valid, true);
});

test("snapshot: optional per-model context/output ceilings narrow effective model values; policy caps always win", async () => {
  const baseLimits = makeProfile().limits;
  const scenarios: Array<{
    label: string;
    model: { id: string; capability: string; context_window?: number; max_output_tokens?: number };
    limits: typeof baseLimits;
    contextWindow: number;
    maxOutputTokens: number;
  }> = [
    {
      label: "both model fields omitted fall back to policy",
      model: { id: "agent-text", capability: "text" },
      limits: baseLimits,
      contextWindow: 131072,
      maxOutputTokens: 4096,
    },
    {
      label: "smaller per-model context and output ceilings are used",
      model: { id: "agent-text", capability: "text", context_window: 64000, max_output_tokens: 128 },
      limits: baseLimits,
      contextWindow: 64000,
      maxOutputTokens: 128,
    },
    {
      label: "model output ceiling above policy token limit is capped",
      model: { id: "agent-text", capability: "text", context_window: 64000, max_output_tokens: 8192 },
      limits: baseLimits,
      contextWindow: 64000,
      maxOutputTokens: 4096,
    },
    {
      label: "model ceilings above policy are capped by policy",
      model: { id: "agent-text", capability: "text", context_window: 200000, max_output_tokens: 8192 },
      limits: baseLimits,
      contextWindow: 131072,
      maxOutputTokens: 4096,
    },
    {
      label: "model output ceiling is capped by effective context window",
      model: { id: "agent-text", capability: "text", context_window: 2048, max_output_tokens: 3000 },
      limits: baseLimits,
      contextWindow: 2048,
      maxOutputTokens: 2048,
    },
    {
      label: "per-model context only falls back on output policy",
      model: { id: "agent-text", capability: "text", context_window: 8192 },
      limits: baseLimits,
      contextWindow: 8192,
      maxOutputTokens: 4096,
    },
    {
      label: "per-model output only falls back on context policy",
      model: { id: "agent-text", capability: "text", max_output_tokens: 1024 },
      limits: baseLimits,
      contextWindow: 131072,
      maxOutputTokens: 1024,
    },
    {
      label: "tight policy ceiling caps larger model fields",
      model: { id: "agent-text", capability: "text", context_window: 16000, max_output_tokens: 2000 },
      limits: { ...baseLimits, context_window: 8000, max_tokens_per_step: 1000 },
      contextWindow: 8000,
      maxOutputTokens: 1000,
    },
    {
      label: "tight policy token ceiling keeps smaller model output",
      model: { id: "agent-text", capability: "text", context_window: 5000, max_output_tokens: 600 },
      limits: { ...baseLimits, context_window: 8000, max_tokens_per_step: 1000 },
      contextWindow: 5000,
      maxOutputTokens: 600,
    },
    {
      label: "effective model output never exceeds effective context window",
      model: { id: "agent-text", capability: "text", context_window: 500, max_output_tokens: 600 },
      limits: { ...baseLimits, context_window: 8000, max_tokens_per_step: 1000 },
      contextWindow: 500,
      maxOutputTokens: 500,
    },
  ];
  for (const scenario of scenarios) {
    const fake = makePlatform(makeProfile({ models: [scenario.model], limits: scenario.limits }));
    const built = await buildInitialSnapshot(buildInput(fake.platform));
    assert.deepEqual(
      built.snapshot.model,
      { id: "agent-text", context_window: scenario.contextWindow, max_output_tokens: scenario.maxOutputTokens },
      scenario.label,
    );
    assert.equal(validateFrame({ type: "snapshot.result", protocol: PROTOCOL, snapshot: built.snapshot }).valid, true);
    assert.equal(Object.keys(built.snapshot.model).length, 3, `${scenario.label}: snake_case effective model only`);
  }
});

test("snapshot: unknown model and budget above the profile ceiling fail closed", async () => {
  const fake = makePlatform();
  await expectCodeAsync(() => buildInitialSnapshot(buildInput(fake.platform, { message: { modelId: "not-allowed" } })), "model_not_allowed");
  await expectCodeAsync(
    () => buildInitialSnapshot(buildInput(fake.platform, { message: { budgetMicrocredits: 50001 } })),
    "budget_exceeded",
  );
  await expectCodeAsync(
    () => buildInitialSnapshot(buildInput(fake.platform, { message: { budgetMicrocredits: -1 } })),
    "invalid_message",
  );
});

test("snapshot: owner_active/scope_enabled false are typed failures", async () => {
  const inactive = makePlatform(makeProfile({ owner_active: false, scope_enabled: false }));
  await expectCodeAsync(() => buildInitialSnapshot(buildInput(inactive.platform)), "owner_inactive");
  const disabled = makePlatform(makeProfile({ scope_enabled: false }));
  await expectCodeAsync(() => buildInitialSnapshot(buildInput(disabled.platform)), "scope_not_enabled");
});

test("snapshot: invalid profiles fail closed (limits, models, tools, approval policy)", async () => {
  const cases: Array<[string, Partial<ReturnType<typeof makeProfile>>]> = [
    ["zero max steps", { limits: { max_steps: 0, max_tokens_per_step: 4096, max_cost_microcredits: 50000, context_window: 131072 } }],
    ["negative cost", { limits: { max_steps: 12, max_tokens_per_step: 4096, max_cost_microcredits: -1, context_window: 131072 } }],
    ["no models", { models: [] }],
    ["non-text model", { models: [{ id: "img", capability: "image", context_window: 1000 }] }],
    ["zero model context window", { models: [{ id: "agent-text", capability: "text", context_window: 0 }] }],
    ["fractional model context window", { models: [{ id: "agent-text", capability: "text", context_window: 12.5 }] }],
    ["string model context window", { models: [{ id: "agent-text", capability: "text", context_window: "131072" as unknown as number }] }],
    ["zero model max output tokens", { models: [{ id: "agent-text", capability: "text", max_output_tokens: 0 }] }],
    ["negative model max output tokens", { models: [{ id: "agent-text", capability: "text", max_output_tokens: -1 }] }],
    ["string model max output tokens", { models: [{ id: "agent-text", capability: "text", max_output_tokens: "128" as unknown as number }] }],
    [
      "duplicate model",
      {
        models: [
          { id: "agent-text", capability: "text", context_window: 1000 },
          { id: "agent-text", capability: "text", context_window: 1000 },
        ],
      },
    ],
    [
      "write tool without approval",
      {
        tools: [
          {
            name: "critique.write",
            version: 1,
            description: "",
            input_schema: { type: "object" },
            output_schema: null,
            write: true,
            approval: "none",
            cost: {},
            surfaces: ["agent"],
            scopes: ["asset"],
          },
        ],
      },
    ],
    [
      "unknown approval",
      {
        tools: [
          {
            name: "critique.write",
            version: 1,
            description: "",
            input_schema: { type: "object" },
            output_schema: null,
            write: false,
            approval: "sometimes",
            cost: {},
            surfaces: ["agent"],
            scopes: ["asset"],
          },
        ],
      },
    ],
    [
      "missing input schema",
      {
        tools: [
          {
            name: "critique.write",
            version: 1,
            description: "",
            input_schema: null,
            output_schema: null,
            write: false,
            approval: "none",
            cost: {},
            surfaces: ["agent"],
            scopes: ["asset"],
          },
        ],
      },
    ],
    [
      "duplicate tool",
      {
        tools: [
          {
            name: "critique.report.read",
            version: 1,
            description: "",
            input_schema: {},
            output_schema: null,
            write: false,
            approval: "none",
            cost: {},
            surfaces: [],
            scopes: [],
          },
          {
            name: "critique.report.read",
            version: 2,
            description: "",
            input_schema: {},
            output_schema: null,
            write: false,
            approval: "none",
            cost: {},
            surfaces: [],
            scopes: [],
          },
        ],
      },
    ],
  ];
  for (const [label, override] of cases) {
    const fake = makePlatform(makeProfile(override));
    await assert.rejects(
      () => buildInitialSnapshot(buildInput(fake.platform)),
      (error: unknown) => error instanceof AgentCoreError && error.code === "invalid_profile",
      label,
    );
  }
});

test("snapshot: skills are admitted only by the static profile; selections and empty text validated", async () => {
  const fake = makePlatform();
  await expectCodeAsync(
    () => buildInitialSnapshot(buildInput(fake.platform, { message: { skillIdsJson: '["critique"]' } })),
    "skill_not_allowed",
  );
  // Explicit static profile admitting the skill passes; snapshot has no skills field.
  const built = await buildInitialSnapshot(
    buildInput(fake.platform, { message: { skillIdsJson: '["critique"]' } }),
    { staticProfile: { skills: ["critique", "drama"] } },
  );
  assert.equal("skills" in (built.snapshot as unknown as Record<string, unknown>), false);
  // Frozen empty list is accepted and stays empty (never expands admitted skills).
  const full = await buildInitialSnapshot(buildInput(fake.platform), { staticProfile: { skills: ["critique"] } });
  assert.equal(validateFrame({ type: "snapshot.result", protocol: PROTOCOL, snapshot: full.snapshot }).valid, true);
  assert.equal("systemPrompt" in full, false);

  const withSelections = await buildInitialSnapshot(
    buildInput(fake.platform, {
      message: { selectionsJson: '[{"id":"sel_1","kind":"node","ref":"node_1"}]' },
    }),
  );
  assert.deepEqual(withSelections.snapshot.input, {
    text: "please review the selected asset",
    selections: [{ id: "sel_1", kind: "node", ref: "node_1" }],
  });
  assert.equal(validateFrame({ type: "snapshot.result", protocol: PROTOCOL, snapshot: withSelections.snapshot }).valid, true);

  await expectCodeAsync(
    () => buildInitialSnapshot(buildInput(fake.platform, { message: { selectionsJson: "not-json" } })),
    "invalid_message",
  );
  await expectCodeAsync(
    () => buildInitialSnapshot(buildInput(fake.platform, { message: { text: "   " } })),
    "invalid_message",
  );
  await expectCodeAsync(
    () => buildInitialSnapshot(buildInput(fake.platform, { session: { id: "sess_other" } })),
    "invalid_input",
  );
});

test("snapshot: scope and static allowlist narrow the frozen tools", async () => {
  const fake = makePlatform(
    makeProfile({
      scope_enabled: true,
      tools: [
        // drama tools explicitly declare both scopes; there is no implicit
        // drama -> drama_episode inheritance on the Node side either.
        ...makeProfile().tools.map((tool) =>
          tool.name === "drama.episode.read" ? { ...tool, scopes: ["drama", "drama_episode"] } : tool,
        ),
        {
          name: "drama.only.read",
          version: 1,
          description: "",
          input_schema: { type: "object" },
          output_schema: null,
          write: false,
          approval: "none",
          cost: {},
          surfaces: ["agent"],
          scopes: ["drama"],
        },
        {
          name: "unscoped.tool",
          version: 1,
          description: "",
          input_schema: { type: "object" },
          output_schema: null,
          write: false,
          approval: "none",
          cost: {},
          surfaces: ["agent"],
          scopes: [],
        },
        {
          name: "critique.episode.read",
          version: 1,
          description: "",
          input_schema: { type: "object" },
          output_schema: null,
          write: false,
          approval: "none",
          cost: {},
          surfaces: ["agent"],
          scopes: ["drama_episode"],
        },
        {
          name: "user.only.tool",
          version: 1,
          description: "",
          input_schema: { type: "object" },
          output_schema: null,
          write: false,
          approval: "none",
          cost: {},
          surfaces: ["user"],
          scopes: [],
        },
      ],
    }),
  );
  const dramaEpisode = await buildInitialSnapshot(buildInput(fake.platform, { session: { scopeType: "drama_episode", scopeId: "ep_1" } }));
  // Scopes are explicit only: a tool must list drama_episode itself; a tool
  // scoped only to drama is NOT inherited; asset and user-only tools excluded.
  assert.deepEqual(dramaEpisode.snapshot.tools.map((tool) => tool.name), ["critique.episode.read", "drama.episode.read"]);
  const drama = await buildInitialSnapshot(buildInput(fake.platform, { session: { scopeType: "drama", scopeId: "work_1" } }));
  assert.deepEqual(drama.snapshot.tools.map((tool) => tool.name), ["drama.episode.read", "drama.only.read"]);

  const narrowed = await buildInitialSnapshot(buildInput(fake.platform), {
    staticProfile: { allowedToolNames: ["critique.report.read"] },
  });
  assert.deepEqual(narrowed.snapshot.tools.map((tool) => tool.name), ["critique.report.read"]);

  // Static allowlist cannot add a tool the platform did not return.
  const unknown = await buildInitialSnapshot(buildInput(fake.platform), {
    staticProfile: { allowedToolNames: ["does.not.exist"] },
  });
  assert.deepEqual(unknown.snapshot.tools, []);
});

test("createSnapshotBuilder returns a scheduler-compatible builder and validates static profile early", async () => {
  const fake = makePlatform();
  const builder = createSnapshotBuilder({ platform: fake.platform });
  assert.equal(typeof builder, "function");
  const built = await builder(buildInput(makePlatform().platform));
  assert.equal(built.snapshot.run_id, RUN);
  // Platform option overrides the request's platform for the actual profile read.
  assert.equal(fake.profileCalls.length, 1);

  expectCode(() => createSnapshotBuilder({ staticProfile: { definitionId: "bad id!" } }), "invalid_profile");
  assert.equal(DEFAULT_STATIC_PROFILE.definitionId, "platform.agent");
  assert.equal(DEFAULT_STATIC_PROFILE.definitionVersion, 1);
  assert.equal(DEFAULT_STATIC_PROFILE.systemPrompt, DEFAULT_AGENT_SYSTEM_PROMPT);
  assert.deepEqual(DEFAULT_STATIC_PROFILE.skills, []);
});

test("resolveSendDefaults: fills model/budget/skills without raising the profile ceiling", () => {
  const profile = makeProfile();
  assert.deepEqual(resolveSendDefaults(profile, {}), {
    modelId: "agent-text",
    budgetMicrocredits: 50000,
    skillIds: [],
    skillVersions: {},
    reasoningLevel: "off",
  });
  assert.deepEqual(resolveSendDefaults(profile, { modelId: "agent-alt", budgetMicrocredits: 10, skillIds: [] }), {
    modelId: "agent-alt",
    budgetMicrocredits: 10,
    skillIds: [],
    skillVersions: {},
    reasoningLevel: "off",
  });
  assert.deepEqual(
    resolveSendDefaults(profile, { skillIds: ["s2"] }, { staticProfile: { skills: ["s1", "s2"] } }),
    { modelId: "agent-text", budgetMicrocredits: 50000, skillIds: ["s2"], skillVersions: {}, reasoningLevel: "off" },
  );
  // Empty skill request means the full admitted set.
  assert.deepEqual(resolveSendWireDefaults(profile, { model_id: "", budget_microcredits: 0, skill_ids: [] }), {
    model_id: "agent-text",
    budget_microcredits: 50000,
    skill_ids: [],
    skill_versions: {},
    reasoning_level: "off",
  });
  assert.deepEqual(
    resolveSendWireDefaults(profile, { model_id: "agent-alt", budget_microcredits: 25 }, { staticProfile: { skills: ["s1"] } }),
    { model_id: "agent-alt", budget_microcredits: 25, skill_ids: ["s1"], skill_versions: {}, reasoning_level: "off" },
  );
  expectCode(() => resolveSendDefaults(profile, { modelId: "nope" }), "model_not_allowed");
  expectCode(() => resolveSendDefaults(profile, { budgetMicrocredits: 50001 }), "budget_exceeded");
  expectCode(() => resolveSendDefaults(profile, { skillIds: ["s1"] }), "skill_not_allowed");
  expectCode(() => resolveSendDefaults(makeProfile({ owner_active: false }), {}), "owner_inactive");
});

test("snapshot: reasoning level is frozen from message and validated against model capability", async () => {
  const profile = makeProfile({
    models: [
      { id: "agent-text", capability: "text", context_window: 131072, reasoning: { supported: true, levels: ["low", "high"], default: "low" } },
      { id: "agent-alt", capability: "text", context_window: 65536 },
    ],
  });
  const fake = makePlatform(profile);
  const built = await buildInitialSnapshot(buildInput(fake.platform, { message: { reasoningLevel: "high" } }));
  assert.equal(built.snapshot.reasoning_level, "high");

  await expectCodeAsync(
    () => buildInitialSnapshot(buildInput(fake.platform, { message: { reasoningLevel: "medium" } })),
    "invalid_input",
  );

  const dflt = await buildInitialSnapshot(buildInput(fake.platform, { message: {} }));
  assert.equal(dflt.snapshot.reasoning_level, "low");

  const off = await buildInitialSnapshot(buildInput(fake.platform, { message: { reasoningLevel: "off" } }));
  assert.equal("reasoning_level" in off.snapshot, false);

  await expectCodeAsync(
    () => buildInitialSnapshot(buildInput(fake.platform, { message: { modelId: "agent-alt", reasoningLevel: "high" } })),
    "invalid_input",
  );
});
