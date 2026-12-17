import { test } from "node:test";
import assert from "node:assert/strict";
import { WorkerConfigError, readWorkerConfig } from "../src/worker/config.js";

const base = {
  BASHART_AGENT_ENDPOINT: "http://127.0.0.1:18080/",
  BASHART_AGENT_TOKEN: "secret-token-value",
  BASHART_AGENT_WORKER_ID: "worker-1",
};

test("no configuration at all means no claim", () => {
  assert.equal(readWorkerConfig({}), null);
  assert.equal(readWorkerConfig({ PATH: "/usr/bin" }), null);
});

test("one missing required field is an explicit startup error without leaking the token", () => {
  for (const missing of ["BASHART_AGENT_ENDPOINT", "BASHART_AGENT_TOKEN", "BASHART_AGENT_WORKER_ID"]) {
    const env: Record<string, string | undefined> = { ...base };
    delete env[missing];
    assert.throws(
      () => readWorkerConfig(env),
      (err: unknown) => {
        assert.ok(err instanceof WorkerConfigError);
        assert.ok(!err.message.includes("secret-token-value"), "token must not appear in errors");
        return true;
      },
    );
  }
});

test("valid configuration is normalized and bounded", () => {
  const config = readWorkerConfig(base);
  assert.ok(config);
  assert.equal(config.endpoint, "http://127.0.0.1:18080");
  assert.equal(config.token, "secret-token-value");
  assert.equal(config.workerId, "worker-1");
  assert.equal(config.concurrency, 4);
  assert.equal(config.maxSessions, 8);
  assert.equal(config.pollIntervalMs, 5000);
  assert.equal(config.requestTimeoutMs, 60000);
});

test("bad url, protocol, worker id and numeric bounds are rejected", () => {
  assert.throws(() => readWorkerConfig({ ...base, BASHART_AGENT_ENDPOINT: "not-a-url" }), WorkerConfigError);
  assert.throws(() => readWorkerConfig({ ...base, BASHART_AGENT_ENDPOINT: "ftp://host" }), WorkerConfigError);
  assert.throws(() => readWorkerConfig({ ...base, BASHART_AGENT_WORKER_ID: "has space" }), WorkerConfigError);
  assert.throws(() => readWorkerConfig({ ...base, BASHART_AGENT_CONCURRENCY: "0" }), WorkerConfigError);
  assert.throws(
    () => readWorkerConfig({ ...base, BASHART_AGENT_CONCURRENCY: "9", BASHART_AGENT_MAX_SESSIONS: "2" }),
    WorkerConfigError,
  );
  assert.throws(() => readWorkerConfig({ ...base, BASHART_AGENT_POLL_MS: "10" }), WorkerConfigError);
});

test("work root and drain grace defaults are bounded and explicit overrides are parsed", () => {
  const defaults = readWorkerConfig(base);
  assert.ok(defaults);
  assert.equal(defaults.drainGraceMs, 30000);
  assert.ok(defaults.workRoot.length > 0);

  const overridden = readWorkerConfig({
    ...base,
    BASHART_AGENT_WORK_ROOT: "agent-work-test",
    BASHART_AGENT_DRAIN_MS: "0",
  });
  assert.ok(overridden);
  assert.equal(overridden.drainGraceMs, 0);
  assert.ok(overridden.workRoot.endsWith("agent-work-test"));

  assert.throws(() => readWorkerConfig({ ...base, BASHART_AGENT_DRAIN_MS: "-1" }), WorkerConfigError);
  assert.throws(() => readWorkerConfig({ ...base, BASHART_AGENT_DRAIN_MS: "600001" }), WorkerConfigError);
});
