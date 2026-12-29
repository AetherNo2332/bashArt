// Node runtime process assembly (B08): private management HTTP listener (B07
// handler injected) + scheduler (dispatch, control leases, Pi loop) + E2
// maintenance. The Go gateway forwards public `/agent/*` and the internal
// approval read to this private listener; Node never exposes a public route.
//
// Wiring seams (main/B10):
//   - managementHandler: B07 private HTTP handler for `/agent/*` and
//     `GET /internal/agent/approvals/{approvalID}`.
//   - buildSnapshot: B09/B10 frozen snapshot builder (profile + context).
//   - recoverySnapshot: B10 recovery ledger enrichment for crash recovery.
//   - toolRuntimeFactory: optional override for the default local tool runtime.
// The B07 handler can be injected or constructed from the shared env; a missing
// buildSnapshot (or neither handler injection nor BASHART_AGENT_DELEGATION_KEY)
// fails startup closed before anything is claimed.

import { createServer, type IncomingMessage, type Server, type ServerResponse } from "node:http";
import { createAgentStoreFromEnv } from "../store/index.js";
import type { AgentStore, OwnerGate, RunOccupancy } from "../store/index.js";
import { createPlatformClient } from "../platform/index.js";
import type { PlatformPort } from "../platform/index.js";
import { createManagementHandler, readManagementConfigFromEnv } from "../management/index.js";
import { readSchedulerConfig, SchedulerConfigError } from "./config.js";
import type { SchedulerConfig } from "./config.js";
import { NodeScheduler } from "./scheduler.js";
import type {
  BuildSnapshot,
  ExecuteRun,
  ManagementHandler,
  ManagementHandlerLike,
  ModelStepEnricher,
  RecoverySnapshotProvider,
  RunSessionFactory,
} from "./types.js";
import type { ToolRuntimeFactory } from "./tool-runtime.js";
import type { LoopProvider } from "../loop/contract/ports.js";
import { RunEvents } from "../worker/event-scheduler.js";

export interface PrivateServerInfo {
  server: Server;
  host: string;
  port: number;
  url: string;
}

/** Start a loopback/private HTTP listener that forwards every request to the injected handler. */
export async function startPrivateServer(input: {
  host: string;
  port: number;
  handler: ManagementHandler;
  log?: (line: string) => void;
}): Promise<PrivateServerInfo> {
  const server = createServer((req: IncomingMessage, res: ServerResponse) => {
    Promise.resolve()
      .then(() => input.handler(req, res))
      .catch(() => {
        try {
          if (!res.headersSent) {
            res.statusCode = 500;
            res.setHeader("content-type", "application/json");
            res.end(JSON.stringify({ error: { code: "internal", message: "internal error", retryable: false } }));
          } else {
            res.destroy();
          }
        } catch {
          // The socket may already be gone; nothing else to clean up here.
        }
      });
  });
  // Long-lived SSE responses are bounded by the gateway cancelling upstream on
  // client disconnect; do not impose a short request timeout on management.
  server.requestTimeout = 0;
  await new Promise<void>((resolve, reject) => {
    const onError = (error: Error): void => {
      server.off("listening", onListening);
      reject(error);
    };
    const onListening = (): void => {
      server.off("error", onError);
      resolve();
    };
    server.once("error", onError);
    server.once("listening", onListening);
    server.listen(input.port, input.host);
  });
  const address = server.address();
  const port = address !== null && typeof address === "object" ? address.port : input.port;
  const hostForUrl = input.host.includes(":") && !input.host.startsWith("[") ? `[${input.host}]` : input.host;
  return { server, host: input.host, port, url: `http://${hostForUrl}:${port}` };
}

async function closePrivateServer(info: PrivateServerInfo, graceMs = 2000): Promise<void> {
  await new Promise<void>((resolve) => {
    let settled = false;
    const finish = (): void => {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      resolve();
    };
    const timer = setTimeout(() => {
      info.server.closeAllConnections?.();
      finish();
    }, Math.max(1, graceMs));
    if (typeof timer === "object" && timer !== null && "unref" in timer) timer.unref();
    info.server.close(() => finish());
    info.server.closeIdleConnections?.();
  });
}

