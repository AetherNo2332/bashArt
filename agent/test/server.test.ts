import { test } from "node:test";
import assert from "node:assert/strict";
import type { ClaimResult } from "../src/frames.js";
import type { ExecuteClaimedRunOptions } from "../src/worker/run.js";
import { main, runWorker, type WorkerBridge } from "../src/server.js";

const PROTOCOL = "agentprotocol/v1";

const baseEnv: Record<string, string> = {
  BASHART_AGENT_ENDPOINT: "http://127.0.0.1:18080/",
  BASHART_AGENT_TOKEN: "secret-token-value",
  BASHART_AGENT_WORKER_ID: "worker-1",
  BASHART_AGENT_POLL_MS: "50",
  BASHART_AGENT_DRAIN_MS: "40",
};

function emptyClaim(): ClaimResult {
  return { type: "claim.result", protocol: PROTOCOL, claim: null, retry_after_ms: 10 };
}

function claimedResult(): ClaimResult {
  return {
    type: "claim.result",
    protocol: PROTOCOL,
    claim: {
      run_id: "run_01",
      lease_id: "lease_run_01",
      fence: 1,
      lease_expires_at: new Date(Date.now() + 60_000).toISOString(),
    },
    retry_after_ms: 0,
  };
}

function fakeBridge(claim: () => Promise<ClaimResult>): WorkerBridge {
  const unused = async (): Promise<never> => {
    throw new Error("unexpected bridge call");
  };
  return {
    claim,
    renew: unused,
    snapshot: unused,
    modelStep: unused,
    toolBatch: unused,
    toolAdvance: unused,
    compaction: unused,
    events: unused,
    terminal: unused,
    cancel: unused,
  } as WorkerBridge;
}

async function waitFor(predicate: () => boolean, timeoutMs = 2000): Promise<void> {
  const start = Date.now();
  while (!predicate()) {
    if (Date.now() - start > timeoutMs) throw new Error("waitFor timed out");
    await new Promise((resolve) => setTimeout(resolve, 5));
  }
}

test("no worker configuration never constructs a bridge or invokes the scheduler", async () => {
  let bridges = 0;
  const lines: string[] = [];
  const result = await runWorker(
    {},
    {
      installSignals: false,
      createBridge: () => {
        bridges += 1;
        throw new Error("must not construct a bridge without configuration");
      },
      executeRun: async () => {
        throw new Error("must not run without configuration");
      },
      log: (line) => lines.push(line),
    },
  );
  assert.equal(result, "unconfigured");
  assert.equal(bridges, 0);
  assert.ok(lines.some((line) => line.includes("not configured")));
});

test("main rejects incomplete configuration without echoing the token", async () => {
  const originalError = console.error;
  const messages: string[] = [];
  console.error = (...parts: unknown[]) => {
    messages.push(parts.map(String).join(" "));
  };
  try {
    const code = await main({ BASHART_AGENT_ENDPOINT: "http://127.0.0.1:18080", BASHART_AGENT_TOKEN: "secret-token-value" });
    assert.equal(code, 2);
    assert.ok(messages.length > 0);
    assert.ok(messages.every((message) => !message.includes("secret-token-value")));
    // B13: even a complete legacy /internal-agent worker config must fail
    // closed as retired, never silently poll the deleted Go routes.
    const retiredCode = await main({
      BASHART_AGENT_ENDPOINT: "http://127.0.0.1:18080",
      BASHART_AGENT_TOKEN: "secret-token-value",
      BASHART_AGENT_WORKER_ID: "worker-1",
    });
    assert.equal(retiredCode, 2);
    assert.ok(messages.some((message) => /legacy \/internal-agent worker configuration is retired/.test(message)));
    assert.ok(messages.every((message) => !message.includes("secret-token-value")));
    assert.equal(await main({}), 0);
  } finally {
    console.error = originalError;
  }
});

test("configured worker claims, then stops claiming promptly on shutdown", async () => {
  const controller = new AbortController();
  let claims = 0;
  const lines: string[] = [];
  const bridge = fakeBridge(async () => {
    claims += 1;
    return emptyClaim();
  });
  const pending = runWorker(baseEnv, {
    installSignals: false,
    signal: controller.signal,
    createBridge: () => bridge,
    executeRun: async () => {
      throw new Error("no claim should have been executed");
    },
    log: (line) => lines.push(line),
  });
  await waitFor(() => claims >= 1);
  controller.abort();
  assert.equal(await pending, "drained");
  assert.ok(lines.some((line) => line.includes("draining")));
  assert.ok(lines.some((line) => line.includes("drained")));
});

test("drain stops new claims, lets the active run continue and aborts local work after the grace", async () => {
  const controller = new AbortController();
  let claims = 0;
  const executeOptions: ExecuteClaimedRunOptions[] = [];
  let stopAbortedAtStart: boolean | undefined;
  let stopAbortedAtEnd: boolean | undefined;
  const bridge = fakeBridge(async () => {
    claims += 1;
    return claims === 1 ? claimedResult() : emptyClaim();
  });
  const pending = runWorker({ ...baseEnv, BASHART_AGENT_CONCURRENCY: "1", BASHART_AGENT_MAX_SESSIONS: "1" }, {
    installSignals: false,
    signal: controller.signal,
    createBridge: () => bridge,
    executeRun: async (options) => {
      executeOptions.push(options);
      stopAbortedAtStart = options.stopSignal?.aborted === true;
      await new Promise<void>((resolve) => {
        if (options.stopSignal?.aborted) {
          resolve();
          return;
        }
        options.stopSignal?.addEventListener("abort", () => resolve(), { once: true });
      });
      stopAbortedAtEnd = options.stopSignal?.aborted === true;
    },
    log: () => {},
  });
  await waitFor(() => executeOptions.length === 1);
  controller.abort();
  assert.equal(await pending, "drained");
  assert.equal(executeOptions.length, 1);
  assert.equal(stopAbortedAtStart, false);
  assert.equal(stopAbortedAtEnd, true);
  assert.equal(executeOptions[0]?.claim.run_id, "run_01");
  assert.ok((executeOptions[0]?.workRoot ?? "").length > 0);
});
