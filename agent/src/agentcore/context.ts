// B09 step context runner (ported from the old Go agentcontext runner +
// assembly step decorator).
//
// Node applies the frozen provider order returned by the platform, enforces
// the per-step token budget, deduplicates fragments by `key || id` (including
// keys delivered on earlier steps of the same run), and merges accepted
// fragments into the canonical model request's `system` string. Required
// provider errors, empty output or over-budget fragments stop the step BEFORE
// any model-step call; optional provider errors/over-budget/duplicate fragments
// are recorded as omitted and the remaining providers continue.
//
// Provider authorization and reading stay in Go; this module never authorizes
// an access and never treats a selection as a permission.

import type { ModelRequest, Snapshot } from "../frames.js";
import type {
  PlatformContextProvider,
  PlatformPort,
  PlatformScope,
} from "../platform/index.js";
import { AgentCoreError } from "./errors.js";
import {
  CONTEXT_TOKEN_BUDGET,
  resolveStaticProfile,
  type StaticAgentProfile,
  type StaticAgentProfileInput,
} from "./profile.js";
import { canonicalJson, isPlainObject, isRecord, sha256Hex, trimmed } from "./util.js";

/** Accepted, normalized context fragment. `key` is always the effective dedupe key (`key || id`). */
export interface ContextFragment {
  id: string;
  key: string;
  provider: string;
  title: string;
  text: string;
  tokens: number;
}

export type ContextOmittedReason = "optional_error" | "over_budget" | "duplicate";

export interface ContextOmitted {
  provider: string;
  key?: string;
  reason: ContextOmittedReason;
}

export interface ContextRunOptions {
  tokenBudget?: number;
  /** Keys already delivered before this attempt (same-run earlier steps / restored attempt). */
  seen?: readonly string[];
}

export interface ContextRunOutcome {
  /** Accepted fragments in provider/fragment acceptance order. */
  fragments: ContextFragment[];
  omitted: ContextOmitted[];
  used: number;
  limit: number;
  /** Declared provider names in response/declared order (trimmed). */
  providerOrder: string[];
}

export interface ContextRunResult extends ContextRunOutcome {
  /** Context block rendered from fragments ordered by declared provider then id. */
  systemBlock: string;
}

export interface ContextSelection {
  id: string;
  kind: string;
  ref: string;
}

function contextInputError(message: string): AgentCoreError {
  return new AgentCoreError("context_invalid_input", message);
}

function contextResponseError(message: string): AgentCoreError {
  return new AgentCoreError("context_invalid_response", message);
}

function requireTokenBudget(value: number | undefined): number {
  const budget = value ?? CONTEXT_TOKEN_BUDGET;
  if (typeof budget !== "number" || !Number.isSafeInteger(budget) || budget <= 0) {
    throw contextInputError("context token budget must be a positive integer");
  }
  return budget;
}

function normalizeSeen(seen: readonly string[] | undefined): Set<string> {
  const out = new Set<string>();
  if (seen === undefined) return out;
  if (!Array.isArray(seen)) throw contextInputError("seen keys must be an array");
  for (const key of seen) {
    if (typeof key !== "string" || key.trim() === "") throw contextInputError("seen keys must be non-empty strings");
    out.add(key);
  }
  return out;
}

interface EffectiveFragment {
  id: string;
  key: string;
  provider: string;
  title: string;
  text: string;
  tokens: number;
}

function parseFragment(raw: unknown, providerName: string): EffectiveFragment | null {
  if (!isPlainObject(raw)) return null;
  const rawId = raw["id"];
  const rawKey = raw["key"];
  const rawProvider = raw["provider"];
  const rawTitle = raw["title"];
  const rawText = raw["text"];
  const rawTokens = raw["tokens"];
  if (typeof rawId !== "string" || rawId.trim() === "") return null;
  if (rawKey !== undefined && rawKey !== null && typeof rawKey !== "string") return null;
  if (rawText !== undefined && rawText !== null && typeof rawText !== "string") return null;
  if (rawTitle !== undefined && rawTitle !== null && typeof rawTitle !== "string") return null;
  if (rawProvider !== undefined && rawProvider !== null && typeof rawProvider !== "string") return null;
  let tokens = 0;
  if (rawTokens !== undefined && rawTokens !== null) {
    if (typeof rawTokens !== "number" || !Number.isSafeInteger(rawTokens) || rawTokens < 0) return null;
    tokens = rawTokens;
  }
  const key = rawKey === undefined || rawKey === null || rawKey === "" ? rawId : rawKey;
  if (key.trim() === "") return null;
  const provider = rawProvider === undefined || rawProvider === null || rawProvider === "" ? providerName : rawProvider;
  return {
    id: rawId,
    key,
    provider,
    title: typeof rawTitle === "string" ? rawTitle : "",
    text: typeof rawText === "string" ? rawText : "",
    tokens,
  };
}

