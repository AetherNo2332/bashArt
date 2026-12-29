// Authoritative Worker connection configuration. Without a complete
// configuration the server refuses to claim anything (readWorkerConfig returns
// null); malformed configuration is an explicit startup error. Secrets are
// never included in error messages.

import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { parseLoopProviderId, type LoopProviderId } from "../loop/provider-selection.js";

export interface WorkerConfig {
  endpoint: string;
  token: string;
  workerId: string;
  concurrency: number;
  maxSessions: number;
  maxSessionsPerGroup: number;
  pollIntervalMs: number;
  requestTimeoutMs: number;
  /** Root under which every run gets a private mkdtemp workspace. */
  workRoot: string;
  /** Time active runs may keep going after shutdown before local work is aborted. */
  drainGraceMs: number;
  /** Closed loop provider selection; unknown values are a startup error. */
  loopProvider: LoopProviderId;
}

export class WorkerConfigError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "WorkerConfigError";
  }
}

const WORKER_ID = /^[A-Za-z0-9][A-Za-z0-9._:-]{0,63}$/;

function positiveInt(raw: string | undefined, fallback: number, min: number, max: number, name: string): number {
  if (raw === undefined || raw.trim() === "") return fallback;
  const value = Number(raw);
  if (!Number.isSafeInteger(value) || value < min || value > max) {
    throw new WorkerConfigError(`${name} must be an integer in [${min}, ${max}]`);
  }
  return value;
}

/**
 * Reads BASHART_AGENT_ENDPOINT / BASHART_AGENT_TOKEN / BASHART_AGENT_WORKER_ID
 * plus optional tuning knobs. Returns null when none of the required three is
 * present: a worker with no configuration must not claim.
 */
export function readWorkerConfig(env: Record<string, string | undefined>): WorkerConfig | null {
  const endpoint = (env["BASHART_AGENT_ENDPOINT"] ?? "").trim();
  const token = (env["BASHART_AGENT_TOKEN"] ?? "").trim();
  const workerId = (env["BASHART_AGENT_WORKER_ID"] ?? "").trim();
  if (!endpoint && !token && !workerId) return null;
  if (!endpoint || !token || !workerId) {
    throw new WorkerConfigError("worker configuration is incomplete: endpoint, token and worker id are all required");
  }
  let url: URL;
  try {
    url = new URL(endpoint);
  } catch {
    throw new WorkerConfigError("BASHART_AGENT_ENDPOINT is not a valid URL");
  }
  if (url.protocol !== "http:" && url.protocol !== "https:") {
    throw new WorkerConfigError("BASHART_AGENT_ENDPOINT must be http or https");
  }
  if (!WORKER_ID.test(workerId)) throw new WorkerConfigError("BASHART_AGENT_WORKER_ID is not a valid worker id");

  const concurrency = positiveInt(env["BASHART_AGENT_CONCURRENCY"], 4, 1, 64, "BASHART_AGENT_CONCURRENCY");
  const maxSessions = positiveInt(env["BASHART_AGENT_MAX_SESSIONS"], Math.max(concurrency, 8), concurrency, 64, "BASHART_AGENT_MAX_SESSIONS");
  const maxSessionsPerGroup = positiveInt(env["BASHART_AGENT_MAX_PER_GROUP"], maxSessions, 1, 64, "BASHART_AGENT_MAX_PER_GROUP");
  const pollIntervalMs = positiveInt(env["BASHART_AGENT_POLL_MS"], 5000, 50, 600000, "BASHART_AGENT_POLL_MS");
  const requestTimeoutMs = positiveInt(env["BASHART_AGENT_REQUEST_TIMEOUT_MS"], 60000, 100, 600000, "BASHART_AGENT_REQUEST_TIMEOUT_MS");
  const drainGraceMs = positiveInt(env["BASHART_AGENT_DRAIN_MS"], 30000, 0, 600000, "BASHART_AGENT_DRAIN_MS");
  const rawWorkRoot = (env["BASHART_AGENT_WORK_ROOT"] ?? "").trim();
  if (rawWorkRoot.includes("\0")) throw new WorkerConfigError("BASHART_AGENT_WORK_ROOT is not a valid path");
  const workRoot = rawWorkRoot ? resolve(rawWorkRoot) : join(tmpdir(), "bashart-agent-worker");
  const loopProvider = parseLoopProviderId(env["BASHART_AGENT_LOOP_PROVIDER"], (message) => {
    throw new WorkerConfigError(message);
  });

  return {
    endpoint: url.toString().replace(/\/+$/, ""),
    token,
    workerId,
    concurrency,
    maxSessions,
    maxSessionsPerGroup,
    pollIntervalMs,
    requestTimeoutMs,
    workRoot,
    drainGraceMs,
    loopProvider,
  };
}
