/**
 * Inbound gateway -> Node private management authentication (B02 §2).
 *
 * Every private request from the Go gateway carries:
 *  - `X-Bashart-Agent-Contract-Version: 1` (else 426 `contract_version_unsupported`);
 *  - `X-Bashart-Agent-User-ID` (required; the only trusted owner/subject);
 *  - `X-Bashart-Agent-Delegation` (HS256 `AgentDelegation` v1 token, aud
 *    `agent-worker`, sub == User-ID, scope `agent`, iat/exp within skew).
 *
 * Client-supplied cookies, bearer tokens and raw channel keys never reach this
 * layer (the Go gateway strips them). Delegation tokens are opaque secrets:
 * failures never echo the token and callers must never log or return it.
 */
import { createHmac, timingSafeEqual } from 'node:crypto';

export const CONTRACT_VERSION = '1';
export const CONTRACT_VERSION_HEADER = 'X-Bashart-Agent-Contract-Version';
export const USER_ID_HEADER = 'X-Bashart-Agent-User-ID';
export const SESSION_ID_HEADER = 'X-Bashart-Agent-Session-ID';
export const DELEGATION_HEADER = 'X-Bashart-Agent-Delegation';
export const REQUEST_ID_HEADER = 'X-Bashart-Agent-Request-ID';
export const APPROVAL_CREDENTIAL_HEADER = 'X-Bashart-Agent-Approval-Credential';

export const DELEGATION_TOKEN_TYPE = 'AgentDelegation';
export const DELEGATION_AUDIENCE = 'agent-worker';
export const DELEGATION_SCOPE = 'agent';

/** `BASHART_AGENT_CLOCK_SKEW_MS` default (B02 §1/§2). */
export const DEFAULT_CLOCK_SKEW_MS = 5000;

/**
 * Single strict parser for `BASHART_AGENT_CLOCK_SKEW_MS`.
 *
 * Unset / blank keeps the default 5000; an explicit `0` stays 0. Anything else
 * must be a base-10 non-negative safe integer — no sign, fraction, exponent,
 * trailing characters or `Number`/`Math.trunc` coercion. Throws a `RangeError`
 * naming only the variable (never its value or a secret).
 */
export function parseClockSkewMsEnv(raw: string | undefined): number {
  const text = (raw ?? '').trim();
  if (text === '') return DEFAULT_CLOCK_SKEW_MS;
  if (!/^\d+$/.test(text)) {
    throw new RangeError('BASHART_AGENT_CLOCK_SKEW_MS must be a non-negative integer');
  }
  const value = Number(text);
  if (!Number.isSafeInteger(value)) {
    throw new RangeError('BASHART_AGENT_CLOCK_SKEW_MS must be a non-negative integer');
  }
  return value;
}

/** Verified `AgentDelegation` payload (only the fields the contract freezes). */
export interface DelegationClaims {
  v: 1;
  aud: 'agent-worker';
  sub: string;
  sid?: string;
  scope: 'agent';
  iat: number;
  exp: number;
}

export type AuthFailureKind =
  | 'missing_contract_version'
  | 'contract_version_unsupported'
  | 'missing_user'
  | 'missing_delegation'
  | 'malformed_delegation'
  | 'unsupported_delegation_header'
  | 'invalid_delegation_signature'
  | 'unsupported_delegation_payload'
  | 'invalid_delegation_claims'
  | 'delegation_expired'
  | 'delegation_not_yet_valid'
  | 'delegation_subject_mismatch'
  | 'delegation_key_unavailable';

/**
 * Classified inbound authentication failure. `publicError` is the legacy
 * public `{"error":"..."}` string; `platformCode` is the B02 vocabulary code
 * used on the gateway-only internal introspection response.
 */
export class AgentAuthError extends Error {
  readonly status: 401 | 426;
  readonly publicError: 'unauthenticated' | 'unauthorized' | 'contract_version_unsupported';
  readonly platformCode: 'unauthorized' | 'contract_version_unsupported';
  readonly kind: AuthFailureKind;

  constructor(
    status: 401 | 426,
    kind: AuthFailureKind,
    publicError: 'unauthenticated' | 'unauthorized' | 'contract_version_unsupported',
    platformCode: 'unauthorized' | 'contract_version_unsupported',
    message: string,
  ) {
    super(message);
    this.name = 'AgentAuthError';
    this.status = status;
    this.kind = kind;
    this.publicError = publicError;
    this.platformCode = platformCode;
  }
}

/** Header bag accepted by the authenticator (`IncomingHttpHeaders` compatible). */
export type AuthHeaderSource = Record<string, string | string[] | undefined>;

export interface DelegationVerifyOptions {
  /** Verification clock; defaults to `new Date()`. */
  now?: Date;
  /** Allowed clock skew in milliseconds; defaults to 5000. */
  clockSkewMs?: number;
}

export interface GatewayAuthOptions {
  /** `BASHART_AGENT_DELEGATION_KEY` bytes (string is UTF-8 encoded). */
  delegationKey: string | Uint8Array;
  now?: () => Date;
  clockSkewMs?: number;
}