/**
 * Pure runner over already-fetched platform provider results (or providers
 * returned by `platform.contextFetch`). Applies the frozen rules in declared
 * order: required provider error/empty/invalid/over-budget fail the step;
 * optional error/over-budget/duplicate are omitted; fragments are deduped by
 * `key || id` and charged against the token budget.
 */
export function runContextProviders(
  providers: readonly PlatformContextProvider[],
  options: ContextRunOptions = {},
): ContextRunOutcome {
  const limit = requireTokenBudget(options.tokenBudget);
  const seen = normalizeSeen(options.seen);
  if (!Array.isArray(providers)) throw contextResponseError("providers must be an array");
  const names = new Set<string>();
  const providerOrder: string[] = [];
  for (let index = 0; index < providers.length; index++) {
    const provider = providers[index];
    if (!isPlainObject(provider)) throw contextResponseError(`providers[${index}] must be an object`);
    const name = provider.name;
    if (typeof name !== "string" || name.trim() === "") throw contextResponseError(`providers[${index}].name is required`);
    if (names.has(name.trim())) throw contextResponseError(`duplicate context provider ${JSON.stringify(name)}`);
    names.add(name.trim());
    providerOrder.push(name.trim());
  }

  const fragments: ContextFragment[] = [];
  const omitted: ContextOmitted[] = [];
  let used = 0;

  for (let index = 0; index < providers.length; index++) {
    const provider = providers[index]!;
    const name = provider.name;
    const requirement = provider.requirement;
    if (requirement !== "required" && requirement !== "optional") {
      throw contextResponseError(`provider ${JSON.stringify(name)} has an unknown requirement`);
    }
    const required = requirement === "required";
    const failed = (message: string): never => {
      throw new AgentCoreError("context_required_error", message, { provider: name, index });
    };

    if (provider.error !== null && provider.error !== undefined) {
      if (required) failed(`required context provider ${JSON.stringify(name)} failed`);
      omitted.push({ provider: name, reason: "optional_error" });
      continue;
    }
    if (!Array.isArray(provider.fragments)) {
      if (required) failed(`required context provider ${JSON.stringify(name)} returned invalid fragments`);
      omitted.push({ provider: name, reason: "optional_error" });
      continue;
    }
    if (provider.fragments.length === 0) {
      if (required) {
        throw new AgentCoreError("context_required_missing", `required context provider ${JSON.stringify(name)} returned no fragments`, {
          provider: name,
          index,
        });
      }
      continue;
    }

    let optionalAborted = false;
    for (const raw of provider.fragments) {
      if (optionalAborted) break;
      const fragment = parseFragment(raw, name);
      if (fragment === null) {
        if (required) {
          throw new AgentCoreError("context_invalid_fragment", `required context provider ${JSON.stringify(name)} returned an invalid fragment`, {
            provider: name,
            index,
          });
        }
        omitted.push({ provider: name, reason: "optional_error" });
        optionalAborted = true;
        continue;
      }
      if (seen.has(fragment.key)) {
        omitted.push({ provider: name, key: fragment.key, reason: "duplicate" });
        continue;
      }
      if (used + fragment.tokens > limit) {
        if (required) {
          throw new AgentCoreError(
            "context_budget_exceeded",
            `required context fragment ${JSON.stringify(fragment.key)} exceeds the step context budget`,
            { provider: name, index, key: fragment.key },
          );
        }
        omitted.push({ provider: name, key: fragment.key, reason: "over_budget" });
        continue;
      }
      seen.add(fragment.key);
      used += fragment.tokens;
      fragments.push({ ...fragment });
    }
    if (optionalAborted) continue;
  }

  return { fragments, omitted, used, limit, providerOrder };
}

export function providerRankFromOrder(providerOrder: readonly string[]): Map<string, number> {
  const rank = new Map<string, number>();
  for (let index = 0; index < providerOrder.length; index++) {
    const name = providerOrder[index];
    if (name !== undefined && !rank.has(name.trim())) rank.set(name.trim(), index);
  }
  return rank;
}

/**
 * Merge accepted fragments over previously delivered ones: same fragment `id`
 * replaces in place, new ids append, and the set is ordered by declared
 * provider rank then provider/id/key so rendering is stable across steps.
 */
