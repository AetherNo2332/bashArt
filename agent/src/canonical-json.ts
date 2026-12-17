/**
 * Single source for canonical compact JSON, Go-compatible string escaping and
 * SHA-256 hex digests shared by agentcore, the scheduler tool runtime and the
 * management send fingerprint.
 *
 * Encoding mirrors Go `encoding/json` with HTML escaping enabled:
 *  - object keys are sorted recursively, array order is kept, output is compact;
 *  - `<`, `>`, `&`, U+2028 and U+2029 are escaped inside strings;
 *  - control characters use Go's spellings (`\b`, `\f`, `\n`, `\r`, `\t`, other
 *    values below U+0020 as `\u00xx`);
 *  - lone UTF-16 surrogates (0xd800..0xdfff) become U+FFFD. Go decodes an
 *    unpaired `\ud800`-style JSON escape to the replacement character and
 *    re-encodes it as plain UTF-8, so JS strings holding a lone surrogate must
 *    do the same or digests drift between the two runtimes.
 *
 * Numbers follow JS `JSON.stringify` (integer/string tool args match Go
 * `json.Number`).
 */
import { createHash } from "node:crypto";

const HEX = "0123456789abcdef";

function unicodeEscape(code: number): string {
  return `\\u${HEX[(code >> 12) & 0xf]}${HEX[(code >> 8) & 0xf]}${HEX[(code >> 4) & 0xf]}${HEX[code & 0xf]}`;
}

/** Encode one JS string the way Go `encoding/json` does with HTML escaping. */
export function goJsonString(value: string): string {
  let out = '"';
  for (const ch of value) {
    const code = ch.codePointAt(0)!;
    if (code === 0x22) out += '\\"';
    else if (code === 0x5c) out += "\\\\";
    else if (code === 0x08) out += "\\b";
    else if (code === 0x0c) out += "\\f";
    else if (code === 0x0a) out += "\\n";
    else if (code === 0x0d) out += "\\r";
    else if (code === 0x09) out += "\\t";
    else if (code < 0x20) out += unicodeEscape(code);
    else if (code === 0x3c) out += "\\u003c";
    else if (code === 0x3e) out += "\\u003e";
    else if (code === 0x26) out += "\\u0026";
    else if (code === 0x2028) out += "\\u2028";
    else if (code === 0x2029) out += "\\u2029";
    else if (code >= 0xd800 && code <= 0xdfff) out += "\ufffd";
    else out += ch;
  }
  return `${out}"`;
}

/**
 * Canonical compact JSON: object keys sorted recursively, array order kept,
 * strings escaped with the Go-compatible encoder above. Used for tool args
 * digests and approval bindings shared with Go `agentWorkerCanonicalJSON`.
 */
export function canonicalJson(value: unknown): string {
  if (typeof value === "string") return goJsonString(value);
  if (value === null || typeof value !== "object") return JSON.stringify(value ?? null);
  if (Array.isArray(value)) return `[${value.map((item) => canonicalJson(item)).join(",")}]`;
  const record = value as Record<string, unknown>;
  const keys = Object.keys(record).sort();
  return `{${keys.map((key) => `${goJsonString(key)}:${canonicalJson(record[key])}`).join(",")}}`;
}

/** Lowercase SHA-256 hex digest of UTF-8 text. */
export function sha256Hex(text: string): string {
  return createHash("sha256").update(text, "utf8").digest("hex");
}

/** sha256(canonical args JSON) hex: same bytes Go checks as the approval call_digest. */
export function argsDigest(args: Record<string, unknown>): string {
  return sha256Hex(canonicalJson(args ?? {}));
}
