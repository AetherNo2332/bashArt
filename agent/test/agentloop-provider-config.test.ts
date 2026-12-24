import { test } from "node:test";
import assert from "node:assert/strict";
import { WorkerConfigError, readWorkerConfig } from "../src/worker/config.js";
import {
  SchedulerConfigError,
  isNodeRuntimeConfigured,
  readSchedulerConfig,
} from "../src/scheduler/index.js";
import { createNodeRuntimeWiring } from "../src/server.js";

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

test("agentloop provider config: worker defaults to pi and rejects unknown ids", () => {
  const config = readWorkerConfig(workerBase);
  assert.ok(config);
  assert.equal(config.loopProvider, "pi");
  assert.equal(readWorkerConfig({ ...workerBase, BASHART_AGENT_LOOP_PROVIDER: "pi" })?.loopProvider, "pi");
  assert.throws(
    () => readWorkerConfig({ ...workerBase, BASHART_AGENT_LOOP_PROVIDER: "not-a-provider" }),
    (error: unknown) =>
      error instanceof WorkerConfigError &&
      /BASHART_AGENT_LOOP_PROVIDER/.test(error.message) &&
      !error.message.includes("secret-token-value"),
  );
});

test("agentloop provider config: scheduler defaults to pi and rejects unknown ids", () => {
  const config = readSchedulerConfig(runtimeBase);
  assert.ok(config);
  assert.equal(config.loopProvider, "pi");
  assert.equal(readSchedulerConfig({ ...runtimeBase, BASHART_AGENT_LOOP_PROVIDER: "pi" })?.loopProvider, "pi");
  assert.equal(isNodeRuntimeConfigured({ BASHART_AGENT_LOOP_PROVIDER: "pi" }), true);
  assert.throws(
    () => readSchedulerConfig({ ...runtimeBase, BASHART_AGENT_LOOP_PROVIDER: "not-a-provider" }),
    (error: unknown) =>
      error instanceof SchedulerConfigError &&
      /BASHART_AGENT_LOOP_PROVIDER/.test(error.message) &&
      !error.message.includes("platform-token-secret"),
  );
});

test("agentloop provider config: default wiring injects the Pi loop provider factory result", () => {
  const wiring = createNodeRuntimeWiring({
    ...runtimeBase,
    BASHART_AGENT_PRIVATE_PORT: "18081",
  });
  assert.ok(wiring.loopProvider);
  assert.equal(wiring.loopProvider.id, "pi");
  assert.deepEqual(wiring.loopProvider.capabilities, {
    tool_ordering: "sequential",
    durable_session: "none",
    resume_from_transcript: true,
    compaction: "external",
    parallel_tool_calls: false,
  });
});
