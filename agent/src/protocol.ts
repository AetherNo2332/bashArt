// Strict validator for /internal-agent frames. Mirrors
// backend/foundation/agentprotocol and is checked against the same
// contracts/agentprotocol/examples/cases.json as the Go side.

export const PROTOCOL = "agentprotocol/v1";
export const MAX_FRAME_BYTES = 4 << 20;
export const RECOVERY_FORMAT = "agent-recovery/v1";

export const CLASS_RETRYABLE = "retryable";
export const CLASS_STOP = "stop";

export type ErrorCode =
  | "unavailable"
  | "rate_limited"
  | "timeout"
  | "stream_interrupted"
  | "invalid_frame"
  | "unknown_field"
  | "unsupported_version"
  | "unauthenticated"
  | "forbidden"
  | "run_not_found"
  | "lease_lost"
  | "canceled"
  | "duplicate_step_mismatch"
  | "approval_pending"
  | "budget_exhausted"
  | "scope_not_enabled"
  | "definition_mismatch"
  | "permission_denied"
  | "internal"
  | "missing_field"
  | "invalid_type"
  | "invalid_value"
  | "invalid_error_class"
  | "duplicate_id"
  | "broken_link"
  | "tool_call_mismatch"
  | "stale_checkpoint";

const RETRYABLE = new Set<string>([
  "unavailable",
  "rate_limited",
  "timeout",
  "stream_interrupted",
]);

const STOP = new Set<string>([
  "invalid_frame",
  "unknown_field",
  "unsupported_version",
  "unauthenticated",
  "forbidden",
  "run_not_found",
  "lease_lost",
  "canceled",
  "duplicate_step_mismatch",
  "approval_pending",
  "budget_exhausted",
  "scope_not_enabled",
  "definition_mismatch",
  "permission_denied",
  "internal",
  "missing_field",
  "invalid_type",
  "invalid_value",
  "invalid_error_class",
  "duplicate_id",
  "broken_link",
  "tool_call_mismatch",
  "stale_checkpoint",
]);

export function classOf(code: string): typeof CLASS_RETRYABLE | typeof CLASS_STOP | "" {
  if (RETRYABLE.has(code)) return CLASS_RETRYABLE;
  if (STOP.has(code)) return CLASS_STOP;
  return "";
}

export function isRetryable(code: string): boolean {
  return RETRYABLE.has(code);
}

export class FrameError extends Error {
  constructor(
    readonly code: string,
    message: string,
  ) {
    super(message);
    this.name = "FrameError";
  }
}

export type ValidationResult =
  | { valid: true }
  | { valid: false; code: string; message: string };

type Obj = Record<string, unknown>;

function isObj(v: unknown): v is Obj {
  return typeof v === "object" && v !== null && !Array.isArray(v);
}

function fail(code: string, message: string): never {
  throw new FrameError(code, message);
}

function verifyKeys(o: Obj, required: string[], optional: string[] = []): void {
  const allowed = new Set([...required, ...optional]);
  for (const k of Object.keys(o)) {
    if (!allowed.has(k)) fail("unknown_field", `unknown field ${JSON.stringify(k)}`);
  }
  for (const k of required) {
    if (!(k in o)) fail("missing_field", `missing field ${JSON.stringify(k)}`);
  }
}

const ID_RE = /^[A-Za-z0-9][A-Za-z0-9._:-]{0,95}$/;

function asString(v: unknown, key: string, allowEmpty = false): string {
  if (typeof v !== "string") fail("invalid_type", `${key} must be a string`);
  if (!allowEmpty && v.trim().length === 0) fail("invalid_value", `${key} must not be empty`);
  return v;
}

function str(o: Obj, key: string, allowEmpty = false): string {
  if (!(key in o)) fail("missing_field", `missing field ${JSON.stringify(key)}`);
  return asString(o[key], key, allowEmpty);
}

function optStr(o: Obj, key: string): string | undefined {
  if (!(key in o)) return undefined;
  return asString(o[key], key);
}

function id(o: Obj, key: string): string {
  const s = str(o, key);
  if (!ID_RE.test(s)) fail("invalid_value", `${key} is not a valid id`);
  return s;
}

