// B09 static Node profile, platform profile validation/narrowing and the
// model/tool/budget/skill selection rules shared by the snapshot builder and
// send defaults.
//
// The static Node-owned profile is the server-owned definition binding:
// `platform.agent` @ v1 with the default system prompt and an empty admissible
// skill set. The platform profile endpoint only supplies the *currently
// allowed* models, limits and tools; Node can narrow that set and can never
// raise a platform ceiling.

import type { ToolSpec } from "../frames.js";
import type {
  PlatformProfileLimits,
  PlatformProfileModel,
  PlatformProfileResponse,
  PlatformProfileTool,
} from "../platform/index.js";
import { DEFAULT_DEFINITION_ID, DEFAULT_DEFINITION_VERSION } from "../management/config.js";
import { AgentCoreError } from "./errors.js";
import { PROTOCOL_ID_RE, isPlainObject, isRecord, trimmed } from "./util.js";

/** Default static Node profile system prompt (mirrors the old Go default definition). */
export const DEFAULT_AGENT_SYSTEM_PROMPT =
  "You are the bashArt agent. Use only the tools provided for the active scope. If a skill references tools or external files unavailable in this scope, report the gap honestly and never claim side effects occurred.";

/** Default per-step context token budget (mirrors the old Go assembly constant). */
export const CONTEXT_TOKEN_BUDGET = 8192;

/** Default upper bound (characters) for the runtime skill index injected into prompts. */
export const DEFAULT_SKILLS_PROMPT_MAX_CHARS = 16_000;

/** Maximum characters one skill summary may occupy in the runtime skill index. */
export const MAX_SKILL_SUMMARY_CHARS = 400;

/** Tools that read files or list manifests of an immutable, send-time pinned skill version. */
export const SKILL_FILE_READ_TOOL = "skill.file.read";
export const SKILL_FILE_LIST_TOOL = "skill.file.list";

export function isSkillVersionTool(name: string): boolean {
  return name === SKILL_FILE_READ_TOOL || name === SKILL_FILE_LIST_TOOL;
}

/** Default and hard bounds for the per-run skill.file.read call budget. */
export const DEFAULT_MAX_READ_CALLS_PER_RUN = 20;
export const MIN_MAX_READ_CALLS_PER_RUN = 1;
export const MAX_MAX_READ_CALLS_PER_RUN = 200;

export const SKILLS_BLOCK_OPEN = "[bashart-skills]";
export const SKILLS_BLOCK_CLOSE = "[/bashart-skills]";

/** One resolved skill entry whose metadata index is injected into the runtime prompt. */
export interface ResolvedSkill {
  id: string;
  name: string;
  version?: string;
  /**
   * Immutable skill version id frozen at send time for skill.file.read
   * (`version_id` on the wire). Never taken from the live profile at execute
   * time.
   */
  versionId?: string;
  /** Short skill description shown before the agent reads the full entry file. */
  summary?: string;
  /** Relative entry file path (e.g. SKILL.md; `entry_path` on the wire) to load via skill.file.read. */
  entryPath?: string;
  /**
   * Readable text files of this resolved version (relative paths, sorted and
   * deduplicated). Metadata only: full content is read on demand through
   * skill.file.read with a send-time version pin.
   */
  files?: string[];
  source?: "default" | "user";
}

export interface StaticAgentProfile {
  /** Definition id frozen into every Run snapshot. */
  definitionId: string;
  /** Definition version frozen into every Run snapshot. */
  definitionVersion: number;
  /** Node-owned system prompt; never returned by the platform profile. */
  systemPrompt: string;
  /**
   * Skill ids the static definition admits. A requested skill list must be a
   * subset. Send-time selection expands `default`-sourced skills (or the full
   * admitted set for static-only profiles without `source` metadata); frozen
   * execution treats the list as exact. Default: none. When `resolvedSkills`
   * is supplied and `skills` is omitted, admitted ids are derived from
   * `resolvedSkills`.
   */
  skills: readonly string[];
  /**
   * Optional resolved skill definitions available for runtime prompt injection.
   * Never serialized into the frozen wire Snapshot schema.
   */
  resolvedSkills?: readonly ResolvedSkill[];
  /**
   * Optional Node-side allowlist further narrowing the platform tools. The
   * effective set is the intersection with the platform profile.
   */
  allowedToolNames?: readonly string[];
}

export type StaticAgentProfileInput = Partial<StaticAgentProfile>;

/** Default Node static profile: platform.agent @ v1, default prompt, no skills. */
export const DEFAULT_STATIC_PROFILE: Readonly<StaticAgentProfile> = Object.freeze({
  definitionId: DEFAULT_DEFINITION_ID,
  definitionVersion: DEFAULT_DEFINITION_VERSION,
  systemPrompt: DEFAULT_AGENT_SYSTEM_PROMPT,
  skills: Object.freeze([]) as readonly string[],
});

function invalidProfile(message: string): AgentCoreError {
  return new AgentCoreError("invalid_profile", `agent profile is invalid: ${message}`);
}

function normalizeSkillList(value: unknown, field: string): string[] {
  if (value === undefined) return [];
  if (!Array.isArray(value)) throw invalidProfile(`${field} must be an array`);
  const out: string[] = [];
  for (const item of value) {
    if (typeof item !== "string" || item.trim() === "") throw invalidProfile(`${field} contains an invalid skill id`);
    out.push(item.trim());
  }
  return out;
}

function normalizeVersionId(value: unknown, field: string): string | undefined {
  if (value === undefined || value === null) return undefined;
  if (typeof value !== "string" || value.trim() === "") {
    throw invalidProfile(`${field} must be a non-empty string`);
  }
  return value.trim();
}

