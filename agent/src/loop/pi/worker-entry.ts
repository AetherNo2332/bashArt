// Single-run stdio worker entry. This file is intentionally thin: redirect
// non-protocol stdout to stderr before dynamically loading Pi modules so no
// import-time or library console.log can corrupt NDJSON.

import { resolve } from "node:path";
import { pathToFileURL } from "node:url";
import { serveLoopProvider } from "../rpc/serve.js";
import { lineWriterFromWrite } from "../rpc/transport.js";

export function installProtocolStdout(): (line: string) => Promise<void> {
  const stdoutWrite = process.stdout.write.bind(process.stdout);
  const protocolWrite = lineWriterFromWrite((line, callback) => stdoutWrite(line, callback));
  const redirect = (...args: unknown[]): unknown =>
    (process.stderr.write as unknown as (...input: unknown[]) => unknown)(...args);
  (process.stdout as unknown as { write: (...input: unknown[]) => unknown }).write = redirect;
  console.log = (...args: unknown[]) => console.error(...args);
  console.info = (...args: unknown[]) => console.error(...args);
  console.debug = (...args: unknown[]) => console.error(...args);
  console.dir = (...args: unknown[]) => console.error(...args);
  return protocolWrite;
}

export async function runWorkerEntry(): Promise<void> {
  const writeLine = installProtocolStdout();
  const { createPiLoopProvider } = await import("./pi-provider.js");
  const worker = serveLoopProvider(createPiLoopProvider(), {
    input: process.stdin,
    writeLine,
    idPrefix: "provider",
  });
  try {
    await worker.done;
  } finally {
    worker.dispose();
    try {
      process.stdin.destroy();
    } catch {
      // stdin is already gone.
    }
  }
}

function isMainModule(): boolean {
  const entry = process.argv[1];
  if (!entry) return false;
  try {
    return pathToFileURL(resolve(entry)).href === import.meta.url;
  } catch {
    return false;
  }
}

if (isMainModule()) {
  void runWorkerEntry().then(
    () => {
      process.exitCode = 0;
    },
    (error: unknown) => {
      process.stderr.write(
        `agentloop worker-entry failed: ${error instanceof Error ? error.message : String(error)}\n`,
      );
      process.exitCode = 1;
    },
  );
}