export function mergeContextFragments(
  prior: readonly ContextFragment[],
  accepted: readonly ContextFragment[],
  providerRank: ReadonlyMap<string, number>,
): ContextFragment[] {
  const byId = new Map<string, ContextFragment>();
  for (const fragment of prior) byId.set(fragment.id, fragment);
  for (const fragment of accepted) byId.set(fragment.id, fragment);
  const rankOf = (fragment: ContextFragment): number => providerRank.get(trimmed(fragment.provider)) ?? providerRank.size + 1;
  return [...byId.values()].sort((a, b) => {
    const ra = rankOf(a);
    const rb = rankOf(b);
    if (ra !== rb) return ra - rb;
    if (a.provider !== b.provider) return a.provider < b.provider ? -1 : 1;
    if (a.id !== b.id) return a.id < b.id ? -1 : 1;
    if (a.key !== b.key) return a.key < b.key ? -1 : 1;
    return 0;
  });
}

export const CONTEXT_BLOCK_OPEN = "[bashart-step-context]";
export const CONTEXT_BLOCK_CLOSE = "[/bashart-step-context]";

/** Deterministic context block injected into the system prompt (old Go renderer). */
export function renderContextBlock(fragments: readonly ContextFragment[]): string {
  if (fragments.length === 0) return "";
  let out = `${CONTEXT_BLOCK_OPEN}\nRead-only context assembled for this step. It carries no authority; tools still authorize every call.`;
  for (const fragment of fragments) {
    const title = trimmed(fragment.title) !== "" ? trimmed(fragment.title) : fragment.id;
    out += `\n\n## ${title}`;
    const provider = trimmed(fragment.provider);
    if (provider !== "") out += ` (${provider})`;
    out += `\n${fragment.text}`;
  }
  out += `\n${CONTEXT_BLOCK_CLOSE}`;
  return out;
}

function effectiveBlock(fragmentsOrBlock: readonly ContextFragment[] | string): string {
  return typeof fragmentsOrBlock === "string" ? fragmentsOrBlock : renderContextBlock(fragmentsOrBlock);
}

function setRequestSystem(request: ModelRequest, system: string): ModelRequest {
  if (Object.prototype.hasOwnProperty.call(request, "system") && "system" in request) {
    // Replace the value in place so non-system key order stays identical.
    const out: ModelRequest = { ...request, system };
    return out;
  }
  return { ...request, system };
}

function combinedSystem(base: string | undefined, block: string): string {
  const baseTrim = typeof base === "string" ? base.trim() : "";
  if (block === "") return base ?? "";
  return baseTrim !== "" ? `${base}\n\n${block}` : block;
}

/**
 * Appends the context block to the canonical request's system string. Every
 * non-system field is carried by reference/same value and key order is kept;
 * with no fragments (or an empty block) the SAME request reference is returned.
 */
export function injectContextIntoRequest(
  request: ModelRequest,
  fragmentsOrBlock: readonly ContextFragment[] | string,
): ModelRequest {
  if (!isRecord(request)) throw contextInputError("model request must be an object");
  const block = effectiveBlock(fragmentsOrBlock);
  if (block === "") return request;
  const base = typeof request.system === "string" ? request.system : "";
  return setRequestSystem(request, combinedSystem(base, block));
}

const JSON_WS = new Set([" ", "\t", "\n", "\r"]);

interface RawProperty {
  key: string;
  valueStart: number;
  valueEnd: number;
}

function scanTopLevelObject(json: string): { closeIndex: number; properties: RawProperty[]; hasProperties: boolean } {
  let i = 0;
  while (i < json.length && JSON_WS.has(json[i]!)) i++;
  if (json[i] !== "{") throw new Error("not an object");
  i++;
  const properties: RawProperty[] = [];
  while (i < json.length) {
    while (i < json.length && JSON_WS.has(json[i]!)) i++;
    if (json[i] === "}") return { closeIndex: i, properties, hasProperties: properties.length > 0 };
    if (json[i] !== '"') throw new Error("expected key");
    const keyStart = i;
    i++;
    while (i < json.length && json[i] !== '"') {
      if (json[i] === "\\") i++;
      i++;
    }
    if (i >= json.length) throw new Error("unterminated key");
    i++;
    const key = JSON.parse(json.slice(keyStart, i)) as string;
    while (i < json.length && JSON_WS.has(json[i]!)) i++;
    if (json[i] !== ":") throw new Error("expected colon");
    i++;
    while (i < json.length && JSON_WS.has(json[i]!)) i++;
    const valueStart = i;
    let depth = 0;
    let inString = false;
    while (i < json.length) {
      const ch = json[i]!;
      if (inString) {
        if (ch === "\\") i++;
        else if (ch === '"') inString = false;
        i++;
        continue;
      }
      if (ch === '"') {
        inString = true;
        i++;
        continue;
      }
      if (ch === "{" || ch === "[") {
        depth++;
        i++;
        continue;
      }
      if (ch === "}" || ch === "]") {
        if (depth === 0) break;
        depth--;
        i++;
        continue;
      }
      if (ch === "," && depth === 0) break;
      i++;
    }
    const valueEnd = i;
    properties.push({ key, valueStart, valueEnd });
    while (i < json.length && JSON_WS.has(json[i]!)) i++;
    if (json[i] === ",") {
      i++;
      continue;
    }
    if (json[i] === "}") return { closeIndex: i, properties, hasProperties: true };
    throw new Error("expected comma or end");
  }
  throw new Error("unterminated object");
}