function normalizeRelativeSkillPath(value: unknown, field: string): string {
  if (typeof value !== "string") throw invalidProfile(`${field} must be a string`);
  const path = value.trim();
  if (path === "" || path.includes("\u0000")) throw invalidProfile(`${field} contains an invalid path`);
  if (path.startsWith("/") || path.startsWith("\\") || /^[A-Za-z]:/.test(path)) {
    throw invalidProfile(`${field} must contain relative paths`);
  }
  if (path.split(/[\\/]+/).some((segment) => segment === "..")) {
    throw invalidProfile(`${field} must not contain parent-directory segments`);
  }
  return path;
}

/**
 * Normalize one skill's readable file paths: trimmed, relative, sorted and
 * deduplicated lexicographically. Missing values default to `[]`; malformed
 * paths fail closed as `invalid_profile`.
 */
export function normalizeSkillFiles(value: unknown, field: string): string[] {
  if (value === undefined || value === null) return [];
  if (!Array.isArray(value)) throw invalidProfile(`${field} must be an array`);
  const unique = new Set<string>();
  for (const item of value) {
    unique.add(normalizeRelativeSkillPath(item, field));
  }
  return [...unique].sort(compareLex);
}

function normalizeOptionalEntryPath(value: unknown, field: string): string | undefined {
  if (value === undefined || value === null) return undefined;
  if (typeof value !== "string") throw invalidProfile(`${field} must be a string`);
  if (value.trim() === "") return undefined;
  return normalizeRelativeSkillPath(value, field);
}

function normalizeResolvedSkills(value: unknown): ResolvedSkill[] | undefined {
  if (value === undefined) return undefined;
  if (!Array.isArray(value)) throw invalidProfile("resolvedSkills must be an array");
  const out: ResolvedSkill[] = [];
  const seen = new Set<string>();
  for (let index = 0; index < value.length; index++) {
    const raw = value[index];
    if (!isPlainObject(raw)) throw invalidProfile(`resolvedSkills[${index}] must be an object`);
    const id = typeof raw["id"] === "string" ? raw["id"].trim() : "";
    if (id === "") throw invalidProfile(`resolvedSkills[${index}].id must be a non-empty string`);
    if (seen.has(id)) throw invalidProfile(`duplicate resolvedSkill ${JSON.stringify(id)}`);
    const name = typeof raw["name"] === "string" ? raw["name"].trim() : "";
    if (name === "") throw invalidProfile(`resolvedSkills[${index}].name must be a non-empty string`);
    const rawVersion = raw["version"];
    if (rawVersion !== undefined && typeof rawVersion !== "string") {
      throw invalidProfile(`resolvedSkills[${index}].version must be a string`);
    }
    const version = typeof rawVersion === "string" ? rawVersion.trim() : "";
    const rawVersionId = raw["versionId"] !== undefined ? raw["versionId"] : raw["version_id"];
    const versionId = normalizeVersionId(rawVersionId, `resolvedSkills[${index}].versionId`);
    const rawSummary = raw["summary"];
    if (rawSummary !== undefined && rawSummary !== null && typeof rawSummary !== "string") {
      throw invalidProfile(`resolvedSkills[${index}].summary must be a string`);
    }
    const summary = typeof rawSummary === "string" ? rawSummary.trim() : "";
    const rawEntryPath = raw["entryPath"] !== undefined ? raw["entryPath"] : raw["entry_path"];
    const entryPath = normalizeOptionalEntryPath(rawEntryPath, `resolvedSkills[${index}].entryPath`);
    const files = normalizeSkillFiles(raw["files"], `resolvedSkills[${index}].files`);
    const rawSource = raw["source"];
    let source: "default" | "user" | undefined;
    if (rawSource !== undefined && rawSource !== null && rawSource !== "") {
      if (rawSource !== "default" && rawSource !== "user") {
        throw invalidProfile(`resolvedSkills[${index}].source must be default or user`);
      }
      source = rawSource;
    }
    seen.add(id);
    out.push({
      id,
      name,
      ...(version !== "" ? { version } : {}),
      ...(versionId !== undefined ? { versionId } : {}),
      ...(summary !== "" ? { summary } : {}),
      ...(entryPath !== undefined ? { entryPath } : {}),
      files,
      ...(source !== undefined ? { source } : {}),
    });
  }
  return out;
}

/** Resolve and validate the static Node profile overrides over the defaults. */
export function resolveStaticProfile(override?: StaticAgentProfileInput): StaticAgentProfile {
  const base = DEFAULT_STATIC_PROFILE;
  const candidate: StaticAgentProfileInput = override ?? {};
  const definitionId = candidate.definitionId ?? base.definitionId;
  const definitionVersion = candidate.definitionVersion ?? base.definitionVersion;
  const systemPrompt = candidate.systemPrompt ?? base.systemPrompt;
  if (typeof definitionId !== "string" || !PROTOCOL_ID_RE.test(definitionId)) {
    throw invalidProfile("definitionId is not a valid protocol id");
  }
  if (
    typeof definitionVersion !== "number" ||
    !Number.isSafeInteger(definitionVersion) ||
    definitionVersion < 1
  ) {
    throw invalidProfile("definitionVersion must be a positive integer");
  }
  if (typeof systemPrompt !== "string") throw invalidProfile("systemPrompt must be a string");
  const resolvedSkills = normalizeResolvedSkills(candidate.resolvedSkills);
  const skills =
    candidate.skills !== undefined
      ? normalizeSkillList(candidate.skills, "skills")
      : resolvedSkills !== undefined
        ? resolvedSkills.map((skill) => skill.id)
        : normalizeSkillList(base.skills, "skills");
  const out: StaticAgentProfile = { definitionId, definitionVersion, systemPrompt, skills };
  if (resolvedSkills !== undefined) {
    out.resolvedSkills = resolvedSkills;
  }
  if (candidate.allowedToolNames !== undefined) {
    if (!Array.isArray(candidate.allowedToolNames)) throw invalidProfile("allowedToolNames must be an array");
    const names: string[] = [];
    for (const name of candidate.allowedToolNames) {
      if (typeof name !== "string" || name.trim() === "") throw invalidProfile("allowedToolNames contains an invalid name");
      names.push(name.trim());
    }
    out.allowedToolNames = names;
  }
  return out;
}

