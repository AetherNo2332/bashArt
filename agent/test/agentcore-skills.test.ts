import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import {
  AgentCoreError,
  DEFAULT_AGENT_SYSTEM_PROMPT,
  SKILLS_BLOCK_CLOSE,
  SKILLS_BLOCK_OPEN,
  buildInitialSnapshot,
  buildSkillsSystemPrompt,
  contextErrorToBridge,
  createSnapshotBuilder,
  formatSkillsPromptSection,
  parseSkillVersionsJson,
  resolveSelectedSkills,
  resolveSendDefaults,
  resolveSendWireDefaults,
  resolveStaticProfile,
  selectFrozenSkillVersions,
  type AgentCoreErrorCode,
  type ResolvedSkill,
} from "../src/agentcore/index.js";
import type { ModelRequest } from "../src/frames.js";
import { PROTOCOL, validateRawFrame } from "../src/protocol.js";
import type { SnapshotBuildRequest } from "../src/scheduler/types.js";
import { PiRunSession, type OpenPiSessionInput, type PiSessionHost } from "../src/loop/pi/pi-provider.js";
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

async function expectCodeAsync(fn: () => Promise<unknown>, code: AgentCoreErrorCode): Promise<void> {
  await assert.rejects(fn, (error: unknown) => error instanceof AgentCoreError && error.code === code);
}

const SKILL_ALPHA: ResolvedSkill = {
  id: "alpha",
  name: "Alpha Critique",
  version: "1.2.0",
  summary: "Check composition, framing, and lighting balance.",
  entryPath: "SKILL.md",
};

const SKILL_BETA: ResolvedSkill = {
  id: "beta",
  name: "Beta Script",
  summary: "Keep dialogue crisp and character-driven.",
  entryPath: "SKILL.md",
};

const SKILL_GAMMA: ResolvedSkill = {
  id: "gamma",
  name: "Gamma Color",
  version: "2",
  summary: "Prefer restrained filmic contrast.",
  entryPath: "guides/color.md",
};

test("skills: empty or unconfigured skills keep snapshot output byte-for-byte unchanged", async () => {
  const fake = makePlatform();
  const baseline = await buildInitialSnapshot(buildInput(fake.platform));
  const withEmpty = await buildInitialSnapshot(buildInput(fake.platform), {
    staticProfile: { resolvedSkills: [] },
  });
  const withIdsOnly = await buildInitialSnapshot(
    buildInput(fake.platform, { message: { skillIdsJson: '["alpha"]' } }),
    { staticProfile: { skills: ["alpha"] } },
  );

  assert.deepEqual(Object.keys(baseline), ["snapshot", "snapshotJson"]);
  assert.deepEqual(Object.keys(withEmpty), ["snapshot", "snapshotJson"]);
  assert.deepEqual(Object.keys(withIdsOnly), ["snapshot", "snapshotJson"]);
  assert.equal("systemPrompt" in baseline, false);
  assert.equal("systemPrompt" in withEmpty, false);
  assert.equal("systemPrompt" in withIdsOnly, false);
  assert.equal(withEmpty.snapshotJson, baseline.snapshotJson);
  assert.equal(withIdsOnly.snapshotJson, baseline.snapshotJson);
});

test("skills: resolvedSkills derives admitted skills when skills is omitted", () => {
  const profile = resolveStaticProfile({ resolvedSkills: [SKILL_BETA, SKILL_ALPHA] });
  assert.deepEqual(profile.skills, ["beta", "alpha"]);
  assert.equal(profile.resolvedSkills?.length, 2);

  const narrowed = resolveStaticProfile({
    skills: ["alpha"],
    resolvedSkills: [SKILL_BETA, SKILL_ALPHA],
  });
  assert.deepEqual(narrowed.skills, ["alpha"]);
});

