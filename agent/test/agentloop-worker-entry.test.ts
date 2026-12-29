import { test } from "node:test";
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { mkdtemp, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { decodeRpcFrameLine, encodeRpcFrame } from "../src/loop/rpc/index.js";

const workerEntry = fileURLToPath(new URL("../src/loop/pi/worker-entry.js", import.meta.url));

test("worker-entry speaks only protocol frames on stdout", async () => {
  const child = spawn(process.execPath, [workerEntry], {
    stdio: ["pipe", "pipe", "pipe"],
    windowsHide: true,
  });
  let stdout = "";
  let stderr = "";
  child.stdout.setEncoding("utf8");
  child.stderr.setEncoding("utf8");
  child.stdout.on("data", (chunk: string) => {
    stdout += chunk;
  });
  child.stderr.on("data", (chunk: string) => {
    stderr += chunk;
  });
  try {
    child.stdin.write(encodeRpcFrame({ type: "hello", rpc_id: "h1", protocol: "agentloop/v1" }));
    const deadline = Date.now() + 30_000;
    while (!stdout.includes("\n") && Date.now() < deadline) {
      await new Promise((resolve) => setTimeout(resolve, 20));
    }
    const lines = stdout.split("\n").filter(Boolean);
    assert.equal(lines.length, 1);
    const frame = decodeRpcFrameLine(lines[0]!);
    assert.equal(frame.type, "hello_ok");
    if (frame.type === "hello_ok") {
      assert.equal(frame.protocol, "agentloop/v1");
      assert.equal(frame.provider_id, "pi");
      assert.equal(frame.capabilities.tool_ordering, "sequential");
      assert.equal(frame.capabilities.durable_session, "none");
      assert.equal(frame.capabilities.compaction, "external");
    }
    assert.equal(stderr, "");
  } finally {
    child.kill("SIGKILL");
    await new Promise<void>((resolve) => child.once("close", () => resolve()));
  }
});

test("worker-entry stdout guard redirects raw and console stdout writes to stderr", async () => {
  const base = await mkdtemp(join(tmpdir(), "bashart-loop-worker-stdout-"));
  try {
    const fixture = join(base, "pollute.mjs");
    await writeFile(
      fixture,
      [
        "import { pathToFileURL } from 'node:url';",
        "const worker = await import(pathToFileURL(process.argv[2]).href);",
        "const write = worker.installProtocolStdout();",
        "process.stdout.write('raw stdout pollution\\n');",
        "console.log('console stdout pollution');",
        "await write(JSON.stringify({ type: 'hello', rpc_id: 'h2', protocol: 'agentloop/v1' }) + '\\n');",
      ].join("\n"),
      "utf8",
    );
    const child = spawn(process.execPath, [fixture, workerEntry], {
      stdio: ["ignore", "pipe", "pipe"],
      windowsHide: true,
    });
    let stdout = "";
    let stderr = "";
    child.stdout.setEncoding("utf8");
    child.stderr.setEncoding("utf8");
    child.stdout.on("data", (chunk: string) => {
      stdout += chunk;
    });
    child.stderr.on("data", (chunk: string) => {
      stderr += chunk;
    });
    await new Promise<void>((resolve, reject) => {
      child.once("error", reject);
      child.once("close", () => resolve());
    });
    const lines = stdout.trim().split("\n").filter(Boolean);
    assert.equal(lines.length, 1);
    assert.equal(decodeRpcFrameLine(lines[0]!).type, "hello");
    assert.match(stderr, /raw stdout pollution/);
    assert.match(stderr, /console stdout pollution/);
  } finally {
    await rm(base, { recursive: true, force: true });
  }
});
