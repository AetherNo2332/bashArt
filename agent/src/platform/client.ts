// Node -> Go platform v1 client (B02 §3). One request per call: every method
// sends the service token, contract-version header and (when the endpoint is
// user-scoped) the opaque stored user delegation. Callers retry only when the
// classified PlatformError says `retryable` and the operation is idempotent
// (control submit/claim/renew/release, model step with the same stable step
// id, tools/result); tools/invoke is reconciled through tools/result instead
// of blind retries.
//
// Secrets (service token, delegation, approval credential) are only placed in
// request headers/bodies and are never included in errors or logs.

import type { ModelRequest, ToolCall, Usage } from "../frames.js";
import { CONTRACT_VERSION, CONTRACT_VERSION_HEADER, DELEGATION_HEADER } from "../auth/tokens.js";
import { isTerminalRunStatus } from "../store/types.js";

/** Same frozen wire contract version as the gateway/management auth layer. */
export const PLATFORM_CONTRACT_VERSION = CONTRACT_VERSION;
export const PLATFORM_BASE_PATH = "/internal/platform/agent/v1";

/** Frozen B02 error vocabulary (unknown envelope codes are normalized to `internal`). */
export const PLATFORM_ERROR_CODES = [
  "invalid",
  "unauthorized",
  "forbidden",
  "not_found",
  "conflict",
  "idempotency_conflict",
  "budget_exhausted",
  "lease_lost",
  "owner_inactive",
  "scope_not_enabled",
  "approval_required",
  "approval_invalid",
  "approval_expired",
  "unavailable",
  "timeout",
  "duplicate_step_mismatch",
  "contract_version_unsupported",
  "internal",
] as const;

export type PlatformErrorCode = (typeof PLATFORM_ERROR_CODES)[number];

const PLATFORM_ERROR_CODE_SET: ReadonlySet<string> = new Set(PLATFORM_ERROR_CODES);
const RETRYABLE_CODES: ReadonlySet<PlatformErrorCode> = new Set<PlatformErrorCode>(["unavailable", "timeout"]);

export interface PlatformErrorOptions {
  retryable?: boolean;
  /** 0 when no HTTP response was received (network error / timeout). */
  httpStatus?: number;
  retryAfterMs?: number;
  cause?: unknown;
}

/** Classified platform failure. Branch on `code`, never on message text. */
export class PlatformError extends Error {
  readonly code: PlatformErrorCode;
  readonly retryable: boolean;
  readonly httpStatus: number;
  readonly retryAfterMs: number | undefined;

  constructor(code: PlatformErrorCode, message: string, options: PlatformErrorOptions = {}) {
    super(message, options.cause !== undefined ? { cause: options.cause } : undefined);
    this.name = "PlatformError";
    this.code = code;
    this.retryable = options.retryable ?? RETRYABLE_CODES.has(code);
    this.httpStatus = options.httpStatus ?? 0;
    this.retryAfterMs = options.retryAfterMs;
  }
}

export interface PlatformScope {
  type: string;
  id: string;
}

export interface PlatformProfileReasoning {
  supported: boolean;
  levels?: string[];
  default?: string;
}

export interface PlatformProfileModel {
  id: string;
  capability: string;
  /** Optional per-model context ceiling; missing falls back to limits.context_window. */
  context_window?: number;
  /** Optional per-model output ceiling; missing falls back to limits.max_tokens_per_step. */
  max_output_tokens?: number;
  reasoning?: PlatformProfileReasoning;
}

export interface PlatformProfileLimits {
  max_steps: number;
  max_tokens_per_step: number;
  max_cost_microcredits: number;
  context_window: number;
  max_tool_calls_per_step?: number;
  max_queue_per_session?: number;
  max_queue_per_user?: number;
  /** Per-run skill.file.read call budget; defaults to 20, valid range 1..200. */
  max_read_calls_per_run?: number;
}

export interface PlatformProfileTool {
  name: string;
  version: number;
  description: string;
  input_schema: unknown;
  output_schema: unknown;
  write: boolean;
  approval: string;
  cost: Record<string, unknown>;
  surfaces: string[];
  scopes: string[];
}

export interface PlatformProfileSkill {
  id: string;
  name: string;
  version?: string;
  /** Immutable version id frozen at send time for skill.file.read. */
  version_id?: string;
  /** Short skill description shown in the runtime skill index before SKILL.md is read. */
  summary?: string;
  /** Relative entry file path (e.g. SKILL.md) for on-demand reads via skill.file.read. */
  entry_path?: string;
  /** Readable relative file paths of this skill version; metadata hint only. */
  files?: string[];
  source?: "default" | "user";
}

export interface PlatformProfileResponse {
  owner_active: boolean;
  scope_enabled: boolean;
  models: PlatformProfileModel[];
  limits: PlatformProfileLimits;
  tools: PlatformProfileTool[];
  skills?: PlatformProfileSkill[];
}

export interface PlatformClaim {
  task_id: string;
  lease_id: string;
  fence: number;
  run_id: string;
  owner_user_id: string;
  scope: PlatformScope;
  expires_at: string;
  cancel_requested: boolean;
}

export interface PlatformControlRef {
  worker_id: string;
  lease_id: string;
  fence: number;
}

export interface PlatformSubmitResponse {
  task_id: string;
  run_id: string;
  owner_user_id: string;
  scope: PlatformScope;
}

export interface PlatformClaimResponse {
  claim: PlatformClaim | null;
  retry_after_ms: number;
}

export interface PlatformReleaseResponse {
  converged: boolean;
  already: boolean;
}

export type PlatformTerminalStatus = "succeeded" | "failed" | "canceled";

export interface PlatformModelStepResponse {
  step_id: string;
  status: "completed";
  message: { text: string; tool_calls: ToolCall[] };
  usage: Usage;
  stop_reason: "stop" | "tool_use" | "length";
  cost_microcredits: number;
}

export interface PlatformToolResultContent {
  kind: string;
  text?: string;
  ref?: string;
  [key: string]: unknown;
}

export interface PlatformToolError {
  class: string;
  message: string;
  retryable: boolean;
}

export interface PlatformToolCost {
  unit: string;
  amount: number;
  ledger: string;
}