export interface GatewayAuth {
  /** Trusted owner/subject from `X-Bashart-Agent-User-ID` (matches delegation `sub`). */
  userId: string;
  /** Login session id for audit correlation only (`sid` claim preferred). */
  sessionId: string;
  /** Raw delegation token: opaque, internal only, persisted on send; never log/return. */
  delegation: string;
  claims: DelegationClaims;
  requestId: string;
  /** Present only when the gateway attached an approval credential (approve decide). */
  approvalCredential: string;
}

const BASE64URL_RE = /^[A-Za-z0-9_-]+$/;

function normalizeKey(key: string | Uint8Array): Buffer {
  if (typeof key === 'string') return Buffer.from(key, 'utf8');
  if (key instanceof Uint8Array) return Buffer.from(key);
  throw new TypeError('agent auth: delegation key must be a string or Uint8Array');
}

function normalizeSkew(clockSkewMs: number | undefined): number {
  const skew = clockSkewMs ?? DEFAULT_CLOCK_SKEW_MS;
  if (typeof skew !== 'number' || !Number.isFinite(skew) || skew < 0) {
    throw new RangeError('agent auth: clockSkewMs must be a non-negative finite number');
  }
  return skew;
}

/** Strict unpadded base64url decoding (rejects padding, whitespace and non-canonical bits). */
function decodeBase64UrlStrict(part: string): Buffer | null {
  if (part === '' || !BASE64URL_RE.test(part) || part.length % 4 === 1) return null;
  const bytes = Buffer.from(part, 'base64url');
  // Re-encoding rejects non-canonical trailing bits that Buffer.from tolerates.
  if (bytes.toString('base64url') !== part) return null;
  return bytes;
}

function decodeJsonObject(bytes: Buffer): Record<string, unknown> | null {
  let parsed: unknown;
  try {
    parsed = JSON.parse(bytes.toString('utf8'));
  } catch {
    return null;
  }
  if (parsed === null || typeof parsed !== 'object' || Array.isArray(parsed)) return null;
  return parsed as Record<string, unknown>;
}

function isEpochSeconds(value: unknown): value is number {
  return typeof value === 'number' && Number.isInteger(value) && value > 0 && Number.isSafeInteger(value * 1000);
}

/**
 * Verify one gateway delegation token exactly as frozen by B02 §2:
 * `base64url(header).base64url(payload).base64url(HMAC-SHA256)` with
 * header `{alg:"HS256",typ:"AgentDelegation",v:1}`, payload
 * `{v:1,aud:"agent-worker",sub,sid?,scope:"agent",iat,exp}`.
 *
 * Signature comparison is constant-time; `exp`/`iat` allow `clockSkewMs`.
 * Failures throw `AgentAuthError` (401 `unauthorized`) and never include the
 * token text in the message.
 */
export function verifyDelegation(
  token: string,
  key: string | Uint8Array,
  options: DelegationVerifyOptions = {},
): DelegationClaims {
  const keyBytes = normalizeKey(key);
  const skewMs = normalizeSkew(options.clockSkewMs);
  const now = options.now ?? new Date();
  const nowMs = now.getTime();
  if (!Number.isFinite(nowMs)) throw new RangeError('agent auth: invalid verification clock');

  const fail = (kind: AuthFailureKind, message: string): never => {
    throw new AgentAuthError(401, kind, 'unauthorized', 'unauthorized', `agent auth: ${message}`);
  };

  if (typeof token !== 'string' || token.trim() === '') return fail('missing_delegation', 'delegation token is required');
  if (keyBytes.length === 0) return fail('delegation_key_unavailable', 'delegation verification key is not configured');

  const parts = token.split('.');
  if (parts.length !== 3) return fail('malformed_delegation', 'delegation token is malformed');
  const [headerPart, payloadPart, signaturePart] = parts as [string, string, string];
  const headerBytes = decodeBase64UrlStrict(headerPart);
  const payloadBytes = decodeBase64UrlStrict(payloadPart);
  const signatureBytes = decodeBase64UrlStrict(signaturePart);
  if (!headerBytes || !payloadBytes || !signatureBytes) {
    return fail('malformed_delegation', 'delegation token is malformed');
  }

  const header = decodeJsonObject(headerBytes);
  if (
    !header ||
    header['alg'] !== 'HS256' ||
    header['typ'] !== DELEGATION_TOKEN_TYPE ||
    header['v'] !== 1
  ) {
    return fail('unsupported_delegation_header', 'delegation token header is not supported');
  }

  // Verify the signature before trusting any payload field.
  const expected = createHmac('sha256', keyBytes).update(`${headerPart}.${payloadPart}`, 'utf8').digest();
  if (signatureBytes.length !== expected.length || !timingSafeEqual(signatureBytes, expected)) {
    return fail('invalid_delegation_signature', 'delegation token signature is invalid');
  }

  const payload = decodeJsonObject(payloadBytes);
  if (!payload) return fail('unsupported_delegation_payload', 'delegation token payload is not supported');
  if (payload['v'] !== 1) return fail('unsupported_delegation_payload', 'delegation token version is not supported');
  if (payload['aud'] !== DELEGATION_AUDIENCE) {
    return fail('invalid_delegation_claims', 'delegation audience is not supported');
  }
  if (payload['scope'] !== DELEGATION_SCOPE) {
    return fail('invalid_delegation_claims', 'delegation scope is not supported');
  }
  const sub = payload['sub'];
  if (typeof sub !== 'string' || sub.trim() === '') {
    return fail('invalid_delegation_claims', 'delegation subject is required');
  }
  if (!isEpochSeconds(payload['exp'])) {
    return fail('invalid_delegation_claims', 'delegation expiry is invalid');
  }
  if (!isEpochSeconds(payload['iat'])) {
    return fail('invalid_delegation_claims', 'delegation issued-at is invalid');
  }
  let sid: string | undefined;
  if (payload['sid'] !== undefined && payload['sid'] !== null) {
    if (typeof payload['sid'] !== 'string') {
      return fail('invalid_delegation_claims', 'delegation session id is invalid');
    }
    if (payload['sid'] !== '') sid = payload['sid'];
  }
  const iat = payload['iat'];
  const exp = payload['exp'];

  // Timestamps are whole epoch seconds; skew is applied in milliseconds so the
  // configured bound is honoured even when it is not a whole second.
  if (nowMs > exp * 1000 + skewMs) return fail('delegation_expired', 'delegation token is expired');
  if (iat * 1000 > nowMs + skewMs) return fail('delegation_not_yet_valid', 'delegation token was issued in the future');

  const claims: DelegationClaims = { v: 1, aud: DELEGATION_AUDIENCE, sub, scope: DELEGATION_SCOPE, iat, exp };
  if (sid !== undefined) claims.sid = sid;
  return claims;
}

