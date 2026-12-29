import { test } from "node:test";
import assert from "node:assert/strict";
import {
  AgentCoreError,
  normalizeProfile,
  selectProfileModel,
} from "../src/agentcore/index.js";
import { makeProfile } from "./agentcore-helpers.js";

test("normalizeProfile: per-model ceilings are optional and validated as positive integers", () => {
  const normalized = normalizeProfile(
    makeProfile({
      models: [
        { id: "m-both", capability: "text", context_window: 32000, max_output_tokens: 512 },
        { id: "m-context", capability: "text", context_window: 65536 },
        { id: "m-policy", capability: "text" },
      ],
      limits: { ...makeProfile().limits, max_tool_calls_per_step: 7 },
    }),
  );
  assert.deepEqual(normalized.models, [
    { id: "m-both", capability: "text", contextWindow: 32000, maxOutputTokens: 512 },
    { id: "m-context", capability: "text", contextWindow: 65536 },
    { id: "m-policy", capability: "text" },
  ]);
  assert.equal(normalized.limits.maxToolCallsPerStep, 7);

  const invalidModels: Array<Record<string, unknown>> = [
    { context_window: 0 },
    { context_window: -1 },
    { context_window: 1.5 },
    { context_window: "32000" },
    { max_output_tokens: 0 },
    { max_output_tokens: -2 },
    { max_output_tokens: 2.5 },
    { max_output_tokens: true },
  ];
  for (const invalid of invalidModels) {
    assert.throws(
      () =>
        normalizeProfile(
          makeProfile({ models: [{ id: "m", capability: "text", ...invalid } as never] }),
        ),
      (error: unknown) => error instanceof AgentCoreError && error.code === "invalid_profile",
      JSON.stringify(invalid),
    );
  }
});

test("selectProfileModel: effective ceilings apply model fallbacks and strict policy/window caps", () => {
  const baseLimits = makeProfile().limits;
  const normalized = normalizeProfile(
    makeProfile({
      models: [
        { id: "m-both", capability: "text", context_window: 32000, max_output_tokens: 512 },
        { id: "m-context", capability: "text", context_window: 65536 },
        { id: "m-output", capability: "text", max_output_tokens: 1024 },
        { id: "m-none", capability: "text" },
        { id: "m-clamped", capability: "text", context_window: 2048, max_output_tokens: 8192 },
        { id: "m-small", capability: "text", context_window: 400, max_output_tokens: 900 },
      ],
      limits: baseLimits,
    }),
  );
  const select = (id: string) => selectProfileModel(normalized, id);
  assert.deepEqual(select("m-both"), { id: "m-both", contextWindow: 32000, maxOutputTokens: 512 });
  assert.deepEqual(select("m-context"), { id: "m-context", contextWindow: 65536, maxOutputTokens: 4096 });
  assert.deepEqual(select("m-output"), { id: "m-output", contextWindow: 131072, maxOutputTokens: 1024 });
  assert.deepEqual(select("m-none"), { id: "m-none", contextWindow: 131072, maxOutputTokens: 4096 });
  assert.deepEqual(select("m-clamped"), { id: "m-clamped", contextWindow: 2048, maxOutputTokens: 2048 });
  assert.deepEqual(select("m-small"), { id: "m-small", contextWindow: 400, maxOutputTokens: 400 });

  // Tightening the policy caps raises nothing: model fields larger than policy lose.
  const tight = normalizeProfile(
    makeProfile({
      models: [{ id: "m-big", capability: "text", context_window: 16000, max_output_tokens: 2000 }],
      limits: { ...baseLimits, context_window: 8000, max_tokens_per_step: 1000 },
    }),
  );
  assert.deepEqual(selectProfileModel(tight), { id: "m-big", contextWindow: 8000, maxOutputTokens: 1000 });

  assert.throws(
    () => selectProfileModel(normalized, "not-allowed"),
    (error: unknown) => error instanceof AgentCoreError && error.code === "model_not_allowed",
  );
});

test("normalizeProfile: max_read_calls_per_run defaults to 20 and is bounded to [1, 200]", () => {
  const base = makeProfile();
  assert.equal(normalizeProfile(base).limits.maxReadCallsPerRun, 20);
  assert.equal(
    normalizeProfile(makeProfile({ limits: { ...base.limits, max_read_calls_per_run: 1 } })).limits.maxReadCallsPerRun,
    1,
  );
  assert.equal(
    normalizeProfile(makeProfile({ limits: { ...base.limits, max_read_calls_per_run: 200 } })).limits.maxReadCallsPerRun,
    200,
  );
  for (const bad of [0, -1, 201, 1.5, "20", true, Number.NaN, Number.POSITIVE_INFINITY]) {
    assert.throws(
      () => normalizeProfile(makeProfile({ limits: { ...base.limits, max_read_calls_per_run: bad as never } })),
      (error: unknown) => error instanceof AgentCoreError && error.code === "invalid_profile",
      JSON.stringify(bad),
    );
  }
});

test("normalizeProfile: skill version_id/summary/entry_path/files normalize fail-closed", () => {
  const normalized = normalizeProfile(
    makeProfile({
      skills: [
        {
          id: "s1",
          name: "Skill One",
          version: "1.0",
          version_id: "ver_s1",
          summary: "  Short guide  ",
          entry_path: " SKILL.md ",
          source: "default",
          files: ["z.md", "a/b.md", "z.md", " a/b.md "],
        },
        { id: "s2", name: "Skill Two", source: "user" },
      ],
    }),
  );
  assert.deepEqual(normalized.skills[0], {
    id: "s1",
    name: "Skill One",
    version: "1.0",
    versionId: "ver_s1",
    summary: "Short guide",
    entryPath: "SKILL.md",
    files: ["a/b.md", "z.md"],
    source: "default",
  });
  assert.equal(normalized.skills[1]?.versionId, undefined);
  assert.equal(normalized.skills[1]?.summary, undefined);
  assert.equal(normalized.skills[1]?.entryPath, undefined);
  assert.deepEqual(normalized.skills[1]?.files, []);

  const invalid: Array<Record<string, unknown>> = [
    { id: "s", name: "S", version_id: "" },
    { id: "s", name: "S", version_id: 7 },
    { id: "s", name: "S", summary: 7 },
    { id: "s", name: "S", entry_path: 7 },
    { id: "s", name: "S", entry_path: "/etc/passwd" },
    { id: "s", name: "S", entry_path: "..\\secret" },
    { id: "s", name: "S", entry_path: "a/../../b" },
    { id: "s", name: "S", files: "a.md" },
    { id: "s", name: "S", files: ["/etc/passwd"] },
    { id: "s", name: "S", files: ["..\\secret"] },
    { id: "s", name: "S", files: ["a/../../b"] },
    { id: "s", name: "S", files: ["C:\\x"] },
    { id: "s", name: "S", files: [""] },
    { id: "s", name: "S", files: [7] },
  ];
  for (const skill of invalid) {
    assert.throws(
      () => normalizeProfile(makeProfile({ skills: [skill as never] })),
      (error: unknown) => error instanceof AgentCoreError && error.code === "invalid_profile",
      JSON.stringify(skill),
    );
  }
});