test("skills: valid subset injects only selected skill summaries without mutating wire snapshot", async () => {
  const fake = makePlatform();
  const baseline = await buildInitialSnapshot(buildInput(fake.platform));
  const built = await buildInitialSnapshot(
    buildInput(fake.platform, { message: { skillIdsJson: '["beta"]' } }),
    { staticProfile: { resolvedSkills: [SKILL_ALPHA, SKILL_BETA, SKILL_GAMMA] } },
  );

  assert.equal(built.snapshotJson, baseline.snapshotJson);
  assert.equal("skills" in (built.snapshot as unknown as Record<string, unknown>), false);
  assert.equal(
    validateRawFrame(JSON.stringify({ type: "snapshot.result", protocol: PROTOCOL, snapshot: built.snapshot })).valid,
    true,
  );
  assert.equal(typeof built.systemPrompt, "string");
  assert.ok(built.systemPrompt!.startsWith(DEFAULT_AGENT_SYSTEM_PROMPT));
  assert.ok(built.systemPrompt!.includes(SKILLS_BLOCK_OPEN));
  assert.ok(built.systemPrompt!.includes(SKILLS_BLOCK_CLOSE));
  assert.ok(built.systemPrompt!.includes(SKILL_BETA.summary!));
  assert.equal(built.systemPrompt!.includes(SKILL_ALPHA.summary!), false);
  assert.equal(built.systemPrompt!.includes(SKILL_GAMMA.summary!), false);

  // Builder passes the same runtime-only systemPrompt through while staying BuildSnapshot-compatible.
  const builder = createSnapshotBuilder({
    platform: fake.platform,
    staticProfile: { resolvedSkills: [SKILL_ALPHA, SKILL_BETA] },
  });
  const fromBuilder = await builder(buildInput(fake.platform, { message: { skillIdsJson: '["alpha"]' } }));
  assert.equal(fromBuilder.snapshotJson, baseline.snapshotJson);
  assert.equal((fromBuilder as { systemPrompt?: string }).systemPrompt?.includes(SKILL_ALPHA.summary!), true);
  assert.equal((fromBuilder as { systemPrompt?: string }).systemPrompt?.includes(SKILL_BETA.summary!), false);
});

test("skills: unallowed skill fails closed with skill_not_allowed", async () => {
  const fake = makePlatform();
  await expectCodeAsync(
    () =>
      buildInitialSnapshot(
        buildInput(fake.platform, { message: { skillIdsJson: '["alpha","unknown"]' } }),
        { staticProfile: { resolvedSkills: [SKILL_ALPHA] } },
      ),
    "skill_not_allowed",
  );
  // Explicit skills list further narrows resolvedSkills.
  await expectCodeAsync(
    () =>
      buildInitialSnapshot(
        buildInput(fake.platform, { message: { skillIdsJson: '["beta"]' } }),
        { staticProfile: { skills: ["alpha"], resolvedSkills: [SKILL_ALPHA, SKILL_BETA] } },
      ),
    "skill_not_allowed",
  );
});

test("skills: formatSkillsPromptSection orders deterministically by id and deduplicates", () => {
  const first = formatSkillsPromptSection([SKILL_GAMMA, SKILL_ALPHA, SKILL_BETA, SKILL_ALPHA]);
  const second = formatSkillsPromptSection([SKILL_BETA, SKILL_GAMMA, SKILL_ALPHA]);
  assert.equal(first, second);
  assert.equal(formatSkillsPromptSection([]), "");

  const alphaIdx = first.indexOf("skill_id=alpha");
  const betaIdx = first.indexOf("skill_id=beta");
  const gammaIdx = first.indexOf("skill_id=gamma");
  assert.ok(alphaIdx > 0 && alphaIdx < betaIdx && betaIdx < gammaIdx);
  assert.equal(first.match(/skill_id=alpha/g)?.length, 1);
  assert.ok(first.includes("- Alpha Critique (v1.2.0) [skill_id=alpha, entry=SKILL.md]: Check composition, framing, and lighting balance."));
  assert.ok(first.includes("- Beta Script [skill_id=beta, entry=SKILL.md]: Keep dialogue crisp and character-driven."));
  assert.ok(first.includes("- Gamma Color (v2) [skill_id=gamma, entry=guides/color.md]: Prefer restrained filmic contrast."));
});

