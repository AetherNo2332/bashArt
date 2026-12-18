/**
 * B07 inbound authentication contract tests (B02 §2).
 *
 * The valid-token vector below was produced by the exact Go gateway signer
 * (`backend/capability/agentgateway/tokens.go`: header `{alg,typ,v}`, payload
 * `{v,aud,sub,sid,scope,iat,exp}`, RawURLEncoding, HMAC-SHA256). It pins the
 * Node verifier to the Go wire format independently of the TS signer helper.
 */
import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  APPROVAL_CREDENTIAL_HEADER,
  CONTRACT_VERSION,
  CONTRACT_VERSION_HEADER,
  DELEGATION_AUDIENCE,
  DELEGATION_HEADER,
  DELEGATION_SCOPE,
  DELEGATION_TOKEN_TYPE,
  DEFAULT_CLOCK_SKEW_MS,
  REQUEST_ID_HEADER,
  SESSION_ID_HEADER,
  USER_ID_HEADER,
  AgentAuthError,
  authenticateGatewayRequest,
  parseClockSkewMsEnv,
  readApprovalCredentialHeader,
  verifyDelegation,
} from '../src/auth/tokens.js';
import {
  HEADER_APPROVAL_CREDENTIAL,
  HEADER_CONTRACT,
  HEADER_DELEGATION,
  HEADER_REQUEST_ID,
  HEADER_SESSION,
  HEADER_USER,
  TEST_DELEGATION_KEY,
  TEST_NOW,
  TEST_NOW_SECONDS,
  gatewayHeaders,
  signDelegationToken,
  signTokenParts,
} from './auth-helpers.js';

const GO_TOKEN =
  'eyJhbGciOiJIUzI1NiIsInR5cCI6IkFnZW50RGVsZWdhdGlvbiIsInYiOjF9.' +
  'eyJ2IjoxLCJhdWQiOiJhZ2VudC13b3JrZXIiLCJzdWIiOiJhbGljZSIsInNpZCI6ImxvZ2luLTEiLCJzY29wZSI6ImFnZW50IiwiaWF0IjoxNzk3NTA4ODAwLCJleHAiOjE3OTc1MTI0MDB9.' +
  'Sp0LQK39hKxauWz-Cjdf2ogUaCsvsNH8e1xRdTNwkDE';

function rawToken(header: unknown, payload: unknown, key: string = TEST_DELEGATION_KEY): string {
  return signTokenParts(header, payload, key);
}

function claimsPayload(overrides: Record<string, unknown> = {}): Record<string, unknown> {
  return {
    v: 1,
    aud: DELEGATION_AUDIENCE,
    sub: 'alice',
    scope: DELEGATION_SCOPE,
    iat: TEST_NOW_SECONDS,
    exp: TEST_NOW_SECONDS + 3600,
    ...overrides,
  };
}

const VALID_HEADER = { alg: 'HS256', typ: DELEGATION_TOKEN_TYPE, v: 1 };

function expectAuthError(
  fn: () => unknown,
  expected: { status: number; publicError?: string; platformCode?: string; kind?: string },
): AgentAuthError {
  let caught: unknown;
  try {
    fn();
  } catch (error) {
    caught = error;
  }
  assert.ok(caught instanceof AgentAuthError, `expected AgentAuthError, got ${String(caught)}`);
  assert.equal(caught.status, expected.status);
  if (expected.publicError !== undefined) assert.equal(caught.publicError, expected.publicError);
  if (expected.platformCode !== undefined) assert.equal(caught.platformCode, expected.platformCode);
  if (expected.kind !== undefined) assert.equal(caught.kind, expected.kind);
  return caught;
}

