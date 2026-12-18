import { test } from "node:test";
import assert from "node:assert/strict";
import {
  SchedulerConfigError,
  isNodeRuntimeConfigured,
  readSchedulerConfig,
} from "../src/scheduler/index.js";

const base = {
  BASHART_AGENT_PLATFORM_URL: "http://127.0.0.1:18090/",
  BASHART_AGENT_PLATFORM_TOKEN: "platform-token-secret",
  BASHART_AGENT_WORKER_ID: "node-worker-1",
};

test("no Node runtime env means unconfigured (legacy worker path remains possible)", () => {
  assert.equal(isNodeRuntimeConfigured({}), false);
  assert.equal(isNodeRuntimeConfigured({ PATH: "/usr/bin", BASHART_AGENT_ENDPOINT: "http://127.0.0.1:1", BASHART_AGENT_WORKER_ID: "w" }), false);
  assert.equal(readSchedulerConfig({}), null);
  assert.equal(readSchedulerConfig({ BASHART_AGENT_ENDPOINT: "http://127.0.0.1:1" }), null);
});

test("defaults are bounded and the private listener defaults to loopback", () => {
  const config = readSchedulerConfig(base);
  assert.ok(config);
  assert.equal(config.platformUrl, "http://127.0.0.1:18090");
  assert.equal(config.platformToken, "platform-token-secret");
  assert.equal(config.workerId, "node-worker-1");
  assert.equal(config.privateHost, "127.0.0.1");
  assert.equal(config.privatePort, 18081);
  assert.equal(config.concurrency, 4);
  assert.equal(config.pollIntervalMs, 2000);
  assert.equal(config.claimRetryMs, 1000);
  assert.equal(config.maintenanceIntervalMs, 30_000);
  assert.equal(config.leaseRenewMs, undefined);
  assert.equal(config.drainGraceMs, 30_000);
  assert.equal(config.platformTimeoutMs, 15_000);
  assert.equal(config.modelTimeoutMs, 600_000);
  assert.equal(config.approvalTtlMs, 1_800_000);
  assert.ok(config.workRoot.length > 0);
});

test("partial new-runtime configuration is an explicit error naming fields, never secrets", () => {
  for (const missing of ["BASHART_AGENT_PLATFORM_URL", "BASHART_AGENT_PLATFORM_TOKEN", "BASHART_AGENT_WORKER_ID"]) {
    const env: Record<string, string | undefined> = { ...base };
    delete env[missing];
    assert.throws(
      () => readSchedulerConfig(env),
      (error: unknown) => {
        assert.ok(error instanceof SchedulerConfigError);
        assert.ok(error.message.includes(missing));
        assert.ok(!error.message.includes("platform-token-secret"));
        return true;
      },
    );
  }
  assert.throws(
    () => readSchedulerConfig({ BASHART_AGENT_PLATFORM_URL: "http://127.0.0.1:1" }),
    (error: unknown) => error instanceof SchedulerConfigError && /BASHART_AGENT_PLATFORM_TOKEN/.test(error.message),
  );
});

test("platform URL, worker id and private host validation reject unsafe values", () => {
  assert.throws(() => readSchedulerConfig({ ...base, BASHART_AGENT_PLATFORM_URL: "not-a-url" }), SchedulerConfigError);
  assert.throws(() => readSchedulerConfig({ ...base, BASHART_AGENT_PLATFORM_URL: "ftp://127.0.0.1:1" }), SchedulerConfigError);
  assert.throws(
    () => readSchedulerConfig({ ...base, BASHART_AGENT_PLATFORM_URL: "http://user:platform-token-secret@127.0.0.1:1" }),
    (error: unknown) => error instanceof SchedulerConfigError && !error.message.includes("platform-token-secret"),
  );
  assert.throws(() => readSchedulerConfig({ ...base, BASHART_AGENT_WORKER_ID: "has space" }), SchedulerConfigError);
  for (const unsafe of ["0.0.0.0", "::", "8.8.8.8", "agent.example.com"]) {
    assert.throws(
      () => readSchedulerConfig({ ...base, BASHART_AGENT_PRIVATE_HOST: unsafe }),
      SchedulerConfigError,
      `private listener must reject ${unsafe}`,
    );
  }
  for (const safe of ["127.0.0.1", "localhost", "::1", "10.1.2.3", "172.16.0.5", "172.31.255.1", "192.168.1.10"]) {
    const config = readSchedulerConfig({ ...base, BASHART_AGENT_PRIVATE_HOST: safe });
    assert.ok(config, `private host ${safe} must be accepted`);
    assert.equal(config.privateHost, safe);
  }
  // 172.15/172.32 are public ranges.
  for (const publicRange of ["172.15.0.1", "172.32.0.1", "192.169.1.1"]) {
    assert.throws(() => readSchedulerConfig({ ...base, BASHART_AGENT_PRIVATE_HOST: publicRange }), SchedulerConfigError);
  }
});