test("skills: source-less static profile keeps send-time full-set semantics, while a frozen empty list never expands", async () => {
  // Send-time only: a static profile without source metadata keeps its legacy
  // meaning (empty request = full admitted set).
  const send = resolveSendDefaults(
    makeProfile(),
    { skillIds: [] },
    { staticProfile: { resolvedSkills: [SKILL_GAMMA, SKILL_ALPHA] } },
  );
  assert.deepEqual(send.skillIds, ["gamma", "alpha"]);

  // Execute/recovery: [] is the frozen truth and never re-expands admitted skills.
  const fake = makePlatform();
  const built = await buildInitialSnapshot(buildInput(fake.platform), {
    staticProfile: { resolvedSkills: [SKILL_GAMMA, SKILL_ALPHA] },
  });
  assert.equal("systemPrompt" in built, false);
  assert.equal(
    buildSkillsSystemPrompt(makeProfile(), [], { resolvedSkills: [SKILL_GAMMA, SKILL_ALPHA] }),
    undefined,
  );
});

test("skills: formatSkillsPromptSection enforces per-summary and maxChars truncation caps", () => {
  const largeSkill: ResolvedSkill = {
    id: "large",
    name: "Large Skill",
    summary: "X".repeat(2000),
    entryPath: "SKILL.md",
  };
  const summaryCapped = formatSkillsPromptSection([largeSkill]);
  assert.ok(summaryCapped.includes("..."));
  assert.equal(summaryCapped.includes("X".repeat(500)), false);

  const manySkills: ResolvedSkill[] = Array.from({ length: 20 }, (_, i) => ({
    id: `s${String(i).padStart(2, "0")}`,
    name: `Skill ${i}`,
    summary: "Y".repeat(300),
    entryPath: "SKILL.md",
  }));
  const capped = formatSkillsPromptSection(manySkills, 320);
  assert.ok(capped.length <= 320);
  assert.ok(capped.includes("truncated"));
  assert.ok(capped.endsWith(SKILLS_BLOCK_CLOSE));

  const tiny = formatSkillsPromptSection([largeSkill], 12);
  assert.ok(tiny.length <= 12);
  assert.equal(formatSkillsPromptSection([largeSkill], 0), "");

  assert.throws(
    () => formatSkillsPromptSection([largeSkill], -1),
    (error: unknown) => error instanceof AgentCoreError && error.code === "invalid_input",
  );
});

test("skills: resolveStaticProfile rejects malformed or duplicate resolvedSkills", () => {
  assert.throws(
    () => resolveStaticProfile({ resolvedSkills: [SKILL_ALPHA, { ...SKILL_ALPHA }] }),
    (error: unknown) => error instanceof AgentCoreError && error.code === "invalid_profile",
  );
  assert.throws(
    () => resolveStaticProfile({ resolvedSkills: [{ id: "", name: "Bad", summary: "x" }] }),
    (error: unknown) => error instanceof AgentCoreError && error.code === "invalid_profile",
  );
  assert.throws(
    () => resolveStaticProfile({ resolvedSkills: [{ id: "a", name: "", summary: "x" }] }),
    (error: unknown) => error instanceof AgentCoreError && error.code === "invalid_profile",
  );
});

