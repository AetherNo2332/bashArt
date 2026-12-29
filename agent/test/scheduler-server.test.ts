import { test } from "node:test";
import assert from "node:assert/strict";
import { main } from "../src/server.js";
import { RunEvents } from "../src/worker/event-scheduler.js";
import {
  SchedulerConfigError,
  createPlatformOwnerGate,
  createPlatformRunOccupancy,
  runNodeRuntime,
  startPrivateServer,
  type NodeRuntimeOptions,
} from "../src/scheduler/index.js";
import type { ExecuteClaimedRunOptions } from "../src/worker/run.js";
import {
  claimFor,
  createFakePlatform,
  createSnapshotBuilder,
  createTestEnv,
  seedQueuedMessage,
  type TestEnv,
} from "./scheduler-helpers.js";
import {
  TEST_DELEGATION_KEY,
  gatewayHeaders,
  httpCall,
  openStream,
  parseSseFrames,
} from "./auth-helpers.js";

const RUNTIME_ENV: Record<string, string> = {
  BASHART_AGENT_PLATFORM_URL: "http://127.0.0.1:9",
  BASHART_AGENT_PLATFORM_TOKEN: "secret-platform-token-value",
  BASHART_AGENT_WORKER_ID: "worker-srv",
  BASHART_AGENT_PRIVATE_PORT: "0",
  BASHART_AGENT_DRAIN_MS: "0",
  BASHART_AGENT_POLL_MS: "50",
  BASHART_AGENT_CLAIM_RETRY_MS: "50",
  BASHART_AGENT_MAINTENANCE_INTERVAL_MS: "60000",
  BASHART_AGENT_PLATFORM_TIMEOUT_MS: "5000",
  BASHART_AGENT_MODEL_TIMEOUT_MS: "5000",
};

type StartedInfo = Parameters<NonNullable<NodeRuntimeOptions["onStarted"]>>[0];

async function waitFor(predicate: () => boolean | Promise<boolean>, timeoutMs = 3000): Promise<void> {
  const start = Date.now();
  while (!(await predicate())) {
    if (Date.now() - start > timeoutMs) throw new Error("waitFor timed out");
    await new Promise((resolve) => setTimeout(resolve, 5));
  }
}

test("startPrivateServer forwards every request to the injected handler and turns handler failures into a 500 envelope", async () => {
  const paths: string[] = [];
  const info = await startPrivateServer({
    host: "127.0.0.1",
    port: 0,
    handler: async (req, res) => {
      paths.push(`${req.method} ${req.url}`);
      if (req.url === "/boom") throw new Error("handler failed");
      res.statusCode = 200;
      res.setHeader("content-type", "application/json");
      res.end(JSON.stringify({ ok: true, path: req.url }));
    },
  });
  try {
    const ok = await fetch(`${info.url}/agent/runs/run-1?after=3`, { method: "GET" });
    assert.equal(ok.status, 200);
    assert.deepEqual(await ok.json(), { ok: true, path: "/agent/runs/run-1?after=3" });
    assert.equal(paths[0], "GET /agent/runs/run-1?after=3");
    assert.equal(info.host, "127.0.0.1");
    assert.ok(info.port > 0);
    const failed = await fetch(`${info.url}/boom`);
    assert.equal(failed.status, 500);
    const body = (await failed.json()) as { error?: { code?: string } };
    assert.equal(body.error?.code, "internal");
    assert.ok(!JSON.stringify(body).includes("handler failed"), "internal handler errors are not echoed");
  } finally {
    info.server.closeAllConnections?.();
    await new Promise<void>((resolve) => info.server.close(() => resolve()));
  }
});

