/**
 * Resolved configuration for the Node Agent management surface.
 *
 * `delegationKey` is `BASHART_AGENT_DELEGATION_KEY` (the same HMAC-SHA256 key
 * the Go gateway signs user delegations with); `clockSkewMs` is
 * `BASHART_AGENT_CLOCK_SKEW_MS` (default 5000). Secrets are validated here and
 * never logged.
 */
import { DEFAULT_CLOCK_SKEW_MS } from '../auth/tokens.js';
import type { AgentStore } from '../store/index.js';
import type { PlatformPort } from '../platform/index.js';

/** B02 §3.1: Node's internal static default profile binding for a first send. */
export const DEFAULT_DEFINITION_ID = 'platform.agent';
export const DEFAULT_DEFINITION_VERSION = 1;
export const DEFAULT_SSE_POLL_INTERVAL_MS = 200;
export const DEFAULT_SSE_BATCH_LIMIT = 100;

export interface ManagementConfig {
  /** `BASHART_AGENT_DELEGATION_KEY`; string is UTF-8 encoded. Required, non-empty. */
  delegationKey: string | Uint8Array;
  /** Allowed delegation iat/exp clock skew in ms; default 5000. */
  clockSkewMs?: number;
  /** Clock used for delegation verification and SSE snapshot `at`; default `() => new Date()`. */
  now?: () => Date;
  /** SSE poll interval while a run is live; default 200ms. */
  ssePollIntervalMs?: number;
  /** Max stored events read per SSE poll; default 100 (clamped to 1..500). */
  sseBatchLimit?: number;
  /** Internal default definition frozen onto a first send until profile resolution is wired. */
  defaultDefinitionId?: string;
  defaultDefinitionVersion?: number;
}

export interface ManagementHandlerOptions {
  store: AgentStore;
  config: ManagementConfig;
  /** Go platform port used to resolve allowed model/budget/skills for new sends. */
  platform?: PlatformPort;
}

export interface ResolvedManagementConfig {
  delegationKey: Buffer;
  clockSkewMs: number;
  now: () => Date;
  ssePollIntervalMs: number;
  sseBatchLimit: number;
  defaultDefinitionId: string;
  defaultDefinitionVersion: number;
}

function requireDelegationKey(value: unknown): Buffer {
  if (typeof value === 'string') {
    if (value.trim() === '') throw new Error('management config: delegationKey is required');
    return Buffer.from(value, 'utf8');
  }
  if (value instanceof Uint8Array) {
    if (value.length === 0) throw new Error('management config: delegationKey is required');
    return Buffer.from(value);
  }
  throw new Error('management config: delegationKey must be a string or Uint8Array');
}

export interface ManagementEnvOptions {
  now?: () => Date;
  ssePollIntervalMs?: number;
  sseBatchLimit?: number;
  defaultDefinitionId?: string;
  defaultDefinitionVersion?: number;
}

/**
 * Read the management side of the frozen Node environment (B02 §1):
 * `BASHART_AGENT_DELEGATION_KEY` (required; never logged/echoed) and
 * `BASHART_AGENT_CLOCK_SKEW_MS` (non-negative integer, default 5000).
 * Transport/DB settings stay with the scheduler/server wiring.
 */
export function readManagementConfigFromEnv(
  env: Record<string, string | undefined>,
  options: ManagementEnvOptions = {},
): ManagementConfig {
  const rawKey = env.BASHART_AGENT_DELEGATION_KEY ?? '';
  if (rawKey.trim() === '') throw new Error('management config: BASHART_AGENT_DELEGATION_KEY is required');
  const rawSkew = (env.BASHART_AGENT_CLOCK_SKEW_MS ?? '').trim();
  let clockSkewMs = DEFAULT_CLOCK_SKEW_MS;
  if (rawSkew !== '') {
    if (!/^\d+$/.test(rawSkew)) {
      throw new Error('management config: BASHART_AGENT_CLOCK_SKEW_MS must be a non-negative integer');
    }
    clockSkewMs = Number(rawSkew);
    if (!Number.isSafeInteger(clockSkewMs)) {
      throw new Error('management config: BASHART_AGENT_CLOCK_SKEW_MS must be a non-negative integer');
    }
  }
  const config: ManagementConfig = { delegationKey: rawKey, clockSkewMs };
  if (options.now !== undefined) config.now = options.now;
  if (options.ssePollIntervalMs !== undefined) config.ssePollIntervalMs = options.ssePollIntervalMs;
  if (options.sseBatchLimit !== undefined) config.sseBatchLimit = options.sseBatchLimit;
  if (options.defaultDefinitionId !== undefined) config.defaultDefinitionId = options.defaultDefinitionId;
  if (options.defaultDefinitionVersion !== undefined) config.defaultDefinitionVersion = options.defaultDefinitionVersion;
  // Validate the complete configuration now (bad overrides fail here, not at first request).
  resolveManagementConfig(config);
  return config;
}

/** Validate and fill defaults; throws before the handler is constructed. */
export function resolveManagementConfig(config: ManagementConfig | undefined): ResolvedManagementConfig {  if (!config || typeof config !== 'object') throw new Error('management config is required');
  const delegationKey = requireDelegationKey(config.delegationKey);
  const clockSkewMs = config.clockSkewMs ?? DEFAULT_CLOCK_SKEW_MS;
  if (typeof clockSkewMs !== 'number' || !Number.isFinite(clockSkewMs) || clockSkewMs < 0) {
    throw new Error('management config: clockSkewMs must be a non-negative finite number');
  }
  const now = config.now ?? (() => new Date());
  if (typeof now !== 'function') throw new Error('management config: now must be a function');
  const ssePollIntervalMs = config.ssePollIntervalMs ?? DEFAULT_SSE_POLL_INTERVAL_MS;
  if (typeof ssePollIntervalMs !== 'number' || !Number.isFinite(ssePollIntervalMs) || ssePollIntervalMs <= 0) {
    throw new Error('management config: ssePollIntervalMs must be a positive finite number');
  }
  let sseBatchLimit = config.sseBatchLimit ?? DEFAULT_SSE_BATCH_LIMIT;
  if (typeof sseBatchLimit !== 'number' || !Number.isFinite(sseBatchLimit) || sseBatchLimit < 1) {
    throw new Error('management config: sseBatchLimit must be a positive integer');
  }
  sseBatchLimit = Math.min(500, Math.floor(sseBatchLimit));
  const defaultDefinitionId = config.defaultDefinitionId ?? DEFAULT_DEFINITION_ID;
  if (typeof defaultDefinitionId !== 'string' || defaultDefinitionId.trim() === '') {
    throw new Error('management config: defaultDefinitionId must be a non-empty string');
  }
  const defaultDefinitionVersion = config.defaultDefinitionVersion ?? DEFAULT_DEFINITION_VERSION;
  if (
    typeof defaultDefinitionVersion !== 'number' ||
    !Number.isInteger(defaultDefinitionVersion) ||
    defaultDefinitionVersion < 1
  ) {
    throw new Error('management config: defaultDefinitionVersion must be a positive integer');
  }
  return {
    delegationKey,
    clockSkewMs,
    now,
    ssePollIntervalMs,
    sseBatchLimit,
    defaultDefinitionId: defaultDefinitionId.trim(),
    defaultDefinitionVersion,
  };
}
