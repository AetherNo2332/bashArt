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
import { AgentStoreError } from '../store/index.js';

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
  if (error instanceof AgentStoreError) {
    switch (error.code) {
      case 'not_found':
        return 'not_found';
      case 'invalid':
        return 'invalid';
      case 'owner_inactive':
        return 'owner_inactive';
      case 'conflict':
      case 'queue_paused':
      case 'lease_held':
      case 'terminal_conflict':
      case 'duplicate_event':
        return 'conflict';
      case 'idempotency_conflict':
        return 'idempotency_conflict';
      case 'lease_lost':
        return 'lease_lost';
      case 'approval_pending':
        return 'approval_required';
      case 'approval_expired':
        return 'approval_expired';
      case 'approval_denied':
      case 'approval_mismatch':
      case 'approval_invalid':
      case 'approval_consumed':
        return 'approval_invalid';
      case 'unavailable':
        return 'unavailable';
      default:
        return 'internal';
    }
  }
  return 'internal';
}