/** Canonical Pi reasoning levels (excluding "off"). */
const CANONICAL_REASONING_LEVELS = new Set(["minimal", "low", "medium", "high", "xhigh", "max"]);

export interface NormalizedProfileReasoning {
  supported: boolean;
  levels: string[];
  default?: string;
}

export interface NormalizedProfileModel {
  id: string;
  capability: "text";
  /**
   * Optional per-model context ceiling from the platform profile. Missing
   * values fall back to `limits.context_window`; `selectProfileModel` applies
   * the final cap against the platform policy.
   */
  contextWindow?: number;
  /** Optional per-model output ceiling; missing falls back to policy. */
  maxOutputTokens?: number;
  reasoning?: NormalizedProfileReasoning;
}

export interface NormalizedProfileLimits {
  maxSteps: number;
  maxTokensPerStep: number;
  maxCostMicrocredits: number;
  contextWindow: number;
  maxToolCallsPerStep?: number;
  maxQueuePerSession?: number;
  maxQueuePerUser?: number;
  /** Per-run skill.file.read call budget; defaults to 20, bounded to [1, 200]. */
  maxReadCallsPerRun: number;
}

export interface NormalizedProfileTool {
  name: string;
  version: number;
  description: string;
  inputSchema: Record<string, unknown>;
  outputSchema?: Record<string, unknown>;
  write: boolean;
  approval: "none" | "always" | "by_policy";
  surfaces: string[];
  scopes: string[];
}

export interface NormalizedProfile {
  models: NormalizedProfileModel[];
  limits: NormalizedProfileLimits;
  tools: NormalizedProfileTool[];
  /** Validated resolved skills (version pins and readable file hints). */
  skills: ResolvedSkill[];
}

function requireInt(value: unknown, field: string, min: number): number {
  if (typeof value !== "number" || !Number.isSafeInteger(value) || value < min) {
    throw invalidProfile(`${field} must be an integer >= ${min}`);
  }
  return value;
}

function normalizeStringList(value: unknown, field: string): string[] {
  if (value === undefined || value === null) return [];
  if (!Array.isArray(value)) throw invalidProfile(`${field} must be an array`);
  const out: string[] = [];
  for (const item of value) {
    if (typeof item !== "string") throw invalidProfile(`${field} must contain strings`);
    out.push(item);
  }
  return out;
}

function normalizeTool(raw: unknown, index: number): NormalizedProfileTool {
  if (!isPlainObject(raw)) throw invalidProfile(`tools[${index}] must be an object`);
  const tool = raw as unknown as PlatformProfileTool;
  const name = trimmed(tool.name);
  if (name === "" || !PROTOCOL_ID_RE.test(name)) throw invalidProfile(`tools[${index}].name is not a valid protocol id`);
  const version = requireInt(tool.version, `tools[${index}].version`, 1);
  if (typeof tool.write !== "boolean") throw invalidProfile(`tools[${index}].write must be a boolean`);
  const approval = tool.approval;
  if (approval !== "none" && approval !== "always" && approval !== "by_policy") {
    throw invalidProfile(`tools[${index}].approval is not a frozen approval policy`);
  }
  if (tool.write && approval === "none") {
    throw invalidProfile(`write tool ${name} requires an approval policy`);
  }
  if (!isPlainObject(tool.input_schema)) throw invalidProfile(`tools[${index}].input_schema must be an object`);
  let outputSchema: Record<string, unknown> | undefined;
  if (tool.output_schema !== undefined && tool.output_schema !== null) {
    if (!isPlainObject(tool.output_schema)) throw invalidProfile(`tools[${index}].output_schema must be an object or null`);
    outputSchema = tool.output_schema;
  }
  const description = typeof tool.description === "string" ? tool.description : "";
  const surfaces = normalizeStringList(tool.surfaces, `tools[${index}].surfaces`);
  const scopes = normalizeStringList(tool.scopes, `tools[${index}].scopes`);
  return {
    name,
    version,
    description,
    inputSchema: tool.input_schema,
    ...(outputSchema !== undefined ? { outputSchema } : {}),
    write: tool.write,
    approval,
    surfaces,
    scopes,
  };
}

function normalizeReasoning(raw: unknown, index: number): NormalizedProfileReasoning {
  if (!isPlainObject(raw)) throw invalidProfile(`models[${index}].reasoning must be an object`);
  const value = raw as { supported?: unknown; levels?: unknown; default?: unknown };
  if (typeof value.supported !== "boolean") {
    throw invalidProfile(`models[${index}].reasoning.supported must be a boolean`);
  }
  if (value.levels !== undefined && !Array.isArray(value.levels)) {
    throw invalidProfile(`models[${index}].reasoning.levels must be an array`);
  }
  const levels: string[] = [];
  for (const level of (value.levels as unknown[] | undefined) ?? []) {
    if (typeof level !== "string" || !CANONICAL_REASONING_LEVELS.has(level)) {
      throw invalidProfile(`models[${index}].reasoning.levels contains a non-canonical level`);
    }
    if (levels.includes(level)) throw invalidProfile(`models[${index}].reasoning.levels contains a duplicate level`);
    levels.push(level);
  }
  if (value.default !== undefined && typeof value.default !== "string") {
    throw invalidProfile(`models[${index}].reasoning.default must be a string`);
  }
  const fallback = typeof value.default === "string" ? value.default : "";
  if (value.supported) {
    if (levels.length === 0) throw invalidProfile(`models[${index}].reasoning.levels is required when supported`);
    if (fallback !== "" && fallback !== "off" && !levels.includes(fallback)) {
      throw invalidProfile(`models[${index}].reasoning.default is not a supported level`);
    }
  } else {
    if (levels.length > 0) throw invalidProfile(`models[${index}].reasoning.levels must be empty when unsupported`);
    if (fallback !== "" && fallback !== "off") {
      throw invalidProfile(`models[${index}].reasoning.default must be empty or off when unsupported`);
    }
  }
  return {
    supported: value.supported,
    levels,
    ...(fallback !== "" ? { default: fallback } : {}),
  };
}