function intVal(v: unknown, key: string, min = Number.MIN_SAFE_INTEGER, max = Number.MAX_SAFE_INTEGER): number {
  if (typeof v !== "number" || !Number.isSafeInteger(v)) fail("invalid_type", `${key} must be an integer`);
  if (v < min || v > max) fail("invalid_value", `${key} out of range`);
  return v;
}

function int(o: Obj, key: string, min?: number, max?: number): number {
  if (!(key in o)) fail("missing_field", `missing field ${JSON.stringify(key)}`);
  return intVal(o[key], key, min, max);
}

function optInt(o: Obj, key: string, min?: number, max?: number): number | undefined {
  if (!(key in o)) return undefined;
  return intVal(o[key], key, min, max);
}

function bool(o: Obj, key: string): boolean {
  if (!(key in o)) fail("missing_field", `missing field ${JSON.stringify(key)}`);
  if (typeof o[key] !== "boolean") fail("invalid_type", `${key} must be a boolean`);
  return o[key] as boolean;
}

function objOf(v: unknown, key: string): Obj {
  if (!isObj(v)) fail("invalid_type", `${key} must be an object`);
  return v;
}

function obj(o: Obj, key: string): Obj {
  if (!(key in o)) fail("missing_field", `missing field ${JSON.stringify(key)}`);
  return objOf(o[key], key);
}

function optObj(o: Obj, key: string): Obj | undefined {
  if (!(key in o)) return undefined;
  return objOf(o[key], key);
}

function arr(o: Obj, key: string): unknown[] {
  if (!(key in o)) fail("missing_field", `missing field ${JSON.stringify(key)}`);
  if (!Array.isArray(o[key])) fail("invalid_type", `${key} must be an array`);
  return o[key] as unknown[];
}

function enumOf(o: Obj, key: string, allowed: string[]): string {
  const s = str(o, key);
  if (!allowed.includes(s)) fail("invalid_value", `${key}=${JSON.stringify(s)} is not allowed`);
  return s;
}

const RFC3339 = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:\d{2})$/;

function timestamp(o: Obj, key: string): string {
  const s = str(o, key);
  if (!RFC3339.test(s) || Number.isNaN(Date.parse(s))) fail("invalid_value", `${key} must be RFC3339`);
  return s;
}

function validateLease(v: unknown): Obj {
  const lease = objOf(v, "lease");
  verifyKeys(lease, ["run_id", "lease_id", "fence"]);
  id(lease, "run_id");
  id(lease, "lease_id");
  int(lease, "fence", 1, 2 ** 40);
  return lease;
}

function leaseField(o: Obj): Obj {
  if (!("lease" in o)) fail("missing_field", `missing field "lease"`);
  return validateLease(o["lease"]);
}

function validateUsage(v: unknown, label = "usage"): void {
  const u = objOf(v, label);
  verifyKeys(u, ["input_tokens", "output_tokens"], ["cached_tokens", "cache_write_tokens"]);
  for (const k of ["input_tokens", "output_tokens", "cached_tokens", "cache_write_tokens"]) {
    if (k in u) int(u, k, 0, 2 ** 40);
  }
}

function validateUsageBucket(v: unknown, label: string): void {
  const b = objOf(v, label);
  verifyKeys(
    b,
    ["steps", "input_tokens", "output_tokens", "cache_countable_input_tokens"],
    ["cached_tokens", "cache_write_tokens"],
  );
  for (const k of [
    "steps",
    "input_tokens",
    "output_tokens",
    "cached_tokens",
    "cache_write_tokens",
    "cache_countable_input_tokens",
  ]) {
    if (k in b) int(b, k, 0, 2 ** 40);
  }
}

function validateUsageBreakdown(v: unknown): void {
  const b = objOf(v, "usage_breakdown");
  verifyKeys(b, ["chat", "compaction"]);
  validateUsageBucket(b["chat"], "usage_breakdown.chat");
  validateUsageBucket(b["compaction"], "usage_breakdown.compaction");
}

function validateToolSpec(v: unknown): void {
  const t = objOf(v, "tools[]");
  verifyKeys(t, ["name", "version", "input_schema", "write", "approval"], ["description", "output_schema"]);
  id(t, "name");
  int(t, "version", 1);
  if (!("input_schema" in t)) fail("missing_field", `missing field "input_schema"`);
  if ("output_schema" in t && typeof t["output_schema"] !== "object") fail("invalid_type", "output_schema must be an object");
  bool(t, "write");
  enumOf(t, "approval", ["none", "always", "by_policy"]);
}