export interface PlatformToolResult {
  status: "ok" | "denied" | "error";
  content: PlatformToolResultContent[];
  error?: PlatformToolError;
  cost?: PlatformToolCost[];
}

export interface PlatformToolsResultResponse {
  found: boolean;
  status?: "intent" | "succeeded" | "failed";
  result?: PlatformToolResult;
}

export interface PlatformContextFragment {
  id: string;
  key: string;
  provider: string;
  title: string;
  text: string;
  tokens: number;
}

export interface PlatformContextProvider {
  name: string;
  requirement: string;
  fragments: PlatformContextFragment[];
  error: { code: string; message: string } | null;
}

export interface PlatformContextResponse {
  providers: PlatformContextProvider[];
}

export interface PlatformClientOptions {
  baseUrl: string;
  token: string;
  fetchImpl?: typeof fetch;
  /** Timeout for control/profile/tools/context calls; default 15s (above Go's 10s write timeout). */
  controlTimeoutMs?: number;
  /** Timeout for model-step; never shorter than Go's model-step hard timeout; default 10m. */
  modelTimeoutMs?: number;
  /** Optional ms clock; used only to default timeouts (tests). */
  now?: () => number;
}

export interface PlatformOwnerCheckInput {
  ownerUserId: string;
  signal?: AbortSignal;
}
export interface PlatformProfileInput {
  ownerUserId: string;
  scope: PlatformScope;
  delegation: string;
  signal?: AbortSignal;
}
export interface PlatformControlSubmitInput {
  ownerUserId: string;
  runId: string;
  /** Fixed to `agent.run:<runId>`; optional only to pass the explicit value. */
  idempotencyKey?: string;
  scope: PlatformScope;
  delegation: string;
  signal?: AbortSignal;
}
export interface PlatformControlClaimInput {
  workerId: string;
  slotsFree: number;
  delegation?: string;
  signal?: AbortSignal;
}
export interface PlatformControlRenewInput {
  workerId: string;
  runId: string;
  scope: PlatformScope;
  leaseId: string;
  fence: number;
  delegation?: string;
  signal?: AbortSignal;
}
export interface PlatformControlReleaseInput {
  workerId: string;
  runId: string;
  scope: PlatformScope;
  leaseId: string;
  fence: number;
  status: PlatformTerminalStatus;
  reason: string;
  delegation?: string;
  signal?: AbortSignal;
}
export interface PlatformModelStepInput {
  ownerUserId: string;
  runId: string;
  stepId: string;
  stepIndex: number;
  modelId: string;
  maxOutputTokens: number;
  control: PlatformControlRef;
  request: ModelRequest;
  delegation: string;
  signal?: AbortSignal;
}
export interface PlatformToolsInvokeInput {
  ownerUserId: string;
  runId: string;
  operationId: string;
  idemKey: string;
  control: PlatformControlRef;
  toolName: string;
  toolVersion: number;
  args: Record<string, unknown>;
  /**
   * Top-level trusted version pin for skill.file.read, resolved by Node from
   * the run's frozen skill_versions. Never merged into `args`.
   */
  skillVersionId?: string;
  scope: PlatformScope;
  approval?: { credential: string };
  delegation: string;
  signal?: AbortSignal;
}
export interface PlatformToolsResultInput {
  ownerUserId: string;
  runId: string;
  operationId: string;
  idemKey: string;
  delegation: string;
  signal?: AbortSignal;
}
export interface PlatformContextFetchInput {
  ownerUserId: string;
  scope: PlatformScope;
  selections: Array<{ id: string; kind: string; ref: string }>;
  delegation: string;
  signal?: AbortSignal;
}

/**
 * Narrow port B08's scheduler/runtime and B09/B10 consume. PlatformClient is
 * the only production implementation; tests inject in-memory fakes.
 * `taskInFlight` is optional because B02/B05/B06 froze no Task in-flight
 * endpoint; when it is absent, cleanup retains evidence conservatively.
 */