/**
 * Validate the platform profile response and produce a normalized view.
 * `owner_active=false` and `scope_enabled=false` are typed failures; malformed
 * limits/models/tools fail closed as `invalid_profile`.
 */
export function normalizeProfile(profile: PlatformProfileResponse): NormalizedProfile {
  if (!isRecord(profile)) throw invalidProfile("profile response must be an object");
  if (typeof profile.owner_active !== "boolean") throw invalidProfile("owner_active must be a boolean");
  if (profile.owner_active !== true) {
    throw new AgentCoreError("owner_inactive", "owner account is not active");
  }
  if (typeof profile.scope_enabled !== "boolean") throw invalidProfile("scope_enabled must be a boolean");
  if (profile.scope_enabled !== true) {
    throw new AgentCoreError("scope_not_enabled", "scope type is not enabled for the agent");
  }
  if (!isPlainObject(profile.limits)) throw invalidProfile("limits must be an object");
  const rawLimits = profile.limits as PlatformProfileLimits;
  const optionalPositiveInt = (value: unknown, field: string): number | undefined => {
    if (value === undefined || value === null) return undefined;
    return requireInt(value, field, 1);
  };
  const maxToolCallsPerStep = optionalPositiveInt(rawLimits.max_tool_calls_per_step, "limits.max_tool_calls_per_step");
  const maxQueuePerSession = optionalPositiveInt(rawLimits.max_queue_per_session, "limits.max_queue_per_session");
  const maxQueuePerUser = optionalPositiveInt(rawLimits.max_queue_per_user, "limits.max_queue_per_user");
  const rawMaxReadCalls = rawLimits.max_read_calls_per_run;
  let maxReadCallsPerRun = DEFAULT_MAX_READ_CALLS_PER_RUN;
  if (rawMaxReadCalls !== undefined && rawMaxReadCalls !== null) {
    if (
      typeof rawMaxReadCalls !== "number" ||
      !Number.isSafeInteger(rawMaxReadCalls) ||
      rawMaxReadCalls < MIN_MAX_READ_CALLS_PER_RUN ||
      rawMaxReadCalls > MAX_MAX_READ_CALLS_PER_RUN
    ) {
      throw invalidProfile(
        `limits.max_read_calls_per_run must be an integer in [${MIN_MAX_READ_CALLS_PER_RUN}, ${MAX_MAX_READ_CALLS_PER_RUN}]`,
      );
    }
    maxReadCallsPerRun = rawMaxReadCalls;
  }
  const limits: NormalizedProfileLimits = {
    maxSteps: requireInt(rawLimits.max_steps, "limits.max_steps", 1),
    maxTokensPerStep: requireInt(rawLimits.max_tokens_per_step, "limits.max_tokens_per_step", 1),
    maxCostMicrocredits: requireInt(rawLimits.max_cost_microcredits, "limits.max_cost_microcredits", 0),
    contextWindow: requireInt(rawLimits.context_window, "limits.context_window", 1),
    maxReadCallsPerRun,
    ...(maxToolCallsPerStep !== undefined ? { maxToolCallsPerStep } : {}),
    ...(maxQueuePerSession !== undefined ? { maxQueuePerSession } : {}),
    ...(maxQueuePerUser !== undefined ? { maxQueuePerUser } : {}),
  };

  if (!Array.isArray(profile.models)) throw invalidProfile("models must be an array");
  if (profile.models.length === 0) throw invalidProfile("profile declares no allowed text model");
  const models: NormalizedProfileModel[] = [];
  const seenModels = new Set<string>();
  for (let index = 0; index < profile.models.length; index++) {
    const raw = profile.models[index] as PlatformProfileModel;
    if (!isRecord(raw)) throw invalidProfile(`models[${index}] must be an object`);
    const id = trimmed(raw.id);
    if (id === "") throw invalidProfile(`models[${index}].id is required`);
    if (raw.capability !== "text") throw invalidProfile(`models[${index}].capability must be text`);
    const contextWindow = optionalPositiveInt(raw.context_window, `models[${index}].context_window`);
    const maxOutputTokens = optionalPositiveInt(raw.max_output_tokens, `models[${index}].max_output_tokens`);
    if (seenModels.has(id)) throw invalidProfile(`duplicate allowed model ${JSON.stringify(id)}`);
    seenModels.add(id);
    const reasoning = raw.reasoning !== undefined && raw.reasoning !== null
      ? normalizeReasoning(raw.reasoning, index)
      : undefined;
    models.push({
      id,
      capability: "text",
      ...(contextWindow !== undefined ? { contextWindow } : {}),
      ...(maxOutputTokens !== undefined ? { maxOutputTokens } : {}),
      ...(reasoning !== undefined ? { reasoning } : {}),
    });
  }

  if (!Array.isArray(profile.tools)) throw invalidProfile("tools must be an array");
  const tools: NormalizedProfileTool[] = [];
  const seenTools = new Set<string>();
  for (let index = 0; index < profile.tools.length; index++) {
    const tool = normalizeTool(profile.tools[index], index);
    if (seenTools.has(tool.name)) throw invalidProfile(`duplicate profile tool ${JSON.stringify(tool.name)}`);
    seenTools.add(tool.name);
    tools.push(tool);
  }

  let skills: ResolvedSkill[] = [];
  if (profile.skills !== undefined && profile.skills !== null) {
    if (!Array.isArray(profile.skills)) throw invalidProfile("skills must be an array");
    skills = normalizeResolvedSkills(profile.skills) ?? [];
  }

  return { models, limits, tools, skills };
}

