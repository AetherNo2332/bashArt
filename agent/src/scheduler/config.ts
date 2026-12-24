// Node runtime (scheduler + private management server) configuration.
//
// B02 §1 frozen Node environment. Secrets (platform token, delegation, approval
// credential) are never echoed in errors or logs; the opaque per-session
// delegation is read from the Agent store by the scheduler, not from env.
// `BASHART_AGENT_DELEGATION_KEY` belongs to the gateway/management side and is
// deliberately not read here.

import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { parseLoopProviderId, type LoopProviderId } from "../loop/provider-selection.js";

export class SchedulerConfigError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "SchedulerConfigError";
  }
}

export interface SchedulerConfig {
  platformUrl: string;
  platformToken: string;
  workerId: string;
  privateHost: string;
  /** 0 asks the OS for an ephemeral port (tests); production uses an explicit port. */
  privatePort: number;
  concurrency: number;
  pollIntervalMs: number;
  claimRetryMs: number;
  maintenanceIntervalMs: number;
  /** Optional explicit renewal cadence; default is one third of the local write TTL. */
  leaseRenewMs?: number;
  /** Closed loop provider selection; unknown values are a startup error. */
  loopProvider: LoopProviderId;
  workRoot: string;
  drainGraceMs: number;
  platformTimeoutMs: number;
  modelTimeoutMs: number;
  approvalTtlMs: number;
}

const WORKER_ID = /^[A-Za-z0-9][A-Za-z0-9._:-]{0,63}$/;

/** Environment names that select the Node-owned runtime (new path) instead of the legacy worker. */
const RUNTIME_ENV_KEYS = [
  "BASHART_AGENT_PLATFORM_URL",
  "BASHART_AGENT_PLATFORM_TOKEN",
  "BASHART_AGENT_PRIVATE_HOST",
  "BASHART_AGENT_PRIVATE_PORT",
  "BASHART_AGENT_DB_URL",
  "BASHART_AGENT_SQLITE_PATH",
  "BASHART_AGENT_MAINTENANCE_INTERVAL_MS",
  "BASHART_AGENT_LEASE_RENEW_MS",
  "BASHART_AGENT_APPROVAL_TTL_MS",
  "BASHART_AGENT_MODEL_TIMEOUT_MS",
  "BASHART_AGENT_PLATFORM_TIMEOUT_MS",
  "BASHART_AGENT_CLAIM_RETRY_MS",
  "BASHART_AGENT_LOOP_PROVIDER",
] as const;

function envText(env: Record<string, string | undefined>, key: string): string {
  return (env[key] ?? "").trim();
}

/**
 * True when any Node-runtime-specific environment variable is present. Used by
 * the process entrypoint to choose the Node-owned runtime over the legacy
 * `/internal-agent` worker loop. A partially configured runtime is an explicit
 * startup error, never a silent fallback.
 */
export function isNodeRuntimeConfigured(env: Record<string, string | undefined>): boolean {
  return RUNTIME_ENV_KEYS.some((key) => envText(env, key) !== "");
}

function positiveInt(
  env: Record<string, string | undefined>,
  key: string,
  fallback: number,
  min: number,
  max: number,
): number {
  const raw = envText(env, key);
  if (raw === "") return fallback;
  const value = Number(raw);
  if (!Number.isSafeInteger(value) || value < min || value > max) {
    throw new SchedulerConfigError(`${key} must be an integer in [${min}, ${max}]`);
  }
  return value;
}

function optionalPositiveInt(
  env: Record<string, string | undefined>,
  key: string,
  min: number,
  max: number,
): number | undefined {
  const raw = envText(env, key);
  if (raw === "") return undefined;
  const value = Number(raw);
  if (!Number.isSafeInteger(value) || value < min || value > max) {
    throw new SchedulerConfigError(`${key} must be an integer in [${min}, ${max}]`);
  }
  return value;
}

function parsePrivateHost(raw: string): string {
  const host = raw.trim().toLowerCase().replace(/^\[|\]$/g, "");
  if (host === "") return "127.0.0.1";
  if (host === "localhost" || host === "::1") return host;
  const ipv4 = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/.exec(host);
  if (ipv4) {
    const octets = ipv4.slice(1).map((part) => Number(part));
    if (octets.some((octet) => !Number.isSafeInteger(octet) || octet < 0 || octet > 255)) {
      throw new SchedulerConfigError("BASHART_AGENT_PRIVATE_HOST is not a valid address");
    }
    const [a, b] = octets;
    const loopback = a === 127;
    const privateA = a === 10;
    const privateB = a === 172 && b !== undefined && b >= 16 && b <= 31;
    const privateC = a === 192 && b === 168;
    if (loopback || privateA || privateB || privateC) return host;
  }
  throw new SchedulerConfigError(
    "BASHART_AGENT_PRIVATE_HOST must be a loopback or private address (management API must not listen publicly)",
  );
}

