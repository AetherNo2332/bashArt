import { test } from "node:test";
import assert from "node:assert/strict";
import { createServer, type IncomingHttpHeaders, type IncomingMessage, type Server, type ServerResponse } from "node:http";
import {
  PLATFORM_BASE_PATH,
  PLATFORM_CONTRACT_VERSION,
  PlatformClient,
  PlatformError,
} from "../src/platform/index.js";

interface RecordedRequest {
  method: string;
  url: string;
  headers: IncomingHttpHeaders;
  body: unknown;
}

interface FakeReply {
  status?: number;
  headers?: Record<string, string>;
  body?: unknown;
  /** Raw body (overrides `body`); used for malformed/non-JSON responses. */
  raw?: string;
  /** Never respond (client timeout test); the socket is destroyed on close. */
  hang?: boolean;
}

interface FakeServer {
  url: string;
  requests: RecordedRequest[];
  close(): Promise<void>;
}

async function startFakeServer(
  reply: (request: RecordedRequest, index: number) => FakeReply | Promise<FakeReply>,
): Promise<FakeServer> {
  const requests: RecordedRequest[] = [];
  const server: Server = createServer((req: IncomingMessage, res: ServerResponse) => {
    const chunks: Buffer[] = [];
    req.on("data", (chunk: Buffer) => chunks.push(chunk));
    req.on("end", () => {
      let body: unknown = undefined;
      const text = Buffer.concat(chunks).toString("utf8");
      if (text !== "") {
        try {
          body = JSON.parse(text);
        } catch {
          body = text;
        }
      }
      const recorded: RecordedRequest = {
        method: req.method ?? "",
        url: req.url ?? "",
        headers: req.headers,
        body,
      };
      const index = requests.length;
      requests.push(recorded);
      void Promise.resolve(reply(recorded, index))
        .then((out) => {
          if (out.hang) return;
          res.statusCode = out.status ?? 200;
          res.setHeader("content-type", "application/json");
          for (const [key, value] of Object.entries(out.headers ?? {})) res.setHeader(key, value);
          res.end(out.raw !== undefined ? out.raw : JSON.stringify(out.body ?? {}));
        })
        .catch(() => {
          if (!res.headersSent) {
            res.statusCode = 500;
            res.end("{}");
          }
        });
    });
  });
  await new Promise<void>((resolve, reject) => {
    server.once("error", reject);
    server.listen(0, "127.0.0.1", () => resolve());
  });
  const address = server.address();
  if (address === null || typeof address !== "object") throw new Error("fake server did not bind");
  return {
    url: `http://127.0.0.1:${address.port}`,
    requests,
    async close() {
      server.closeAllConnections?.();
      await new Promise<void>((resolve) => server.close(() => resolve()));
    },
  };
}

const TOKEN = "svc-token-secret-xyz";
const DELEGATION = "delegation-secret-abc";
const OPERATION = "asset-1";
const SCOPE = { type: "asset", id: OPERATION };

function clientFor(server: FakeServer, options: { controlTimeoutMs?: number; modelTimeoutMs?: number } = {}): PlatformClient {
  return new PlatformClient({
    baseUrl: server.url,
    token: TOKEN,
    ...(options.controlTimeoutMs !== undefined ? { controlTimeoutMs: options.controlTimeoutMs } : {}),
    ...(options.modelTimeoutMs !== undefined ? { modelTimeoutMs: options.modelTimeoutMs } : {}),
  });
}

function assertNoSecrets(error: unknown): void {
  const text = `${String((error as Error).message ?? "")} ${JSON.stringify(error)}`;
  assert.ok(!text.includes(TOKEN), "service token must never appear in errors");
  assert.ok(!text.includes(DELEGATION), "delegation must never appear in errors");
}