/**
 * Byte-preserving JSON variant of `injectContextIntoRequest`: only the
 * top-level `system` value is replaced/inserted; all other property bytes are
 * kept verbatim. With no fragments (or an empty block) the same JSON string is
 * returned unchanged. The request must be a JSON object whose optional
 * `system` field is a string.
 */
export function injectContextIntoRequestJson(
  requestJson: string,
  fragmentsOrBlock: readonly ContextFragment[] | string,
): string {
  if (typeof requestJson !== "string" || requestJson.trim() === "") {
    throw contextInputError("model request JSON must be a non-empty string");
  }
  let parsed: unknown;
  try {
    parsed = JSON.parse(requestJson);
  } catch {
    throw contextInputError("model request JSON is not valid JSON");
  }
  if (!isPlainObject(parsed)) throw contextInputError("model request JSON must be an object");
  if (parsed["system"] !== undefined && typeof parsed["system"] !== "string") {
    throw contextInputError("model request system must be a string");
  }
  const block = effectiveBlock(fragmentsOrBlock);
  if (block === "") return requestJson;
  let layout: { closeIndex: number; properties: RawProperty[]; hasProperties: boolean };
  try {
    layout = scanTopLevelObject(requestJson);
  } catch {
    throw contextInputError("model request JSON must be a single object");
  }
  // JSON.parse keeps the last duplicate key; find the last matching "system".
  let systemProp: RawProperty | undefined;
  for (const property of layout.properties) {
    if (property.key === "system") systemProp = property;
  }
  const base = typeof parsed["system"] === "string" ? (parsed["system"] as string) : "";
  const newSystem = combinedSystem(base, block);
  const encoded = JSON.stringify(newSystem);
  if (systemProp) {
    return `${requestJson.slice(0, systemProp.valueStart)}${encoded}${requestJson.slice(systemProp.valueEnd)}`;
  }
  const insert = `${layout.hasProperties ? "," : ""}"system":${encoded}`;
  return `${requestJson.slice(0, layout.closeIndex)}${insert}${requestJson.slice(layout.closeIndex)}`;
}

/**
 * Build the model request `system` string from the static Node profile prompt
 * plus optional context fragments. Returns the base prompt unchanged when the
 * context block is empty.
 */
export function buildModelSystemPrompt(input: {
  systemPrompt?: string;
  staticProfile?: StaticAgentProfileInput;
  fragments?: readonly ContextFragment[];
} = {}): string {
  const staticProfile = resolveStaticProfile(input.staticProfile);
  const base = input.systemPrompt ?? staticProfile.systemPrompt;
  const block = renderContextBlock(input.fragments ?? []);
  if (block === "") return base;
  return base.trim() !== "" ? `${base}\n\n${block}` : block;
}

/**
 * Ensure the request carries the static Node system prompt when it has none.
 * An existing non-blank request.system is preserved (it is the base the context
 * block is appended to); a blank/absent system is replaced by the static
 * profile prompt. With no prompt to apply the same request reference returns.
 */
export function withAgentSystemPrompt(
  request: ModelRequest,
  staticProfile?: StaticAgentProfileInput,
): ModelRequest {
  if (!isRecord(request)) throw contextInputError("model request must be an object");
  const prompt = resolveStaticProfile(staticProfile).systemPrompt;
  const existing = typeof request.system === "string" ? request.system : "";
  if (existing.trim() !== "") return request;
  if (prompt === "") return request;
  return setRequestSystem(request, prompt);
}

export interface FetchContextInput {
  platform: PlatformPort;
  ownerUserId: string;
  scope: PlatformScope;
  selections: readonly ContextSelection[];
  delegation: string;
  /** Accepted for parity with the frozen Turn; platform v1 context/fetch carries no step index. */
  stepIndex?: number;
  tokenBudget?: number;
  seen?: readonly string[];
  signal?: AbortSignal;
}