/**
 * Default trusted owner gate for the Node runtime: live Go identity check via
 * the service-only `/owner/check` endpoint. Any error/unavailability is false
 * (fail closed; B03 refuses new work with `owner_inactive`).
 */
export function createPlatformOwnerGate(platform: PlatformPort): OwnerGate {
  return async (ownerUserId: string): Promise<boolean> => {
    try {
      const result = await platform.ownerCheck({ ownerUserId });
      return result.active === true;
    } catch {
      return false;
    }
  };
}

/**
 * Default cleanup occupancy gate (E3). When the platform exposes a Task
 * in-flight read it is used; errors or an absent port retain evidence (`true`).
 * The frozen B02/B05/B06 contract has no in-flight endpoint yet, so the default
 * is deliberately conservative: cleanup never purges while occupancy is unknown.
 */
export function createPlatformRunOccupancy(platform: PlatformPort): RunOccupancy {
  return async (ownerUserId: string, runId: string): Promise<boolean> => {
    if (typeof platform.taskInFlight === "function") {
      try {
        return (await platform.taskInFlight(ownerUserId, runId)) === true;
      } catch {
        return true;
      }
    }
    return true;
  };
}

export interface NodeRuntimeOptions {
  /** B07 private management handler (required). */
  managementHandler?: ManagementHandlerLike;
  /** B09/B10 frozen snapshot builder (required; startup fails closed without it). */
  buildSnapshot?: BuildSnapshot;
  recoverySnapshot?: RecoverySnapshotProvider;
  modelStepEnricher?: ModelStepEnricher;
  toolRuntimeFactory?: ToolRuntimeFactory;
  executeRun?: ExecuteRun;
  createSession?: RunSessionFactory;
  loopProvider?: LoopProvider;
  approvalPollMs?: number;
  /** Injections for tests/main; otherwise constructed from env + Go platform. */
  store?: AgentStore;
  platform?: PlatformPort;
  ownerGate?: OwnerGate;
  runOccupancy?: RunOccupancy;
  leaseSkewMs?: number;
  newId?: () => string;
  /** Milliseconds clock (bridge + store); default Date.now. */
  now?: () => number;
  installSignals?: boolean;
  signal?: AbortSignal;
  log?: (line: string) => void;
  /** Override the bind address/port (tests use port 0 for an ephemeral port). */
  listen?: { host: string; port: number };
  /**
   * Session wake hub shared by the management handler and the scheduler.
   * Supplied by an injector that wants an injected management handler to share
   * the scheduler's hub; otherwise the runtime creates one for its own handler.
   */
  sessionEvents?: RunEvents;
  onStarted?: (info: {
    host: string;
    port: number;
    url: string;
    config: SchedulerConfig;
    scheduler: NodeScheduler;
    store: AgentStore;
    platform: PlatformPort;
    sessionEvents: RunEvents;
  }) => void;
}

export interface NodeRuntimeWiring {
  managementHandler?: ManagementHandlerLike;
  buildSnapshot?: BuildSnapshot;
  recoverySnapshot?: RecoverySnapshotProvider;
  modelStepEnricher?: ModelStepEnricher;
  toolRuntimeFactory?: ToolRuntimeFactory;
  executeRun?: ExecuteRun;
  createSession?: RunSessionFactory;
  loopProvider?: LoopProvider;
  approvalPollMs?: number;
  store?: AgentStore;
  platform?: PlatformPort;
  ownerGate?: OwnerGate;
  runOccupancy?: RunOccupancy;
  leaseSkewMs?: number;
  newId?: () => string;
  now?: () => number;
  log?: (line: string) => void;
  sessionEvents?: RunEvents;
  onStarted?: NodeRuntimeOptions["onStarted"];
}