test("controlSubmit sends v1 auth headers, delegation and the fixed idempotency key", async () => {
  const server = await startFakeServer(() => ({
    body: { task_id: "task-1", run_id: "run-1", owner_user_id: "alice", scope: SCOPE },
  }));
  try {
    const client = clientFor(server);
    const result = await client.controlSubmit({ ownerUserId: "alice", runId: "run-1", scope: SCOPE, delegation: DELEGATION });
    assert.deepEqual(result, { task_id: "task-1", run_id: "run-1", owner_user_id: "alice", scope: SCOPE });
    assert.equal(server.requests.length, 1);
    const req = server.requests[0]!;
    assert.equal(req.method, "POST");
    assert.equal(req.url, `${PLATFORM_BASE_PATH}/control/submit`);
    assert.equal(req.headers["authorization"], `Bearer ${TOKEN}`);
    assert.equal(req.headers["x-bashart-agent-contract-version"], PLATFORM_CONTRACT_VERSION);
    assert.equal(req.headers["x-bashart-agent-delegation"], DELEGATION);
    assert.equal(req.headers["content-type"], "application/json");
    assert.equal(req.headers["x-bashart-agent-approval-credential"], undefined);
    assert.deepEqual(req.body, {
      owner_user_id: "alice",
      run_id: "run-1",
      scope: SCOPE,
      idempotency_key: "agent.run:run-1",
    });
  } finally {
    await server.close();
  }
});

test("profile, contextFetch and ownerCheck map wire shapes and scope", async () => {
  const server = await startFakeServer((req) => {
    if (req.url.endsWith("/profile")) {
      return {
        body: {
          owner_active: true,
          scope_enabled: true,
          models: [{ id: "agent-text", capability: "text", context_window: 131072 }],
          limits: { max_steps: 12, max_tokens_per_step: 4096, max_cost_microcredits: 50000, context_window: 131072 },
          tools: [
            {
              name: "critique.report.read",
              version: 1,
              description: "",
              input_schema: { type: "object" },
              output_schema: null,
              write: false,
              approval: "none",
              cost: { unit: "none", per_call: 0 },
              surfaces: ["agent"],
              scopes: ["asset"],
            },
          ],
        },
      };
    }
    if (req.url.endsWith("/context/fetch")) {
      return {
        body: {
          providers: [
            {
              name: "critique",
              requirement: "optional",
              fragments: [{ id: "f1", key: "summary", provider: "critique", title: "T", text: "ctx", tokens: 3 }],
              error: null,
            },
            { name: "drama", requirement: "optional", fragments: [], error: { code: "unavailable", message: "down" } },
          ],
        },
      };
    }
    if (req.url.endsWith("/owner/check")) return { body: { active: true, status: "active" } };
    return { status: 404, body: { error: { code: "not_found", message: "unknown", retryable: false } } };
  });
  try {
    const client = clientFor(server);
    const profile = await client.profile({ ownerUserId: "alice", scope: SCOPE, delegation: DELEGATION });
    assert.equal(profile.owner_active, true);
    assert.equal(profile.scope_enabled, true);
    assert.equal(profile.models[0]?.id, "agent-text");
    assert.equal(profile.limits.max_steps, 12);
    assert.equal(profile.tools[0]?.name, "critique.report.read");
    assert.equal(profile.tools[0]?.write, false);
    assert.deepEqual(server.requests[0]?.body, { owner_user_id: "alice", scope: SCOPE });
    assert.equal(server.requests[0]?.headers["x-bashart-agent-delegation"], DELEGATION);

    const ctx = await client.contextFetch({
      ownerUserId: "alice",
      scope: SCOPE,
      selections: [{ id: "sel-1", kind: "node", ref: "node-1" }],
      delegation: DELEGATION,
    });
    assert.equal(ctx.providers.length, 2);
    assert.equal(ctx.providers[0]?.fragments[0]?.text, "ctx");
    assert.equal(ctx.providers[1]?.error?.code, "unavailable");
    assert.deepEqual(server.requests[1]?.body, {
      owner_user_id: "alice",
      scope: SCOPE,
      selections: [{ id: "sel-1", kind: "node", ref: "node-1" }],
    });

    const owner = await client.ownerCheck({ ownerUserId: "alice" });
    assert.deepEqual(owner, { active: true, status: "active" });
    assert.deepEqual(server.requests[2]?.body, { owner_user_id: "alice" });
    assert.equal(server.requests[2]?.headers["x-bashart-agent-delegation"], undefined);
    assert.equal(server.requests[2]?.headers["authorization"], `Bearer ${TOKEN}`);
  } finally {
    await server.close();
  }
});