export interface PlatformPort {
  ownerCheck(input: PlatformOwnerCheckInput): Promise<{ active: boolean; status: string }>;
  profile(input: PlatformProfileInput): Promise<PlatformProfileResponse>;
  controlSubmit(input: PlatformControlSubmitInput): Promise<PlatformSubmitResponse>;
  controlClaim(input: PlatformControlClaimInput): Promise<PlatformClaimResponse>;
  controlRenew(input: PlatformControlRenewInput): Promise<PlatformClaim>;
  controlRelease(input: PlatformControlReleaseInput): Promise<PlatformReleaseResponse>;
  modelStep(input: PlatformModelStepInput): Promise<PlatformModelStepResponse>;
  toolsPreview?(input: PlatformToolsInvokeInput): Promise<{ callDigest: string; summary: string }>;
  toolsInvoke(input: PlatformToolsInvokeInput): Promise<PlatformToolResult>;
  toolsResult(input: PlatformToolsResultInput): Promise<PlatformToolsResultResponse>;
  contextFetch(input: PlatformContextFetchInput): Promise<PlatformContextResponse>;
  /** Reserved: Task in-flight read for Agent cleanup (E3). Not in the frozen B02 endpoint list. */
  taskInFlight?(ownerUserId: string, runId: string): Promise<boolean>;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function clip(value: string, max = 300): string {
  const flat = value.replace(/[\r\n\t]+/g, " ").trim();
  return flat.length <= max ? flat : `${flat.slice(0, max - 1)}…`;
}

function invalidResponse(field: string, httpStatus = 0): PlatformError {
  return new PlatformError("internal", `invalid platform response: ${field}`, { retryable: false, httpStatus });
}

function requireString(record: Record<string, unknown>, field: string, httpStatus = 0): string {
  const value = record[field];
  if (typeof value !== "string") throw invalidResponse(field, httpStatus);
  return value;
}

function requireTrimmed(record: Record<string, unknown>, field: string, httpStatus = 0): string {
  const value = requireString(record, field, httpStatus);
  if (value.trim() === "") throw invalidResponse(field, httpStatus);
  return value;
}

function requireBool(record: Record<string, unknown>, field: string, httpStatus = 0): boolean {
  const value = record[field];
  if (typeof value !== "boolean") throw invalidResponse(field, httpStatus);
  return value;
}

function requireInt(record: Record<string, unknown>, field: string, min: number, httpStatus = 0): number {
  const value = record[field];
  if (typeof value !== "number" || !Number.isSafeInteger(value) || value < min) throw invalidResponse(field, httpStatus);
  return value;
}

function requireArray(record: Record<string, unknown>, field: string, httpStatus = 0): unknown[] {
  const value = record[field];
  if (!Array.isArray(value)) throw invalidResponse(field, httpStatus);
  return value;
}

function requireObject(value: unknown, field: string, httpStatus = 0): Record<string, unknown> {
  if (!isRecord(value)) throw invalidResponse(field, httpStatus);
  return value;
}

function parseScope(value: unknown, field: string, httpStatus = 0): PlatformScope {
  const obj = requireObject(value, field, httpStatus);
  const type = requireTrimmed(obj, "type", httpStatus);
  const id = requireTrimmed(obj, "id", httpStatus);
  return { type, id };
}

function parseClaim(value: unknown, field: string, httpStatus = 0): PlatformClaim {
  const obj = requireObject(value, field, httpStatus);
  const claim: PlatformClaim = {
    task_id: requireTrimmed(obj, "task_id", httpStatus),
    lease_id: requireTrimmed(obj, "lease_id", httpStatus),
    fence: requireInt(obj, "fence", 1, httpStatus),
    run_id: requireTrimmed(obj, "run_id", httpStatus),
    owner_user_id: requireTrimmed(obj, "owner_user_id", httpStatus),
    scope: parseScope(obj["scope"], `${field}.scope`, httpStatus),
    expires_at: requireTrimmed(obj, "expires_at", httpStatus),
    cancel_requested: requireBool(obj, "cancel_requested", httpStatus),
  };
  if (!Number.isFinite(Date.parse(claim.expires_at))) throw invalidResponse(`${field}.expires_at`, httpStatus);
  return claim;
}

function parseErrorEnvelope(parsed: unknown, httpStatus: number, headers: Headers): PlatformError | null {
  if (!isRecord(parsed) || !isRecord(parsed["error"])) return null;
  const envelope = parsed["error"];
  const rawCode = envelope["code"];
  if (typeof rawCode !== "string" || rawCode.trim() === "") return null;
  const code: PlatformErrorCode = PLATFORM_ERROR_CODE_SET.has(rawCode) ? (rawCode as PlatformErrorCode) : "internal";
  const rawMessage = typeof envelope["message"] === "string" && envelope["message"].trim() !== "" ? envelope["message"] : "platform request failed";
  const retryable =
    typeof envelope["retryable"] === "boolean" ? envelope["retryable"] : RETRYABLE_CODES.has(code);
  return new PlatformError(code, clip(rawMessage), {
    retryable,
    httpStatus,
    ...(retryAfterMs(headers) !== undefined ? { retryAfterMs: retryAfterMs(headers) } : {}),
  });
}

function retryAfterMs(headers: Headers): number | undefined {
  const raw = headers.get("retry-after");
  if (!raw) return undefined;
  const seconds = Number(raw);
  if (Number.isFinite(seconds) && seconds >= 0) return Math.floor(seconds * 1000);
  const date = Date.parse(raw);
  if (Number.isFinite(date)) {
    const delta = date - Date.now();
    return delta > 0 ? delta : 0;
  }
  return undefined;
}

/** HTTP-status fallback when a response carries no valid error envelope. */
function statusFallback(httpStatus: number, headers: Headers): PlatformError {
  const retryAfter = retryAfterMs(headers);
  const extra = retryAfter !== undefined ? { retryAfterMs: retryAfter } : {};
  if (httpStatus === 401) return new PlatformError("unauthorized", "platform rejected the service or delegation credentials", { retryable: false, httpStatus });
  if (httpStatus === 403) return new PlatformError("forbidden", "platform denied the request", { retryable: false, httpStatus });
  if (httpStatus === 404) return new PlatformError("not_found", "platform resource was not found", { retryable: false, httpStatus });
  if (httpStatus === 409) return new PlatformError("conflict", "platform reported a conflict", { retryable: false, httpStatus });
  if (httpStatus === 408) return new PlatformError("timeout", "platform request timed out", { retryable: true, httpStatus });
  if (httpStatus === 425 || httpStatus === 426) {
    return new PlatformError("contract_version_unsupported", "platform contract version is not supported", { retryable: false, httpStatus });
  }
  if (httpStatus === 429) return new PlatformError("unavailable", "platform is rate limited", { retryable: true, httpStatus, ...extra });
  if (httpStatus >= 500) return new PlatformError("unavailable", "platform is unavailable", { retryable: true, httpStatus, ...extra });
  return new PlatformError("internal", `platform returned HTTP ${httpStatus}`, { retryable: false, httpStatus });
}

function validateModelRequest(request: ModelRequest): void {
  if (!Array.isArray(request.messages) || request.messages.length === 0) {
    throw new PlatformError("invalid", "model request requires at least one message", { retryable: false, httpStatus: 0 });
  }
  for (const message of request.messages) {
    if (!isRecord(message) || typeof message.role !== "string" || typeof message.content !== "string") {
      throw new PlatformError("invalid", "model request contains an invalid message", { retryable: false, httpStatus: 0 });
    }
    if (message.content.trim() === "") {
      throw new PlatformError("invalid", "model request messages require non-empty content", { retryable: false, httpStatus: 0 });
    }
  }
}

export class PlatformClient implements PlatformPort {
  private readonly baseUrl: string;
  private readonly token: string;
  private readonly fetchImpl: typeof fetch;
  private readonly controlTimeoutMs: number;
  private readonly modelTimeoutMs: number;