test("default owner gate uses platform ownerCheck and fails closed; default occupancy retains evidence", async () => {
  const calls: string[] = [];
  const fake = createFakePlatform({
    async ownerCheck(input) {
      calls.push(input.ownerUserId);
      if (input.ownerUserId === "inactive") return { active: false, status: "inactive" };
      if (input.ownerUserId === "broken") throw new Error("identity unavailable");
      return { active: true, status: "active" };
    },
  });
  const gate = createPlatformOwnerGate(fake.platform);
  assert.equal(await gate("alice"), true);
  assert.equal(await gate("inactive"), false);
  assert.equal(await gate("broken"), false, "ownerCheck failure is fail-closed");
  assert.deepEqual(calls, ["alice", "inactive", "broken"]);

  const withoutInFlight = createPlatformRunOccupancy(fake.platform);
  assert.equal(await withoutInFlight("alice", "run-1"), true, "missing Task in-flight endpoint retains cleanup evidence");
  const withInFlight = createPlatformRunOccupancy({
    ...fake.platform,
    async taskInFlight(_owner: string, runId: string) {
      if (runId === "run-busy") return true;
      if (runId === "run-idle") return false;
      throw new Error("task lookup failed");
    },
  });
  assert.equal(await withInFlight("alice", "run-busy"), true);
  assert.equal(await withInFlight("alice", "run-idle"), false);
  assert.equal(await withInFlight("alice", "run-broken"), true, "occupancy lookup failure retains evidence");
});

test("runNodeRuntime without buildSnapshot/managementHandler fails startup closed before touching the store", async () => {
  const env = { ...RUNTIME_ENV };
  await assert.rejects(
    runNodeRuntime(env, {}),
    (error: unknown) =>
      error instanceof SchedulerConfigError &&
      /buildSnapshot/.test(error.message) &&
      !error.message.includes("secret-platform-token-value"),
  );
  await assert.rejects(
    runNodeRuntime(env, {
      buildSnapshot: async () => {
        throw new Error("must not be called");
      },
    }),
    (error: unknown) =>
      error instanceof SchedulerConfigError &&
      /management handler/.test(error.message) &&
      !error.message.includes("secret-platform-token-value"),
  );
  assert.equal(await runNodeRuntime({}, {}), "unconfigured");
});

test("runNodeRuntime serves the injected B07 management handler, dispatches the queue, and stops cleanly on abort", async () => {
  const env: TestEnv = await createTestEnv();
  try {
    const seeded = await seedQueuedMessage(env, "alice", "hello runtime");
    const probe = createSnapshotBuilder();
    const fake = createFakePlatform({
      async controlClaim() {
        const runs = await env.store.runs.listSessionRuns("alice", seeded.sessionId, 10);
        const run = runs.find((candidate) => candidate.status === "queued" || (candidate.status === "running" && candidate.control.taskId === ""));
        if (!run) return { claim: null, retry_after_ms: 0 };
        return {
          claim: claimFor({
            runId: run.id,
            ownerUserId: "alice",
            taskId: `task-${run.id}`,
            leaseId: `task-${run.id}`,
            fence: 7,
            expiresAt: new Date(env.clock.value.getTime() + 120_000).toISOString(),
          }),
          retry_after_ms: 0,
        };
      },
    });
    const executed: ExecuteClaimedRunOptions[] = [];
    const requestLog: string[] = [];
    const logs: string[] = [];
    const controller = new AbortController();
    let started: StartedInfo | undefined;

    const managementHandler = {
      async handle(req: { method?: string; url?: string; [Symbol.asyncIterator]: () => AsyncIterator<unknown> }, res: {
        statusCode: number;
        setHeader(name: string, value: string): void;
        end(body: string): void;
      }): Promise<void> {
        const chunks: Buffer[] = [];
        for await (const chunk of req) chunks.push(Buffer.isBuffer(chunk) ? chunk : Buffer.from(String(chunk)));
        requestLog.push(`${req.method} ${req.url}`);
        res.statusCode = 200;
        res.setHeader("content-type", "application/json");
        res.end(JSON.stringify({ ok: true, method: req.method, path: req.url, body: Buffer.concat(chunks).toString("utf8") }));
      },
    };

    const runtime = runNodeRuntime(
      { ...RUNTIME_ENV, BASHART_AGENT_PRIVATE_PORT: "0" },
      {
        store: env.store,
        platform: fake.platform,
        buildSnapshot: probe.buildSnapshot,
        managementHandler: managementHandler as never,
        executeRun: async (options: ExecuteClaimedRunOptions) => {
          executed.push(options);
          await options.bridge.terminal(
            { run_id: options.claim.run_id, lease_id: options.claim.lease_id, fence: options.claim.fence },
            { status: "succeeded", final_text: "served" },
          );
        },
        now: () => env.clock.value.getTime(),
        installSignals: false,
        signal: controller.signal,
        listen: { host: "127.0.0.1", port: 0 },
        log: (line: string) => logs.push(line),
        onStarted: (info: StartedInfo) => {
          started = info;
        },
      },
    );

    await waitFor(() => started !== undefined);
    const info = started!;
    assert.equal(info.host, "127.0.0.1");
    assert.ok(info.port > 0);
    assert.equal(info.config.workerId, "worker-srv");

    // The private listener forwards management paths to the injected handler.
    const response = await fetch(`${info.url}/agent/runs/run-1/events?after=2`, { method: "GET" });
    assert.equal(response.status, 200);
    const body = (await response.json()) as { ok: boolean; method: string; path: string; body: string };
    assert.deepEqual(body, { ok: true, method: "GET", path: "/agent/runs/run-1/events?after=2", body: "" });

    // Dispatch through the scheduler wired by runNodeRuntime.
    await info.scheduler.tick();
    await info.scheduler.whenIdle();
    const runs = await env.store.runs.listSessionRuns("alice", seeded.sessionId, 10);
    assert.equal(runs.length, 1);
    const run = runs[0]!;
    assert.equal(executed.length, 1);
    assert.equal(run.status, "succeeded");
    assert.equal(run.control.workerId, "worker-srv");
    assert.equal(run.control.releaseState, "released");
    assert.equal(fake.calls.controlRelease.length >= 1, true);
    assert.equal(probe.requests.length, 1);

    controller.abort();
    assert.equal(await runtime, "stopped");
    await assert.rejects(fetch(`${info.url}/agent/runs/run-1/events`), "private listener is closed after shutdown");
    assert.ok(logs.some((line) => line.includes("node runtime listening")));
    assert.ok(logs.some((line) => line.includes("node runtime stopped")));
    assert.ok(logs.every((line) => !line.includes("secret-platform-token-value")), "logs never include the platform token");
    assert.equal(requestLog.length, 1);
    // Injected store is owned by the caller and remains usable.
    assert.equal((await env.store.runs.getRun("alice", run.id)).status, "succeeded");
  } finally {
    await env.close();
  }
});

