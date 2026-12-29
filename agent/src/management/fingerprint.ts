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
import { goJsonString, sha256Hex } from '../canonical-json.js';

export { goJsonString } from '../canonical-json.js';

export interface SendFingerprintInput {
  scope: { type: string; id: string };
  sessionId: string;
  text: string;
  selections: readonly { id: string; kind: string; ref: string }[];
  modelId: string;
  /**
   * Optional; when non-empty it is appended as a separate member so legacy
   * fingerprints (no reasoning level) stay byte-for-byte compatible.
   */
  reasoningLevel?: string;
  skillIds: readonly string[];
  budgetMicrocredits: number;
  queueMode: string;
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
  const base =
    `{"scope":{"type":${goJsonString(input.scope.type)},"id":${goJsonString(input.scope.id)}},` +
    `"session_id":${goJsonString(input.sessionId)},` +
    `"text":${goJsonString(input.text)},` +
    `"selections":[${selections}],` +
    `"model_id":${goJsonString(input.modelId)},` +
    `"skill_ids":[${skills}],` +
    `"budget_microcredits":${JSON.stringify(input.budgetMicrocredits)},` +
    `"queue_mode":${goJsonString(input.queueMode)}}`;
  const reasoningLevel = input.reasoningLevel ?? "";
  if (reasoningLevel === "") return base;
  return `${base.slice(0, -1)},"reasoning_level":${goJsonString(reasoningLevel)}}`;
}

/** Lowercase SHA-256 hex digest of the canonical send body. */
export function sendFingerprint(input: SendFingerprintInput): string {
  return sha256Hex(sendFingerprintBody(input));
}