function validateScope(v: unknown): void {
  const s = objOf(v, "scope");
  verifyKeys(s, ["type", "id"]);
  str(s, "type");
  id(s, "id");
}

function validateToolCall(c: unknown, key: string): void {
  const call = objOf(c, key);
  verifyKeys(call, ["call_id", "name", "args"]);
  id(call, "call_id");
  id(call, "name");
  obj(call, "args");
}

function validateErrorFrame(m: Obj): void {
  verifyKeys(m, ["type", "protocol", "code", "class", "message"], ["step_id", "retry_after_ms"]);
  const code = str(m, "code");
  const want = classOf(code);
  if (want === "") fail("invalid_value", `unknown error code ${JSON.stringify(code)}`);
  const cls = enumOf(m, "class", [CLASS_RETRYABLE, CLASS_STOP]);
  if (cls !== want) fail("invalid_error_class", `code ${code} requires class ${want}`);
  str(m, "message");
  const step = optStr(m, "step_id");
  if (code === "stream_interrupted" && !step) fail("missing_field", "stream_interrupted requires step_id");
  optInt(m, "retry_after_ms", 0, 600000);
}

// ---- recovery ledger (snapshot.recovery) ----
// Single source for reconstructing the active branch. snapshot.history stays
// a display projection only.

function optionalIdOf(o: Obj, key: string): string {
  if (!(key in o)) return "";
  const s = asString(o[key], key);
  if (!ID_RE.test(s)) fail("invalid_value", `${key} is not a valid id`);
  return s;
}

function nullableIdOf(v: unknown, key: string): string {
  if (v === null) return "";
  const s = asString(v, key);
  if (!ID_RE.test(s)) fail("invalid_value", `${key} is not a valid id`);
  return s;
}

function validateRecoveryContent(items: unknown[]): void {
  for (const item of items) {
    const part = objOf(item, "content[]");
    const typ = enumOf(part, "type", ["text", "asset"]);
    if (typ === "text") {
      verifyKeys(part, ["type", "text"]);
      str(part, "text");
    } else {
      verifyKeys(part, ["type", "ref", "version", "kind"], ["mime_type", "alt"]);
      id(part, "ref");
      str(part, "version");
      enumOf(part, "kind", ["image", "video", "audio", "file"]);
      optStr(part, "mime_type");
      optStr(part, "alt");
    }
  }
}

interface RecoveryEntryShape {
  id: string;
  parent: string;
  role: string;
  calls: string[];
  toolCall: string;
  message: string;
}