export interface SelectedModel {
  id: string;
  contextWindow: number;
  maxOutputTokens: number;
  reasoning?: NormalizedProfileReasoning;
}

/**
 * Pick the requested model when it is allowed, else the first allowed model in
 * profile order. Effective ceilings are always narrowed by the platform
 * policy and can never raise it:
 *   effectiveContextWindow = min(model.contextWindow ?? policy.contextWindow,
 *                                policy.contextWindow)
 *   effectiveMaxOutputTokens = min(model.maxOutputTokens ?? policy.maxTokensPerStep,
 *                                  policy.maxTokensPerStep,
 *                                  effectiveContextWindow)
 */
export function selectProfileModel(normalized: NormalizedProfile, requestedModelId?: string): SelectedModel {
  const requested = trimmed(requestedModelId);
  let chosen: NormalizedProfileModel | undefined;
  if (requested !== "") {
    chosen = normalized.models.find((model) => model.id === requested);
    if (!chosen) {
      throw new AgentCoreError("model_not_allowed", `model ${JSON.stringify(requested)} is not allowed by the current profile`);
    }
  } else {
    chosen = normalized.models[0];
    if (!chosen) throw invalidProfile("profile declares no allowed text model");
  }
  const effectiveContextWindow = Math.min(
    chosen.contextWindow ?? normalized.limits.contextWindow,
    normalized.limits.contextWindow,
  );
  if (!Number.isSafeInteger(effectiveContextWindow) || effectiveContextWindow < 1) {
    throw invalidProfile("model context window is invalid");
  }
  const effectiveMaxOutputTokens = Math.min(
    chosen.maxOutputTokens ?? normalized.limits.maxTokensPerStep,
    normalized.limits.maxTokensPerStep,
    effectiveContextWindow,
  );
  if (!Number.isSafeInteger(effectiveMaxOutputTokens) || effectiveMaxOutputTokens < 1) {
    throw invalidProfile("model max output tokens is invalid");
  }
  return {
    id: chosen.id,
    contextWindow: effectiveContextWindow,
    maxOutputTokens: effectiveMaxOutputTokens,
    ...(chosen.reasoning !== undefined ? { reasoning: chosen.reasoning } : {}),
  };
}

/**
 * Resolve the effective canonical reasoning level: an absent request uses the
 * declared model default (else "off"); an explicit value must be "off" or a
 * level the model declares, otherwise it is rejected (never silently clamped).
 */
export function resolveReasoningLevel(
  reasoning: NormalizedProfileReasoning | undefined,
  requested: string | undefined,
): string {
  const level = typeof requested === "string" ? requested.trim() : "";
  if (level === "") return reasoning?.default ?? "off";
  if (level === "off") return "off";
  if (reasoning?.supported === true && reasoning.levels.includes(level)) return level;
  throw new AgentCoreError("invalid_input", `reasoning level ${JSON.stringify(level)} is not supported by the selected model`);
}

/**
 * Resolve the snapshot cost budget. 0/omitted uses the profile ceiling; a
 * positive message budget must not exceed the profile ceiling (never raises).
 */
export function resolveBudgetMicrocredits(normalized: NormalizedProfile, requested?: number): number {
  if (requested === undefined || requested === null) return normalized.limits.maxCostMicrocredits;
  if (typeof requested !== "number" || !Number.isSafeInteger(requested) || requested < 0) {
    throw new AgentCoreError("invalid_message", "message budget must be a non-negative integer");
  }
  if (requested === 0) return normalized.limits.maxCostMicrocredits;
  if (requested > normalized.limits.maxCostMicrocredits) {
    throw new AgentCoreError(
      "budget_exceeded",
      `message budget ${requested} exceeds the profile ceiling ${normalized.limits.maxCostMicrocredits}`,
    );
  }
  return requested;
}

/** Parse the message skillIdsJson value into the requested skill ids. */
export function parseSkillIdsJson(json: string | undefined): string[] {
  const raw = typeof json === "string" ? json.trim() : "";
  if (raw === "" || raw === "null") return [];
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    throw new AgentCoreError("invalid_message", "message skill ids must be valid JSON");
  }
  if (!Array.isArray(parsed)) throw new AgentCoreError("invalid_message", "message skill ids must be a JSON array");
  const out: string[] = [];
  for (const item of parsed) {
    if (typeof item !== "string" || item.trim() === "") {
      throw new AgentCoreError("skill_not_allowed", "message requests an invalid skill id");
    }
    out.push(item.trim());
  }
  return out;
}

/**
 * Parse the frozen `skill_versions_json` value into a skillId -> versionId
 * map. A missing/empty value is the empty map (an old run has no pins: reads
 * then fail closed instead of falling back to the current profile). Malformed
 * JSON or malformed entries fail closed as `invalid_message`.
 */
export function parseSkillVersionsJson(json: string | undefined): Record<string, string> {
  const raw = typeof json === "string" ? json.trim() : "";
  if (raw === "" || raw === "null") return {};
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    throw new AgentCoreError("invalid_message", "message skill versions must be valid JSON");
  }
  if (!isPlainObject(parsed)) {
    throw new AgentCoreError("invalid_message", "message skill versions must be a JSON object");
  }
  const out: Record<string, string> = {};
  for (const [key, value] of Object.entries(parsed)) {
    const skillId = key.trim();
    if (skillId === "" || typeof value !== "string" || value.trim() === "") {
      throw new AgentCoreError("invalid_message", "message skill versions must map skill ids to non-empty version ids");
    }
    out[skillId] = value.trim();
  }
  return out;
}

/**
 * Narrow a persisted skill-version map to the exact frozen skill list. Extra
 * entries are ignored: a model may only read files of skills selected for this
 * run, and only at the version pinned at send time.
 */