test('header constants and defaults match the frozen B02 wire contract', () => {
  assert.equal(CONTRACT_VERSION, '1');
  assert.equal(CONTRACT_VERSION_HEADER, HEADER_CONTRACT);
  assert.equal(CONTRACT_VERSION_HEADER, 'X-Bashart-Agent-Contract-Version');
  assert.equal(USER_ID_HEADER, HEADER_USER);
  assert.equal(USER_ID_HEADER, 'X-Bashart-Agent-User-ID');
  assert.equal(SESSION_ID_HEADER, HEADER_SESSION);
  assert.equal(SESSION_ID_HEADER, 'X-Bashart-Agent-Session-ID');
  assert.equal(DELEGATION_HEADER, HEADER_DELEGATION);
  assert.equal(DELEGATION_HEADER, 'X-Bashart-Agent-Delegation');
  assert.equal(REQUEST_ID_HEADER, HEADER_REQUEST_ID);
  assert.equal(REQUEST_ID_HEADER, 'X-Bashart-Agent-Request-ID');
  assert.equal(APPROVAL_CREDENTIAL_HEADER, HEADER_APPROVAL_CREDENTIAL);
  assert.equal(APPROVAL_CREDENTIAL_HEADER, 'X-Bashart-Agent-Approval-Credential');
  assert.equal(DELEGATION_TOKEN_TYPE, 'AgentDelegation');
  assert.equal(DELEGATION_AUDIENCE, 'agent-worker');
  assert.equal(DELEGATION_SCOPE, 'agent');
  assert.equal(DEFAULT_CLOCK_SKEW_MS, 5000);
});

test('parseClockSkewMsEnv is the single strict BASHART_AGENT_CLOCK_SKEW_MS parser', () => {
  assert.equal(parseClockSkewMsEnv(undefined), DEFAULT_CLOCK_SKEW_MS);
  assert.equal(parseClockSkewMsEnv(''), DEFAULT_CLOCK_SKEW_MS);
  assert.equal(parseClockSkewMsEnv('   '), DEFAULT_CLOCK_SKEW_MS);
  assert.equal(parseClockSkewMsEnv('0'), 0);
  assert.equal(parseClockSkewMsEnv(' 250 '), 250);
  assert.equal(parseClockSkewMsEnv('0007'), 7);
  assert.equal(parseClockSkewMsEnv('9007199254740991'), 9007199254740991);
  for (const bad of ['-1', '+1', '5.5', '1e3', '0x10', 'abc', '12abc', '9007199254740992']) {
    assert.throws(
      () => parseClockSkewMsEnv(bad),
      /BASHART_AGENT_CLOCK_SKEW_MS must be a non-negative integer/,
      `expected ${JSON.stringify(bad)} to be rejected`,
    );
  }
  try {
    parseClockSkewMsEnv('secret-garbage-value');
    assert.fail('expected a parse error');
  } catch (error) {
    assert.equal(String(error).includes('secret-garbage-value'), false);
  }
});

test('Go gateway-signed token vector verifies and our signer reproduces it byte-for-byte', () => {
  const now = new Date(TEST_NOW_SECONDS * 1000);
  assert.equal(now.toISOString(), '2026-12-17T12:00:00.000Z');
  const claims = verifyDelegation(GO_TOKEN, TEST_DELEGATION_KEY, { now });
  assert.deepEqual(claims, {
    v: 1,
    aud: 'agent-worker',
    sub: 'alice',
    sid: 'login-1',
    scope: 'agent',
    iat: 1797508800,
    exp: 1797512400,
  });
  assert.equal(
    signDelegationToken({ sid: 'login-1', iat: 1797508800, exp: 1797512400 }),
    GO_TOKEN,
  );
  // Key bytes may be supplied as Uint8Array as well as string.
  assert.deepEqual(verifyDelegation(GO_TOKEN, new TextEncoder().encode(TEST_DELEGATION_KEY), { now }), claims);
  // Optional sid is omitted when absent; extra payload fields are ignored.
  const noSid = rawToken(VALID_HEADER, claimsPayload({ extra: 'ignored', sid: undefined }));
  const verified = verifyDelegation(noSid, TEST_DELEGATION_KEY, { now });
  assert.equal(verified.sub, 'alice');
  assert.equal('sid' in verified, false);
});