  constructor(options: PlatformClientOptions) {
    const baseUrl = (options.baseUrl ?? "").trim();
    const token = (options.token ?? "").trim();
    if (baseUrl === "" || token === "") throw new PlatformError("invalid", "platform client requires baseUrl and token", { retryable: false });
    let url: URL;
    try {
      url = new URL(baseUrl);
    } catch {
      throw new PlatformError("invalid", "platform base URL is not a valid URL", { retryable: false });
    }
    if (url.protocol !== "http:" && url.protocol !== "https:") {
      throw new PlatformError("invalid", "platform base URL must use http or https", { retryable: false });
    }
    if (url.username !== "" || url.password !== "") {
      throw new PlatformError("invalid", "platform base URL must not embed credentials", { retryable: false });
    }
    this.baseUrl = baseUrl.replace(/\/+$/, "");
    this.token = token;
    this.fetchImpl = options.fetchImpl ?? globalThis.fetch;
    const controlTimeout = options.controlTimeoutMs ?? 15_000;
    const modelTimeout = options.modelTimeoutMs ?? 600_000;
    if (!Number.isFinite(controlTimeout) || controlTimeout < 100) throw new PlatformError("invalid", "controlTimeoutMs must be at least 100ms", { retryable: false });
    if (!Number.isFinite(modelTimeout) || modelTimeout < controlTimeout) {
      throw new PlatformError("invalid", "modelTimeoutMs must be at least the control timeout", { retryable: false });
    }
    this.controlTimeoutMs = Math.floor(controlTimeout);
    this.modelTimeoutMs = Math.floor(modelTimeout);
  }

  async ownerCheck(input: PlatformOwnerCheckInput): Promise<{ active: boolean; status: string }> {
    const owner = this.requireText(input.ownerUserId, "ownerUserId");
    const parsed = await this.post(
      "/owner/check",
      { owner_user_id: owner },
      { timeoutMs: this.controlTimeoutMs, requireDelegation: false, ...(input.signal ? { signal: input.signal } : {}) },
    );
    const obj = requireObject(parsed, "response");
    const active = requireBool(obj, "active");
    const status = typeof obj["status"] === "string" ? obj["status"] : active ? "active" : "inactive";
    return { active, status };
  }

  async profile(input: PlatformProfileInput): Promise<PlatformProfileResponse> {
    const owner = this.requireText(input.ownerUserId, "ownerUserId");
    const scope = this.requireScope(input.scope);
    const parsed = await this.post(
      "/profile",
      { owner_user_id: owner, scope },
      { timeoutMs: this.controlTimeoutMs, delegation: input.delegation, requireDelegation: true, ...(input.signal ? { signal: input.signal } : {}) },
    );
    const obj = requireObject(parsed, "response");
    const ownerActive = requireBool(obj, "owner_active");
    const scopeEnabled = requireBool(obj, "scope_enabled");
    const limitsObj = requireObject(obj["limits"], "limits");
    const optionalPositiveInt = (field: string): number | undefined => {
      const value = limitsObj[field];
      if (value === undefined || value === null) return undefined;
      return requireInt(limitsObj, field, 1);
    };
    const maxToolCallsPerStep = optionalPositiveInt("max_tool_calls_per_step");
    const maxQueuePerSession = optionalPositiveInt("max_queue_per_session");
    const maxQueuePerUser = optionalPositiveInt("max_queue_per_user");
    const maxReadCallsPerRun = optionalPositiveInt("max_read_calls_per_run");
    const limits: PlatformProfileLimits = {
      max_steps: requireInt(limitsObj, "max_steps", 1),
      max_tokens_per_step: requireInt(limitsObj, "max_tokens_per_step", 1),
      max_cost_microcredits: requireInt(limitsObj, "max_cost_microcredits", 0),
      context_window: requireInt(limitsObj, "context_window", 1),
      ...(maxToolCallsPerStep !== undefined ? { max_tool_calls_per_step: maxToolCallsPerStep } : {}),
      ...(maxQueuePerSession !== undefined ? { max_queue_per_session: maxQueuePerSession } : {}),
      ...(maxQueuePerUser !== undefined ? { max_queue_per_user: maxQueuePerUser } : {}),
      ...(maxReadCallsPerRun !== undefined ? { max_read_calls_per_run: maxReadCallsPerRun } : {}),
    };
    const models = requireArray(obj, "models").map((item) => {
      const m = requireObject(item, "models[]");
      const rawReasoning = m["reasoning"];
      let reasoning: PlatformProfileReasoning | undefined;
      if (rawReasoning !== undefined && rawReasoning !== null) {
        const r = requireObject(rawReasoning, "models[].reasoning");
        const supported = requireBool(r, "supported");
        const levels = Array.isArray(r["levels"])
          ? r["levels"].filter((value): value is string => typeof value === "string")
          : [];
        const rawDefault = r["default"];
        const levelDefault = typeof rawDefault === "string" && rawDefault !== "" ? rawDefault : undefined;
        reasoning = {
          supported,
          ...(levels.length > 0 ? { levels } : {}),
          ...(levelDefault !== undefined ? { default: levelDefault } : {}),
        };
      }
      const optionalModelPositiveInt = (field: string): number | undefined => {
        const value = m[field];
        if (value === undefined || value === null) return undefined;
        return requireInt(m, field, 1);
      };
      const contextWindow = optionalModelPositiveInt("context_window");
      const maxOutputTokens = optionalModelPositiveInt("max_output_tokens");
      return {
        id: requireTrimmed(m, "id"),
        capability: requireTrimmed(m, "capability"),
        ...(contextWindow !== undefined ? { context_window: contextWindow } : {}),
        ...(maxOutputTokens !== undefined ? { max_output_tokens: maxOutputTokens } : {}),
        ...(reasoning !== undefined ? { reasoning } : {}),
      };
    });
    const tools = requireArray(obj, "tools").map((item) => {
      const t = requireObject(item, "tools[]");
      const cost = isRecord(t["cost"]) ? (t["cost"] as Record<string, unknown>) : {};
      const surfaces = Array.isArray(t["surfaces"]) ? t["surfaces"].filter((v): v is string => typeof v === "string") : [];
      const scopes = Array.isArray(t["scopes"]) ? t["scopes"].filter((v): v is string => typeof v === "string") : [];
      return {
        name: requireTrimmed(t, "name"),
        version: requireInt(t, "version", 1),
        description: typeof t["description"] === "string" ? t["description"] : "",
        input_schema: t["input_schema"],
        output_schema: t["output_schema"] ?? null,
        write: requireBool(t, "write"),
        approval: requireTrimmed(t, "approval"),
        cost,
        surfaces,
        scopes,
      };
    });
    const rawSkills = obj["skills"];
    const skills: PlatformProfileSkill[] = rawSkills === undefined || rawSkills === null
      ? []
      : requireArray(obj, "skills").map((item) => {
          const s = requireObject(item, "skills[]");
          const rawVersion = s["version"];
          const version = typeof rawVersion === "string" && rawVersion.trim() !== "" ? rawVersion.trim() : undefined;
          const rawVersionId = s["version_id"];
          let versionId: string | undefined;
          if (rawVersionId !== undefined && rawVersionId !== null) {
            if (typeof rawVersionId !== "string" || rawVersionId.trim() === "") {
              throw invalidResponse("skills[].version_id must be a non-empty string");
            }
            versionId = rawVersionId.trim();
          }
          const rawFiles = s["files"];
          let files: string[] | undefined;
          if (rawFiles !== undefined && rawFiles !== null) {
            if (!Array.isArray(rawFiles) || rawFiles.some((value) => typeof value !== "string")) {
              throw invalidResponse("skills[].files must be an array of strings");
            }
            files = rawFiles.map((value) => (value as string).trim());
          }
          const rawSource = s["source"];
          let source: "default" | "user" | undefined;
          if (rawSource !== undefined && rawSource !== null && rawSource !== "") {
            if (rawSource !== "default" && rawSource !== "user") {
              throw invalidResponse("skills[].source must be default or user");
            }
            source = rawSource;
          }
          const rawSummary = s["summary"];
          let summary: string | undefined;
          if (rawSummary !== undefined && rawSummary !== null) {
            if (typeof rawSummary !== "string") {
              throw invalidResponse("skills[].summary must be a string");
            }
            const trimmedSummary = rawSummary.trim();
            if (trimmedSummary !== "") summary = trimmedSummary;
          }
          const rawEntryPath = s["entry_path"];
          let entryPath: string | undefined;
          if (rawEntryPath !== undefined && rawEntryPath !== null) {
            if (typeof rawEntryPath !== "string") {
              throw invalidResponse("skills[].entry_path must be a string");
            }
            const trimmedEntryPath = rawEntryPath.trim();
            if (trimmedEntryPath !== "") entryPath = trimmedEntryPath;
          }
          return {
            id: requireTrimmed(s, "id"),
            name: requireTrimmed(s, "name"),
            ...(version !== undefined ? { version } : {}),
            ...(versionId !== undefined ? { version_id: versionId } : {}),
            ...(summary !== undefined ? { summary } : {}),
            ...(entryPath !== undefined ? { entry_path: entryPath } : {}),
            ...(files !== undefined ? { files } : {}),
            ...(source !== undefined ? { source } : {}),
          };
        });
    return {
      owner_active: ownerActive,
      scope_enabled: scopeEnabled,
      models,
      limits,
      tools,
      ...(rawSkills !== undefined && rawSkills !== null ? { skills } : {}),
    };
  }