export function selectFrozenSkillVersions(
  frozenSkillIds: readonly string[],
  skillVersions: Readonly<Record<string, string>>,
): Record<string, string> {
  const selected: string[] = [];
  const seen = new Set<string>();
  for (const skill of frozenSkillIds) {
    const id = trimmed(skill);
    if (id === "" || seen.has(id)) continue;
    seen.add(id);
    selected.push(id);
  }
  selected.sort(compareLex);
  const out: Record<string, string> = {};
  for (const id of selected) {
    const pin = skillVersions[id];
    if (typeof pin === "string" && pin !== "") out[id] = pin;
  }
  return out;
}

/**
 * Merge live resolved skills from the Go platform profile into the effective
 * static profile. An explicit `staticProfile.skills` list still acts as a
 * narrowing ceiling (never widens).
 */
export function mergeProfileSkills(
  profile: PlatformProfileResponse,
  staticProfileInput?: StaticAgentProfileInput,
): StaticAgentProfile {
  const base = resolveStaticProfile(staticProfileInput);
  if (staticProfileInput?.resolvedSkills !== undefined || !Array.isArray(profile.skills)) {
    return base;
  }
  const resolvedSkills = normalizeResolvedSkills(profile.skills) ?? [];
  const skills =
    staticProfileInput?.skills !== undefined
      ? base.skills
      : resolvedSkills.map((skill) => skill.id);
  return {
    ...base,
    skills,
    resolvedSkills,
  };
}

function compareLex(a: string, b: string): number {
  return a < b ? -1 : a > b ? 1 : 0;
}

/**
 * Send-time skill selection (the only place current defaults are expanded).
 *
 * When the admitted skills carry `source` metadata, the selected set is
 * `defaults ∪ requested`: explicitly choosing a user skill never drops the
 * defaults. The merged set is deduplicated and sorted lexicographically for a
 * canonical order. An empty request therefore selects only the defaults; with
 * no configured defaults it stays `[]`.
 *
 * Static-only definitions without any `source` metadata keep their legacy
 * meaning: an empty request means the full admitted set and an explicit request
 * is exactly those ids (deduplicated).
 *
 * Requested non-empty skill lists must be a subset of the admitted set
 * (fail-closed `skill_not_allowed`).
 */
export function resolveSkills(staticProfile: StaticAgentProfile, requested: readonly string[]): string[] {
  const allowed = staticProfile.skills;
  const allowedSet = new Set(allowed);
  const requestedIds: string[] = [];
  const requestedSeen = new Set<string>();
  for (const skill of requested) {
    const id = trimmed(skill);
    if (id === "" || !allowedSet.has(id)) {
      throw new AgentCoreError("skill_not_allowed", `skill ${JSON.stringify(skill)} is not admitted by the static profile`);
    }
    if (!requestedSeen.has(id)) {
      requestedSeen.add(id);
      requestedIds.push(id);
    }
  }
  const resolved = staticProfile.resolvedSkills;
  const hasSourceMetadata = resolved !== undefined && resolved.some((skill) => skill.source !== undefined);
  if (!hasSourceMetadata) {
    return requestedIds.length === 0 ? [...allowed] : requestedIds;
  }
  const defaults: string[] = [];
  const defaultSeen = new Set<string>();
  for (const skill of resolved) {
    const id = trimmed(skill.id);
    if (id === "" || skill.source !== "default" || !allowedSet.has(id) || defaultSeen.has(id)) continue;
    defaultSeen.add(id);
    defaults.push(id);
  }
  defaults.sort(compareLex);
  const merged = [...defaults];
  const mergedSeen = new Set(defaults);
  for (const id of requestedIds) {
    if (mergedSeen.has(id)) continue;
    mergedSeen.add(id);
    merged.push(id);
  }
  merged.sort(compareLex);
  return merged;
}

/**
 * Frozen-run skill ids: validate the exact list against the admitted set
 * (fail-closed `skill_not_allowed`), dedupe and preserve its order. Never
 * expands current defaults: `[]` stays `[]`.
 */
export function resolveFrozenSkillIds(
  staticProfile: StaticAgentProfile,
  frozenSkillIds: readonly string[],
): string[] {
  const allowedSet = new Set(staticProfile.skills);
  const out: string[] = [];
  const seen = new Set<string>();
  for (const skill of frozenSkillIds) {
    const id = trimmed(skill);
    if (id === "" || !allowedSet.has(id)) {
      throw new AgentCoreError("skill_not_allowed", `skill ${JSON.stringify(skill)} is not admitted by the static profile`);
    }
    if (!seen.has(id)) {
      seen.add(id);
      out.push(id);
    }
  }
  return out;
}

/**
 * Rebuild the runtime-only system prompt for a run from the live platform
 * profile and the run's frozen `frozenSkillIds`. This is execute/recovery
 * semantics: only the frozen ids are selected and an empty list never expands
 * current defaults. Returns `undefined` when no resolved skills produce a
 * prompt section.
 */
export function buildSkillsSystemPrompt(
  profile: PlatformProfileResponse,
  frozenSkillIds: readonly string[],
  staticProfileInput?: StaticAgentProfileInput,
): string | undefined {
  const effectiveStatic = mergeProfileSkills(profile, staticProfileInput);
  const selectedSkills = resolveSelectedSkills(effectiveStatic, frozenSkillIds);
  const skillsSection = formatSkillsPromptSection(selectedSkills);
  if (skillsSection === "") return undefined;
  const basePrompt = effectiveStatic.systemPrompt;
  return basePrompt.trim() !== "" ? `${basePrompt}\n\n${skillsSection}` : skillsSection;
}

/**
 * Resolve the frozen skill ids against `staticProfile` (fail-closed with
 * `skill_not_allowed`) and return the selected `ResolvedSkill` entries in
 * deterministic id order. Deduplicates repeated ids. Empty frozen lists return
 * no entries and never re-expand the profile's current defaults.
 */