test("skills: BuiltSnapshotWithPrompt.systemPrompt flows into PiRunSession and model-step request without entering snapshotJson", async () => {
  const fake = makePlatform();
  const built = await buildInitialSnapshot(
    buildInput(fake.platform, { message: { skillIdsJson: '["alpha"]' } }),
    { staticProfile: { resolvedSkills: [SKILL_ALPHA, SKILL_BETA], allowedToolNames: [] } },
  );
  assert.equal(built.snapshotJson.includes("systemPrompt"), false);
  assert.equal(built.snapshotJson.includes(SKILL_ALPHA.summary!), false);
  assert.ok(built.systemPrompt?.includes(SKILL_ALPHA.summary!));

  const base = await mkdtemp(join(tmpdir(), "bashart-skills-wire-"));
  try {
    const modelRequests: ModelRequest[] = [];
    let capturedHostInput: OpenPiSessionInput | undefined;
    const host: PiSessionHost = async (input) => {
      capturedHostInput = input;
      return {
        async prompt(text: string): Promise<void> {
          const stream = input.stream.streamSimple(
            { api: "x", provider: "test", id: "model_a", name: "model_a" } as never,
            { messages: [{ role: "system", content: "must not leak", timestamp: 0 }, { role: "user", content: text, timestamp: 1 }] } as never,
            {} as never,
          );
          for await (const _event of stream as AsyncIterable<unknown>) {
            // Drain stream events so modelStep completes.
          }
        },
        async abort(): Promise<void> {},
        dispose(): void {},
        finalAssistant() {
          return { text: "ok", stopReason: "stop" };
        },
      };
    };
    const session = new PiRunSession({
      snapshot: built.snapshot,
      ...(built.systemPrompt !== undefined ? { systemPrompt: built.systemPrompt } : {}),
      bridge: {
        async modelStep(_lease, stepId, _stepIndex, request) {
          modelRequests.push(request);
          return {
            type: "model-step.result",
            protocol: PROTOCOL,
            step_id: stepId,
            status: "completed",
            message: { text: "ok", tool_calls: [] },
            usage: { input_tokens: 1, output_tokens: 1 },
            stop_reason: "stop",
            cost_microcredits: 0,
          };
        },
      },
      lease: { run_id: built.snapshot.run_id, lease_id: "lease_01", fence: 1 },
      workRoot: join(base, "work"),
      host,
    });
    const outcome = await session.execute(new AbortController().signal);
    assert.deepEqual(outcome, { status: "succeeded", finalText: "ok" });
    assert.equal(capturedHostInput?.systemPrompt, built.systemPrompt);
    assert.equal(modelRequests.length, 1);
    assert.equal(modelRequests[0]?.system, built.systemPrompt);
    await session.dispose();
  } finally {
    await rm(base, { recursive: true, force: true });
  }
});

test("skills (Option B): empty request freezes only default-source skills from platform profile", async () => {
  const profileSkills: ResolvedSkill[] = [
    { id: "def-b", name: "Default B", source: "default", summary: "Default rule B." },
    { id: "user-x", name: "User X", source: "user", summary: "User rule X." },
    { id: "def-a", name: "Default A", version: "1", source: "default", summary: "Default rule A." },
  ];
  const fake = makePlatform(makeProfile({ skills: profileSkills }));
  const profile = await fake.platform.profile({
    ownerUserId: OWNER,
    scope: { type: "platform", id: "self" },
    delegation: "delegation.token",
  });

  // Empty selection freezes ONLY default-source skills in deterministic order.
  const defaultsOnly = resolveSendWireDefaults(profile, { skill_ids: [] });
  assert.deepEqual(defaultsOnly.skill_ids, ["def-a", "def-b"]);

  // Explicit user skill selection keeps the defaults and dedupes deterministically.
  const explicit = resolveSendWireDefaults(profile, { skill_ids: ["user-x", "user-x", "def-b"] });
  assert.deepEqual(explicit.skill_ids, ["def-a", "def-b", "user-x"]);

  // Unknown skill fails closed and maps to non-retryable invalid_value (not internal).
  let caught: unknown;
  try {
    resolveSendWireDefaults(profile, { skill_ids: ["missing"] });
  } catch (error) {
    caught = error;
  }
  assert.ok(caught instanceof AgentCoreError && caught.code === "skill_not_allowed");
  assert.deepEqual(contextErrorToBridge(caught), {
    code: "invalid_value",
    message: caught.message,
    retryable: false,
  });

  // Runtime prompt built from frozen list injects only the requested skills.
  const rebuilt = buildSkillsSystemPrompt(profile, ["user-x"]);
  assert.ok(rebuilt?.includes("User rule X."));
  assert.equal(rebuilt?.includes("Default rule A."), false);
  // Empty frozen list when profile has ONLY user skills yields undefined.
  const userOnlyProfile = { ...profile, skills: [profileSkills[1]!] };
  assert.equal(buildSkillsSystemPrompt(userOnlyProfile, []), undefined);
  assert.deepEqual(resolveSendWireDefaults(userOnlyProfile, { skill_ids: [] }).skill_ids, []);
});