  async controlSubmit(input: PlatformControlSubmitInput): Promise<PlatformSubmitResponse> {
    const owner = this.requireText(input.ownerUserId, "ownerUserId");
    const runId = this.requireText(input.runId, "runId");
    const idempotencyKey = this.requireText(input.idempotencyKey ?? `agent.run:${runId}`, "idempotencyKey");
    if (idempotencyKey !== `agent.run:${runId}`) {
      throw new PlatformError("invalid", "control submit idempotency key must be agent.run:<runId>", { retryable: false });
    }
    const parsed = await this.post(
      "/control/submit",
      { owner_user_id: owner, run_id: runId, scope: this.requireScope(input.scope), idempotency_key: idempotencyKey },
      { timeoutMs: this.controlTimeoutMs, delegation: input.delegation, requireDelegation: true, ...(input.signal ? { signal: input.signal } : {}) },
    );
    const obj = requireObject(parsed, "response");
    const taskId = requireTrimmed(obj, "task_id");
    const responseRun = requireTrimmed(obj, "run_id");
    const responseOwner = requireTrimmed(obj, "owner_user_id");
    const responseScope = parseScope(obj["scope"], "response.scope");
    const scope = this.requireScope(input.scope);
    if (responseRun !== runId || responseOwner !== owner || responseScope.type !== scope.type || responseScope.id !== scope.id) {
      throw invalidResponse("control submit response does not match the request");
    }
    return { task_id: taskId, run_id: responseRun, owner_user_id: responseOwner, scope: responseScope };
  }

  async controlClaim(input: PlatformControlClaimInput): Promise<PlatformClaimResponse> {
    const workerId = this.requireText(input.workerId, "workerId");
    if (!Number.isSafeInteger(input.slotsFree) || input.slotsFree < 0) {
      throw new PlatformError("invalid", "slotsFree must be a non-negative integer", { retryable: false });
    }
    const parsed = await this.post(
      "/control/claim",
      { worker_id: workerId, slots_free: input.slotsFree },
      { timeoutMs: this.controlTimeoutMs, ...(input.delegation ? { delegation: input.delegation } : {}), requireDelegation: false, ...(input.signal ? { signal: input.signal } : {}) },
    );
    const obj = requireObject(parsed, "response");
    const retryAfter = obj["retry_after_ms"];
    if (typeof retryAfter !== "number" || !Number.isSafeInteger(retryAfter) || retryAfter < 0) throw invalidResponse("retry_after_ms");
    const claim = obj["claim"] === null || obj["claim"] === undefined ? null : parseClaim(obj["claim"], "claim");
    return { claim, retry_after_ms: retryAfter };
  }