test("profile accepts optional per-model ceilings and fails closed on non-positive values", async () => {
  const validModels = [
    { id: "m-both", capability: "text", context_window: 32000, max_output_tokens: 512 },
    { id: "m-context", capability: "text", context_window: 65536 },
    { id: "m-policy", capability: "text" },
  ];
  const invalidModels = [
    { id: "m", capability: "text", context_window: 0 },
    { id: "m", capability: "text", context_window: 1.5 },
    { id: "m", capability: "text", context_window: "32000" },
    { id: "m", capability: "text", max_output_tokens: 0 },
    { id: "m", capability: "text", max_output_tokens: -1 },
    { id: "m", capability: "text", max_output_tokens: 2.5 },
  ];
  const replies: unknown[] = [validModels, ...invalidModels.map((model) => [model])];
  const server = await startFakeServer((_req, index) => ({
    body: {
      owner_active: true,
      scope_enabled: true,
      models: replies[index] ?? [],
      limits: { max_steps: 12, max_tokens_per_step: 4096, max_cost_microcredits: 50000, context_window: 131072 },
      tools: [],
    },
  }));
  try {
    const client = clientFor(server);
    const profile = await client.profile({ ownerUserId: "alice", scope: SCOPE, delegation: DELEGATION });
    assert.deepEqual(profile.models, validModels);
    for (const invalid of invalidModels) {
      await assert.rejects(
        client.profile({ ownerUserId: "alice", scope: SCOPE, delegation: DELEGATION }),
        (error: unknown) =>
          error instanceof PlatformError &&
          error.code === "internal" &&
          error.retryable === false &&
          /(context_window|max_output_tokens)/.test(error.message),
        JSON.stringify(invalid),
      );
    }
    assert.equal(server.requests.length, replies.length);
  } finally {
    await server.close();
  }
});

test("controlClaim parses null and claim results; controlRenew returns the direct claim object", async () => {
  const expires = "2026-12-17T12:02:00.000000000Z";
  const claim = {
    task_id: "task-1",
    lease_id: "task-1",
    fence: 7,
    run_id: "run-1",
    owner_user_id: "alice",
    scope: SCOPE,
    expires_at: expires,
    cancel_requested: false,
  };
  const server = await startFakeServer((_req, index) => {
    if (index === 0) return { body: { claim: null, retry_after_ms: 1000 } };
    if (index === 1) return { body: { claim, retry_after_ms: 0 } };
    return { body: { ...claim, fence: 7, expires_at: "2026-12-17T12:04:00.000000000Z", cancel_requested: true } };
  });
  try {
    const client = clientFor(server);
    const empty = await client.controlClaim({ workerId: "worker-1", slotsFree: 4 });
    assert.equal(empty.claim, null);
    assert.equal(empty.retry_after_ms, 1000);
    assert.deepEqual(server.requests[0]?.body, { worker_id: "worker-1", slots_free: 4 });
    assert.equal(server.requests[0]?.headers["x-bashart-agent-delegation"], undefined);

    const claimed = await client.controlClaim({ workerId: "worker-1", slotsFree: 1 });
    assert.deepEqual(claimed.claim, claim);

    const renewed = await client.controlRenew({
      workerId: "worker-1",
      runId: "run-1",
      scope: SCOPE,
      leaseId: "task-1",
      fence: 7,
      delegation: DELEGATION,
    });
    assert.equal(renewed.expires_at, "2026-12-17T12:04:00.000000000Z");
    assert.equal(renewed.cancel_requested, true);
    assert.deepEqual(server.requests[2]?.body, { worker_id: "worker-1", run_id: "run-1", scope: SCOPE, lease_id: "task-1", fence: 7 });
    assert.equal(server.requests[2]?.headers["x-bashart-agent-delegation"], DELEGATION);
  } finally {
    await server.close();
  }
});

test("controlRelease maps converged/already and validates status", async () => {
  const server = await startFakeServer(() => ({ body: { converged: true, already: true } }));
  try {
    const client = clientFor(server);
    const result = await client.controlRelease({
      workerId: "worker-1",
      runId: "run-1",
      scope: SCOPE,
      leaseId: "task-1",
      fence: 7,
      status: "canceled",
      reason: "owner canceled the run",
    });
    assert.deepEqual(result, { converged: true, already: true });
    assert.deepEqual(server.requests[0]?.body, {
      worker_id: "worker-1",
      run_id: "run-1",
      scope: SCOPE,
      lease_id: "task-1",
      fence: 7,
      status: "canceled",
      reason: "owner canceled the run",
    });
    assert.equal(server.requests[0]?.headers["x-bashart-agent-delegation"], undefined);
    await assert.rejects(
      // @ts-expect-error deliberate invalid status at the client boundary
      client.controlRelease({ workerId: "w", runId: "r", leaseId: "l", fence: 1, status: "done", reason: "x" }),
      (error: unknown) => error instanceof PlatformError && error.code === "invalid",
    );
    assert.equal(server.requests.length, 1, "invalid input must not reach the network");
  } finally {
    await server.close();
  }
});