test("skills (Option B): explicit user selection unions defaults ∪ requested; empty selection only expands defaults", () => {
  const withDefaults = makeProfile({
    skills: [
      { id: "def-z", name: "Default Z", source: "default", summary: "Z." },
      { id: "user-x", name: "User X", source: "user", summary: "X." },
      { id: "def-a", name: "Default A", source: "default", summary: "A." },
      { id: "user-a", name: "User A", source: "user", summary: "UA." },
    ],
  });
  assert.deepEqual(
    resolveSendWireDefaults(withDefaults, { skill_ids: ["user-x"] }).skill_ids,
    ["def-a", "def-z", "user-x"],
  );
  assert.deepEqual(
    resolveSendWireDefaults(withDefaults, { skill_ids: ["user-x", "user-a", "def-a", "user-x"] }).skill_ids,
    ["def-a", "def-z", "user-a", "user-x"],
  );
  assert.deepEqual(resolveSendWireDefaults(withDefaults, { skill_ids: [] }).skill_ids, ["def-a", "def-z"]);
  assert.deepEqual(resolveSendWireDefaults(withDefaults, {}).skill_ids, ["def-a", "def-z"]);

  // With no configured default, an empty send selection stays [].
  const userOnly = makeProfile({
    skills: [{ id: "user-x", name: "User X", source: "user", summary: "X." }],
  });
  assert.deepEqual(resolveSendWireDefaults(userOnly, { skill_ids: [] }).skill_ids, []);
  assert.deepEqual(resolveSendWireDefaults(userOnly, {}).skill_ids, []);
  assert.deepEqual(resolveSendWireDefaults(userOnly, { skill_ids: ["user-x"] }).skill_ids, ["user-x"]);

  const noSkills = makeProfile({ skills: [] });
  assert.deepEqual(resolveSendWireDefaults(noSkills, { skill_ids: [] }).skill_ids, []);
});

test("skills (Option B): frozen user-only list loads only its ids during execution and recovery, never old or new defaults", async () => {
  const profileSkills: ResolvedSkill[] = [
    { id: "old-default", name: "Old Default", source: "default", summary: "OLD_DEFAULT_RULE" },
    { id: "new-default", name: "New Default", source: "default", summary: "NEW_DEFAULT_RULE" },
    { id: "user-only", name: "User Only", source: "user", summary: "USER_ONLY_RULE" },
  ];
  const fake = makePlatform(makeProfile({ skills: profileSkills }));
  const built = await buildInitialSnapshot(
    buildInput(fake.platform, { message: { skillIdsJson: '["user-only"]' } }),
  );
  assert.equal(built.systemPrompt?.includes("USER_ONLY_RULE"), true);
  assert.equal(built.systemPrompt?.includes("OLD_DEFAULT_RULE"), false);
  assert.equal(built.systemPrompt?.includes("NEW_DEFAULT_RULE"), false);

  // Recovery rebuilds from the same frozen list against the live profile.
  const profile = await fake.platform.profile({
    ownerUserId: OWNER,
    scope: { type: "asset", id: "asset_abc" },
    delegation: "delegation.token",
  });
  const rebuilt = buildSkillsSystemPrompt(profile, ["user-only"]);
  assert.equal(rebuilt?.includes("USER_ONLY_RULE"), true);
  assert.equal(rebuilt?.includes("OLD_DEFAULT_RULE"), false);
  assert.equal(rebuilt?.includes("NEW_DEFAULT_RULE"), false);

  // Exact validation loads only the frozen entries; [] stays [].
  const effective = resolveStaticProfile({ resolvedSkills: profileSkills });
  assert.deepEqual(resolveSelectedSkills(effective, ["user-only"]).map((skill) => skill.id), ["user-only"]);
  assert.deepEqual(resolveSelectedSkills(effective, []), []);
  assert.throws(
    () => resolveSelectedSkills(effective, ["new-default", "unknown"]),
    (error: unknown) => error instanceof AgentCoreError && error.code === "skill_not_allowed",
  );
});

test("skills (Option B): frozen empty list never re-expands defaults in snapshot build or recovery prompt", async () => {
  const profileSkills: ResolvedSkill[] = [
    { id: "def-a", name: "Default A", source: "default", summary: "DEFAULT_ONLY_RULE" },
    { id: "user-x", name: "User X", source: "user", summary: "USER_RULE" },
  ];
  const profile = makeProfile({ skills: profileSkills });
  const fake = makePlatform(profile);
  const built = await buildInitialSnapshot(buildInput(fake.platform));
  assert.equal("systemPrompt" in built, false);
  assert.equal(buildSkillsSystemPrompt(profile, []), undefined);
  assert.deepEqual(resolveSelectedSkills(resolveStaticProfile({ resolvedSkills: profileSkills }), []), []);
});