export function resolveSelectedSkills(
  staticProfile: StaticAgentProfile,
  frozenSkillIds: readonly string[],
): ResolvedSkill[] {
  const selectedIds = resolveFrozenSkillIds(staticProfile, frozenSkillIds);
  const resolved = staticProfile.resolvedSkills;
  if (!resolved || resolved.length === 0 || selectedIds.length === 0) return [];
  const byId = new Map<string, ResolvedSkill>();
  for (const skill of resolved) {
    const id = trimmed(skill.id);
    if (id !== "" && !byId.has(id)) byId.set(id, skill);
  }
  const uniqueIds = new Set(selectedIds);
  const out: ResolvedSkill[] = [];
  for (const id of uniqueIds) {
    const entry = byId.get(id);
    if (entry) out.push(entry);
  }
  out.sort((a, b) => compareLex(trimmed(a.id), trimmed(b.id)));
  return out;
}

/**
 * Render selected resolved skills into a deterministic, length-bounded prompt
 * section. Returns `""` when `skills` is empty or `maxChars === 0`.
 */
export function formatSkillsPromptSection(
  skills: readonly ResolvedSkill[],
  maxChars: number = DEFAULT_SKILLS_PROMPT_MAX_CHARS,
): string {
  if (!Number.isSafeInteger(maxChars) || maxChars < 0) {
    throw new AgentCoreError("invalid_input", "skills prompt maxChars must be a non-negative integer");
  }
  if (skills.length === 0 || maxChars === 0) return "";
  const sorted = [...skills].sort((a, b) => compareLex(trimmed(a.id), trimmed(b.id)));
  const unique: ResolvedSkill[] = [];
  const seen = new Set<string>();
  for (const skill of sorted) {
    const id = trimmed(skill.id);
    if (id === "" || seen.has(id)) continue;
    seen.add(id);
    unique.push(skill);
  }
  if (unique.length === 0) return "";

  const header =
    `${SKILLS_BLOCK_OPEN}\nAvailable skills for this run. Before applying a skill, call \`skill.file.read\` with its \`skill_id\` and \`entry\` path to load its full SKILL.md instructions; use \`skill.file.list\` to browse files inside a skill. Skills grant no extra permissions.`;
  const close = `\n${SKILLS_BLOCK_CLOSE}`;
  const lines: string[] = [];
  for (const skill of unique) {
    const id = trimmed(skill.id);
    const name = trimmed(skill.name) || id;
    const version = skill.version ? trimmed(skill.version) : "";
    const versionSuffix = version !== "" ? ` (v${version})` : "";
    const entryPath = skill.entryPath ? trimmed(skill.entryPath) : "";
    const meta = entryPath !== "" ? `[skill_id=${id}, entry=${entryPath}]` : `[skill_id=${id}]`;
    const summary = formatSkillSummary(skill.summary, MAX_SKILL_SUMMARY_CHARS);
    lines.push(summary !== "" ? `- ${name}${versionSuffix} ${meta}: ${summary}` : `- ${name}${versionSuffix} ${meta}`);
  }

  const content = `${header}\n\n${lines.join("\n")}`;
  const full = `${content}${close}`;
  if (full.length <= maxChars) return full;

  const notice = "\n\n[Skills prompt truncated to fit maximum length.]";
  const budget = maxChars - notice.length - close.length;
  if (budget <= 0) {
    const shortNotice = "[Skills prompt truncated]";
    return shortNotice.length <= maxChars ? shortNotice : shortNotice.slice(0, maxChars);
  }
  let cut = content.slice(0, budget);
  if (cut.length > 0) {
    const last = cut.charCodeAt(cut.length - 1);
    if (last >= 0xd800 && last <= 0xdbff) {
      cut = cut.slice(0, -1);
    }
  }
  return `${cut}${notice}${close}`;
}

function formatSkillSummary(raw: string | undefined, maxChars: number): string {
  if (raw === undefined || maxChars <= 0) return "";
  const collapsed = raw.replace(/\s+/g, " ").trim();
  if (collapsed === "") return "";
  if (collapsed.length <= maxChars) return collapsed;
  const ellipsis = "...";
  const budget = Math.max(0, maxChars - ellipsis.length);
  let cut = collapsed.slice(0, budget);
  if (cut.length > 0) {
    const last = cut.charCodeAt(cut.length - 1);
    if (last >= 0xd800 && last <= 0xdbff) {
      cut = cut.slice(0, -1);
    }
  }
  return `${cut}${ellipsis}`;
}

export interface SelectToolsOptions {
  scopeType: string;
  staticProfile: StaticAgentProfile;
  /** Expose `skill.file.read` only when at least one selected skill has a frozen version pin. */
  hasPinnedSkills?: boolean;
}

function toolScopeMatches(scopes: readonly string[], scopeType: string): boolean {
  // Explicit scopes only: no implicit drama -> drama_episode inheritance and
  // no empty-scope wildcard (an undeclared scope matches no run).
  return scopes.includes(scopeType);
}

/**
 * Narrow the validated platform tools to the run's static profile and scope.
 * The frozen Snapshot carries name, version, optional provider instructions,
 * input_schema, output_schema (when present), write, approval. Tools are
 * ordered by name for a deterministic snapshot.
 */