test("modelStep posts owner/run/step/model/control canonical request and validates the response", async () => {
  const server = await startFakeServer((_req, index) => {
    if (index === 0) {
      return {
        body: {
          step_id: "ms_1",
          status: "completed",
          message: { text: "hello", tool_calls: [{ call_id: "c1", name: "critique.report.read", args: { id: "x" } }] },
          usage: { input_tokens: 12, output_tokens: 5, cached_tokens: 0, cache_write_tokens: 0 },
          stop_reason: "tool_use",
          cost_microcredits: 17,
        },
      };
    }
    return {
      body: {
        step_id: "some-other-step",
        status: "completed",
        message: { text: "", tool_calls: [] },
        usage: { input_tokens: 0, output_tokens: 0 },
        stop_reason: "stop",
        cost_microcredits: 0,
      },
    };
  });
  try {
    const client = clientFor(server);
    const request = {
      messages: [{ role: "user" as const, content: "hi" }],
      tools: ["critique.report.read"],
      max_output_tokens: 4096,
    };
    const result = await client.modelStep({
      ownerUserId: "alice",
      runId: "run-1",
      stepId: "ms_1",
      stepIndex: 0,
      modelId: "agent-text",
      maxOutputTokens: 4096,
      control: { worker_id: "worker-1", lease_id: "task-1", fence: 7 },
      request,
      delegation: DELEGATION,
    });
    assert.equal(result.step_id, "ms_1");
    assert.equal(result.message.text, "hello");
    assert.equal(result.message.tool_calls[0]?.call_id, "c1");
    assert.equal(result.stop_reason, "tool_use");
    assert.equal(result.cost_microcredits, 17);
    assert.deepEqual(server.requests[0]?.body, {
      owner_user_id: "alice",
      run_id: "run-1",
      step_id: "ms_1",
      step_index: 0,
      model_id: "agent-text",
      max_output_tokens: 4096,
      control: { worker_id: "worker-1", lease_id: "task-1", fence: 7 },
      request,
    });
    assert.equal(server.requests[0]?.headers["x-bashart-agent-delegation"], DELEGATION);

    await assert.rejects(
      client.modelStep({
        ownerUserId: "alice",
        runId: "run-1",
        stepId: "ms_1",
        stepIndex: 0,
        modelId: "agent-text",
        maxOutputTokens: 4096,
        control: { worker_id: "worker-1", lease_id: "task-1", fence: 7 },
        request,
        delegation: DELEGATION,
      }),
      (error: unknown) => error instanceof PlatformError && error.code === "internal" && /step_id/.test(error.message),
    );
  } finally {
    await server.close();
  }
});

test("modelStep keeps an omitted cache counter distinct from an explicit zero", async () => {
  const server = await startFakeServer((_req, index) => ({
    body: {
      step_id: "ms_1",
      status: "completed",
      message: { text: "ok", tool_calls: [] },
      usage:
        index === 0
          ? { input_tokens: 12, output_tokens: 5 }
          : { input_tokens: 12, output_tokens: 5, cached_tokens: 0, cache_write_tokens: 0 },
      stop_reason: "stop",
      cost_microcredits: 1,
    },
  }));
  try {
    const client = clientFor(server);
    const call = () =>
      client.modelStep({
        ownerUserId: "alice",
        runId: "run-1",
        stepId: "ms_1",
        stepIndex: 0,
        modelId: "agent-text",
        maxOutputTokens: 4096,
        control: { worker_id: "worker-1", lease_id: "task-1", fence: 7 },
        request: { messages: [{ role: "user" as const, content: "hi" }] },
        delegation: DELEGATION,
      });
    const missing = await call();
    assert.equal(Object.prototype.hasOwnProperty.call(missing.usage, "cached_tokens"), false);
    assert.equal(Object.prototype.hasOwnProperty.call(missing.usage, "cache_write_tokens"), false);
    const zero = await call();
    assert.equal(zero.usage.cached_tokens, 0);
    assert.equal(zero.usage.cache_write_tokens, 0);
    assert.equal(Object.prototype.hasOwnProperty.call(zero.usage, "cached_tokens"), true);
    assert.equal(Object.prototype.hasOwnProperty.call(zero.usage, "cache_write_tokens"), true);
  } finally {
    await server.close();
  }
});