function validateSnapshotScope(snapshot: Snapshot): {
  runId: string;
  ownerUserId: string;
  scope: PlatformScope;
  selections: ContextSelection[];
} {
  if (!isRecord(snapshot)) throw contextInputError("snapshot must be an object");
  const runId = trimmed(snapshot.run_id);
  const ownerUserId = trimmed(snapshot.owner_user_id);
  if (runId === "" || ownerUserId === "") throw contextInputError("snapshot run/owner identity is incomplete");
  const scope = snapshot.scope;
  if (!isRecord(scope) || trimmed(scope.type) === "" || trimmed(scope.id) === "") {
    throw contextInputError("snapshot scope is incomplete");
  }
  const selections: ContextSelection[] = [];
  const rawSelections = snapshot.input && Array.isArray(snapshot.input.selections) ? snapshot.input.selections : [];
  for (const item of rawSelections) {
    if (
      !isRecord(item) ||
      trimmed(item.id) === "" ||
      trimmed(item.kind) === "" ||
      trimmed(item.ref) === ""
    ) {
      throw contextInputError("snapshot input selections are invalid");
    }
    selections.push({ id: item.id, kind: item.kind, ref: item.ref });
  }
  return { runId, ownerUserId, scope: { type: scope.type, id: scope.id }, selections };
}

function validateFetchInput(input: FetchContextInput): {
  platform: PlatformPort;
  ownerUserId: string;
  scope: PlatformScope;
  selections: ContextSelection[];
  delegation: string;
  tokenBudget: number;
  seen: readonly string[] | undefined;
} {
  if (!isRecord(input)) throw contextInputError("context input must be an object");
  if (!isRecord(input.platform) || typeof input.platform.contextFetch !== "function") {
    throw contextInputError("platform contextFetch port is required");
  }
  const ownerUserId = trimmed(input.ownerUserId);
  if (ownerUserId === "") throw contextInputError("ownerUserId is required");
  if (!isRecord(input.scope)) throw contextInputError("scope is required");
  const scopeType = trimmed(input.scope.type);
  const scopeId = trimmed(input.scope.id);
  if (scopeType === "" || scopeId === "") throw contextInputError("scope.type and scope.id are required");
  const delegation = trimmed(input.delegation);
  if (delegation === "") throw contextInputError("user delegation is required for context/fetch");
  if (!Array.isArray(input.selections)) throw contextInputError("selections must be an array");
  const selections: ContextSelection[] = [];
  for (const selection of input.selections) {
    if (!isRecord(selection)) throw contextInputError("each selection must be an object");
    const id = trimmed(selection.id);
    const kind = trimmed(selection.kind);
    const ref = trimmed(selection.ref);
    if (id === "" || kind === "" || ref === "") {
      throw contextInputError("every selection needs id, kind and ref");
    }
    selections.push({ id, kind, ref });
  }
  if (input.stepIndex !== undefined) {
    if (typeof input.stepIndex !== "number" || !Number.isSafeInteger(input.stepIndex) || input.stepIndex < 0) {
      throw contextInputError("stepIndex must be a non-negative integer");
    }
  }
  const tokenBudget = requireTokenBudget(input.tokenBudget);
  // Normalize/validate seen keys upfront.
  normalizeSeen(input.seen);
  return {
    platform: input.platform,
    ownerUserId,
    scope: { type: scopeType, id: scopeId },
    selections,
    delegation,
    tokenBudget,
    seen: input.seen,
  };
}

/**
 * Fetch context from the Go platform and run it through the frozen Node
 * runner. A `PlatformError` from `contextFetch` propagates unchanged so the
 * caller's platform-error classification (lease_lost/forbidden/timeout/...)
 * still applies; provider-level required failures throw a typed AgentCoreError
 * before any model-step call.
 */
export async function fetchAndRunContext(input: FetchContextInput): Promise<ContextRunResult> {
  const validated = validateFetchInput(input);
  const response = await validated.platform.contextFetch({
    ownerUserId: validated.ownerUserId,
    scope: validated.scope,
    selections: validated.selections.map((selection) => ({ ...selection })),
    delegation: validated.delegation,
    ...(input.signal ? { signal: input.signal } : {}),
  });
  if (!isRecord(response) || !Array.isArray(response.providers)) {
    throw contextResponseError("context/fetch response has no providers array");
  }
  const outcome = runContextProviders(response.providers, {
    tokenBudget: validated.tokenBudget,
    ...(validated.seen !== undefined ? { seen: validated.seen } : {}),
  });
  const rank = providerRankFromOrder(outcome.providerOrder);
  const ordered = mergeContextFragments([], outcome.fragments, rank);
  return { ...outcome, systemBlock: renderContextBlock(ordered) };
}

export interface EnrichedModelRequest {
  /** Final model request: static system prompt (when configured) + context block. */
  request: ModelRequest;
  /** All fragments delivered to this run/step so far, in render order. */
  fragments: ContextFragment[];
  omitted: ContextOmitted[];
  used: number;
  limit: number;
  cached: boolean;
  /** True when a non-empty context block was injected into `system`. */
  injected: boolean;
  /** Final `request.system` (empty string when none). */
  system: string;
}