test('delegation signature and token shape failures are 401 unauthorized and never echo the token', () => {
  const now = TEST_NOW;
  const valid = signDelegationToken();
  const forgedKey = signDelegationToken({ key: `${TEST_DELEGATION_KEY}-other` });
  const tampered = (() => {
    const parts = valid.split('.');
    const h = parts[0]!;
    const s = parts[2]!;
    const otherPayload = Buffer.from(JSON.stringify(claimsPayload({ sub: 'bob' }))).toString('base64url');
    return `${h}.${otherPayload}.${s}`;
  })();
  const cases: Array<[string, string, string]> = [
    ['empty token', '', 'missing_delegation'],
    ['only whitespace', '   ', 'missing_delegation'],
    ['not three parts', 'abc.def', 'malformed_delegation'],
    ['four parts', 'a.b.c.d', 'malformed_delegation'],
    ['empty part', '.a.b', 'malformed_delegation'],
    ['padded base64url', `${Buffer.from('{}').toString('base64url')}=.a.b`, 'malformed_delegation'],
    ['invalid alphabet', 'a*b.c.d', 'malformed_delegation'],
    ['non-canonical base64url bits', 'AB.eyJ2IjoxfQ.AA', 'malformed_delegation'],
    [
      'non-object header JSON',
      `${Buffer.from('[]').toString('base64url')}.${Buffer.from('{}').toString('base64url')}.AA`,
      'unsupported_delegation_header',
    ],
    ['forged with another key', forgedKey, 'invalid_delegation_signature'],
    ['tampered payload', tampered, 'invalid_delegation_signature'],
  ];
  for (const [label, token, kind] of cases) {
    const error = expectAuthError(
      () => verifyDelegation(token, TEST_DELEGATION_KEY, { now }),
      { status: 401, publicError: 'unauthorized', platformCode: 'unauthorized', kind },
    );
    assert.equal(label.length > 0, true);
    if (token.trim() !== '') assert.equal(error.message.includes(token), false, `${label}: token leaked in message`);
  }
});