test("main routes new-runtime env to the Node runtime and fails closed with exit 2 without wiring (never echoes secrets)", async () => {
  const originalError = console.error;
  const messages: string[] = [];
  console.error = (...parts: unknown[]) => {
    messages.push(parts.map(String).join(" "));
  };
  try {
    const code = await main({
      BASHART_AGENT_PLATFORM_URL: "http://127.0.0.1:9",
      BASHART_AGENT_PLATFORM_TOKEN: "secret-platform-token-value",
      BASHART_AGENT_WORKER_ID: "worker-1",
    });
    assert.equal(code, 2);
    assert.ok(messages.length > 0);
    assert.ok(messages.every((message) => !message.includes("secret-platform-token-value")));
    assert.ok(messages.some((message) => /buildSnapshot/.test(message)));
    assert.equal(await main({}), 0, "no env still means unconfigured clean exit");
  } finally {
    console.error = originalError;
  }
});

test("runNodeRuntime auto-wires the B07 management handler from BASHART_AGENT_DELEGATION_KEY when none is injected", async () => {
  const env: TestEnv = await createTestEnv();
  try {
    const probe = createSnapshotBuilder();
    const fake = createFakePlatform();
    const controller = new AbortController();
    let started: StartedInfo | undefined;
    const runtime = runNodeRuntime(
      {
        ...RUNTIME_ENV,
        BASHART_AGENT_PRIVATE_PORT: "0",
        BASHART_AGENT_DELEGATION_KEY: "shared-delegation-key-value",
      },
      {
        store: env.store,
        platform: fake.platform,
        buildSnapshot: probe.buildSnapshot,
        executeRun: async () => {
          throw new Error("no run should be dispatched");
        },
        now: () => env.clock.value.getTime(),
        installSignals: false,
        signal: controller.signal,
        listen: { host: "127.0.0.1", port: 0 },
        log: () => {},
        onStarted: (info: StartedInfo) => {
          started = info;
        },
      },
    );
    await waitFor(() => started !== undefined);
    // The real B07 handler now owns every private route; an unauthenticated
    // request without the contract header is refused with the public auth error.
    const response = await fetch(`${started!.url}/agent/runs/run-x`);
    assert.equal(response.status, 426, "B07's handler answers the request (missing contract header)");
    const body = (await response.json()) as { error?: string };
    assert.equal(body.error, "contract_version_unsupported");
    controller.abort();
    assert.equal(await runtime, "stopped");
  } finally {
    await env.close();
  }
});