export interface EnrichModelRequestInput {
  platform: PlatformPort;
  snapshot: Snapshot;
  request: ModelRequest;
  delegation: string;
  /** Defaults to `snapshot.owner_user_id`; when supplied it must match. */
  ownerUserId?: string;
  stepIndex?: number;
  /** Accepted for callers/tests; the cache key is owned by the stateful enricher. */
  stepId?: string;
  tokenBudget?: number;
  seen?: readonly string[];
  priorFragments?: readonly ContextFragment[];
  systemPrompt?: string;
  staticProfile?: StaticAgentProfileInput;
  signal?: AbortSignal;
}

function baseRequestFor(request: ModelRequest, staticPrompt: string): ModelRequest {
  const existing = typeof request.system === "string" ? request.system : "";
  if (existing.trim() !== "") return request;
  if (staticPrompt === "") return request;
  return setRequestSystem(request, staticPrompt);
}

function decorateRequest(baseRequest: ModelRequest, ordered: readonly ContextFragment[]): { request: ModelRequest; system: string; injected: boolean } {
  const block = renderContextBlock(ordered);
  const request = block === "" ? baseRequest : injectContextIntoRequest(baseRequest, block);
  const system = typeof request.system === "string" ? request.system : "";
  return { request, system, injected: block !== "" };
}

/**
 * One-shot step enrichment (no cross-step state): fetch context for the
 * snapshot's owner/scope/selections, merge with any prior fragments, and build
 * the decorated request. `createStepContextEnricher` is the stateful variant
 * that also caches retries and remembers delivered fragments across steps.
 */
export async function enrichModelRequest(input: EnrichModelRequestInput): Promise<EnrichedModelRequest> {
  if (!isRecord(input)) throw contextInputError("enrich input must be an object");
  if (!isRecord(input.request)) throw contextInputError("model request must be an object");
  if (!isRecord(input.snapshot)) throw contextInputError("snapshot must be an object");
  const snapshotInfo = validateSnapshotScope(input.snapshot);
  const ownerUserId = input.ownerUserId === undefined ? snapshotInfo.ownerUserId : trimmed(input.ownerUserId);
  if (ownerUserId !== snapshotInfo.ownerUserId) {
    throw contextInputError("ownerUserId does not match the frozen snapshot owner");
  }
  const staticProfile = resolveStaticProfile(input.staticProfile);
  const systemPrompt = input.systemPrompt ?? staticProfile.systemPrompt;
  if (typeof systemPrompt !== "string") throw contextInputError("systemPrompt must be a string");
  const result = await fetchAndRunContext({
    platform: input.platform,
    ownerUserId,
    scope: snapshotInfo.scope,
    selections: snapshotInfo.selections,
    delegation: input.delegation,
    ...(input.stepIndex !== undefined ? { stepIndex: input.stepIndex } : {}),
    ...(input.tokenBudget !== undefined ? { tokenBudget: input.tokenBudget } : {}),
    ...(input.seen !== undefined ? { seen: input.seen } : {}),
    ...(input.signal ? { signal: input.signal } : {}),
  });
  const rank = providerRankFromOrder(result.providerOrder);
  const merged = mergeContextFragments(input.priorFragments ?? [], result.fragments, rank);
  const baseRequest = baseRequestFor(input.request, systemPrompt);
  const decorated = decorateRequest(baseRequest, merged);
  const used = merged.reduce((sum, fragment) => sum + fragment.tokens, 0);
  return {
    request: decorated.request,
    fragments: merged,
    omitted: result.omitted,
    used,
    limit: result.limit,
    cached: false,
    injected: decorated.injected,
    system: decorated.system,
  };
}

export interface StepContextEnricherOptions {
  platform: PlatformPort;
  staticProfile?: StaticAgentProfileInput;
  tokenBudget?: number;
  now?: () => number;
  /** In-memory cache TTL for finished steps and per-run delivered fragments. Default 30m. */
  ttlMs?: number;
  maxStepRecords?: number;
  maxRunStates?: number;
}

export interface EnrichStepInput {
  snapshot: Snapshot;
  stepId: string;
  stepIndex: number;
  request: ModelRequest;
  delegation: string;
  signal?: AbortSignal;
}

export interface StepContextRecord {
  baseDigest: string;
  stepIndex: number;
  request: ModelRequest;
  fragments: ContextFragment[];
  omitted: ContextOmitted[];
  used: number;
  limit: number;
  system: string;
  injected: boolean;
  touchedAt: number;
}

