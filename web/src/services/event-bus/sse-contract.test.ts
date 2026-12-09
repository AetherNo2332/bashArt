import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";

import { createSSEParser, createSSETransport, SSE_PROTOCOL } from "./index";

const fixture = new URL("../../../../backend/internal/eventbus/frame/testdata/sse-contract.json", import.meta.url);
const { goldenFrame, ...snapshot } = JSON.parse(readFileSync(fixture, "utf8"));

test("SSE protocol defaults match the backend snapshot", () => {
    assert.deepEqual(SSE_PROTOCOL, snapshot);
    assert.ok(SSE_PROTOCOL.watchdogMs >= 3 * SSE_PROTOCOL.heartbeatIntervalMs);
});

test("SSE parser ignores the backend heartbeat and decodes its golden frame", () => {
    assert.equal(typeof goldenFrame, "string");
    const parser = createSSEParser();
    assert.deepEqual(parser.push(snapshot.heartbeatFrame), []);
    const split = Math.floor(goldenFrame.length / 2);
    assert.deepEqual(parser.push(goldenFrame.slice(0, split)), []);
    assert.deepEqual(parser.push(goldenFrame.slice(split)), [{ id: "42", event: "delta", data: "line one\nline two" }]);
    assert.deepEqual(parser.flush(), []);
});

test("SSE transport uses the shared cursor fields and its watchdog default to connect", () => {
    const delays: number[] = [];
    const requests: { url: string; headers: Headers }[] = [];
    const transport = createSSETransport({
        fetch: async (input, init) => {
            requests.push({ url: String(input), headers: new Headers(init?.headers) });
            return new Response(null, { status: 400 });
        },
        schedule: (_callback, delay) => delays.push(delay),
        clear: () => {},
    });

    const handle = transport.subscribe({ url: "https://example.test/events", cursor: "42", onMessage: () => {} });
    try {
        assert.equal(requests.length, 1);
        const [request] = requests;
        assert.equal(new URL(request.url).searchParams.get(snapshot.cursorQuery), "42");
        assert.equal(request.headers.get(snapshot.cursorHeader), "42");
        assert.deepEqual(delays, [snapshot.watchdogMs]);
    } finally {
        handle.close();
    }
});
