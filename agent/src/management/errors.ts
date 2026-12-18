/**
 * Public status mapping for AgentStore failures.
 *
 * Mirrors the retired Go handler `statusOf` plus the new store error codes:
 *  - invalid -> 400
 *  - denied / owner_inactive -> 403
 *  - not_found -> 404
 *  - conflict, idempotency_conflict, queue_paused, approval_expired and the
 *    lease/terminal/approval conflict family -> 409
 *  - everything else (internal, unavailable, unknown) -> 500
 */
import { AgentStoreError, toPlatformErrorCode } from '../store/errors.js';

const STATUS_BY_CODE: Record<string, number> = {
  invalid: 400,
  owner_inactive: 403,
  not_found: 404,
  conflict: 409,
  idempotency_conflict: 409,
  queue_paused: 409,
  approval_expired: 409,
  lease_lost: 409,
  lease_held: 409,
  terminal_conflict: 409,
  duplicate_event: 409,
  approval_pending: 409,
  approval_denied: 409,
  approval_mismatch: 409,
  approval_invalid: 409,
  approval_consumed: 409,
  unavailable: 500,
  internal: 500,
};

/** HTTP status for a store/management error; unclassified errors are 500. */
export function httpStatusForError(error: unknown): number {
  if (error instanceof AgentStoreError) {
    return STATUS_BY_CODE[error.code] ?? 500;
  }
  return 500;
}

/** Frozen B02 platform error code for a store failure (used on internal routes). */
export function platformErrorCodeFor(error: unknown): string {
  if (error instanceof AgentStoreError) return toPlatformErrorCode(error.code);
  return 'internal';
}