  async controlRenew(input: PlatformControlRenewInput): Promise<PlatformClaim> {
    const workerId = this.requireText(input.workerId, "workerId");
    const runId = this.requireText(input.runId, "runId");
    const leaseId = this.requireText(input.leaseId, "leaseId");
    this.requireFence(input.fence);
    const parsed = await this.post(
      "/control/renew",
      { worker_id: workerId, run_id: runId, scope: this.requireScope(input.scope), lease_id: leaseId, fence: input.fence },
      { timeoutMs: this.controlTimeoutMs, ...(input.delegation ? { delegation: input.delegation } : {}), requireDelegation: false, ...(input.signal ? { signal: input.signal } : {}) },
    );
    // Go returns the claim object directly (not wrapped in {claim}).
    const claim = parseClaim(parsed, "claim");
    const scope = this.requireScope(input.scope);
    if (claim.task_id !== leaseId || claim.lease_id !== leaseId || claim.run_id !== runId || claim.owner_user_id === "" ||
      claim.scope.type !== scope.type || claim.scope.id !== scope.id) {
      throw invalidResponse("renewed claim does not match the requested lease");
    }
    return claim;
  }

  async controlRelease(input: PlatformControlReleaseInput): Promise<PlatformReleaseResponse> {
    const workerId = this.requireText(input.workerId, "workerId");
    const runId = this.requireText(input.runId, "runId");
    const leaseId = this.requireText(input.leaseId, "leaseId");
    this.requireFence(input.fence);
    if (!isTerminalRunStatus(input.status)) {
      throw new PlatformError("invalid", "release status must be succeeded, failed or canceled", { retryable: false });
    }
    const reason = typeof input.reason === "string" && input.reason.trim() !== "" ? clip(input.reason, 300) : input.status;
    const parsed = await this.post(
      "/control/release",
      { worker_id: workerId, run_id: runId, scope: this.requireScope(input.scope), lease_id: leaseId, fence: input.fence, status: input.status, reason },
      { timeoutMs: this.controlTimeoutMs, ...(input.delegation ? { delegation: input.delegation } : {}), requireDelegation: false, ...(input.signal ? { signal: input.signal } : {}) },
    );
    const obj = requireObject(parsed, "response");
    const converged = requireBool(obj, "converged");
    const already = typeof obj["already"] === "boolean" ? obj["already"] : false;
    return { converged, already };
  }

  async modelStep(input: PlatformModelStepInput): Promise<PlatformModelStepResponse> {
    const owner = this.requireText(input.ownerUserId, "ownerUserId");
    const runId = this.requireText(input.runId, "runId");
    const stepId = this.requireText(input.stepId, "stepId");
    if (!Number.isSafeInteger(input.stepIndex) || input.stepIndex < 0) {
      throw new PlatformError("invalid", "stepIndex must be a non-negative integer", { retryable: false });
    }
    const modelId = this.requireText(input.modelId, "modelId");
    if (!Number.isSafeInteger(input.maxOutputTokens) || input.maxOutputTokens <= 0) {
      throw new PlatformError("invalid", "maxOutputTokens must be a positive integer", { retryable: false });
    }
    const control = this.requireControl(input.control);
    validateModelRequest(input.request);
    const parsed = await this.post(
      "/model-step",
      {
        owner_user_id: owner,
        run_id: runId,
        step_id: stepId,
        step_index: input.stepIndex,
        model_id: modelId,
        max_output_tokens: input.maxOutputTokens,
        control,
        request: input.request,
      },
      { timeoutMs: this.modelTimeoutMs, delegation: input.delegation, requireDelegation: true, ...(input.signal ? { signal: input.signal } : {}) },
    );
    const obj = requireObject(parsed, "response");
    const responseStep = requireTrimmed(obj, "step_id");
    if (responseStep !== stepId) throw invalidResponse("model-step response step_id does not match the request");
    if (obj["status"] !== "completed") throw invalidResponse("model-step status");
    const messageObj = requireObject(obj["message"], "message");
    const text = messageObj["text"];
    if (typeof text !== "string") throw invalidResponse("message.text");
    const toolCalls = Array.isArray(messageObj["tool_calls"])
      ? messageObj["tool_calls"].map((item) => {
          const c = requireObject(item, "message.tool_calls[]");
          const callId = requireTrimmed(c, "call_id");
          const name = requireTrimmed(c, "name");
          const args = c["args"] === undefined || c["args"] === null ? {} : requireObject(c["args"], "message.tool_calls[].args");
          return { call_id: callId, name, args } satisfies ToolCall;
        })
      : null;
    if (toolCalls === null) throw invalidResponse("message.tool_calls");
    const usageObj = requireObject(obj["usage"], "usage");
    const usage: Usage = {
      input_tokens: requireInt(usageObj, "input_tokens", 0),
      output_tokens: requireInt(usageObj, "output_tokens", 0),
      ...(usageObj["cached_tokens"] !== undefined ? { cached_tokens: requireInt(usageObj, "cached_tokens", 0) } : {}),
      ...(usageObj["cache_write_tokens"] !== undefined ? { cache_write_tokens: requireInt(usageObj, "cache_write_tokens", 0) } : {}),
    };
    const stopReason = obj["stop_reason"];
    if (stopReason !== "stop" && stopReason !== "tool_use" && stopReason !== "length") throw invalidResponse("stop_reason");
    const cost = obj["cost_microcredits"];
    if (typeof cost !== "number" || !Number.isSafeInteger(cost)) throw invalidResponse("cost_microcredits");
    return {
      step_id: responseStep,
      status: "completed",
      message: { text, tool_calls: toolCalls },
      usage,
      stop_reason: stopReason,
      cost_microcredits: cost,
    };
  }

  async toolsPreview(input: PlatformToolsInvokeInput): Promise<{ callDigest: string; summary: string }> {
    const response = await this.toolRequest(input, true);
    const failure = response["error"];
    if (failure) {
      const detail = requireObject(failure, "error");
      throw new PlatformError("invalid", clip(requireString(detail, "message")), { retryable: false });
    }
    return { callDigest: requireTrimmed(response, "call_digest"), summary: requireTrimmed(response, "summary") };
  }