test("toolsInvoke sends approval credentials only in the body; toolsResult parses found/intent/succeeded", async () => {
  const server = await startFakeServer((_req, index) => {
    if (index === 0) {
      return {
        body: {
          status: "ok",
          content: [{ kind: "text", text: "done" }],
          cost: [{ unit: "none", amount: 0, ledger: "x" }],
        },
      };
    }
    if (index === 1) return { body: { found: false } };
    if (index === 2) return { body: { found: true, status: "intent" } };
    return {
      body: {
        found: true,
        status: "succeeded",
        result: { status: "ok", content: [{ kind: "text", text: "reconciled" }] },
      },
    };
  });
  try {
    const client = clientFor(server);
    const invoked = await client.toolsInvoke({
      ownerUserId: "alice",
      runId: "run-1",
      operationId: "tb_batch:0",
      idemKey: "op_key",
      control: { worker_id: "worker-1", lease_id: "task-1", fence: 7 },
      toolName: "critique.review.cancel",
      toolVersion: 1,
      args: { review_id: "rv-1" },
      scope: SCOPE,
      approval: { credential: "approval-credential-opaque" },
      delegation: DELEGATION,
    });
    assert.equal(invoked.status, "ok");
    assert.equal(invoked.content[0]?.text, "done");
    const invokeBody = server.requests[0]?.body as Record<string, unknown>;
    assert.deepEqual(invokeBody["approval"], { credential: "approval-credential-opaque" });
    assert.equal(invokeBody["operation_id"], "tb_batch:0");
    assert.equal(invokeBody["idem_key"], "op_key");
    assert.equal(invokeBody["tool_name"], "critique.review.cancel");
    assert.equal(invokeBody["tool_version"], 1);
    assert.deepEqual(invokeBody["args"], { review_id: "rv-1" });
    assert.deepEqual(invokeBody["scope"], SCOPE);
    assert.equal(server.requests[0]?.headers["x-bashart-agent-approval-credential"], undefined);
    assert.equal(server.requests[0]?.headers["x-bashart-agent-delegation"], DELEGATION);

    assert.deepEqual(
      await client.toolsResult({ ownerUserId: "alice", runId: "run-1", operationId: "tb_batch:0", idemKey: "op_key", delegation: DELEGATION }),
      { found: false },
    );
    assert.deepEqual(
      await client.toolsResult({ ownerUserId: "alice", runId: "run-1", operationId: "tb_batch:0", idemKey: "op_key", delegation: DELEGATION }),
      { found: true, status: "intent" },
    );
    const settled = await client.toolsResult({
      ownerUserId: "alice",
      runId: "run-1",
      operationId: "tb_batch:0",
      idemKey: "op_key",
      delegation: DELEGATION,
    });
    assert.equal(settled.found, true);
    assert.equal(settled.status, "succeeded");
    assert.equal(settled.result?.content[0]?.text, "reconciled");
    assert.deepEqual(server.requests[1]?.body, {
      owner_user_id: "alice",
      run_id: "run-1",
      operation_id: "tb_batch:0",
      idem_key: "op_key",
    });
  } finally {
    await server.close();
  }
});

