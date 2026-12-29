import { test } from "node:test";
import assert from "node:assert/strict";
import { WorkerConfigError, readWorkerConfig } from "../src/worker/config.js";
import {
  SchedulerConfigError,
  isNodeRuntimeConfigured,
  readSchedulerConfig,
} from "../src/scheduler/index.js";
import { createNodeRuntimeWiring, runWorker } from "../src/server.js";
import { createLoopProvider } from "../src/loop/provider-registry.js";
import type { LoopProvider } from "../src/loop/contract/ports.js";

const workerBase = {
  BASHART_AGENT_ENDPOINT: "http://127.0.0.1:18080/",
  BASHART_AGENT_TOKEN: "secret-token-value",
  BASHART_AGENT_WORKER_ID: "worker-1",
};
const runtimeBase = {
  BASHART_AGENT_PLATFORM_URL: "http://127.0.0.1:18090/",
  BASHART_AGENT_PLATFORM_TOKEN: "platform-token-secret",
  BASHART_AGENT_WORKER_ID: "node-worker-1",
};

test("agentloop provider config: worker defaults to pi-process and rejects unknown ids", () => {
  const config = readWorkerConfig(workerBase);
  assert.ok(config);
  assert.equal(config.loopProvider, "pi-process");
  assert.equal(readWorkerConfig({ ...workerBase, BASHART_AGENT_LOOP_PROVIDER: "pi" })?.loopProvider, "pi");
  assert.equal(readWorkerConfig({ ...workerBase, BASHART_AGENT_LOOP_PROVIDER: "pi-process" })?.loopProvider, "pi-process");
  assert.throws(
    () => readWorkerConfig({ ...workerBase, BASHART_AGENT_LOOP_PROVIDER: "not-a-provider" }),
    (error: unknown) =>
      error instanceof WorkerConfigError &&
      /BASHART_AGENT_LOOP_PROVIDER/.test(error.message) &&
      !error.message.includes("secret-token-value"),
  );
});

test("agentloop provider config: scheduler defaults to pi-process and rejects unknown ids", () => {
  const config = readSchedulerConfig(runtimeBase);
  assert.ok(config);
  assert.equal(config.loopProvider, "pi-process");
  assert.equal(readSchedulerConfig({ ...runtimeBase, BASHART_AGENT_LOOP_PROVIDER: "pi" })?.loopProvider, "pi");
  assert.equal(readSchedulerConfig({ ...runtimeBase, BASHART_AGENT_LOOP_PROVIDER: "pi-process" })?.loopProvider, "pi-process");
  assert.equal(isNodeRuntimeConfigured({ BASHART_AGENT_LOOP_PROVIDER: "pi" }), true);
  assert.throws(
    () => readSchedulerConfig({ ...runtimeBase, BASHART_AGENT_LOOP_PROVIDER: "not-a-provider" }),
    (error: unknown) =>
      error instanceof SchedulerConfigError &&
      /BASHART_AGENT_LOOP_PROVIDER/.test(error.message) &&
      !error.message.includes("platform-token-secret"),
  );
});

test("agentloop provider config: default wiring injects the process Pi loop provider factory result", () => {
  const wiring = createNodeRuntimeWiring({
    ...runtimeBase,
    BASHART_AGENT_PRIVATE_PORT: "18081",
  });
  assert.ok(wiring.loopProvider);
  assert.equal(wiring.loopProvider.id, "pi-process");
  assert.deepEqual(wiring.loopProvider.capabilities, {
    tool_ordering: "sequential",
    durable_session: "none",
    resume_from_transcript: true,
    compaction: "external",
    parallel_tool_calls: false,
  });
});

test("agentloop provider registry: config id selects through one fail-closed switch", () => {
  const created = createLoopProvider("pi");
  assert.equal(created.id, "pi");
  const processProvider = createLoopProvider("pi-process");
  assert.equal(processProvider.id, "pi-process");
  const fake: LoopProvider = {
    id: "selected-by-registry",
    capabilities: created.capabilities,
    async run() {
      return { status: "succeeded", final_text: "selected" };
    },
  };
  assert.equal(createLoopProvider("pi", { pi: () => fake }), fake);
  assert.equal(createLoopProvider("pi-process", { "pi-process": () => fake }), fake);
  assert.throws(
    () => createLoopProvider("unknown" as never),
    /unsupported loop provider/,
  );
});

test("agentloop provider config: runWorker passes configured loop provider into the claimed run", async () => {
  let claims = 0;
  const bridge = {
    async claim() {
      if (claims++ > 0) {
        return { type: "claim.result", protocol: "agentprotocol/v1", claim: null, retry_after_ms: 1000 };
      }
      return {
        type: "claim.result",
        protocol: "agentprotocol/v1",
        claim: {
          run_id: "run_cfg",
          lease_id: "lease_cfg",
          fence: 1,
          lease_expires_at: new Date(Date.now() + 60_000).toISOString(),
        },
        retry_after_ms: 0,
      };
    },
  };
  const controller = new AbortController();
  const providerIds: string[] = [];
  await runWorker(
    {
      ...workerBase,
      BASHART_AGENT_LOOP_PROVIDER: "pi",
      BASHART_AGENT_CONCURRENCY: "1",
      BASHART_AGENT_MAX_SESSIONS: "1",
    },
    {
      installSignals: false,
      signal: controller.signal,
      createBridge: () => bridge as never,
      executeRun: async (options) => {
        providerIds.push(options.loopProvider?.id ?? "");
        controller.abort();
      },
      log: () => {},
    },
  );
  assert.deepEqual(providerIds, ["pi"]);
});