  private async toolRequest(input: PlatformToolsInvokeInput, preview: boolean): Promise<Record<string, unknown>> {
    const owner = this.requireText(input.ownerUserId, "ownerUserId");
    const runId = this.requireText(input.runId, "runId");
    const operationId = this.requireText(input.operationId, "operationId");
    const idemKey = this.requireText(input.idemKey, "idemKey");
    const toolName = this.requireText(input.toolName, "toolName");
    if (!Number.isSafeInteger(input.toolVersion) || input.toolVersion < 1) {
      throw new PlatformError("invalid", "toolVersion must be a positive integer", { retryable: false });
    }
    const control = this.requireControl(input.control);
    const scope = this.requireScope(input.scope);
    if (!isRecord(input.args)) throw new PlatformError("invalid", "tool args must be a JSON object", { retryable: false });
    let skillVersionId: string | undefined;
    if (input.skillVersionId !== undefined) {
      skillVersionId = this.requireText(input.skillVersionId, "skillVersionId");
    }
    const body: Record<string, unknown> = {
      owner_user_id: owner,
      run_id: runId,
      operation_id: operationId,
      idem_key: idemKey,
      control,
      tool_name: toolName,
      tool_version: input.toolVersion,
      args: input.args,
      ...(skillVersionId !== undefined ? { skill_version_id: skillVersionId } : {}),
      scope,
    };
    if (input.approval) {
      const credential = this.requireText(input.approval.credential, "approval.credential");
      body["approval"] = { credential };
    }
    if (preview) body["preview_only"] = true;
    const parsed = await this.post("/tools/invoke", body, {
      timeoutMs: this.controlTimeoutMs,
      delegation: input.delegation,
      requireDelegation: true,
      ...(input.signal ? { signal: input.signal } : {}),
    });
    return requireObject(parsed, "response");
  }

  async toolsInvoke(input: PlatformToolsInvokeInput): Promise<PlatformToolResult> {
    const obj = await this.toolRequest(input, false);
    const status = obj["status"];
    if (status !== "ok" && status !== "denied" && status !== "error") throw invalidResponse("status");
    const content = Array.isArray(obj["content"])
      ? obj["content"].map((item) => {
          const c = requireObject(item, "content[]");
          if (typeof c["kind"] !== "string") throw invalidResponse("content[].kind");
          return c as PlatformToolResultContent;
        })
      : [];
    let error: PlatformToolError | undefined;
    if (obj["error"] !== undefined && obj["error"] !== null) {
      const e = requireObject(obj["error"], "error");
      if (typeof e["class"] !== "string" || typeof e["message"] !== "string") throw invalidResponse("error");
      error = { class: e["class"], message: e["message"], retryable: e["retryable"] === true };
    }
    let cost: PlatformToolCost[] | undefined;
    if (Array.isArray(obj["cost"])) {
      cost = obj["cost"].map((item) => {
        const c = requireObject(item, "cost[]");
        return {
          unit: requireString(c, "unit"),
          amount: typeof c["amount"] === "number" ? c["amount"] : 0,
          ledger: typeof c["ledger"] === "string" ? c["ledger"] : "",
        };
      });
    }
    return { status, content, ...(error ? { error } : {}), ...(cost ? { cost } : {}) };
  }

  async toolsResult(input: PlatformToolsResultInput): Promise<PlatformToolsResultResponse> {
    const owner = this.requireText(input.ownerUserId, "ownerUserId");
    const runId = this.requireText(input.runId, "runId");
    const operationId = this.requireText(input.operationId, "operationId");
    const idemKey = this.requireText(input.idemKey, "idemKey");
    const parsed = await this.post(
      "/tools/result",
      { owner_user_id: owner, run_id: runId, operation_id: operationId, idem_key: idemKey },
      { timeoutMs: this.controlTimeoutMs, delegation: input.delegation, requireDelegation: true, ...(input.signal ? { signal: input.signal } : {}) },
    );
    const obj = requireObject(parsed, "response");
    const found = requireBool(obj, "found");
    if (!found) return { found: false };
    const status = obj["status"];
    if (status !== "intent" && status !== "succeeded" && status !== "failed") throw invalidResponse("status");
    let result: PlatformToolResult | undefined;
    if (isRecord(obj["result"])) {
      const raw = obj["result"];
      const rawStatus = raw["status"];
      if (rawStatus === "ok" || rawStatus === "denied" || rawStatus === "error") {
        const content = Array.isArray(raw["content"]) ? raw["content"] : [];
        const rawError = isRecord(raw["error"])
          ? {
              class: typeof raw["error"]["class"] === "string" ? raw["error"]["class"] : "internal",
              message: typeof raw["error"]["message"] === "string" ? raw["error"]["message"] : "",
              retryable: raw["error"]["retryable"] === true,
            }
          : undefined;
        result = {
          status: rawStatus,
          content: content as PlatformToolResultContent[],
          ...(rawError ? { error: rawError } : {}),
        };
      }
    }
    if (status !== "intent" && result === undefined) throw invalidResponse("result");
    return { found: true, status, ...(result !== undefined ? { result } : {}) };
  }

  async contextFetch(input: PlatformContextFetchInput): Promise<PlatformContextResponse> {
    const owner = this.requireText(input.ownerUserId, "ownerUserId");
    const scope = this.requireScope(input.scope);
    if (!Array.isArray(input.selections)) {
      throw new PlatformError("invalid", "selections must be an array", { retryable: false });
    }
    const selections = input.selections.map((selection) => ({
      id: this.requireText(selection.id, "selections[].id"),
      kind: this.requireText(selection.kind, "selections[].kind"),
      ref: this.requireText(selection.ref, "selections[].ref"),
    }));
    const parsed = await this.post(
      "/context/fetch",
      { owner_user_id: owner, scope, selections },
      { timeoutMs: this.controlTimeoutMs, delegation: input.delegation, requireDelegation: true, ...(input.signal ? { signal: input.signal } : {}) },
    );
    const obj = requireObject(parsed, "response");
    const providers = requireArray(obj, "providers").map((item) => {
      const p = requireObject(item, "providers[]");
      const name = requireTrimmed(p, "name");
      const requirement = typeof p["requirement"] === "string" ? p["requirement"] : "optional";
      const fragments = Array.isArray(p["fragments"])
        ? p["fragments"].map((fragment) => {
            const f = requireObject(fragment, "fragments[]");
            return {
              id: requireString(f, "id"),
              key: requireString(f, "key"),
              provider: requireString(f, "provider"),
              title: typeof f["title"] === "string" ? f["title"] : "",
              text: typeof f["text"] === "string" ? f["text"] : "",
              tokens: requireInt(f, "tokens", 0),
            };
          })
        : [];
      let error: { code: string; message: string } | null = null;
      if (p["error"] !== undefined && p["error"] !== null) {
        const e = requireObject(p["error"], "error");
        error = {
          code: typeof e["code"] === "string" ? e["code"] : "unavailable",
          message: typeof e["message"] === "string" ? clip(e["message"], 300) : "",
        };
      }
      return { name, requirement, fragments, error };
    });
    return { providers };
  }

