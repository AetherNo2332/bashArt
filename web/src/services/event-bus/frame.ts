export { createSSEParser, type SSEMessage, type SSEParser } from "./sse-parser";

export const SSE_MEDIA_TYPE = "text/event-stream";

export const SSE_PROTOCOL = Object.freeze({
    heartbeatIntervalMs: 15_000,
    heartbeatFrame: ": heartbeat\n\n",
    writeTimeoutMs: 10_000,
    watchdogMs: 45_000,
    retryBaseMs: 500,
    retryMaxMs: 30_000,
    retryJitter: 0.2,
    cursorQuery: "after",
    cursorHeader: "Last-Event-ID",
});