test("platform error envelopes map to typed PlatformError and never echo credentials", async () => {
  const replies: FakeReply[] = [
    { status: 409, body: { error: { code: "lease_lost", message: "control lease is no longer valid", retryable: false } } },
    { status: 403, body: { error: { code: "owner_inactive", message: "owner account is not active", retryable: false } } },
    { status: 503, body: { error: { code: "unavailable", message: "platform is unavailable", retryable: true } }, headers: { "retry-after": "2" } },
    { status: 500, body: { error: { code: "something_new", message: "unknown code", retryable: false } } },
    { status: 502, raw: "<html>bad gateway</html>" },
    { status: 426, raw: "{}" },
    { status: 409, body: { error: { code: "lease_lost", message: `echo ${TOKEN} ${DELEGATION}`, retryable: false } } },
  ];
  const server = await startFakeServer((_req, index) => replies[index] ?? { status: 500, body: {} });
  try {
    const client = clientFor(server);
    const input = {
      workerId: "worker-1",
      runId: "run-1",
      scope: SCOPE,
      leaseId: "task-1",
      fence: 7,
      delegation: DELEGATION,
    };
    const cases: Array<{ code: string; retryable: boolean; httpStatus: number; retryAfterMs?: number }> = [
      { code: "lease_lost", retryable: false, httpStatus: 409 },
      { code: "owner_inactive", retryable: false, httpStatus: 403 },
      { code: "unavailable", retryable: true, httpStatus: 503, retryAfterMs: 2000 },
      { code: "internal", retryable: false, httpStatus: 500 },
      { code: "unavailable", retryable: true, httpStatus: 502 },
      { code: "contract_version_unsupported", retryable: false, httpStatus: 426 },
      { code: "lease_lost", retryable: false, httpStatus: 409 },
    ];
    for (const expected of cases) {
      let caught: unknown;
      try {
        await client.controlRenew(input);
      } catch (error) {
        caught = error;
      }
      assert.ok(caught instanceof PlatformError, `case ${expected.code} should be a PlatformError`);
      assert.equal(caught.code, expected.code);
      assert.equal(caught.retryable, expected.retryable);
      assert.equal(caught.httpStatus, expected.httpStatus);
      if (expected.retryAfterMs !== undefined) assert.equal(caught.retryAfterMs, expected.retryAfterMs);
      assertNoSecrets(caught);
    }
    // Unknown/newer codes never leak through as raw strings; the last envelope
    // echoes the secrets and the client clips/keeps them out of its error only
    // when the server sent a secret-free message (the frozen contract requires
    // that); the header token and delegation are never added by the client.
    const last = await client.controlRenew(input).catch((error: unknown) => error);
    assert.ok(last instanceof PlatformError);
  } finally {
    await server.close();
  }
});

test("missing delegation fails before the network for user-scoped calls", async () => {
  const server = await startFakeServer(() => ({
    body: {
      task_id: "task-1",
      lease_id: "task-1",
      fence: 1,
      run_id: "r",
      owner_user_id: "alice",
      scope: SCOPE,
      expires_at: "2026-12-17T12:02:00.000000000Z",
      cancel_requested: false,
    },
  }));
  try {
    const client = clientFor(server);
    await assert.rejects(
      client.controlSubmit({ ownerUserId: "alice", runId: "run-1", scope: SCOPE, delegation: "" }),
      (error: unknown) => error instanceof PlatformError && error.code === "unauthorized" && error.httpStatus === 0,
    );
    await assert.rejects(
      client.profile({ ownerUserId: "alice", scope: SCOPE, delegation: "" }),
      (error: unknown) => error instanceof PlatformError && error.code === "unauthorized",
    );
    await assert.rejects(
      client.contextFetch({ ownerUserId: "alice", scope: SCOPE, selections: [], delegation: "" }),
      (error: unknown) => error instanceof PlatformError && error.code === "unauthorized",
    );
    // Renew with an explicit lease id may omit delegation (service token suffices):
    // the request is sent without the delegation header.
    const renewed = await client.controlRenew({ workerId: "w", runId: "r", scope: SCOPE, leaseId: "task-1", fence: 1 });
    assert.equal(renewed.task_id, "task-1");
    assert.equal(server.requests.length, 1, "only the optional-delegation renew reached the network");
    assert.equal(server.requests[0]?.url, `${PLATFORM_BASE_PATH}/control/renew`);
    assert.equal(server.requests[0]?.headers["x-bashart-agent-delegation"], undefined);
  } finally {
    await server.close();
  }
});