test('delegation header and payload claim validation rejects unsupported shapes', () => {
  const now = TEST_NOW;
  const check = (token: string, kind: string): AgentAuthError =>
    expectAuthError(() => verifyDelegation(token, TEST_DELEGATION_KEY, { now }), {
      status: 401,
      publicError: 'unauthorized',
      platformCode: 'unauthorized',
      kind,
    });

  // Header: type, algorithm and version are all mandatory and exact.
  check(rawToken({ alg: 'HS256', typ: 'AgentApproval', v: 1 }, claimsPayload()), 'unsupported_delegation_header');
  check(rawToken({ alg: 'HS512', typ: 'AgentDelegation', v: 1 }, claimsPayload()), 'unsupported_delegation_header');
  check(rawToken({ alg: 'none', typ: 'AgentDelegation', v: 1 }, claimsPayload()), 'unsupported_delegation_header');
  check(rawToken({ typ: 'AgentDelegation', v: 1 }, claimsPayload()), 'unsupported_delegation_header');
  check(rawToken({ alg: 'HS256', typ: 'AgentDelegation', v: 2 }, claimsPayload()), 'unsupported_delegation_header');
  check(rawToken({ alg: 'HS256', typ: 'AgentDelegation', v: '1' }, claimsPayload()), 'unsupported_delegation_header');
  const nonObjectHeader = rawToken([], claimsPayload());
  check(nonObjectHeader, 'unsupported_delegation_header');

  // Payload version is checked before the remaining claims.
  check(rawToken(VALID_HEADER, claimsPayload({ v: 2 })), 'unsupported_delegation_payload');
  check(rawToken(VALID_HEADER, claimsPayload({ v: '1' })), 'unsupported_delegation_payload');

  check(rawToken(VALID_HEADER, claimsPayload({ aud: 'agent-platform' })), 'invalid_delegation_claims');
  check(rawToken(VALID_HEADER, claimsPayload({ scope: 'platform' })), 'invalid_delegation_claims');
  check(rawToken(VALID_HEADER, claimsPayload({ sub: '' })), 'invalid_delegation_claims');
  check(rawToken(VALID_HEADER, claimsPayload({ sub: '   ' })), 'invalid_delegation_claims');
  check(rawToken(VALID_HEADER, claimsPayload({ sub: 42 })), 'invalid_delegation_claims');
  check(rawToken(VALID_HEADER, claimsPayload({ exp: 0 })), 'invalid_delegation_claims');
  check(rawToken(VALID_HEADER, claimsPayload({ exp: '9999999999' })), 'invalid_delegation_claims');
  check(rawToken(VALID_HEADER, claimsPayload({ exp: 1.5 })), 'invalid_delegation_claims');
  check(rawToken(VALID_HEADER, claimsPayload({ iat: 0 })), 'invalid_delegation_claims');
  check(rawToken(VALID_HEADER, claimsPayload({ iat: '123' })), 'invalid_delegation_claims');
  check(rawToken(VALID_HEADER, claimsPayload({ sid: 7 })), 'invalid_delegation_claims');

  // Empty sid is treated as absent; null sid is tolerated like Go zero value.
  const emptySid = verifyDelegation(rawToken(VALID_HEADER, claimsPayload({ sid: '' })), TEST_DELEGATION_KEY, { now });
  assert.equal('sid' in emptySid, false);
  const nullSid = verifyDelegation(rawToken(VALID_HEADER, claimsPayload({ sid: null })), TEST_DELEGATION_KEY, { now });
  assert.equal('sid' in nullSid, false);
});

test('delegation exp/iat honour CLOCK_SKEW_MS in milliseconds', () => {
  const iat = TEST_NOW_SECONDS;
  const exp = iat + 60;
  const token = signDelegationToken({ iat, exp });

  // exp is whole seconds; skew is added before comparing with the clock.
  assert.equal(verifyDelegation(token, TEST_DELEGATION_KEY, { now: new Date(exp * 1000 + 5000) }).sub, 'alice');
  expectAuthError(() => verifyDelegation(token, TEST_DELEGATION_KEY, { now: new Date(exp * 1000 + 5001) }), {
    status: 401,
    kind: 'delegation_expired',
  });
  // Custom skew from config (e.g. 0 means strict).
  assert.equal(
    verifyDelegation(token, TEST_DELEGATION_KEY, { now: new Date(exp * 1000 + 250), clockSkewMs: 250 }).sub,
    'alice',
  );
  expectAuthError(
    () => verifyDelegation(token, TEST_DELEGATION_KEY, { now: new Date(exp * 1000 + 251), clockSkewMs: 250 }),
    { status: 401, kind: 'delegation_expired' },
  );
  expectAuthError(() => verifyDelegation(token, TEST_DELEGATION_KEY, { now: new Date(exp * 1000 + 1), clockSkewMs: 0 }), {
    status: 401,
    kind: 'delegation_expired',
  });

  // iat may be at most skew ahead of the verifier clock.
  const base = TEST_NOW;
  const baseMs = base.getTime();
  const baseSec = Math.floor(baseMs / 1000);
  const futureOk = signDelegationToken({ iat: baseSec + 5, exp: baseSec + 3600 });
  assert.equal(verifyDelegation(futureOk, TEST_DELEGATION_KEY, { now: base }).sub, 'alice');
  const futureBad = signDelegationToken({ iat: baseSec + 6, exp: baseSec + 3600 });
  expectAuthError(() => verifyDelegation(futureBad, TEST_DELEGATION_KEY, { now: base }), {
    status: 401,
    kind: 'delegation_not_yet_valid',
  });
  expectAuthError(() => verifyDelegation(futureOk, TEST_DELEGATION_KEY, { now: base, clockSkewMs: 2000 }), {
    status: 401,
    kind: 'delegation_not_yet_valid',
  });
});

