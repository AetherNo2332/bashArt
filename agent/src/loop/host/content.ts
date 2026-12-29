// Canonical content carried in the frozen model-step message `content` string.
//
// The frozen frame only has a string content per message. Plain text stays a
// plain string. Whenever order-sensitive non-text parts are present (asset
// references, assistant tool calls) the whole content is serialized into a
// deterministic, self-describing envelope:
//
//   "\u0001bashart/content/v1\u0001" + JSON.stringify({ parts: [...] })
//
// The prefix is a control character that normal user/assistant text does not
// start with; a plain message that happens to start with it is itself encoded
// as an envelope so decoding is unambiguous. No URLs, credentials or bytes are
// ever embedded; asset parts only carry pinned (ref, version, kind) references
// for Go to authorize and resolve.

import type { RecoveryContentPart } from "../../frames.js";
import { ASSET_KINDS } from "../contract/generated.js";
import { RunFailure } from "../../worker/run-error.js";

export const CANONICAL_CONTENT_PREFIX = "\u0001bashart/content/v1\u0001";

const ID_RE = /^[A-Za-z0-9][A-Za-z0-9._:-]{0,95}$/;
const VALID_ASSET_KINDS = new Set<string>(ASSET_KINDS);

export type CanonicalAssetKind = (typeof ASSET_KINDS)[number];

export interface CanonicalTextPart {
  type: "text";
  text: string;
}

export interface CanonicalAssetPart {
  type: "asset";
  ref: string;
  version: string;
  kind: CanonicalAssetKind;
  mime_type?: string;
  alt?: string;
}

export interface CanonicalToolCallPart {
  type: "tool_call";
  call_id: string;
  name: string;
  args: Record<string, unknown>;
}

export type CanonicalPart = CanonicalTextPart | CanonicalAssetPart | CanonicalToolCallPart;

function invalid(message: string): never {
  throw new RunFailure("invalid_value", message);
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function exactKeys(value: Record<string, unknown>, required: string[], optional: string[], what: string): void {
  const allowed = new Set([...required, ...optional]);
  for (const key of Object.keys(value)) {
    if (!allowed.has(key)) invalid(`${what} has unknown field ${JSON.stringify(key)}`);
  }
  for (const key of required) {
    if (!(key in value)) invalid(`${what} is missing field ${JSON.stringify(key)}`);
  }
}

function validId(value: unknown, what: string): string {
  if (typeof value !== "string" || !ID_RE.test(value)) invalid(`${what} is not a valid id`);
  return value;
}

function nonEmptyString(value: unknown, what: string): string {
  if (typeof value !== "string" || value.trim() === "") invalid(`${what} must be a non-empty string`);
  return value;
}

export function normalizeAssetPart(input: unknown, what = "asset part"): CanonicalAssetPart {
  if (!isRecord(input)) invalid(`${what} must be an object`);
  exactKeys(input, ["type", "ref", "version", "kind"], ["mime_type", "alt"], what);
  if (input["type"] !== "asset") invalid(`${what} must have type "asset"`);
  const kind = input["kind"];
  if (typeof kind !== "string" || !VALID_ASSET_KINDS.has(kind)) invalid(`${what} has an unsupported kind`);
  const part: CanonicalAssetPart = {
    type: "asset",
    ref: validId(input["ref"], `${what}.ref`),
    version: nonEmptyString(input["version"], `${what}.version`),
    kind: kind as CanonicalAssetKind,
  };
  if (input["mime_type"] !== undefined) part.mime_type = nonEmptyString(input["mime_type"], `${what}.mime_type`);
  if (input["alt"] !== undefined) part.alt = nonEmptyString(input["alt"], `${what}.alt`);
  return part;
}

export function normalizeCanonicalPart(input: unknown, what = "content part"): CanonicalPart {
  if (!isRecord(input)) invalid(`${what} must be an object`);
  const type = input["type"];
  if (type === "text") {
    exactKeys(input, ["type", "text"], [], what);
    if (typeof input["text"] !== "string") invalid(`${what}.text must be a string`);
    return { type: "text", text: input["text"] };
  }
  if (type === "asset") return normalizeAssetPart(input, what);
  if (type === "tool_call") {
    exactKeys(input, ["type", "call_id", "name", "args"], [], what);
    if (!isRecord(input["args"])) invalid(`${what}.args must be an object`);
    return {
      type: "tool_call",
      call_id: validId(input["call_id"], `${what}.call_id`),
      name: validId(input["name"], `${what}.name`),
      args: input["args"],
    };
  }
  invalid(`${what} has an unsupported type`);
}

/** Recovery ledger parts are strictly validated before becoming canonical parts. */
export function normalizeRecoveryParts(content: readonly RecoveryContentPart[]): CanonicalPart[] {
  const parts: CanonicalPart[] = [];
  for (const part of content) {
    if (part.type === "text") {
      if (typeof part.text !== "string") invalid("recovery text part must be a string");
      parts.push({ type: "text", text: part.text });
    } else {
      parts.push(normalizeAssetPart(part, "recovery asset part"));
    }
  }
  return parts;
}

/** Serializes ordered parts. Text-only content stays readable plain text. */
export function serializeContentParts(parts: readonly CanonicalPart[]): string {
  const normalized = parts.map((part) => normalizeCanonicalPart(part));
  if (normalized.every((part) => part.type === "text")) {
    const joined = normalized.map((part) => (part as CanonicalTextPart).text).join("\n");
    if (!joined.startsWith(CANONICAL_CONTENT_PREFIX)) return joined;
  }
  if (normalized.length === 0) return "";
  return CANONICAL_CONTENT_PREFIX + JSON.stringify({ parts: normalized });
}

/**
 * Returns undefined when text is ordinary plain text. Malformed envelopes are
 * rejected, never treated as literal text.
 */
export function decodeCanonicalContent(text: string): CanonicalPart[] | undefined {
  if (!text.startsWith(CANONICAL_CONTENT_PREFIX)) return undefined;
  let parsed: unknown;
  try {
    parsed = JSON.parse(text.slice(CANONICAL_CONTENT_PREFIX.length));
  } catch {
    invalid("canonical content envelope is not valid json");
  }
  if (!isRecord(parsed)) invalid("canonical content envelope must be an object");
  exactKeys(parsed, ["parts"], [], "canonical content envelope");
  if (!Array.isArray(parsed["parts"]) || parsed["parts"].length === 0) {
    invalid("canonical content envelope must contain parts");
  }
  return parsed["parts"].map((part: unknown) => normalizeCanonicalPart(part, "canonical content part"));
}

/** Plain text projection of ordered parts (used for final text and input matching). */
export function plainTextOfParts(parts: readonly CanonicalPart[]): string {
  const texts: string[] = [];
  for (const part of parts) {
    if (part.type === "text" && part.text !== "") texts.push(part.text);
  }
  return texts.join("\n");
}

/** Serializes one recovery ledger content list into the canonical string. */
export function serializeRecoveryContent(content: readonly RecoveryContentPart[]): string {
  return serializeContentParts(normalizeRecoveryParts(content));
}