function validateRecovery(v: unknown): void {
  const r = objOf(v, "recovery");
  verifyKeys(r, ["format", "entries", "leaf_id", "injected_message_ids", "confirmed_seq"], ["checkpoint"]);
  const format = str(r, "format");
  if (format !== RECOVERY_FORMAT) fail("invalid_value", `recovery.format must be ${RECOVERY_FORMAT}`);
  const entries = new Map<string, RecoveryEntryShape>();
  for (const item of arr(r, "entries")) {
    const e = objOf(item, "recovery.entries[]");
    const role = enumOf(e, "role", ["user", "assistant", "tool", "injected"]);
    if (role === "user" || role === "injected") {
      verifyKeys(e, ["id", "parent_id", "run_id", "role", "content"], ["message_id"]);
    } else if (role === "assistant") {
      verifyKeys(e, ["id", "parent_id", "run_id", "role", "content", "tool_calls"]);
    } else {
      verifyKeys(
        e,
        ["id", "parent_id", "run_id", "role", "content", "tool_call_id", "name", "is_error"],
        ["receipt_id"],
      );
    }
    const entryId = id(e, "id");
    if (entries.has(entryId)) fail("duplicate_id", `duplicate recovery entry id ${entryId}`);
    const parent = nullableIdOf(e["parent_id"], "parent_id");
    id(e, "run_id");
    validateRecoveryContent(arr(e, "content"));
    const info: RecoveryEntryShape = { id: entryId, parent, role, calls: [], toolCall: "", message: "" };
    if (role === "user" || role === "injected") {
      info.message = optionalIdOf(e, "message_id");
    } else if (role === "assistant") {
      for (const ci of arr(e, "tool_calls")) {
        const c = objOf(ci, "tool_calls[]");
        verifyKeys(c, ["call_id", "name", "args"], ["receipt_id"]);
        const callId = id(c, "call_id");
        id(c, "name");
        obj(c, "args");
        optionalIdOf(c, "receipt_id");
        info.calls.push(callId);
      }
    } else {
      info.toolCall = id(e, "tool_call_id");
      id(e, "name");
      bool(e, "is_error");
      optionalIdOf(e, "receipt_id");
    }
    entries.set(entryId, info);
  }

  for (const e of entries.values()) {
    if (e.parent !== "" && !entries.has(e.parent)) fail("broken_link", `parent_id ${e.parent} does not exist`);
  }

  const leaf = nullableIdOf(r["leaf_id"], "leaf_id");
  let branch: RecoveryEntryShape[] = [];
  if (leaf !== "") {
    if (!entries.has(leaf)) fail("broken_link", `leaf_id ${leaf} is not an entry`);
    const seen = new Set<string>();
    let cur = leaf;
    while (cur !== "") {
      if (seen.has(cur)) fail("broken_link", `recovery parent cycle at ${cur}`);
      const en = entries.get(cur);
      if (!en) fail("broken_link", `parent_id ${cur} does not exist`);
      seen.add(cur);
      branch.push(en);
      cur = en.parent;
    }
    branch = branch.reverse();
  }

  const definedCalls = new Set<string>();
  const resultSeen = new Set<string>();
  const branchMessages = new Set<string>();
  const onBranch = new Set<string>();
  for (const e of branch) {
    onBranch.add(e.id);
    if (e.message !== "") branchMessages.add(e.message);
    if (e.role === "assistant") {
      for (const callId of e.calls) {
        if (definedCalls.has(callId)) fail("duplicate_id", `duplicate tool call id ${callId} on the active branch`);
        definedCalls.add(callId);
      }
    } else if (e.role === "tool") {
      if (!definedCalls.has(e.toolCall)) fail("tool_call_mismatch", `tool result ${e.toolCall} has no matching call`);
      if (resultSeen.has(e.toolCall)) fail("duplicate_id", `duplicate tool result for call ${e.toolCall}`);
      resultSeen.add(e.toolCall);
    }
  }

  const injected = new Set<string>();
  for (const item of arr(r, "injected_message_ids")) {
    const mid = asString(item, "injected_message_ids[]");
    if (!ID_RE.test(mid)) fail("invalid_value", "injected_message_ids[] is not a valid id");
    if (injected.has(mid)) fail("duplicate_id", `duplicate injected message id ${mid}`);
    injected.add(mid);
    if (!branchMessages.has(mid)) {
      fail("invalid_value", `injected message id ${mid} is not a user/injected entry on the active branch`);
    }
  }

  const confirmedSeq = int(r, "confirmed_seq", 0, 2 ** 50);
  if ("checkpoint" in r && r["checkpoint"] !== null) {
    const cp = objOf(r["checkpoint"], "checkpoint");
    verifyKeys(cp, ["id", "summary", "through_entry_id", "confirmed_seq"]);
    id(cp, "id");
    str(cp, "summary");
    const through = id(cp, "through_entry_id");
    const cpSeq = int(cp, "confirmed_seq", 0, 2 ** 50);
    if (!onBranch.has(through)) fail("stale_checkpoint", `checkpoint through_entry_id ${through} is not on the active branch`);
    if (cpSeq > confirmedSeq) fail("stale_checkpoint", "checkpoint confirmed_seq is ahead of recovery.confirmed_seq");
  }
}