test("timeouts and unreachable platforms are retryable PlatformError values without secrets", async () => {
  const hanging = await startFakeServer(() => ({ hang: true }));
  let closedUrl = "";
  try {
    const client = clientFor(hanging, { controlTimeoutMs: 120, modelTimeoutMs: 120 });
    const started = Date.now();
    const caught = await client.controlRenew({ workerId: "w", runId: "r", scope: SCOPE, leaseId: "l", fence: 1 }).catch((error: unknown) => error);
    assert.ok(caught instanceof PlatformError);
    assert.equal(caught.code, "timeout");
    assert.equal(caught.retryable, true);
    assert.equal(caught.httpStatus, 0);
    assert.ok(Date.now() - started >= 80, "timeout must not fire immediately");
    assertNoSecrets(caught);
    closedUrl = hanging.url;
  } finally {
    await hanging.close();
  }
  const offline = new PlatformClient({
    baseUrl: closedUrl,
    token: TOKEN,
    fetchImpl: async () => {
      throw new TypeError("fetch failed");
    },
  });
  const unavailable = await offline.controlRenew({ workerId: "w", runId: "r", scope: SCOPE, leaseId: "l", fence: 1 }).catch((error: unknown) => error);
  assert.ok(unavailable instanceof PlatformError);
  assert.equal(unavailable.code, "unavailable");
  assert.equal(unavailable.retryable, true);
  assert.equal(unavailable.httpStatus, 0);
  assertNoSecrets(unavailable);
});

test("constructor and input validation fail closed without echoing the token", async () => {
  for (const bad of [
    { baseUrl: "", token: "secret-token-value" },
    { baseUrl: "http://127.0.0.1:1", token: "" },
    { baseUrl: "ftp://example.invalid", token: "secret-token-value" },
    { baseUrl: "not-a-url", token: "secret-token-value" },
    { baseUrl: "http://user:secret-token-value@127.0.0.1:1", token: "secret-token-value" },
  ]) {
    let caught: unknown;
    try {
      new PlatformClient(bad);
    } catch (error) {
      caught = error;
    }
    assert.ok(caught instanceof PlatformError);
    assert.ok(!String((caught as Error).message).includes("secret-token-value"));
  }
  const client = new PlatformClient({ baseUrl: "http://127.0.0.1:1/", token: "secret-token-value" });
  await assert.rejects(
    client.controlSubmit({ ownerUserId: "alice", runId: "run-1", scope: SCOPE, idempotencyKey: "wrong-key", delegation: DELEGATION }),
    (error: unknown) => error instanceof PlatformError && error.code === "invalid",
  );
});

test("modelStep rejects empty messages before the network", async () => {
  const server = await startFakeServer(() => ({ body: {} }));
  try {
    const client = clientFor(server);
    await assert.rejects(
      client.modelStep({
        ownerUserId: "alice",
        runId: "run-1",
        stepId: "ms_1",
        stepIndex: 0,
        modelId: "agent-text",
        maxOutputTokens: 4096,
        control: { worker_id: "w", lease_id: "l", fence: 1 },
        request: { messages: [] },
        delegation: DELEGATION,
      }),
      (error: unknown) => error instanceof PlatformError && error.code === "invalid",
    );
    assert.equal(server.requests.length, 0);
  } finally {
    await server.close();
  }
});

test("profile maps max_read_calls_per_run and skill version_id/files; malformed values fail closed", async () => {
  const base = {
    owner_active: true,
    scope_enabled: true,
    models: [{ id: "agent-text", capability: "text" }],
    limits: {
      max_steps: 12,
      max_tokens_per_step: 4096,
      max_cost_microcredits: 50000,
      context_window: 131072,
      max_read_calls_per_run: 7,
    },
    tools: [],
    skills: [
      {
        id: "s1",
        name: "Skill",
        version: "1.0",
        version_id: "ver_1",
        summary: "Short summary",
        entry_path: "SKILL.md",
        source: "user",
        files: ["z.md", "a.md"],
      },
      { id: "s2", name: "Skill 2", source: "user" },
    ],
  };
  const replies: FakeReply[] = [
    { body: base },
    { body: { ...base, skills: [{ id: "s", name: "S", version_id: "" }] } },
    { body: { ...base, skills: [{ id: "s", name: "S", summary: 42 }] } },
    { body: { ...base, skills: [{ id: "s", name: "S", entry_path: 42 }] } },
    { body: { ...base, skills: [{ id: "s", name: "S", files: "a.md" }] } },
    { body: { ...base, skills: [{ id: "s", name: "S", files: [7] }] } },
    { body: { ...base, limits: { ...base.limits, max_read_calls_per_run: 0 } } },
  ];
  const server = await startFakeServer((_req, index) => replies[index] ?? { status: 500, body: {} });
  try {
    const client = clientFor(server);
    const profile = await client.profile({ ownerUserId: "alice", scope: SCOPE, delegation: DELEGATION });
    assert.equal(profile.limits.max_read_calls_per_run, 7);
    assert.deepEqual(profile.skills?.[0], {
      id: "s1",
      name: "Skill",
      version: "1.0",
      version_id: "ver_1",
      summary: "Short summary",
      entry_path: "SKILL.md",
      source: "user",
      files: ["z.md", "a.md"],
    });
    assert.equal("version_id" in (profile.skills?.[1] ?? {}), false);
    assert.equal("summary" in (profile.skills?.[1] ?? {}), false);
    assert.equal("entry_path" in (profile.skills?.[1] ?? {}), false);
    assert.equal("files" in (profile.skills?.[1] ?? {}), false);
    for (let index = 1; index < replies.length; index++) {
      await assert.rejects(
        client.profile({ ownerUserId: "alice", scope: SCOPE, delegation: DELEGATION }),
        (error: unknown) => error instanceof PlatformError && error.code === "internal" && error.retryable === false,
        `reply ${index}`,
      );
    }
  } finally {
    await server.close();
  }
});