test("skills (regression): createSnapshotBuilder({ platform }) without staticProfile inherits live profile skills", async () => {
  const profileSkills: ResolvedSkill[] = [
    { id: "def-1", name: "Default One", source: "default", summary: "End with [DEF-1]." },
    { id: "usr-1", name: "User One", source: "user", summary: "Start with [USR-1]." },
  ];
  const fake = makePlatform(makeProfile({ skills: profileSkills }));
  const builder = createSnapshotBuilder({ platform: fake.platform });

  const builtDefault = await builder(buildInput(fake.platform, { message: { skillIdsJson: '["def-1"]' } }));
  const defPrompt = (builtDefault as { systemPrompt?: string }).systemPrompt ?? "";
  assert.ok(defPrompt.includes("End with [DEF-1]."));
  assert.equal(defPrompt.includes("Start with [USR-1]."), false);
  assert.equal(builtDefault.snapshotJson.includes("[DEF-1]"), false);

  const builtUser = await builder(buildInput(fake.platform, { message: { skillIdsJson: '["usr-1"]' } }));
  const usrPrompt = (builtUser as { systemPrompt?: string }).systemPrompt ?? "";
  assert.ok(usrPrompt.includes("Start with [USR-1]."));
  assert.equal(usrPrompt.includes("End with [DEF-1]."), false);
});

test("skills (recovery): revoked skill fails closed cleanly inside executeClaimedRun via invalid_value", async () => {
  const { BridgeError } = await import("../src/bridge.js");
  const { executeClaimedRun } = await import("../src/worker/run.js");
  const fake = makePlatform(makeProfile({
    skills: [{ id: "def-a", name: "Default A", source: "default", summary: "A." }],
  }));
  const built = await buildInitialSnapshot(buildInput(fake.platform));
  const terminals: unknown[] = [];
  await executeClaimedRun({
    claim: {
      run_id: built.snapshot.run_id,
      lease_id: "lease_1",
      fence: 1,
      lease_expires_at: new Date(Date.now() + 60_000).toISOString(),
    },
    workRoot: tmpdir(),
    bridge: {
      snapshot: async () => built.snapshot,
      renew: async () => ({
        type: "renew.result",
        protocol: PROTOCOL,
        lease_expires_at: new Date(Date.now() + 60_000).toISOString(),
        cancel_requested: false,
      }),
      modelStep: async () => {
        throw new Error("must not execute model step");
      },
      toolBatch: async () => {
        throw new Error("must not execute tool batch");
      },
      toolAdvance: async () => {
        throw new Error("must not execute tool advance");
      },
      events: async () => ({
        type: "events.result",
        protocol: PROTOCOL,
        accepted: 0,
        latest_seq: 0,
        confirmed_seq: 0,
      }),
      compaction: async () => {
        throw new Error("must not execute compaction");
      },
      cancel: async () => ({
        type: "cancel.result",
        protocol: PROTOCOL,
        status: "canceled",
        already: false,
      }),
      terminal: async (_lease, input) => {
        terminals.push(input);
        return {
          type: "terminal.result",
          protocol: PROTOCOL,
          status: input.status,
          already: false,
          duplicate: false,
        };
      },
    },
    resolveRuntimePolicy: async () => {
      throw new BridgeError("invalid_value", 'skill "revoked" is not admitted', false);
    },
  });
  assert.equal(terminals.length, 1);
  assert.deepEqual(terminals[0], {
    status: "failed",
    error: { code: "invalid_value", message: 'skill "revoked" is not admitted', retryable: false },
  });
});

const SKILL_PINNED: ResolvedSkill = {
  id: "pinned",
  name: "Pinned Skill",
  version: "2.1.0",
  versionId: "ver_pinned_2",
  summary: "Use the pinned references.",
  entryPath: "SKILL.md",
  files: ["references/b.md", "SKILL.md"],
  source: "user",
};