test("runNodeRuntime shares one session wake hub between the auto-wired management handler and the scheduler", async () => {
  const env: TestEnv = await createTestEnv();
  try {
    const probe = createSnapshotBuilder();
    const fake = createFakePlatform();
    const sharedHub = new RunEvents();
    const controller = new AbortController();
    let started: StartedInfo | undefined;
    const runtime = runNodeRuntime(
      {
        ...RUNTIME_ENV,
        BASHART_AGENT_PRIVATE_PORT: "0",
        BASHART_AGENT_DELEGATION_KEY: TEST_DELEGATION_KEY,
      },
      {
        store: env.store,
        platform: fake.platform,
        buildSnapshot: probe.buildSnapshot,
        sessionEvents: sharedHub,
        executeRun: async () => {
          throw new Error("no claim is served in this test");
        },
        now: () => env.clock.value.getTime(),
        installSignals: false,
        signal: controller.signal,
        listen: { host: "127.0.0.1", port: 0 },
        log: () => {},
        onStarted: (info: StartedInfo) => {
          started = info;
        },
      },
    );
    await waitFor(() => started !== undefined);
    const info = started!;
    assert.equal(info.sessionEvents, sharedHub, "the runtime reuses the injected hub for both sides");

    const headers = { ...gatewayHeaders({ sub: "alice" }), "Content-Type": "application/json" };
    const first = await httpCall(info.port, {
      method: "POST",
      path: "/agent/conversations/messages",
      headers,
      body: JSON.stringify({
        scope: { type: "asset", id: "asset-1" },
        idempotency_key: "runtime-wake-1",
        text: "first message",
      }),
    });
    assert.equal(first.status, 200, first.body);
    const sid = JSON.parse(first.body).session_id as string;
    // Wait for the scheduler's first pass to claim the message and bind the
    // active run; the queue is then stable until we write again.
    await waitFor(async () => (await env.store.runs.listSessionRuns("alice", sid, 10)).length === 1);
    const runs = await env.store.runs.listSessionRuns("alice", sid, 10);
    const run = runs[0]!;
    assert.equal(run.status, "queued");

    const stream = await openStream(info.port, {
      path: `/agent/sessions/${sid}/events`,
      headers: gatewayHeaders({ sub: "alice" }),
    });
    assert.equal(stream.status, 200);
    const snapshotRaw = await stream.waitFor((text) => text.includes("event: snapshot") && text.includes("\n\n"), 3000);
    const snapshot = parseSseFrames(snapshotRaw)[0]!;
    assert.equal(snapshot.event, "snapshot");
    const snapshotData = snapshot.data as any;
    assert.equal(snapshotData.active_run.id, run.id);
    assert.equal(snapshotData.active_run.status, "queued");
    assert.equal(snapshotData.active_run.message_id, run.messageId);
    const revision = snapshotData.revision as number;

    // A management continuation commit wakes the same hub the stream waits on;
    // the contract default fallback poll is 5000ms, so a state frame within
    // this short window proves the wake hint reached the shared stream.
    env.clock.advance(1000);
    const second = await httpCall(info.port, {
      method: "POST",
      path: "/agent/conversations/messages",
      headers,
      body: JSON.stringify({
        session_id: sid,
        scope: { type: "asset", id: "asset-1" },
        idempotency_key: "runtime-wake-2",
        text: "second message",
      }),
    });
    assert.equal(second.status, 200, second.body);
    const raw = await stream.waitFor(
      (text) =>
        parseSseFrames(text).some(
          (frame) =>
            frame.event === "state" &&
            (frame.data as any).revision === revision + 1 &&
            (frame.data as any).queue.items.some((item: any) => item.text === "second message"),
        ),
      2500,
    );
    const frames = parseSseFrames(raw);
    const state = frames.find((frame) => frame.event === "state" && (frame.data as any).revision === revision + 1)!;
    assert.equal(state.id, String(revision + 1));
    const data = state.data as any;
    assert.equal(data.kind, "state");
    assert.equal(data.session_id, sid);
    assert.equal(data.active_run.id, run.id, "active run is unchanged by a queued continuation");
    assert.equal(data.queue.items.some((item: any) => item.text === "second message"), true);

    stream.abort();
    controller.abort();
    assert.equal(await runtime, "stopped");
  } finally {
    await env.close();
  }
});