test('authenticateGatewayRequest accepts valid headers and returns the trusted identity only', () => {
  const token = signDelegationToken({ sid: 'login-1' });
  const auth = authenticateGatewayRequest(
    gatewayHeaders({
      sid: 'login-1',
      requestId: 'req-7',
      credential: 'opaque-approval-credential',
      sessionId: 'header-session-ignored',
    }),
    { delegationKey: TEST_DELEGATION_KEY, now: () => TEST_NOW },
  );
  assert.equal(auth.userId, 'alice');
  assert.equal(auth.sessionId, 'login-1');
  assert.equal(auth.delegation, token);
  assert.equal(auth.claims.sub, 'alice');
  assert.equal(auth.requestId, 'req-7');
  assert.equal(auth.approvalCredential, 'opaque-approval-credential');
  assert.equal(readApprovalCredentialHeader({ [HEADER_APPROVAL_CREDENTIAL]: 'opaque' }), 'opaque');

  // Without a sid claim the audit session header is used; lowercase header names work.
  const headers = gatewayHeaders({ token: signDelegationToken({ sid: undefined }), sessionId: 'sess-audit' });
  const lower: Record<string, string> = {};
  for (const [key, value] of Object.entries(headers)) lower[key.toLowerCase()] = value;
  const auth2 = authenticateGatewayRequest(lower, { delegationKey: TEST_DELEGATION_KEY, now: () => TEST_NOW });
  assert.equal(auth2.sessionId, 'sess-audit');
  assert.equal(auth2.approvalCredential, '');
  assert.equal(auth2.requestId, '');
  // The raw token is returned to callers only so send can persist it; it is never a public field.
  assert.equal(auth2.delegation, headers[HEADER_DELEGATION]);
});