/**
 * Reads the Node runtime environment. Returns null when no Node-runtime
 * variable is present (legacy worker configuration / unconfigured process).
 * Any partial configuration throws `SchedulerConfigError` naming fields only.
 */
export function readSchedulerConfig(env: Record<string, string | undefined>): SchedulerConfig | null {
  if (!isNodeRuntimeConfigured(env)) return null;

  const platformUrlRaw = envText(env, "BASHART_AGENT_PLATFORM_URL");
  const platformToken = envText(env, "BASHART_AGENT_PLATFORM_TOKEN");
  const workerId = envText(env, "BASHART_AGENT_WORKER_ID");
  const missing: string[] = [];
  if (platformUrlRaw === "") missing.push("BASHART_AGENT_PLATFORM_URL");
  if (platformToken === "") missing.push("BASHART_AGENT_PLATFORM_TOKEN");
  if (workerId === "") missing.push("BASHART_AGENT_WORKER_ID");
  if (missing.length > 0) {
    throw new SchedulerConfigError(`Node runtime configuration is incomplete: ${missing.join(", ")} required`);
  }
  let url: URL;
  try {
    url = new URL(platformUrlRaw);
  } catch {
    throw new SchedulerConfigError("BASHART_AGENT_PLATFORM_URL is not a valid URL");
  }
  if (url.protocol !== "http:" && url.protocol !== "https:") {
    throw new SchedulerConfigError("BASHART_AGENT_PLATFORM_URL must be http or https");
  }
  if (url.username !== "" || url.password !== "") {
    throw new SchedulerConfigError("BASHART_AGENT_PLATFORM_URL must not embed credentials");
  }
  if (!WORKER_ID.test(workerId)) throw new SchedulerConfigError("BASHART_AGENT_WORKER_ID is not a valid worker id");

  const privateHost = parsePrivateHost(envText(env, "BASHART_AGENT_PRIVATE_HOST"));
  const privatePort = positiveInt(env, "BASHART_AGENT_PRIVATE_PORT", 18081, 0, 65535);
  const concurrency = positiveInt(env, "BASHART_AGENT_CONCURRENCY", 4, 1, 64);
  const pollIntervalMs = positiveInt(env, "BASHART_AGENT_POLL_MS", 2000, 50, 600_000);
  const claimRetryMs = positiveInt(env, "BASHART_AGENT_CLAIM_RETRY_MS", 1000, 50, 600_000);
  const maintenanceIntervalMs = positiveInt(env, "BASHART_AGENT_MAINTENANCE_INTERVAL_MS", 30_000, 1000, 3_600_000);
  const leaseRenewMs = optionalPositiveInt(env, "BASHART_AGENT_LEASE_RENEW_MS", 100, 600_000);
  const drainGraceMs = positiveInt(env, "BASHART_AGENT_DRAIN_MS", 30_000, 0, 600_000);
  const platformTimeoutMs = positiveInt(env, "BASHART_AGENT_PLATFORM_TIMEOUT_MS", 15_000, 100, 600_000);
  const modelTimeoutMs = positiveInt(env, "BASHART_AGENT_MODEL_TIMEOUT_MS", 600_000, 1000, 3_600_000);
  if (modelTimeoutMs < platformTimeoutMs) {
    throw new SchedulerConfigError("BASHART_AGENT_MODEL_TIMEOUT_MS must not be shorter than BASHART_AGENT_PLATFORM_TIMEOUT_MS");
  }
  const approvalTtlMs = positiveInt(env, "BASHART_AGENT_APPROVAL_TTL_MS", 1_800_000, 1000, 86_400_000);
  const loopProvider = parseLoopProviderId(env["BASHART_AGENT_LOOP_PROVIDER"], (message) => {
    throw new SchedulerConfigError(message);
  });
  const rawWorkRoot = envText(env, "BASHART_AGENT_WORK_ROOT");
  if (rawWorkRoot.includes("\0")) throw new SchedulerConfigError("BASHART_AGENT_WORK_ROOT is not a valid path");
  const workRoot = rawWorkRoot !== "" ? resolve(rawWorkRoot) : join(tmpdir(), "bashart-agent-worker");

  return {
    platformUrl: platformUrlRaw.replace(/\/+$/, ""),
    platformToken,
    workerId,
    privateHost,
    privatePort,
    concurrency,
    pollIntervalMs,
    claimRetryMs,
    maintenanceIntervalMs,
    ...(leaseRenewMs !== undefined ? { leaseRenewMs } : {}),
    loopProvider,
    workRoot,
    drainGraceMs,
    platformTimeoutMs,
    modelTimeoutMs,
    approvalTtlMs,
  };
}