function validateFrameObject(m: Obj): void {
  const type = str(m, "type");
  const proto = str(m, "protocol");
  if (proto !== PROTOCOL) fail("unsupported_version", `protocol ${JSON.stringify(proto)} is not ${PROTOCOL}`);

  switch (type) {
    case "claim.request":
      verifyKeys(m, ["type", "protocol", "worker_id", "slots_free"]);
      id(m, "worker_id");
      int(m, "slots_free", 1, 64);
      return;
    case "claim.result": {
      verifyKeys(m, ["type", "protocol", "claim", "retry_after_ms"]);
      int(m, "retry_after_ms", 0, 600000);
      const claim = m["claim"];
      if (claim === null) return;
      const c = objOf(claim, "claim");
      verifyKeys(c, ["run_id", "lease_id", "fence", "lease_expires_at"]);
      id(c, "run_id");
      id(c, "lease_id");
      int(c, "fence", 1, 2 ** 40);
      timestamp(c, "lease_expires_at");
      return;
    }
    case "renew.request":
      verifyKeys(m, ["type", "protocol", "lease"]);
      leaseField(m);
      return;
    case "renew.result":
      verifyKeys(m, ["type", "protocol", "lease_expires_at", "cancel_requested"]);
      timestamp(m, "lease_expires_at");
      bool(m, "cancel_requested");
      return;
    case "cancel.request":
      verifyKeys(m, ["type", "protocol", "lease"], ["reason"]);
      leaseField(m);
      optStr(m, "reason");
      return;
    case "cancel.result":
      verifyKeys(m, ["type", "protocol", "status"]);
      enumOf(m, "status", ["canceled", "terminal"]);
      return;
    case "snapshot.request":
      verifyKeys(m, ["type", "protocol", "lease"]);
      leaseField(m);
      return;
    case "snapshot.result": {
      verifyKeys(m, ["type", "protocol", "snapshot"]);
      const s = obj(m, "snapshot");
      verifyKeys(
        s,
        ["run_id", "session_id", "definition_id", "definition_version", "scope", "owner_user_id", "status", "model", "input", "history", "tools", "budget", "cancel_requested"],
        ["recovery", "reasoning_level"],
      );
      for (const k of ["run_id", "session_id", "owner_user_id", "definition_id"]) id(s, k);
      int(s, "definition_version", 1);
      enumOf(s, "status", ["running"]);
      validateScope(s["scope"]);
      const model = obj(s, "model");
      verifyKeys(model, ["id", "context_window", "max_output_tokens"]);
      str(model, "id");
      int(model, "context_window", 1);
      int(model, "max_output_tokens", 1);
      const input = obj(s, "input");
      verifyKeys(input, ["text"], ["selections"]);
      str(input, "text");
      if ("selections" in input) {
        if (!Array.isArray(input["selections"])) fail("invalid_type", "selections must be an array");
        for (const item of input["selections"] as unknown[]) {
          const sel = objOf(item, "selection");
          verifyKeys(sel, ["id", "kind", "ref"]);
          str(sel, "id");
          str(sel, "kind");
          str(sel, "ref");
        }
      }
      for (const item of arr(s, "history")) {
        const msg = objOf(item, "history[]");
        verifyKeys(msg, ["role", "content"]);
        enumOf(msg, "role", ["user", "assistant", "tool"]);
        str(msg, "content");
      }
      for (const item of arr(s, "tools")) validateToolSpec(item);
      const budget = obj(s, "budget");
      verifyKeys(budget, ["max_steps", "max_cost_microcredits"]);
      int(budget, "max_steps", 1, 2 ** 20);
      int(budget, "max_cost_microcredits", 0, 2 ** 50);
      if ("reasoning_level" in s) {
        enumOf(s, "reasoning_level", ["minimal", "low", "medium", "high", "xhigh", "max"]);
      }
      bool(s, "cancel_requested");
      if ("recovery" in s) validateRecovery(s["recovery"]);
      return;
    }
    case "model-step.request": {
      verifyKeys(m, ["type", "protocol", "lease", "step_id", "step_index", "request"]);
      leaseField(m);
      id(m, "step_id");
      int(m, "step_index", 0);
      const req = obj(m, "request");
      verifyKeys(req, ["messages"], ["system", "tools", "max_output_tokens", "reasoning"]);
      optStr(req, "system");
      optInt(req, "max_output_tokens", 1);
      if ("reasoning" in req) {
        enumOf(req, "reasoning", ["minimal", "low", "medium", "high", "xhigh", "max"]);
      }
      if ("tools" in req) {
        if (!Array.isArray(req["tools"])) fail("invalid_type", "tools must be an array");
        for (const t of req["tools"] as unknown[]) {
          const name = asString(t, "tools[]");
          if (!ID_RE.test(name)) fail("invalid_value", "tools[] is not a valid tool name");
        }
      }
      const messages = arr(req, "messages");
      if (messages.length === 0) fail("invalid_value", "messages must not be empty");
      for (const item of messages) {
        const msg = objOf(item, "messages[]");
        verifyKeys(msg, ["role", "content"], ["tool_call_id", "name"]);
        enumOf(msg, "role", ["user", "assistant", "tool"]);
        str(msg, "content");
        optStr(msg, "tool_call_id");
        optStr(msg, "name");
      }
      return;
    }
    case "model-step.result": {
      verifyKeys(m, ["type", "protocol", "step_id", "status", "message", "usage", "stop_reason", "cost_microcredits"]);
      id(m, "step_id");
      enumOf(m, "status", ["completed"]);
      int(m, "cost_microcredits", 0, 2 ** 50);
      enumOf(m, "stop_reason", ["stop", "tool_use", "length"]);
      validateUsage(m["usage"]);
      const msg = obj(m, "message");
      verifyKeys(msg, ["text", "tool_calls"]);
      str(msg, "text", true);
      for (const c of arr(msg, "tool_calls")) validateToolCall(c, "tool_calls[]");
      return;
    }
    case "tool-batch.request": {
      verifyKeys(m, ["type", "protocol", "lease", "batch_id", "step_id", "calls"]);
      leaseField(m);
      id(m, "batch_id");
      id(m, "step_id");
      const calls = arr(m, "calls");
      if (calls.length === 0 || calls.length > 64) fail("invalid_value", "calls must contain 1..64 entries");
      for (const c of calls) validateToolCall(c, "calls[]");
      return;
    }
    case "tool-batch.result": {
      verifyKeys(m, ["type", "protocol", "batch_id", "decisions", "next_index"]);
      id(m, "batch_id");
      int(m, "next_index", 0);
      for (const item of arr(m, "decisions")) {
        const d = objOf(item, "decisions[]");
        verifyKeys(d, ["call_id", "status"], ["approval_id", "reason"]);
        id(d, "call_id");
        enumOf(d, "status", ["execute", "pending_approval", "denied"]);
        optStr(d, "approval_id");
        optStr(d, "reason");
      }
      return;
    }
    case "tool-advance.request":
      verifyKeys(m, ["type", "protocol", "lease", "batch_id", "after_index"]);
      leaseField(m);
      id(m, "batch_id");
      int(m, "after_index", 0);
      return;
    case "tool-advance.result": {
      verifyKeys(m, ["type", "protocol", "batch_id", "status", "results", "next_index"], ["approval"]);
      id(m, "batch_id");
      enumOf(m, "status", ["pending_approval", "partial", "complete", "denied"]);
      int(m, "next_index", 0);
      for (const item of arr(m, "results")) {
        const r = objOf(item, "results[]");
        verifyKeys(r, ["call_id", "status"], ["content", "error", "cost", "calls"]);
        id(r, "call_id");
        enumOf(r, "status", ["ok", "error", "denied", "pending_approval"]);
        if ("content" in r) {
          if (!Array.isArray(r["content"])) fail("invalid_type", "content must be an array");
          for (const ci of r["content"] as unknown[]) {
            const c = objOf(ci, "content[]");
            verifyKeys(c, ["kind"], ["text", "ref"]);
            str(c, "kind");
          }
        }
        if ("error" in r) {
          const e = objOf(r["error"], "error");
          verifyKeys(e, ["class", "message"], ["retryable"]);
          enumOf(e, "class", ["invalid", "denied", "unavailable", "rate_limited", "internal"]);
          str(e, "message");
          if ("retryable" in e && typeof e["retryable"] !== "boolean") fail("invalid_type", "retryable must be a boolean");
        }
        if ("cost" in r) {
          if (!Array.isArray(r["cost"])) fail("invalid_type", "cost must be an array");
          for (const ci of r["cost"] as unknown[]) {
            const c = objOf(ci, "cost[]");
            verifyKeys(c, ["unit", "amount", "ledger"]);
            str(c, "unit");
            int(c, "amount", 0);
            str(c, "ledger");
          }
        }
        if ("calls" in r) str(r, "calls");
      }
      if ("approval" in m) {
        const ap = objOf(m["approval"], "approval");
        verifyKeys(ap, ["approval_id", "status"]);
        id(ap, "approval_id");
        enumOf(ap, "status", ["pending", "approved", "denied"]);
      }
      return;
    }
    case "compaction.request": {
      verifyKeys(m, ["type", "protocol", "lease", "compaction_id", "reason", "checkpoint"]);
      leaseField(m);
      id(m, "compaction_id");
      enumOf(m, "reason", ["budget", "overflow", "manual"]);
      const cp = obj(m, "checkpoint");
      verifyKeys(cp, ["summary", "replaces_through_index", "tokens_before", "tokens_after"]);
      str(cp, "summary");
      for (const k of ["replaces_through_index", "tokens_before", "tokens_after"]) int(cp, k, 0);
      return;
    }
    case "compaction.result":
      verifyKeys(m, ["type", "protocol", "compaction_id", "status"], ["checkpoint_id"]);
      id(m, "compaction_id");
      enumOf(m, "status", ["accepted", "rejected", "stale"]);
      optStr(m, "checkpoint_id");
      return;
    case "events.request": {
      verifyKeys(m, ["type", "protocol", "lease", "events"]);
      leaseField(m);
      for (const item of arr(m, "events")) {
        const e = objOf(item, "events[]");
        verifyKeys(e, ["event_id", "kind"], ["text", "call_id", "name", "status"]);
        id(e, "event_id");
        enumOf(e, "kind", ["text_delta", "tool_call", "tool_result", "status"]);
        for (const k of ["text", "call_id", "name", "status"]) optStr(e, k);
      }
      return;
    }
    case "events.result":
      verifyKeys(m, ["type", "protocol", "accepted", "latest_seq"]);
      int(m, "accepted", 0);
      int(m, "latest_seq", 0);
      return;
    case "terminal.request": {
      verifyKeys(m, ["type", "protocol", "lease", "status"], [
        "final_text",
        "error",
        "usage",
        "last_usage",
        "last_chat_usage",
        "usage_breakdown",
      ]);
      leaseField(m);
      enumOf(m, "status", ["succeeded", "failed", "canceled"]);
      optStr(m, "final_text");
      if ("error" in m) {
        const e = objOf(m["error"], "error");
        verifyKeys(e, ["code", "message"], ["retryable"]);
        const code = str(e, "code");
        if (classOf(code) === "") fail("invalid_value", `unknown error code ${JSON.stringify(code)}`);
        str(e, "message");
        if ("retryable" in e && typeof e["retryable"] !== "boolean") fail("invalid_type", "retryable must be a boolean");
      }
      if ("usage" in m) validateUsage(m["usage"], "usage");
      if ("last_usage" in m) validateUsage(m["last_usage"], "last_usage");
      if ("last_chat_usage" in m) validateUsage(m["last_chat_usage"], "last_chat_usage");
      if ("usage_breakdown" in m) validateUsageBreakdown(m["usage_breakdown"]);
      return;
    }
    case "terminal.result":
      verifyKeys(m, ["type", "protocol", "status", "duplicate"]);
      enumOf(m, "status", ["succeeded", "failed", "canceled"]);
      bool(m, "duplicate");
      return;
    case "error":
      validateErrorFrame(m);
      return;
    default:
      fail("invalid_frame", `unknown frame type ${JSON.stringify(type)}`);
  }
}

