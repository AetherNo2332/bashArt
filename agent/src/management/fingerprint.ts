/**
 * Send idempotency fingerprint compatible with the retired Go surface.
 *
 * The stored `agent_send_requests.fingerprint` column is shared with legacy
 * rows (S2 import) and with Go's `sendFingerprint`: SHA-256 hex of the Go
 * `json.Marshal` encoding of:
 *
 *   {scope:{type,id}, session_id, text, selections:[{id,kind,ref}],
 *    model_id, skill_ids, budget_microcredits, queue_mode}
 *
 * Go's encoder orders struct fields as declared, keeps empty arrays as `[]`,
 * has no `omitempty` on this shape, and HTML-escapes `<`, `>`, `&`, U+2028 and
 * U+2029. Reproducing it byte-for-byte keeps legacy-key replays idempotent
 * instead of turning them into `idempotency_conflict`.
 */
import { createHash } from 'node:crypto';

export interface SendFingerprintInput {
  scope: { type: string; id: string };
  sessionId: string;
  text: string;
  selections: readonly { id: string; kind: string; ref: string }[];
  modelId: string;
  skillIds: readonly string[];
  budgetMicrocredits: number;
  queueMode: string;
}

const HEX = '0123456789abcdef';

function unicodeEscape(code: number): string {
  return `\\u${HEX[(code >> 12) & 0xf]}${HEX[(code >> 8) & 0xf]}${HEX[(code >> 4) & 0xf]}${HEX[code & 0xf]}`;
}

/** Encode one JS string the way Go `encoding/json` does with HTML escaping. */
export function goJsonString(value: string): string {
  let out = '"';
  for (const ch of value) {
    const code = ch.codePointAt(0)!;
    if (code === 0x22) out += '\\"';
    else if (code === 0x5c) out += '\\\\';
    else if (code === 0x0a) out += '\\n';
    else if (code === 0x0d) out += '\\r';
    else if (code === 0x09) out += '\\t';
    else if (code < 0x20) out += unicodeEscape(code);
    else if (code === 0x3c) out += '\\u003c';
    else if (code === 0x3e) out += '\\u003e';
    else if (code === 0x26) out += '\\u0026';
    else if (code === 0x2028) out += '\\u2028';
    else if (code === 0x2029) out += '\\u2029';
    else if (code >= 0xd800 && code <= 0xdfff) out += '\ufffd';
    else out += ch;
  }
  return `${out}"`;
}

/** Canonical JSON bytes (as a string) hashed by the legacy fingerprint. */
export function sendFingerprintBody(input: SendFingerprintInput): string {
  const selections = input.selections
    .map(
      (sel) =>
        `{"id":${goJsonString(sel.id)},"kind":${goJsonString(sel.kind)},"ref":${goJsonString(sel.ref)}}`,
    )
    .join(',');
  const skills = input.skillIds.map((id) => goJsonString(id)).join(',');
  return (
    `{"scope":{"type":${goJsonString(input.scope.type)},"id":${goJsonString(input.scope.id)}},` +
    `"session_id":${goJsonString(input.sessionId)},` +
    `"text":${goJsonString(input.text)},` +
    `"selections":[${selections}],` +
    `"model_id":${goJsonString(input.modelId)},` +
    `"skill_ids":[${skills}],` +
    `"budget_microcredits":${JSON.stringify(input.budgetMicrocredits)},` +
    `"queue_mode":${goJsonString(input.queueMode)}}`
  );
}

/** Lowercase SHA-256 hex digest of the canonical send body. */
export function sendFingerprint(input: SendFingerprintInput): string {
  return createHash('sha256').update(sendFingerprintBody(input), 'utf8').digest('hex');
}
