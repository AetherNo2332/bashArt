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
  "You are the bashArt agent. Use only the tools provided for the active scope.";

/** Default per-step context token budget (mirrors the old Go assembly constant). */
export const CONTEXT_TOKEN_BUDGET = 8192;

export interface StaticAgentProfile {
  /** Definition id frozen into every Run snapshot. */
  definitionId: string;
  /** Definition version frozen into every Run snapshot. */
  definitionVersion: number;
  /** Node-owned system prompt; never returned by the platform profile. */
  systemPrompt: string;
  /**
   * Skill ids the static definition admits. A requested skill list must be a
   * subset; an empty request means the full declared set. Default: none.
   */
  skills: readonly string[];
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
  const skills = normalizeSkillList(candidate.skills ?? base.skills, "skills");
  const out: StaticAgentProfile = { definitionId, definitionVersion, systemPrompt, skills };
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

export interface NormalizedProfileModel {
  id: string;
  capability: "text";
  contextWindow: number;
}

export interface NormalizedProfileLimits {
  maxSteps: number;
  maxTokensPerStep: number;
  maxCostMicrocredits: number;
  contextWindow: number;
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
  const limits: NormalizedProfileLimits = {
    maxSteps: requireInt(rawLimits.max_steps, "limits.max_steps", 1),
    maxTokensPerStep: requireInt(rawLimits.max_tokens_per_step, "limits.max_tokens_per_step", 1),
    maxCostMicrocredits: requireInt(rawLimits.max_cost_microcredits, "limits.max_cost_microcredits", 0),
    contextWindow: requireInt(rawLimits.context_window, "limits.context_window", 1),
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
    const contextWindow = requireInt(raw.context_window, `models[${index}].context_window`, 1);
    if (seenModels.has(id)) throw invalidProfile(`duplicate allowed model ${JSON.stringify(id)}`);
    seenModels.add(id);
    models.push({ id, capability: "text", contextWindow });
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

  return { models, limits, tools };
}

export interface SelectedModel {
  id: string;
  contextWindow: number;
  maxOutputTokens: number;
}

/**
 * Pick the requested model when it is allowed, else the first allowed model in
 * profile order. The snapshot context window is capped by the platform limit;
 * max output tokens is capped by both the platform per-step token limit and the
 * chosen model window.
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
  const contextWindow = Math.min(chosen.contextWindow, normalized.limits.contextWindow);
  if (!Number.isSafeInteger(contextWindow) || contextWindow < 1) {
    throw invalidProfile("model context window is invalid");
  }
  const maxOutputTokens = Math.min(normalized.limits.maxTokensPerStep, contextWindow);
  if (!Number.isSafeInteger(maxOutputTokens) || maxOutputTokens < 1) {
    throw invalidProfile("model max output tokens is invalid");
  }
  return { id: chosen.id, contextWindow, maxOutputTokens };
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
 * Validate requested skills against the static profile's admitted set. An
 * empty request means the full admitted set. Requested skills must be a subset.
 */
export function resolveSkills(staticProfile: StaticAgentProfile, requested: readonly string[]): string[] {
  const allowed = staticProfile.skills;
  const allowedSet = new Set(allowed);
  if (requested.length === 0) return [...allowed];
  const out: string[] = [];
  for (const skill of requested) {
    const id = trimmed(skill);
    if (id === "" || !allowedSet.has(id)) {
      throw new AgentCoreError("skill_not_allowed", `skill ${JSON.stringify(skill)} is not admitted by the static profile`);
    }
    out.push(id);
  }
  return out;
}

export interface SelectToolsOptions {
  scopeType: string;
  staticProfile: StaticAgentProfile;
}

function toolScopeMatches(scopes: readonly string[], scopeType: string): boolean {
  if (scopes.length === 0) return true;
  for (const scope of scopes) {
    if (scope === scopeType) return true;
    if (scopeType === "drama_episode" && scope === "drama") return true;
  }
  return false;
}

/**
 * Narrow the validated platform tools to the run's static profile and scope.
 * The frozen Snapshot tool shape is the Go `toolDoc`: name, version,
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
    selected.push(tool);
  }
  selected.sort((a, b) => (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
  return selected.map((tool) => {
    const spec: ToolSpec = {
      name: tool.name,
      version: tool.version,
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
}

export interface ResolvedSendDefaults {
  modelId: string;
  budgetMicrocredits: number;
  skillIds: string[];
}

export interface SendWireDefaultsInput {
  model_id?: string;
  budget_microcredits?: number;
  skill_ids?: readonly string[];
}

export interface ResolvedSendWireDefaults {
  model_id: string;
  budget_microcredits: number;
  skill_ids: string[];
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
 *  - skills: requested subset of the static profile skills, [] -> full set.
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
  const staticProfile = resolveStaticProfile(options.staticProfile);
  const model = selectProfileModel(normalized, input.modelId);
  const budgetMicrocredits = resolveBudgetMicrocredits(normalized, input.budgetMicrocredits);
  const requestedSkills = checkSkillInput(input.skillIds);
  const skillIds = resolveSkills(staticProfile, requestedSkills);
  return { modelId: model.id, budgetMicrocredits, skillIds };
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
    },
    options,
  );
  return {
    model_id: resolved.modelId,
    budget_microcredits: resolved.budgetMicrocredits,
    skill_ids: resolved.skillIds,
  };
}