  /**
   * E3 Task occupancy read for deleted-session cleanup. Service-token only
   * (an optional delegation is accepted when present). The Go Task module
   * remains the source of truth; Node never reads a Task table.
   */
  async taskInFlight(ownerUserId: string, runId: string): Promise<boolean> {
    const owner = this.requireText(ownerUserId, "ownerUserId");
    const run = this.requireText(runId, "runId");
    const parsed = await this.post(
      "/control/inflight",
      { owner_user_id: owner, run_id: run },
      { timeoutMs: this.controlTimeoutMs, requireDelegation: false },
    );
    const obj = requireObject(parsed, "response");
    return requireBool(obj, "in_flight");
  }

  // -------------------------------------------------------------------------

  private async post<T>(
    path: string,
    body: Record<string, unknown>,
    options: { timeoutMs: number; delegation?: string; requireDelegation: boolean; signal?: AbortSignal },
  ): Promise<T> {
    const delegation = options.delegation?.trim() ?? "";
    if (options.requireDelegation && delegation === "") {
      throw new PlatformError("unauthorized", "user delegation is required for this platform call", { retryable: false, httpStatus: 0 });
    }
    const headers: Record<string, string> = {
      "content-type": "application/json",
      accept: "application/json",
      authorization: `Bearer ${this.token}`,
      [CONTRACT_VERSION_HEADER]: PLATFORM_CONTRACT_VERSION,
    };
    if (delegation !== "") headers[DELEGATION_HEADER] = delegation;

    const timeout = AbortSignal.timeout(options.timeoutMs);
    const combined = options.signal ? AbortSignal.any([timeout, options.signal]) : timeout;
    let response: Response;
    try {
      response = await this.fetchImpl(`${this.baseUrl}${PLATFORM_BASE_PATH}${path}`, {
        method: "POST",
        headers,
        body: JSON.stringify(body),
        signal: combined,
      });
    } catch (error) {
      throw this.transportError(error, timeout, options.timeoutMs, options.signal);
    }

    let text: string;
    try {
      text = await response.text();
    } catch (error) {
      throw this.transportError(error, timeout, options.timeoutMs, options.signal);
    }
    let parsed: unknown;
    try {
      parsed = text === "" ? null : JSON.parse(text);
    } catch {
      parsed = null;
    }
    if (!response.ok) {
      const envelope = parseErrorEnvelope(parsed, response.status, response.headers);
      if (envelope) throw this.sanitizeError(envelope, delegation);
      throw statusFallback(response.status, response.headers);
    }
    // A 2xx carrying an error envelope is treated as a classified failure.
    const stray = parseErrorEnvelope(parsed, response.status, response.headers);
    if (stray) throw this.sanitizeError(stray, delegation);
    if (parsed === null) throw invalidResponse("empty body", response.status);
    return parsed as T;
  }

  private transportError(error: unknown, timeout: AbortSignal, timeoutMs: number, callerSignal?: AbortSignal): PlatformError {
    if (callerSignal?.aborted) {
      return new PlatformError("unavailable", "platform request was aborted", {
        retryable: false,
        httpStatus: 0,
        cause: error,
      });
    }
    if (timeout.aborted) {
      return new PlatformError("timeout", `platform request timed out after ${timeoutMs}ms`, {
        retryable: true,
        httpStatus: 0,
        cause: error,
      });
    }
    return new PlatformError("unavailable", "platform is unreachable", {
      retryable: true,
      httpStatus: 0,
      cause: error,
    });
  }

  /**
   * Defence in depth: even if a peer echoes credentials in an error message,
   * the client never propagates its own service token or the current delegation
   * in the error text (the frozen contract requires peers not to echo them).
   */
  private sanitizeError(error: PlatformError, delegation: string): PlatformError {
    let message = error.message;
    for (const secret of [this.token, delegation]) {
      if (secret !== "" && message.includes(secret)) {
        message = message.split(secret).join("[redacted]");
      }
    }
    if (message === error.message) return error;
    return new PlatformError(error.code, message, {
      retryable: error.retryable,
      httpStatus: error.httpStatus,
      ...(error.retryAfterMs !== undefined ? { retryAfterMs: error.retryAfterMs } : {}),
    });
  }

  private requireText(value: unknown, field: string): string {
    if (typeof value !== "string" || value.trim() === "") {
      throw new PlatformError("invalid", `${field} is required`, { retryable: false, httpStatus: 0 });
    }
    return value.trim();
  }

  private requireFence(fence: unknown): number {
    if (typeof fence !== "number" || !Number.isSafeInteger(fence) || fence < 1) {
      throw new PlatformError("invalid", "fence must be a positive integer", { retryable: false, httpStatus: 0 });
    }
    return fence;
  }

  private requireScope(scope: PlatformScope): PlatformScope {
    if (!isRecord(scope)) throw new PlatformError("invalid", "scope is required", { retryable: false, httpStatus: 0 });
    return { type: this.requireText(scope.type, "scope.type"), id: this.requireText(scope.id, "scope.id") };
  }

  private requireControl(control: PlatformControlRef): PlatformControlRef {
    if (!isRecord(control)) throw new PlatformError("invalid", "control is required", { retryable: false, httpStatus: 0 });
    return {
      worker_id: this.requireText(control.worker_id, "control.worker_id"),
      lease_id: this.requireText(control.lease_id, "control.lease_id"),
      fence: this.requireFence(control.fence),
    };
  }
}

/** Build the production platform client from explicit configuration (never logs secrets). */
export function createPlatformClient(options: PlatformClientOptions): PlatformClient {
  return new PlatformClient(options);
}