export interface StepContextEnricher {
  /**
   * Decorate one model step. Retries of the same durable step (same
   * owner+run+stepId and identical base request) reuse the exact first
   * decoration without a second provider fetch; later steps of the same run
   * dedupe against earlier delivered keys and render the merged delivered set.
   */
  enrich(input: EnrichStepInput): Promise<EnrichedModelRequest>;
  /** Read one finalized step decoration for diagnostics/tests. */
  contextRecord(ownerUserId: string, runId: string, stepId: string): StepContextRecord | undefined;
  /** Forget in-memory state for one run (or everything). */
  clear(ownerUserId?: string, runId?: string): void;
}

interface RunContextState {
  fragments: ContextFragment[];
  seen: Set<string>;
  touchedAt: number;
}

const DEFAULT_CONTEXT_CACHE_TTL_MS = 30 * 60 * 1000;
const DEFAULT_MAX_STEP_RECORDS = 512;
const DEFAULT_MAX_RUN_STATES = 256;

/**
 * Stateful per-step context enricher suitable for wiring into the runtime
 * bridge `modelStep` (B10). The returned `request` is the canonical model
 * request for that step: non-system fields are identical to the worker's
 * request, the base `system` is the worker's existing system (or the static
 * Node prompt when absent), and the `[bashart-step-context]` block is appended.
 *
 * Provider authorization/fetching is delegated to `platform.contextFetch`.
 * The delivered-fragment set is memory-only (same scope as the old Go
 * assembly cache): a process restart must re-fetch context (read-only) and
 * may redeliver it; this is not a durable side effect.
 */