test('authenticateGatewayRequest refuses contract/user/delegation failures in the frozen order', () => {
  const opts = { delegationKey: TEST_DELEGATION_KEY, now: () => TEST_NOW };

  // Contract version is checked before anything else; 426 contract_version_unsupported.
  {
    const headers = gatewayHeaders({ version: null, user: '', token: null });
    const error = expectAuthError(() => authenticateGatewayRequest(headers, opts), {
      status: 426,
      publicError: 'contract_version_unsupported',
      platformCode: 'contract_version_unsupported',
      kind: 'missing_contract_version',
    });
    assert.equal(error.message.includes('alice'), false);
  }
  {
    const headers = gatewayHeaders({ version: '2' });
    expectAuthError(() => authenticateGatewayRequest(headers, opts), {
      status: 426,
      kind: 'contract_version_unsupported',
    });
  }
  {
    // Duplicate/ambiguous version values do not equal "1".
    const headers = { ...gatewayHeaders(), [HEADER_CONTRACT]: ['1', '2'] };
    expectAuthError(() => authenticateGatewayRequest(headers, opts), { status: 426 });
  }
  {
    // Whitespace around "1" is tolerated like Go strings.TrimSpace.
    const headers = { ...gatewayHeaders(), [HEADER_CONTRACT]: ' 1 ' };
    assert.equal(authenticateGatewayRequest(headers, opts).userId, 'alice');
    const single = { ...gatewayHeaders(), [HEADER_CONTRACT]: ['1'] };
    assert.equal(authenticateGatewayRequest(single, opts).userId, 'alice');
  }

  // Missing trusted user id: legacy public 401 unauthenticated; platform code unauthorized.
  for (const headers of [
    gatewayHeaders({ user: '', token: null }),
    gatewayHeaders({ user: '   ' }),
    (() => {
      const h = gatewayHeaders();
      delete h[HEADER_USER];
      return h;
    })(),
  ]) {
    expectAuthError(() => authenticateGatewayRequest(headers, opts), {
      status: 401,
      publicError: 'unauthenticated',
      platformCode: 'unauthorized',
      kind: 'missing_user',
    });
  }

  // Missing delegation.
  expectAuthError(() => authenticateGatewayRequest(gatewayHeaders({ token: null }), opts), {
    status: 401,
    publicError: 'unauthorized',
    platformCode: 'unauthorized',
    kind: 'missing_delegation',
  });

  // Invalid signature, expired token, future iat: all 401 unauthorized.
  const expired = signDelegationToken({ iat: TEST_NOW_SECONDS - 7200, exp: TEST_NOW_SECONDS - 100 });
  expectAuthError(() => authenticateGatewayRequest(gatewayHeaders({ token: expired }), opts), {
    status: 401,
    kind: 'delegation_expired',
  });
  const forged = signDelegationToken({ key: 'not-the-gateway-key' });
  expectAuthError(() => authenticateGatewayRequest(gatewayHeaders({ token: forged }), opts), {
    status: 401,
    kind: 'invalid_delegation_signature',
  });
  const future = signDelegationToken({ iat: TEST_NOW_SECONDS + 30, exp: TEST_NOW_SECONDS + 3600 });
  expectAuthError(() => authenticateGatewayRequest(gatewayHeaders({ token: future }), opts), {
    status: 401,
    kind: 'delegation_not_yet_valid',
  });

  // Delegation subject must equal the trusted user header (body never grants identity).
  expectAuthError(() => authenticateGatewayRequest(gatewayHeaders({ sub: 'alice', user: 'bob' }), opts), {
    status: 401,
    publicError: 'unauthorized',
    kind: 'delegation_subject_mismatch',
  });
  // A token signed for bob presented with user alice is also refused.
  expectAuthError(
    () => authenticateGatewayRequest(gatewayHeaders({ token: signDelegationToken({ sub: 'bob' }), user: 'alice' }), opts),
    { status: 401, kind: 'delegation_subject_mismatch' },
  );
  // Matching token+user pair is accepted.
  assert.equal(authenticateGatewayRequest(gatewayHeaders({ sub: 'bob', user: 'bob' }), opts).userId, 'bob');

  // No auth error leaks the raw token.
  const raw = gatewayHeaders({ token: forged })[HEADER_DELEGATION]!;
  let caught: unknown;
  try {
    authenticateGatewayRequest(gatewayHeaders({ token: forged }), opts);
  } catch (error) {
    caught = error;
  }
  assert.ok(caught instanceof AgentAuthError);
  assert.equal(caught.message.includes(raw), false);
  assert.equal(JSON.stringify(caught).includes(raw), false);
});

test('authenticateGatewayRequest checks delegation before user id, and rejects a missing key', () => {
  // Missing both user and delegation -> missing user (401 unauthenticated).
  expectAuthError(() => authenticateGatewayRequest({ [HEADER_CONTRACT]: '1' }, { delegationKey: TEST_DELEGATION_KEY }), {
    status: 401,
    publicError: 'unauthenticated',
    kind: 'missing_user',
  });
  // Empty delegation key fails closed (config rejects it at construction too).
  expectAuthError(() => verifyDelegation(signDelegationToken(), '', { now: TEST_NOW }), {
    status: 401,
    kind: 'delegation_key_unavailable',
  });
  // Invalid skew configuration is a programmer error, not an auth refusal.
  assert.throws(
    () => verifyDelegation(signDelegationToken(), TEST_DELEGATION_KEY, { now: TEST_NOW, clockSkewMs: -1 }),
    RangeError,
  );
  assert.throws(
    () => verifyDelegation(signDelegationToken(), TEST_DELEGATION_KEY, { now: new Date(Number.NaN) }),
    RangeError,
  );
});