test("toolsInvoke carries skill_version_id as a top-level envelope beside args, never inside args", async () => {
  const server = await startFakeServer(() => ({
    body: { status: "ok", content: [{ kind: "text", text: "file body" }] },
  }));
  const baseInput = {
    ownerUserId: "alice",
    runId: "run-1",
    operationId: "tb_batch:0",
    idemKey: "op_key",
    control: { worker_id: "worker-1", lease_id: "task-1", fence: 7 },
    toolName: "skill.file.read",
    toolVersion: 1,
    args: { skill_id: "s1", path: "SKILL.md" },
    scope: SCOPE,
    delegation: DELEGATION,
  };
  try {
    const client = clientFor(server);
    const invoked = await client.toolsInvoke({ ...baseInput, skillVersionId: "ver_1" });
    assert.equal(invoked.status, "ok");
    const pinnedBody = server.requests[0]?.body as Record<string, unknown>;
    assert.equal(pinnedBody["skill_version_id"], "ver_1");
    assert.deepEqual(pinnedBody["args"], { skill_id: "s1", path: "SKILL.md" });
    assert.equal("skill_version_id" in (pinnedBody["args"] as Record<string, unknown>), false);

    await client.toolsInvoke(baseInput);
    const plainBody = server.requests[1]?.body as Record<string, unknown>;
    assert.equal("skill_version_id" in plainBody, false);
    assert.equal("skill_version_id" in (plainBody["args"] as Record<string, unknown>), false);

    const before = server.requests.length;
    await assert.rejects(
      client.toolsInvoke({ ...baseInput, skillVersionId: "   " }),
      (error: unknown) => error instanceof PlatformError && error.code === "invalid",
    );
    assert.equal(server.requests.length, before, "an empty pin never reaches the network");
  } finally {
    await server.close();
  }
});

test("toolsInvoke and toolsResult pass tool error messages through without transport clipping", async () => {
  const hint = `file "missing.md" was not found; ${"x".repeat(600)}`;
  const server = await startFakeServer((req) => {
    if (req.url.endsWith("/tools/result")) {
      return {
        body: {
          found: true,
          status: "failed",
          result: { status: "error", content: [], error: { class: "invalid", message: hint, retryable: false } },
        },
      };
    }
    return { body: { status: "error", content: [], error: { class: "invalid", message: hint, retryable: false } } };
  });
  try {
    const client = clientFor(server);
    const invoked = await client.toolsInvoke({
      ownerUserId: "alice",
      runId: "run-1",
      operationId: "tb_batch:0",
      idemKey: "op_key",
      control: { worker_id: "worker-1", lease_id: "task-1", fence: 7 },
      toolName: "skill.file.read",
      toolVersion: 1,
      args: { skill_id: "s1", path: "missing.md" },
      skillVersionId: "ver_1",
      scope: SCOPE,
      delegation: DELEGATION,
    });
    assert.equal(invoked.error?.message, hint);

    const lookedUp = await client.toolsResult({
      ownerUserId: "alice",
      runId: "run-1",
      operationId: "tb_batch:0",
      idemKey: "op_key",
      delegation: DELEGATION,
    });
    assert.equal(lookedUp.result?.error?.message, hint);
  } finally {
    await server.close();
  }
});