export function createStepContextEnricher(options: StepContextEnricherOptions): StepContextEnricher {
  if (!isRecord(options) || !isRecord(options.platform) || typeof options.platform.contextFetch !== "function") {
    throw contextInputError("step context enricher requires a platform contextFetch port");
  }
  const platform = options.platform;
  const staticProfile = resolveStaticProfile(options.staticProfile);
  const tokenBudget = requireTokenBudget(options.tokenBudget);
  const now = options.now ?? (() => Date.now());
  const ttlMs = options.ttlMs ?? DEFAULT_CONTEXT_CACHE_TTL_MS;
  const maxStepRecords = options.maxStepRecords ?? DEFAULT_MAX_STEP_RECORDS;
  const maxRunStates = options.maxRunStates ?? DEFAULT_MAX_RUN_STATES;
  if (typeof now !== "function") throw contextInputError("now must be a function");
  if (!Number.isFinite(ttlMs) || ttlMs <= 0) throw contextInputError("ttlMs must be positive");
  if (!Number.isSafeInteger(maxStepRecords) || maxStepRecords < 1) throw contextInputError("maxStepRecords must be a positive integer");
  if (!Number.isSafeInteger(maxRunStates) || maxRunStates < 1) throw contextInputError("maxRunStates must be a positive integer");

  const steps = new Map<string, StepContextRecord>();
  const runs = new Map<string, RunContextState>();
  const stepKey = (owner: string, runId: string, stepId: string): string => `${owner}\u0000${runId}\u0000${stepId}`;
  const runKey = (owner: string, runId: string): string => `${owner}\u0000${runId}`;

  const evict = (nowMs: number): void => {
    for (const [key, record] of steps) {
      if (nowMs - record.touchedAt > ttlMs) steps.delete(key);
    }
    while (steps.size > maxStepRecords) {
      let oldestKey: string | undefined;
      let oldest = Number.POSITIVE_INFINITY;
      for (const [key, record] of steps) {
        if (record.touchedAt < oldest) {
          oldest = record.touchedAt;
          oldestKey = key;
        }
      }
      if (oldestKey === undefined) break;
      steps.delete(oldestKey);
    }
    for (const [key, state] of runs) {
      if (nowMs - state.touchedAt > ttlMs) runs.delete(key);
    }
    while (runs.size > maxRunStates) {
      let oldestKey: string | undefined;
      let oldest = Number.POSITIVE_INFINITY;
      for (const [key, state] of runs) {
        if (state.touchedAt < oldest) {
          oldest = state.touchedAt;
          oldestKey = key;
        }
      }
      if (oldestKey === undefined) break;
      runs.delete(oldestKey);
    }
  };

  const currentRunState = (owner: string, runId: string, nowMs: number): RunContextState | undefined => {
    const key = runKey(owner, runId);
    const state = runs.get(key);
    if (!state) return undefined;
    if (nowMs - state.touchedAt > ttlMs) {
      runs.delete(key);
      return undefined;
    }
    return state;
  };

  return {
    async enrich(input: EnrichStepInput): Promise<EnrichedModelRequest> {
      if (!isRecord(input)) throw contextInputError("enrich step input must be an object");
      if (!isRecord(input.request)) throw contextInputError("model request must be an object");
      if (!isRecord(input.snapshot)) throw contextInputError("snapshot must be an object");
      const snapshotInfo = validateSnapshotScope(input.snapshot);
      const stepId = trimmed(input.stepId);
      if (stepId === "") throw contextInputError("stepId is required");
      if (typeof input.stepIndex !== "number" || !Number.isSafeInteger(input.stepIndex) || input.stepIndex < 0) {
        throw contextInputError("stepIndex must be a non-negative integer");
      }
      const nowMs = now();
      const baseDigest = sha256Hex(canonicalJson(input.request));
      const sKey = stepKey(snapshotInfo.ownerUserId, snapshotInfo.runId, stepId);
      const cachedRecord = steps.get(sKey);
      if (
        cachedRecord &&
        nowMs - cachedRecord.touchedAt <= ttlMs &&
        cachedRecord.baseDigest === baseDigest &&
        cachedRecord.stepIndex === input.stepIndex
      ) {
        cachedRecord.touchedAt = nowMs;
        return {
          request: cachedRecord.request,
          fragments: [...cachedRecord.fragments],
          omitted: [...cachedRecord.omitted],
          used: cachedRecord.used,
          limit: cachedRecord.limit,
          cached: true,
          injected: cachedRecord.injected,
          system: cachedRecord.system,
        };
      }

      const priorState = currentRunState(snapshotInfo.ownerUserId, snapshotInfo.runId, nowMs);
      const priorFragments = priorState ? priorState.fragments : [];
      const seen = priorState ? [...priorState.seen].sort() : [];
      const result = await fetchAndRunContext({
        platform,
        ownerUserId: snapshotInfo.ownerUserId,
        scope: snapshotInfo.scope,
        selections: snapshotInfo.selections,
        delegation: input.delegation,
        stepIndex: input.stepIndex,
        tokenBudget,
        seen,
        ...(input.signal ? { signal: input.signal } : {}),
      });
      const rank = providerRankFromOrder(result.providerOrder);
      // Update per-run delivered fragments and seen keys (replacement by id
      // supersedes an older key of the same fragment).
      let state = priorState;
      if (!state) {
        state = { fragments: [], seen: new Set<string>(), touchedAt: nowMs };
        runs.set(runKey(snapshotInfo.ownerUserId, snapshotInfo.runId), state);
      }
      for (const accepted of result.fragments) {
        const newKey = accepted.key;
        for (const existing of state.fragments) {
          const oldKey = existing.key || existing.id;
          if (existing.id === accepted.id && oldKey !== newKey) state.seen.delete(oldKey);
        }
      }
      const merged = mergeContextFragments(state.fragments, result.fragments, rank);
      state.fragments = merged;
      for (const accepted of result.fragments) state.seen.add(accepted.key);
      state.touchedAt = nowMs;

      const baseRequest = baseRequestFor(input.request, staticProfile.systemPrompt);
      const decorated = decorateRequest(baseRequest, merged);
      const used = merged.reduce((sum, fragment) => sum + fragment.tokens, 0);
      const record: StepContextRecord = {
        baseDigest,
        stepIndex: input.stepIndex,
        request: decorated.request,
        fragments: merged,
        omitted: result.omitted,
        used,
        limit: result.limit,
        system: decorated.system,
        injected: decorated.injected,
        touchedAt: nowMs,
      };
      steps.set(sKey, record);
      evict(nowMs);
      return {
        request: decorated.request,
        fragments: [...merged],
        omitted: [...result.omitted],
        used,
        limit: result.limit,
        cached: false,
        injected: decorated.injected,
        system: decorated.system,
      };
    },

    contextRecord(ownerUserId: string, runId: string, stepId: string): StepContextRecord | undefined {
      const record = steps.get(stepKey(ownerUserId, runId, stepId));
      return record ? { ...record, fragments: [...record.fragments], omitted: [...record.omitted] } : undefined;
    },

    clear(ownerUserId?: string, runId?: string): void {
      if (ownerUserId === undefined) {
        steps.clear();
        runs.clear();
        return;
      }
      if (runId === undefined) {
        const prefix = `${ownerUserId}\u0000`;
        for (const key of [...steps.keys()]) if (key.startsWith(prefix)) steps.delete(key);
        for (const key of [...runs.keys()]) if (key.startsWith(`${prefix}`)) runs.delete(key);
        return;
      }
      for (const key of [...steps.keys()]) if (key.startsWith(stepKey(ownerUserId, runId, ""))) steps.delete(key);
      runs.delete(runKey(ownerUserId, runId));
    },
  };
}