function readHeader(headers: AuthHeaderSource | undefined, name: string): string {
  if (!headers) return '';
  const wanted = name.toLowerCase();
  for (const key of Object.keys(headers)) {
    if (key.toLowerCase() !== wanted) continue;
    const value = headers[key];
    if (value === undefined) return '';
    if (Array.isArray(value)) return value.join(', ');
    return value;
  }
  return '';
}

/** Look up the gateway-only approval credential header (opaque; never echo it). */
export function readApprovalCredentialHeader(headers: AuthHeaderSource | undefined): string {
  return readHeader(headers, APPROVAL_CREDENTIAL_HEADER);
}

/**
 * Authenticate a gateway -> Node private request.
 *
 * Order of refusal: contract version (426), trusted user id (401
 * `unauthenticated`), delegation presence/signature/claims/expiry and
 * `sub == user id` (401 `unauthorized`). Never trusts any body/query user id.
 */
export function authenticateGatewayRequest(
  headers: AuthHeaderSource | undefined,
  options: GatewayAuthOptions,
): GatewayAuth {
  const now = options.now ? options.now() : new Date();
  const skewMs = normalizeSkew(options.clockSkewMs);

  const version = readHeader(headers, CONTRACT_VERSION_HEADER).trim();
  if (version === '') {
    throw new AgentAuthError(
      426,
      'missing_contract_version',
      'contract_version_unsupported',
      'contract_version_unsupported',
      'agent auth: contract version header is required',
    );
  }
  if (version !== CONTRACT_VERSION) {
    throw new AgentAuthError(
      426,
      'contract_version_unsupported',
      'contract_version_unsupported',
      'contract_version_unsupported',
      'agent auth: contract version is not supported',
    );
  }

  const userId = readHeader(headers, USER_ID_HEADER).trim();
  if (userId === '') {
    throw new AgentAuthError(
      401,
      'missing_user',
      'unauthenticated',
      'unauthorized',
      'agent auth: trusted user header is required',
    );
  }

  const delegation = readHeader(headers, DELEGATION_HEADER).trim();
  if (delegation === '') {
    throw new AgentAuthError(
      401,
      'missing_delegation',
      'unauthorized',
      'unauthorized',
      'agent auth: user delegation is required',
    );
  }

  let claims: DelegationClaims;
  try {
    claims = verifyDelegation(delegation, options.delegationKey, { now, clockSkewMs: skewMs });
  } catch (error) {
    if (error instanceof AgentAuthError) {
      throw new AgentAuthError(
        error.status,
        error.kind,
        error.publicError,
        error.platformCode,
        error.message,
      );
    }
    throw new AgentAuthError(401, 'invalid_delegation_claims', 'unauthorized', 'unauthorized', 'agent auth: delegation token is invalid');
  }
  if (claims.sub !== userId) {
    throw new AgentAuthError(
      401,
      'delegation_subject_mismatch',
      'unauthorized',
      'unauthorized',
      'agent auth: delegation subject does not match the trusted user',
    );
  }

  const headerSessionId = readHeader(headers, SESSION_ID_HEADER).trim();
  const requestId = readHeader(headers, REQUEST_ID_HEADER).trim();
  const approvalCredential = readApprovalCredentialHeader(headers).trim();

  return {
    userId,
    sessionId: claims.sid ?? headerSessionId,
    delegation,
    claims,
    requestId,
    approvalCredential,
  };
}