test("numeric settings are parsed and bounded", () => {
  const config = readSchedulerConfig({
    ...base,
    BASHART_AGENT_PRIVATE_PORT: "0",
    BASHART_AGENT_CONCURRENCY: "8",
    BASHART_AGENT_POLL_MS: "250",
    BASHART_AGENT_CLAIM_RETRY_MS: "300",
    BASHART_AGENT_MAINTENANCE_INTERVAL_MS: "5000",
    BASHART_AGENT_LEASE_RENEW_MS: "15000",
    BASHART_AGENT_DRAIN_MS: "0",
    BASHART_AGENT_PLATFORM_TIMEOUT_MS: "20000",
    BASHART_AGENT_MODEL_TIMEOUT_MS: "900000",
    BASHART_AGENT_APPROVAL_TTL_MS: "60000",
    BASHART_AGENT_WORK_ROOT: "agent-work-test",
  });
  assert.ok(config);
  assert.equal(config.privatePort, 0);
  assert.equal(config.concurrency, 8);
  assert.equal(config.pollIntervalMs, 250);
  assert.equal(config.claimRetryMs, 300);
  assert.equal(config.maintenanceIntervalMs, 5000);
  assert.equal(config.leaseRenewMs, 15000);
  assert.equal(config.drainGraceMs, 0);
  assert.equal(config.platformTimeoutMs, 20_000);
  assert.equal(config.modelTimeoutMs, 900_000);
  assert.equal(config.approvalTtlMs, 60_000);
  assert.ok(config.workRoot.endsWith("agent-work-test"));

  const bad: Array<[string, string]> = [
    ["BASHART_AGENT_PRIVATE_PORT", "70000"],
    ["BASHART_AGENT_CONCURRENCY", "0"],
    ["BASHART_AGENT_CONCURRENCY", "65"],
    ["BASHART_AGENT_POLL_MS", "10"],
    ["BASHART_AGENT_CLAIM_RETRY_MS", "abc"],
    ["BASHART_AGENT_MAINTENANCE_INTERVAL_MS", "500"],
    ["BASHART_AGENT_LEASE_RENEW_MS", "1"],
    ["BASHART_AGENT_DRAIN_MS", "600001"],
    ["BASHART_AGENT_APPROVAL_TTL_MS", "0"],
    ["BASHART_AGENT_MODEL_TIMEOUT_MS", "1000"],
  ];
  for (const [key, value] of bad) {
    assert.throws(
      () => readSchedulerConfig({ ...base, [key]: value }),
      (error: unknown) => error instanceof SchedulerConfigError && error.message.includes(key),
      `${key}=${value} must be rejected`,
    );
  }
});

test("a model timeout shorter than the control timeout is rejected", () => {
  assert.throws(
    () => readSchedulerConfig({ ...base, BASHART_AGENT_PLATFORM_TIMEOUT_MS: "20000", BASHART_AGENT_MODEL_TIMEOUT_MS: "15000" }),
    (error: unknown) => error instanceof SchedulerConfigError && /MODEL_TIMEOUT_MS/.test(error.message),
  );
});