test("skills: send defaults freeze selected skill versions from profile version_id and static versionId", () => {
  const profile = makeProfile({
    skills: [
      {
        id: "def",
        name: "Default",
        version: "1.0",
        version_id: "ver_def_1",
        summary: "D.",
        entry_path: "SKILL.md",
        source: "default",
        files: ["z.md", "a.md"],
      },
      {
        id: "user-s",
        name: "User",
        version: "3",
        version_id: "ver_user_3",
        summary: "U.",
        entry_path: "SKILL.md",
        source: "user",
        files: ["SKILL.md"],
      },
    ],
  });
  const defaults = resolveSendWireDefaults(profile, { skill_ids: [] });
  assert.deepEqual(defaults.skill_ids, ["def"]);
  assert.deepEqual(defaults.skill_versions, { def: "ver_def_1" });
  const explicit = resolveSendWireDefaults(profile, { skill_ids: ["user-s"] });
  assert.deepEqual(explicit.skill_ids, ["def", "user-s"]);
  assert.deepEqual(explicit.skill_versions, { def: "ver_def_1", "user-s": "ver_user_3" });

  // Static ResolvedSkill uses camelCase versionId/files; only selected skills are pinned.
  const send = resolveSendDefaults(
    makeProfile(),
    { skillIds: ["pinned"] },
    { staticProfile: { resolvedSkills: [SKILL_ALPHA, SKILL_PINNED] } },
  );
  assert.deepEqual(send.skillIds, ["pinned"]);
  assert.deepEqual(send.skillVersions, { pinned: "ver_pinned_2" });

  const normalized = resolveStaticProfile({ resolvedSkills: [SKILL_PINNED] }).resolvedSkills?.[0];
  assert.equal(normalized?.versionId, "ver_pinned_2");
  assert.deepEqual(normalized?.files, ["SKILL.md", "references/b.md"]);
  const sorted = resolveStaticProfile({
    resolvedSkills: [{ ...SKILL_PINNED, files: ["z.md", "a.md", "z.md"] }],
  }).resolvedSkills?.[0];
  assert.deepEqual(sorted?.files, ["a.md", "z.md"]);

  // A selected skill with no version_id contributes no pin: execution then
  // fails closed for skill.file.read instead of consulting the live profile.
  const profileWithUnpinned = makeProfile({
    skills: [{ id: "user-s", name: "User", source: "user", summary: "U." }],
  });
  const unpinned = resolveSendDefaults(profileWithUnpinned, { skillIds: ["user-s"] });
  assert.deepEqual(unpinned.skillIds, ["user-s"]);
  assert.deepEqual(unpinned.skillVersions, {});
});

test("skills: parseSkillVersionsJson fails closed on malformed pins and selectFrozenSkillVersions narrows to selected", () => {
  assert.deepEqual(parseSkillVersionsJson(undefined), {});
  assert.deepEqual(parseSkillVersionsJson(""), {});
  assert.deepEqual(parseSkillVersionsJson("{}"), {});
  assert.deepEqual(parseSkillVersionsJson('{"a":"v1","b":"v2"}'), { a: "v1", b: "v2" });
  for (const bad of ["not-json", "[]", '"x"', '{"a":""}', '{"a":1}', '{"a":null}', '{"": "v1"}']) {
    assert.throws(
      () => parseSkillVersionsJson(bad),
      (error: unknown) => error instanceof AgentCoreError && error.code === "invalid_message",
      bad,
    );
  }
  assert.deepEqual(selectFrozenSkillVersions(["b", "a", "a"], { a: "v1", b: "v2", c: "v3" }), { a: "v1", b: "v2" });
  assert.deepEqual(selectFrozenSkillVersions(["a"], {}), {});
});