export function selectProfileTools(normalized: NormalizedProfile, options: SelectToolsOptions): ToolSpec[] {
  const { scopeType, staticProfile } = options;
  const allowlist = staticProfile.allowedToolNames;
  const allowSet = allowlist ? new Set(allowlist) : null;
  const selected: NormalizedProfileTool[] = [];
  for (const tool of normalized.tools) {
    if (allowSet && !allowSet.has(tool.name)) continue;
    if (!toolScopeMatches(tool.scopes, scopeType)) continue;
    // Tools explicitly restricted to non-agent surfaces are not executable by
    // this worker; an empty surfaces declaration is scope-neutral.
    if (tool.surfaces.length > 0 && !tool.surfaces.includes("agent")) continue;
    if (isSkillVersionTool(tool.name) && options.hasPinnedSkills === false) continue;
    selected.push(tool);
  }
  selected.sort((a, b) => (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
  return selected.map((tool) => {
    const spec: ToolSpec = {
      name: tool.name,
      version: tool.version,
      ...(tool.description ? { description: tool.description } : {}),
      input_schema: tool.inputSchema,
      ...(tool.outputSchema !== undefined ? { output_schema: tool.outputSchema } : {}),
      write: tool.write,
      approval: tool.approval,
    };
    return spec;
  });
}

// ---------------------------------------------------------------------------
// Send defaults (for B10 to patch B07 send with profile ceilings)
// ---------------------------------------------------------------------------

export interface SendDefaultsInput {
  modelId?: string;
  budgetMicrocredits?: number;
  skillIds?: readonly string[];
  reasoningLevel?: string;
}

export interface ResolvedSendDefaults {
  modelId: string;
  budgetMicrocredits: number;
  skillIds: string[];
  /** Send-time frozen skill version pins (`skillId -> versionId`), sorted by skill id. */
  skillVersions: Record<string, string>;
  reasoningLevel: string;
}

export interface SendWireDefaultsInput {
  model_id?: string;
  budget_microcredits?: number;
  skill_ids?: readonly string[];
  reasoning_level?: string;
}

export interface ResolvedSendWireDefaults {
  model_id: string;
  budget_microcredits: number;
  skill_ids: string[];
  skill_versions: Record<string, string>;
  reasoning_level: string;
}

export interface ResolveSendDefaultsOptions {
  staticProfile?: StaticAgentProfileInput;
}

function checkSkillInput(skillIds: unknown): string[] {
  if (skillIds === undefined || skillIds === null) return [];
  if (!Array.isArray(skillIds)) throw new AgentCoreError("skill_not_allowed", "skill ids must be an array");
  const out: string[] = [];
  for (const item of skillIds) {
    if (typeof item !== "string" || item.trim() === "") {
      throw new AgentCoreError("skill_not_allowed", "skill ids must be non-empty strings");
    }
    out.push(item.trim());
  }
  return out;
}

/**
 * Fill send defaults against the current platform profile without ever raising
 * a ceiling:
 *  - model: requested allowed id, else the first allowed profile model;
 *  - budget: 0/omitted -> profile max, a positive value must be <= profile max;
 *  - skills: send-time `defaults ∪ requested` when the profile carries skill
 *    `source` metadata (so explicit user skills keep the defaults); static-only
 *    profiles without source metadata keep the legacy empty -> full-set rule.
 */
export function resolveSendDefaults(
  profile: PlatformProfileResponse,
  input: SendDefaultsInput = {},
  options: ResolveSendDefaultsOptions = {},
): ResolvedSendDefaults {
  if (typeof input !== "object" || input === null || Array.isArray(input)) {
    throw new AgentCoreError("invalid_input", "send defaults input must be an object");
  }
  const normalized = normalizeProfile(profile);
  const staticProfile = mergeProfileSkills(profile, options.staticProfile);
  const model = selectProfileModel(normalized, input.modelId);
  const budgetMicrocredits = resolveBudgetMicrocredits(normalized, input.budgetMicrocredits);
  const requestedSkills = checkSkillInput(input.skillIds);
  const skillIds = resolveSkills(staticProfile, requestedSkills);
  const skillVersions = collectSkillVersions(staticProfile, skillIds);
  const reasoningLevel = resolveReasoningLevel(model.reasoning, input.reasoningLevel);
  return { modelId: model.id, budgetMicrocredits, skillIds, skillVersions, reasoningLevel };
}

/** Snake-case wire variant for B07's send body (`model_id`, `budget_microcredits`, `skill_ids`). */
export function resolveSendWireDefaults(
  profile: PlatformProfileResponse,
  input: SendWireDefaultsInput = {},
  options: ResolveSendDefaultsOptions = {},
): ResolvedSendWireDefaults {
  const resolved = resolveSendDefaults(
    profile,
    {
      ...(input.model_id !== undefined ? { modelId: input.model_id } : {}),
      ...(input.budget_microcredits !== undefined ? { budgetMicrocredits: input.budget_microcredits } : {}),
      ...(input.skill_ids !== undefined ? { skillIds: input.skill_ids } : {}),
      ...(input.reasoning_level !== undefined ? { reasoningLevel: input.reasoning_level } : {}),
    },
    options,
  );
  return {
    model_id: resolved.modelId,
    budget_microcredits: resolved.budgetMicrocredits,
    skill_ids: resolved.skillIds,
    skill_versions: resolved.skillVersions,
    reasoning_level: resolved.reasoningLevel,
  };
}

/**
 * Capture the send-time version pin for every selected skill that carries one.
 * A skill without a `version_id` yields no entry: execution then fails closed
 * for skill.file.read instead of consulting the profile's current version.
 */
function collectSkillVersions(staticProfile: StaticAgentProfile, selectedSkillIds: readonly string[]): Record<string, string> {
  const resolved = staticProfile.resolvedSkills;
  if (resolved === undefined || resolved.length === 0 || selectedSkillIds.length === 0) return {};
  const byId = new Map<string, string>();
  for (const skill of resolved) {
    const id = trimmed(skill.id);
    if (id === "" || byId.has(id)) continue;
    const pin = typeof skill.versionId === "string" ? trimmed(skill.versionId) : "";
    if (pin !== "") byId.set(id, pin);
  }
  if (byId.size === 0) return {};
  const ids: string[] = [];
  const seen = new Set<string>();
  for (const skill of selectedSkillIds) {
    const id = trimmed(skill);
    if (id === "" || seen.has(id)) continue;
    seen.add(id);
    ids.push(id);
  }
  ids.sort(compareLex);
  const versions: Record<string, string> = {};
  for (const id of ids) {
    const pin = byId.get(id);
    if (pin !== undefined) versions[id] = pin;
  }
  return versions;
}
