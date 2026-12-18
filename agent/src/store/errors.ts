/**
 * Classified Agent store failures. Callers branch on `code`, never on message
 * text. `toPlatformErrorCode` maps the detailed store code to the frozen B02
 * platform error vocabulary; B07/B08 can use either layer.
 */
export type StoreErrorCode =
  | 'invalid'
  | 'not_found'
  | 'conflict'
  | 'idempotency_conflict'
  | 'queue_paused'
  | 'owner_inactive'
  | 'lease_lost'
  | 'lease_held'
  | 'terminal_conflict'
  | 'duplicate_event'
  | 'approval_pending'
  | 'approval_denied'
  | 'approval_expired'
  | 'approval_mismatch'
  | 'approval_invalid'
  | 'approval_consumed'
  | 'unavailable'
  | 'internal';

const DEFAULT_RETRYABLE: Record<StoreErrorCode, boolean> = {
  invalid: false,
  not_found: false,
  conflict: false,
  idempotency_conflict: false,
  queue_paused: false,
  owner_inactive: false,
  lease_lost: false,
  lease_held: true,
  terminal_conflict: false,
  duplicate_event: false,
  approval_pending: false,
  approval_denied: false,
  approval_expired: false,
  approval_mismatch: false,
  approval_invalid: false,
  approval_consumed: false,
  unavailable: true,
  internal: true,
};

const PLATFORM_CODES: Record<StoreErrorCode, string> = {
  invalid: 'invalid',
  not_found: 'not_found',
  conflict: 'conflict',
  idempotency_conflict: 'idempotency_conflict',
  queue_paused: 'conflict',
  owner_inactive: 'owner_inactive',
  lease_lost: 'lease_lost',
  lease_held: 'conflict',
  terminal_conflict: 'conflict',
  duplicate_event: 'conflict',
  approval_pending: 'approval_required',
  approval_denied: 'approval_invalid',
  approval_expired: 'approval_expired',
  approval_mismatch: 'approval_invalid',
  approval_invalid: 'approval_invalid',
  approval_consumed: 'approval_invalid',
  unavailable: 'unavailable',
  internal: 'internal',
};

export interface StoreErrorOptions {
  cause?: unknown;
  retryable?: boolean;
}

export class AgentStoreError extends Error {
  readonly code: StoreErrorCode;
  readonly retryable: boolean;

  constructor(code: StoreErrorCode, message: string, options: StoreErrorOptions = {}) {
    super(message, options.cause !== undefined ? { cause: options.cause } : undefined);
    this.name = 'AgentStoreError';
    this.code = code;
    this.retryable = options.retryable ?? DEFAULT_RETRYABLE[code];
  }
}

export function storeError(code: StoreErrorCode, message: string, options: StoreErrorOptions = {}): AgentStoreError {
  return new AgentStoreError(code, message, options);
}

export function isAgentStoreError(error: unknown): error is AgentStoreError {
  return error instanceof AgentStoreError;
}

/** Detailed store code, or `internal` for any unclassified error. */
export function errorCode(error: unknown): StoreErrorCode {
  return isAgentStoreError(error) ? error.code : 'internal';
}

/** Map a detailed store code to the frozen platform/gateway error vocabulary. */
export function toPlatformErrorCode(code: StoreErrorCode): string {
  return PLATFORM_CODES[code];
}

/** True for database constraint violations (unique / primary key). */
export function isUniqueViolation(error: unknown): boolean {
  if (error === null || typeof error !== 'object') return false;
  const e = error as { code?: unknown; errno?: unknown; message?: unknown; cause?: unknown };
  if (e.code === '23505' || e.errno === 23505) return true;
  if (e.code === 'SQLITE_CONSTRAINT_UNIQUE' || e.code === 'SQLITE_CONSTRAINT_PRIMARYKEY') return true;
  if (typeof e.message === 'string' && /UNIQUE constraint failed|duplicate key value violates unique constraint/i.test(e.message)) {
    return true;
  }
  // DB adapters wrap driver errors in AgentStoreError('internal') with the
  // original error as `cause`; keep unique-constraint detection working there.
  if (e.cause !== undefined && e.cause !== error) return isUniqueViolation(e.cause);
  return false;
}

/** Normalize an unknown DB error without leaking SQL parameters or DSNs. */
export function databaseError(error: unknown): AgentStoreError {
  if (isAgentStoreError(error)) return error;
  // Include only the driver's short code (never SQL parameters, DSNs or
  // constraint detail values) so operations can diagnose a permission or
  // missing-schema failure without leaking data.
  const code =
    error !== null && typeof error === 'object' && typeof (error as { code?: unknown }).code === 'string'
      ? ` [${(error as { code: string }).code}]`
      : '';
  return new AgentStoreError('internal', `agent store database operation failed${code}`, { cause: error });
}
