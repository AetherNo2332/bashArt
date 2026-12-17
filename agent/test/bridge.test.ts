import { test } from "node:test";
import assert from "node:assert/strict";
import { createServer, type IncomingMessage, type ServerResponse } from "node:http";
import { AgentBridge, BridgeError, framePath } from "../src/bridge.js";
import { PROTOCOL } from "../src/protocol.js";
import type { Lease } from "../src/frames.js";

const lease: Lease = { run_id: "run_01", lease_id: "lease_01", fence: 3 };
const TOKEN = "secret-token-do-not-leak";

function readBody(req: IncomingMessage): Promise<string> {
  return new Promise((resolve, reject) => {
    const chunks: Buffer[] = [];
    req.on("data", (chunk: Buffer) => chunks.push(chunk));
    req.on("end", () => resolve(Buffer.concat(chunks).toString("utf8")));
    req.on("error", reject);
  });
}

async function withServer(
  handler: (req: IncomingMessage, res: ServerResponse, body: string) => void | Promise<void>,
  fn: (baseUrl: string) => Promise<void>,
): Promise<void> {
  const server = createServer((req, res) => {
    void readBody(req)
      .then((body) => handler(req, res, body))
      .catch(() => {
        res.statusCode = 500;
        res.end();
      });
  });
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  const address = server.address();
  if (address === null || typeof address === "string") throw new Error("server did not bind");
  try {
    await fn(`http://127.0.0.1:${address.port}`);
  } finally {
    server.closeAllConnections();
    await new Promise<void>((resolve) => server.close(() => resolve()));
  }
}

test("claim sends one strict frame with the bearer token and returns the parsed result", async () => {
  let seenAuth: string | undefined;
  let seenBody: Record<string, unknown> | undefined;
  await withServer(
    (req, res, body) => {
      seenAuth = req.headers.authorization;
      seenBody = JSON.parse(body) as Record<string, unknown>;
      assert.equal(req.url, "/internal-agent/claim");
      res.setHeader("content-type", "application/json");
      res.end(
        JSON.stringify({
          type: "claim.result",
          protocol: PROTOCOL,
          claim: { run_id: "run_01", lease_id: "lease_01", fence: 3, lease_expires_at: "2026-12-17T00:00:00Z" },
          retry_after_ms: 0,
        }),
      );
    },
    async (baseUrl) => {
      const bridge = new AgentBridge({ baseUrl, token: TOKEN, workerId: "worker-1", timeoutMs: 2000 });
      const result = await bridge.claim(2);
      assert.equal(result.claim?.run_id, "run_01");
      assert.equal(result.retry_after_ms, 0);
    },
  );
  assert.equal(seenAuth, `Bearer ${TOKEN}`);
  assert.equal(seenBody?.type, "claim.request");
  assert.equal(seenBody?.protocol, PROTOCOL);
  assert.equal(seenBody?.worker_id, "worker-1");
  assert.equal(seenBody?.slots_free, 2);
});

test("every request type maps onto /internal-agent/<op>", () => {
  const paths = [
    framePath("claim.request"),
    framePath("renew.request"),
    framePath("cancel.request"),
    framePath("snapshot.request"),
    framePath("model-step.request"),
    framePath("tool-batch.request"),
    framePath("tool-advance.request"),
    framePath("compaction.request"),
    framePath("events.request"),
    framePath("terminal.request"),
  ];
  assert.deepEqual(paths, [
    "/internal-agent/claim",
    "/internal-agent/renew",
    "/internal-agent/cancel",
    "/internal-agent/snapshot",
    "/internal-agent/model-step",
    "/internal-agent/tool-batch",
    "/internal-agent/tool-advance",
    "/internal-agent/compaction",
    "/internal-agent/events",
    "/internal-agent/terminal",
  ]);
});

test("401/403 are stop errors and error frames keep their retry class", async () => {
  await withServer(
    (req, res) => {
      if (req.url === "/internal-agent/claim") {
        res.statusCode = 401;
        res.end("nope");
        return;
      }
      if (req.url === "/internal-agent/renew") {
        res.statusCode = 503;
        res.end(
          JSON.stringify({
            type: "error",
            protocol: PROTOCOL,
            code: "stream_interrupted",
            class: "retryable",
            message: "upstream stream closed",
            step_id: "step_01",
            retry_after_ms: 250,
          }),
        );
        return;
      }
      res.statusCode = 404;
      res.end();
    },
    async (baseUrl) => {
      const bridge = new AgentBridge({ baseUrl, token: TOKEN, workerId: "worker-1", timeoutMs: 2000 });
      await assert.rejects(
        () => bridge.claim(1),
        (err: unknown) => err instanceof BridgeError && err.code === "unauthenticated" && !err.retryable,
      );
      await assert.rejects(
        () => bridge.renew(lease),
        (err: unknown) =>
          err instanceof BridgeError && err.code === "stream_interrupted" && err.retryable && err.retryAfterMs === 250,
      );
    },
  );
});

test("an abort signal interrupts an in-flight request promptly", async () => {
  await withServer(
    (_req, _res) => {
      // never respond: the client must still reject on abort
    },
    async (baseUrl) => {
      const bridge = new AgentBridge({ baseUrl, token: TOKEN, workerId: "worker-1", timeoutMs: 10_000 });
      const controller = new AbortController();
      const pending = bridge.snapshot(lease, controller.signal);
      setTimeout(() => controller.abort(), 30);
      const start = Date.now();
      await assert.rejects(
        pending,
        (err: unknown) => err instanceof BridgeError && err.code === "canceled" && !err.retryable,
      );
      assert.ok(Date.now() - start < 2000, "abort must not wait for the server");
    },
  );
});

test("a timed out request is retryable and never leaks the token", async () => {
  await withServer(
    (_req, res) => {
      setTimeout(() => {
        if (!res.writableEnded) res.end();
      }, 500);
    },
    async (baseUrl) => {
      const bridge = new AgentBridge({ baseUrl, token: TOKEN, workerId: "worker-1", timeoutMs: 40 });
      await assert.rejects(
        () => bridge.renew(lease),
        (err: unknown) => {
          assert.ok(err instanceof BridgeError);
          assert.equal(err.code, "timeout");
          assert.equal(err.retryable, true);
          assert.ok(!err.message.includes(TOKEN), "token must not appear in error messages");
          return true;
        },
      );
    },
  );
});

test("malformed result frames are rejected as invalid_frame", async () => {
  await withServer(
    (_req, res) => {
      res.end(JSON.stringify({ type: "renew.result", protocol: PROTOCOL, lease_expires_at: "not-a-date", cancel_requested: false }));
    },
    async (baseUrl) => {
      const bridge = new AgentBridge({ baseUrl, token: TOKEN, workerId: "worker-1", timeoutMs: 2000 });
      await assert.rejects(
        () => bridge.renew(lease),
        (err: unknown) => err instanceof BridgeError && err.code === "invalid_frame" && !err.retryable,
      );
    },
  );
});