/**
 * Run the Node-owned runtime until a shutdown signal/abort: private management
 * server + scheduler + maintenance. Returns "unconfigured" only when no
 * Node-runtime environment variable is present; a partial configuration or
 * missing B07/B09 injection throws (startup fails closed, nothing is claimed).
 * `main` in server.ts maps failures to exit code 2 for configuration errors.
 */
export async function runNodeRuntime(
  env: Record<string, string | undefined>,
  options: NodeRuntimeOptions = {},
): Promise<"unconfigured" | "stopped"> {
  const config = readSchedulerConfig(env);
  const log = options.log ?? ((line: string) => console.error(line));
  if (!config) {
    log("node runtime is not configured; no claim will be made");
    return "unconfigured";
  }
  if (typeof options.buildSnapshot !== "function") {
    throw new SchedulerConfigError("Node runtime requires an injected buildSnapshot implementation (B09/B10)");
  }
  // One hub per runtime: committed writes from the management handler and the
  // scheduler wake Session SSE readers. Wakes are hints; the stream still
  // re-reads the store on every wake and on its 5s fallback poll.
  const sessionEvents = options.sessionEvents ?? new RunEvents();
  const rawManagementHandler = options.managementHandler;
  const injectedManagementHandler: ManagementHandler | undefined =
    typeof rawManagementHandler === "function"
      ? rawManagementHandler
      : rawManagementHandler && typeof rawManagementHandler.handle === "function"
        ? (req, res) => rawManagementHandler.handle(req, res)
        : undefined;
  // B07's private handler can be injected or constructed from the shared env
  // (`BASHART_AGENT_DELEGATION_KEY`, `BASHART_AGENT_CLOCK_SKEW_MS`). Without
  // either, fail before touching the database so nothing is claimed.
  if (injectedManagementHandler === undefined && (env.BASHART_AGENT_DELEGATION_KEY ?? "").trim() === "") {
    throw new SchedulerConfigError(
      "Node runtime requires an injected private management handler (B07) or BASHART_AGENT_DELEGATION_KEY to construct it",
    );
  }
  const buildSnapshot = options.buildSnapshot;

  let platform: PlatformPort;
  try {
    platform =
      options.platform ??
      createPlatformClient({
        baseUrl: config.platformUrl,
        token: config.platformToken,
        controlTimeoutMs: config.platformTimeoutMs,
        modelTimeoutMs: config.modelTimeoutMs,
      });
  } catch (error) {
    throw new SchedulerConfigError(
      error instanceof Error && !/token|secret|Bearer/i.test(error.message)
        ? `platform client configuration is invalid: ${error.message}`
        : "platform client configuration is invalid",
    );
  }

  const ownStore = options.store === undefined;
  let store: AgentStore;
  if (options.store) {
    store = options.store;
  } else {
    try {
      store = await createAgentStoreFromEnv(env, {
        ownerGate: options.ownerGate ?? createPlatformOwnerGate(platform),
        runOccupancy: options.runOccupancy ?? createPlatformRunOccupancy(platform),
        ...(options.now ? { now: () => new Date(options.now!()) } : {}),
        ...(options.newId ? { newId: options.newId } : {}),
        ...(options.leaseSkewMs !== undefined ? { leaseSkewMs: options.leaseSkewMs } : {}),
      });
    } catch (error) {
      throw new SchedulerConfigError(
        error instanceof Error ? `agent store configuration is invalid: ${error.message}` : "agent store configuration is invalid",
      );
    }
  }

  let managementHandler: ManagementHandler | undefined = injectedManagementHandler;
  if (managementHandler === undefined) {
    try {
      const handler = createManagementHandler({
        store,
        config: readManagementConfigFromEnv(env, options.now ? { now: () => new Date(options.now!()) } : {}),
        platform,
        sessionEvents,
      });
      managementHandler = (req, res) => handler.handle(req, res);
    } catch (error) {
      if (ownStore) await store.close().catch(() => undefined);
      throw new SchedulerConfigError(
        `private management handler (B07) configuration is invalid: ${error instanceof Error ? error.message : "invalid configuration"}`,
      );
    }
  }

  let scheduler: NodeScheduler;
  try {
    scheduler = new NodeScheduler({
      store,
      platform,
      workerId: config.workerId,
      concurrency: config.concurrency,
      workRoot: config.workRoot,
      buildSnapshot,
      ...(options.recoverySnapshot ? { recoverySnapshot: options.recoverySnapshot } : {}),
      ...(options.modelStepEnricher ? { modelStepEnricher: options.modelStepEnricher } : {}),
      ...(options.toolRuntimeFactory ? { toolRuntimeFactory: options.toolRuntimeFactory } : {}),
      ...(options.executeRun ? { executeRun: options.executeRun } : {}),
      ...(options.createSession ? { createSession: options.createSession } : {}),
      ...(options.loopProvider ? { loopProvider: options.loopProvider } : {}),
      ...(options.approvalPollMs !== undefined ? { approvalPollMs: options.approvalPollMs } : {}),
      pollIntervalMs: config.pollIntervalMs,
      claimRetryMs: config.claimRetryMs,
      maintenanceIntervalMs: config.maintenanceIntervalMs,
      ...(config.leaseRenewMs !== undefined ? { leaseRenewMs: config.leaseRenewMs } : {}),
      approvalTtlMs: config.approvalTtlMs,
      drainGraceMs: config.drainGraceMs,
      sessionEvents,
      ...(options.now ? { now: options.now } : {}),
      log,
    });
  } catch (error) {
    if (ownStore) await store.close().catch(() => undefined);
    throw error;
  }

  const listen = options.listen ?? { host: config.privateHost, port: config.privatePort };
  let http: PrivateServerInfo;
  try {
    http = await startPrivateServer({ host: listen.host, port: listen.port, handler: managementHandler, log });
  } catch (error) {
    await scheduler.stop().catch(() => undefined);
    if (ownStore) await store.close().catch(() => undefined);
    const code = error instanceof Error ? (error as Error & { code?: unknown }).code : undefined;
    throw new SchedulerConfigError(
      `private management listener could not bind ${listen.host}:${listen.port}: ${typeof code === "string" ? code : "listen failed"}`,
    );
  }

  const shutdown = new AbortController();
  let stopping = false;
  const stopRuntime = (reason: string): void => {
    if (stopping) return;
    stopping = true;
    log(`node runtime draining: ${reason}`);
    shutdown.abort(new Error(reason));
  };
  const onSigint = (): void => stopRuntime("SIGINT");
  const onSigterm = (): void => stopRuntime("SIGTERM");
  const onExternal = (): void => stopRuntime("external stop");
  if (options.installSignals !== false) {
    process.on("SIGINT", onSigint);
    process.on("SIGTERM", onSigterm);
  }
  options.signal?.addEventListener("abort", onExternal, { once: true });

  log(
    `node runtime listening on ${http.url} worker=${config.workerId} concurrency=${config.concurrency} maintenance_ms=${config.maintenanceIntervalMs}`,
  );
  scheduler.start();
  try {
    options.onStarted?.({
      host: http.host,
      port: http.port,
      url: http.url,
      config,
      scheduler,
      store,
      platform,
      sessionEvents,
    });
    if (options.signal?.aborted) stopRuntime("external stop");
    if (!shutdown.signal.aborted) {
      await new Promise<void>((resolve) => {
        shutdown.signal.addEventListener("abort", () => resolve(), { once: true });
      });
    }
    await scheduler.stop();
  } catch (error) {
    // A failing onStarted observer / unexpected stop error must not leave the
    // scheduler or maintenance loop running.
    await scheduler.stop().catch(() => undefined);
    throw error;
  } finally {
    options.signal?.removeEventListener("abort", onExternal);
    if (options.installSignals !== false) {
      process.off("SIGINT", onSigint);
      process.off("SIGTERM", onSigterm);
    }
    await closePrivateServer(http);
    if (ownStore) await store.close().catch(() => undefined);
  }
  log("node runtime stopped");
  return "stopped";
}