test("skills: prompt renders compact index (summary + entry) without files or body; skill.file.read is gated on pinned skills", async () => {
  const section = formatSkillsPromptSection([
    {
      id: "docs",
      name: "Docs",
      version: "1",
      versionId: "ver_docs",
      summary: "READ_THE_DOCS_SUMMARY\n\nSecond line.",
      entryPath: "guides/SKILL.md",
      files: ["z/notes.md", "SKILL.md", "references/a.md", "SKILL.md"],
    },
  ]);
  assert.ok(section.includes("- Docs (v1) [skill_id=docs, entry=guides/SKILL.md]: READ_THE_DOCS_SUMMARY Second line."));
  assert.equal(section.includes("Readable files"), false);
  assert.equal(section.includes("references/a.md"), false);
  assert.equal(section.includes("z/notes.md"), false);

  // Skill without entryPath or summary omits those pieces cleanly.
  const minimal = formatSkillsPromptSection([{ id: "bare", name: "Bare Skill" }]);
  assert.ok(minimal.includes("- Bare Skill [skill_id=bare]"));
  assert.equal(minimal.includes("entry="), false);

  const skillReadTool = {
    name: "skill.file.read",
    version: 1,
    description: "read a skill file",
    input_schema: { type: "object" },
    output_schema: null,
    write: false,
    approval: "none",
    cost: {},
    surfaces: ["agent"],
    scopes: ["asset"],
  };
  const skillListTool = {
    name: "skill.file.list",
    version: 1,
    description: "list readable skill files",
    input_schema: { type: "object" },
    output_schema: null,
    write: false,
    approval: "none",
    cost: {},
    surfaces: ["agent"],
    scopes: ["asset"],
  };
  const fake = makePlatform(
    makeProfile({
      tools: [skillListTool, skillReadTool],
      skills: [
        {
          id: "docs",
          name: "Docs",
          version: "1",
          version_id: "ver_docs",
          summary: "READ_THE_DOCS_SUMMARY",
          entry_path: "SKILL.md",
          source: "user",
          files: ["SKILL.md", "references/a.md"],
        },
      ],
    }),
  );

  // Empty selected skills -> no skill.file.{read,list} tools exposed.
  const noSkills = await buildInitialSnapshot(buildInput(fake.platform));
  assert.equal(noSkills.snapshot.tools.some((t) => t.name === "skill.file.read"), false);
  assert.equal(noSkills.snapshot.tools.some((t) => t.name === "skill.file.list"), false);
  assert.equal("systemPrompt" in noSkills, false);

  // Selected skill without a frozen version pin -> no skill.file.{read,list} tools exposed.
  const unpinned = await buildInitialSnapshot(
    buildInput(fake.platform, { message: { skillIdsJson: '["docs"]', skillVersionsJson: "{}" } }),
  );
  assert.equal(unpinned.snapshot.tools.some((t) => t.name === "skill.file.read"), false);
  assert.equal(unpinned.snapshot.tools.some((t) => t.name === "skill.file.list"), false);
  assert.ok(unpinned.systemPrompt?.includes("- Docs (v1) [skill_id=docs, entry=SKILL.md]: READ_THE_DOCS_SUMMARY"));
  assert.equal(unpinned.systemPrompt?.includes("references/a.md"), false);

  // Selected skill WITH a frozen version pin -> skill.file.{read,list} ARE exposed; wire snapshot stays free of metadata.
  const pinned = await buildInitialSnapshot(
    buildInput(fake.platform, {
      message: { skillIdsJson: '["docs"]', skillVersionsJson: '{"docs":"ver_docs"}' },
    }),
  );
  assert.equal(pinned.snapshot.tools.some((t) => t.name === "skill.file.read"), true);
  assert.equal(pinned.snapshot.tools.some((t) => t.name === "skill.file.list"), true);
  assert.ok(pinned.systemPrompt?.includes("skill.file.list"));
  assert.ok(pinned.systemPrompt?.includes("- Docs (v1) [skill_id=docs, entry=SKILL.md]: READ_THE_DOCS_SUMMARY"));
  assert.equal(pinned.snapshotJson.includes("READ_THE_DOCS_SUMMARY"), false);
  assert.equal(pinned.snapshotJson.includes("references/a.md"), false);
  assert.equal(pinned.snapshotJson.includes("ver_docs"), false);

  // Malformed persisted version pins make snapshot build fail closed.
  await expectCodeAsync(
    () => buildInitialSnapshot(buildInput(fake.platform, { message: { skillVersionsJson: "not-json" } })),
    "invalid_message",
  );
});