/** Validate one already-parsed frame value. */
export function validateFrame(input: unknown): ValidationResult {
  try {
    if (!isObj(input)) return { valid: false, code: "invalid_frame", message: "not a json object" };
    validateFrameObject(input);
    return { valid: true };
  } catch (e) {
    if (e instanceof FrameError) return { valid: false, code: e.code, message: e.message };
    throw e;
  }
}

/** Validate one raw JSON frame (bytes or text): bounded, strict, no trailing content. */
export function validateRawFrame(raw: string | Uint8Array): ValidationResult {
  const bytes = typeof raw === "string" ? Buffer.byteLength(raw, "utf8") : raw.byteLength;
  if (bytes === 0) return { valid: false, code: "invalid_frame", message: "empty frame" };
  if (bytes > MAX_FRAME_BYTES) return { valid: false, code: "invalid_frame", message: "frame too large" };
  let parsed: unknown;
  try {
    parsed = JSON.parse(typeof raw === "string" ? raw : Buffer.from(raw).toString("utf8"));
  } catch {
    return { valid: false, code: "invalid_frame", message: "not valid json" };
  }
  return validateFrame(parsed);
}

export function assertValidFrame(input: unknown): void {
  const result = validateFrame(input);
  if (!result.valid) throw new FrameError(result.code, result.message);
}
