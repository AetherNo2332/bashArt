#!/usr/bin/env node
/**
 * V2 stale-generation probe for the Node-owned Agent store.
 *
 * Opens the dedicated Agent PG database with the old writer's LeaseGuard and
 * attempts one guarded worker-event append. The store must reject it with
 * `lease_lost` without writing a row (the generation was fenced by a newer
 * control claim). Prints one JSON line; never prints the DSN or row data.
 *
 * Usage (the parent test supplies DB env):
 *   node scripts/stale-guard-probe.mjs <workerId> <fence> <epoch> <owner> <runId>
 */
import { createAgentStoreFromEnv } from "../dist/src/store/index.js";

const [workerId, fenceRaw, epochRaw, owner, runId] = process.argv.slice(2);
const fence = Number(fenceRaw);
const epoch = Number(epochRaw);
if (!workerId || !Number.isSafeInteger(fence) || fence < 0 || !Number.isSafeInteger(epoch) || epoch < 0 || !owner || !runId) {
  process.stderr.write("usage: stale-guard-probe.mjs <workerId> <fence> <epoch> <owner> <runId>\n");
  process.exit(2);
}
const eventId = `stale-probe-${workerId}-${fence}-${epoch}`;
let store;
try {
  store = await createAgentStoreFromEnv(process.env, {
    ownerGate: async () => true,
    runOccupancy: async () => false,
  });
  try {
    await store.runs.appendWorkerEvents(
      { workerId, fence, epoch },
      owner,
      runId,
      [{ eventId, kind: "text_delta", text: "stale writer must not be persisted" }],
    );
    process.stdout.write(`${JSON.stringify({ result: "unexpected_write", eventId })}\n`);
    process.exitCode = 2;
  } catch (error) {
    const code = error && typeof error === "object" && "code" in error ? String(error.code) : "unknown";
    process.stdout.write(`${JSON.stringify({ result: code === "lease_lost" ? "lease_lost" : "error", code, eventId })}\n`);
    process.exitCode = code === "lease_lost" ? 0 : 3;
  }
} finally {
  await store?.close().catch(() => undefined);
}
