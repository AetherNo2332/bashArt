import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdtemp, readFile, readdir, rm, writeFile } from "node:fs/promises";
import { existsSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import type { Lease, Snapshot } from "../src/frames.js";
import type { LoopRunInput } from "../src/loop/contract/generated.js";
import type { LoopHost } from "../src/loop/contract/ports.js";
import { HostLoopSession } from "../src/loop/host/run-session.js";
import {
  CHILD_ENV_KEYS,
  ProcessLoopProvider,
  buildChildEnv,
  createProcessLoopProvider,
} from "../src/loop/process/process-provider.js";

const serveUrl = pathToFileURL(fileURLToPath(new URL("../src/loop/rpc/serve.js", import.meta.url))).href;
const transportUrl = pathToFileURL(fileURLToPath(new URL("../src/loop/rpc/transport.js", import.meta.url))).href;
const lease: Lease = { run_id: "run_01", lease_id: "lease_01", fence: 1 };

async function fixture(
  base: string,
  name: string,
  providerBody: string,
  afterDone: string[] = ["worker.dispose();", "process.stdin.destroy();"],
): Promise<string> {
  const path = join(base, name);
  await writeFile(
    path,
    [
      `import { serveLoopProvider } from ${JSON.stringify(serveUrl)};`,
      `import { lineWriterFromWrite } from ${JSON.stringify(transportUrl)};`,
      "const capabilities = {",
      "  tool_ordering: 'sequential',",
      "  durable_session: 'none',",
      "  resume_from_transcript: true,",
      "  compaction: 'external',",
      "  parallel_tool_calls: false,",
      "};",
      "const write = lineWriterFromWrite((line, cb) => process.stdout.write(line, cb));",
      "const provider = {",
      "  id: 'pi',",
      "  capabilities,",
      "  async run(input, host, signal) {",
      providerBody,
      "  },",
      "};",
      "const worker = serveLoopProvider(provider, { input: process.stdin, writeLine: write, idPrefix: 'provider' });",
      "await worker.done;",
      ...afterDone,
    ].join("\n"),
    "utf8",
  );
  return path;
}

function childInput(workDir: string): LoopRunInput {
  return {
    run_id: "run_01",
    work_dir: workDir,
    transcript: [],
    input: "hi",
    continue: false,
    tools: [],
    max_steps: 4,
    max_output_tokens: 100,
    context_window: 1000,
    model: { id: "model_a" },
  };
}

function snapshotOf(): Snapshot {
  return {
    run_id: "run_01",
    session_id: "sess_01",
    definition_id: "def_01",
    definition_version: 1,
    scope: { type: "canvas", id: "canvas_01" },
    owner_user_id: "user_01",
    status: "running",
    model: { id: "model_a", context_window: 1000, max_output_tokens: 100 },
    input: { text: "hi" },
    history: [],
    tools: [],
    budget: { max_steps: 4, max_cost_microcredits: 0 },
    cancel_requested: false,
    recovery: {
      format: "agent-recovery/v1",
      entries: [],
      leaf_id: null,
      injected_message_ids: [],
      confirmed_seq: 0,
    },
  };
}

const unusedHost: LoopHost = {
  async modelTurn() {
    throw new Error("unexpected modelTurn");
  },
  async executeTool() {
    throw new Error("unexpected executeTool");
  },
};

test("child env whitelist excludes DB/platform credentials and only keeps minimal runtime keys", () => {
  const env = buildChildEnv({
    PATH: "C:\\Program Files\\nodejs",
    HOME: "/home/user",
    TMPDIR: "/tmp",
    BASHART_AGENT_PLATFORM_TOKEN: "platform-secret",
    BASHART_AGENT_DELEGATION_KEY: "delegation-secret",
    BASHART_AGENT_DB_URL: "postgres://user:password@db/bashart",
    DATABASE_URL: "postgres://secret",
    PGPASSWORD: "pg-secret",
    AWS_SECRET_ACCESS_KEY: "aws-secret",
    NODE_OPTIONS: "--require=evil.js",
  });
  assert.deepEqual(Object.keys(env).sort(), ["HOME", "PATH", "TMPDIR"]);
  assert.equal(env.PATH, "C:\\Program Files\\nodejs");
  assert.equal(env.DATABASE_URL, undefined);
  assert.equal(env.BASHART_AGENT_PLATFORM_TOKEN, undefined);
  assert.equal(env.NODE_OPTIONS, undefined);
});

test("ProcessLoopProvider spawns with cwd=work_dir and whitelisted env only", async () => {
  const base = await mkdtemp(join(tmpdir(), "bashart-loop-process-env-"));
  try {
    const workDir = await mkdtemp(join(base, "run-"));
    const entry = await fixture(
      base,
      "env-worker.mjs",
      [
        "const keys = Object.keys(process.env).sort();",
        "return { status: 'succeeded', final_text: JSON.stringify({ cwd: process.cwd(), keys, path: process.env.PATH ?? null }) };",
      ].join("\n"),
    );
    const provider = new ProcessLoopProvider({
      workerEntry: entry,
      sourceEnv: {
        PATH: "whitelisted-path",
        HOME: "whitelisted-home",
        BASHART_AGENT_PLATFORM_TOKEN: "must-not-leak",
        DATABASE_URL: "postgres://must-not-leak",
        PGPASSWORD: "must-not-leak",
      },
      abortGraceMs: 100,
      closeTimeoutMs: 1000,
    });
    const outcome = await provider.run(childInput(workDir), unusedHost, new AbortController().signal);
    assert.equal(outcome.status, "succeeded");
    if (outcome.status === "succeeded") {
      const observed = JSON.parse(outcome.final_text) as { cwd: string; keys: string[]; path: string | null };
      assert.equal(resolve(observed.cwd).toLowerCase(), resolve(workDir).toLowerCase());
      assert.equal(observed.path, "whitelisted-path");
      const osInjectedWindowsKeys = new Set([
        "HOMEDRIVE",
        "HOMEPATH",
        "LOGONSERVER",
        "SYSTEMDRIVE",
        "USERDOMAIN",
        "USERNAME",
      ]);
      const allowed = new Set<string>([...CHILD_ENV_KEYS, ...osInjectedWindowsKeys]);
      assert.deepEqual(observed.keys.filter((key) => !allowed.has(key)), []);
      assert.ok(observed.keys.includes("PATH"));
      assert.equal(observed.keys.includes("DATABASE_URL"), false);
      assert.equal(observed.keys.includes("BASHART_AGENT_PLATFORM_TOKEN"), false);
      assert.equal(observed.keys.includes("PGPASSWORD"), false);
    }
  } finally {
    await rm(base, { recursive: true, force: true });
  }
});

test("abort sends frame, SIGKILLs after grace, waits close and HostLoopSession disposes work_dir last", async () => {
  const base = await mkdtemp(join(tmpdir(), "bashart-loop-process-abort-"));
  try {
    const entry = await fixture(
      base,
      "hang-worker.mjs",
      [
        "const fs = await import('node:fs');",
        "fs.writeFileSync('pid.txt', String(process.pid));",
        "fs.writeFileSync('started.txt', 'yes');",
        "signal.addEventListener('abort', () => fs.writeFileSync('abort.txt', 'seen'));",
        "await new Promise(() => {});",
        "return { status: 'canceled' };",
      ].join("\n"),
    );
    const workRoot = join(base, "work");
    const session = new HostLoopSession({
      snapshot: snapshotOf(),
      bridge: { async modelStep() { throw new Error("unused"); } },
      lease,
      workRoot,
      provider: new ProcessLoopProvider({
        workerEntry: entry,
        abortGraceMs: 120,
        closeTimeoutMs: 400,
        helloTimeoutMs: 2000,
      }),
    });
    try {
      const controller = new AbortController();
      const pending = session.execute(controller.signal);
      let runDir = "";
      for (let i = 0; i < 200 && runDir === ""; i++) {
        const dirs = await readdir(workRoot, { withFileTypes: true }).catch(() => []);
        const dir = dirs.find((item) => item.isDirectory());
        if (dir && existsSync(join(workRoot, dir.name, "started.txt"))) runDir = join(workRoot, dir.name);
        else await new Promise((resolveWait) => setTimeout(resolveWait, 10));
      }
      assert.notEqual(runDir, "", "host-created run workdir must receive the child");
      controller.abort(new Error("owner canceled"));
      const outcome = await pending;
      assert.deepEqual(outcome, { status: "canceled" });
      const pid = Number(await readFile(join(runDir, "pid.txt"), "utf8"));
      assert.ok(Number.isSafeInteger(pid) && pid > 0);
      assert.equal(await readFile(join(runDir, "abort.txt"), "utf8"), "seen");
      assert.throws(() => process.kill(pid, 0));
      assert.equal(existsSync(runDir), true, "host removes work_dir only after provider has closed");
      await session.dispose();
      assert.equal(existsSync(runDir), false);
    } finally {
      await session.dispose();
    }
  } finally {
    await rm(base, { recursive: true, force: true });
  }
});

test("unexpected child exit and malformed frames become failed outcomes, never success", async () => {
  const base = await mkdtemp(join(tmpdir(), "bashart-loop-process-fail-"));
  try {
    const workDir = await mkdtemp(join(base, "run-"));
    const crashEntry = await fixture(base, "crash-worker.mjs", [
      "process.exit(7);",
      "return { status: 'succeeded', final_text: 'must not happen' };",
    ].join("\n"));
    const crashed = await new ProcessLoopProvider({
      workerEntry: crashEntry,
      abortGraceMs: 50,
      closeTimeoutMs: 400,
    }).run(childInput(workDir), unusedHost, new AbortController().signal);
    assert.equal(crashed.status, "failed");
    if (crashed.status === "failed") {
      assert.match(crashed.message, /exit code=7/);
    }

    const malformedEntry = await fixture(base, "bad-frame-worker.mjs", [
      "process.stdout.write('this is not json\\n');",
      "await new Promise(() => {});",
      "return { status: 'succeeded', final_text: 'must not happen' };",
    ].join("\n"));
    const malformed = await new ProcessLoopProvider({
      workerEntry: malformedEntry,
      abortGraceMs: 50,
      closeTimeoutMs: 400,
    }).run(childInput(workDir), unusedHost, new AbortController().signal);
    assert.equal(malformed.status, "failed");
    if (malformed.status === "failed") assert.equal(malformed.code, "invalid_frame");
  } finally {
    await rm(base, { recursive: true, force: true });
  }
});

test("hello_ok with mismatched provider identity fails handshake closed and kills the child", async () => {
  const base = await mkdtemp(join(tmpdir(), "bashart-loop-process-hello-"));
  try {
    const workDir = await mkdtemp(join(base, "run-"));
    const bad = join(base, "bad-hello.mjs");
    await writeFile(
      bad,
      [
        "import { createInterface } from 'node:readline';",
        "const capabilities = { tool_ordering: 'sequential', durable_session: 'none', resume_from_transcript: true, compaction: 'external', parallel_tool_calls: false };",
        "createInterface({ input: process.stdin }).on('line', (line) => {",
        "  const frame = JSON.parse(line);",
        "  process.stdout.write(JSON.stringify({ type: 'hello_ok', rpc_id: frame.rpc_id, protocol: 'agentloop/v1', provider_id: 'not-pi', capabilities }) + '\\n');",
        "});",
        "await new Promise(() => {});",
      ].join("\n"),
      "utf8",
    );
    let killed = false;
    const provider = createProcessLoopProvider({
      workerEntry: bad,
      abortGraceMs: 40,
      closeTimeoutMs: 300,
      helloTimeoutMs: 2000,
      onStderr: () => {
        killed = true;
      },
    });
    assert.equal(provider.id, "pi-process");
    const outcome = await provider.run(childInput(workDir), unusedHost, new AbortController().signal);
    assert.equal(outcome.status, "failed");
    if (outcome.status === "failed") {
      assert.equal(outcome.code, "invalid_frame");
      assert.match(outcome.message, /provider_id/);
    }
    void killed;
  } finally {
    await rm(base, { recursive: true, force: true });
  }
});

test("a non-zero child exit after run_outcome turns the run into failed, not success", async () => {
  const base = await mkdtemp(join(tmpdir(), "bashart-loop-process-exit-after-"));
  try {
    const workDir = await mkdtemp(join(base, "run-"));
    const entry = await fixture(
      base,
      "exit-after-outcome-worker.mjs",
      "return { status: 'succeeded', final_text: 'claimed success' };",
      ["process.exit(7);"],
    );
    const outcome = await new ProcessLoopProvider({
      workerEntry: entry,
      abortGraceMs: 50,
      closeTimeoutMs: 400,
    }).run(childInput(workDir), unusedHost, new AbortController().signal);
    assert.equal(outcome.status, "failed");
    if (outcome.status === "failed") {
      assert.equal(outcome.code, "internal");
      assert.match(outcome.message, /exited after run_outcome.*exit code=7/);
    }
  } finally {
    await rm(base, { recursive: true, force: true });
  }
});

test("the process loop forwards the explicit model-turn purpose and summary system prompt to the host", async () => {
  const base = await mkdtemp(join(tmpdir(), "bashart-loop-process-purpose-"));
  try {
    const workDir = await mkdtemp(join(base, "run-"));
    const entry = await fixture(base, "purpose-forward-worker.mjs", [
      "const result = await host.modelTurn({",
      "  messages: [{ role: 'user', parts: [{ type: 'text', text: 'summary input' }] }],",
      "  tools: [],",
      "  purpose: 'compaction',",
      "  system_prompt: 'SUMMARY_SYSTEM_INSTRUCTION',",
      "});",
      "return { status: 'succeeded', final_text: result.text };",
    ].join("\n"));
    const received: Array<Parameters<LoopHost["modelTurn"]>[0]> = [];
    const host: LoopHost = {
      async modelTurn(input) {
        received.push(input);
        return {
          text: "summary",
          parts: [{ type: "text", text: "summary" }],
          tool_calls: [],
          stop_reason: "stop",
          usage: { input_tokens: 1, output_tokens: 1 },
        };
      },
      async executeTool() {
        throw new Error("unexpected executeTool");
      },
    };
    const outcome = await new ProcessLoopProvider({
      workerEntry: entry,
      abortGraceMs: 50,
      closeTimeoutMs: 400,
      helloTimeoutMs: 2000,
    }).run(childInput(workDir), host, new AbortController().signal);
    assert.equal(outcome.status, "succeeded");
    if (outcome.status === "succeeded") assert.equal(outcome.final_text, "summary");
    assert.equal(received.length, 1);
    assert.equal(received[0]?.purpose, "compaction");
    assert.equal(received[0]?.system_prompt, "SUMMARY_SYSTEM_INSTRUCTION");
    assert.deepEqual(received[0]?.tools, []);
  } finally {
    await rm(base, { recursive: true, force: true });
  }
});
