import { expect, test } from "bun:test";
import { createSSETransport } from "@/services/event-bus/sse-transport";
import { createWSTransport, type WebSocketLike } from "@/services/event-bus/ws-transport";

function scheduler() {
    let id = 0;
    const timers = new Map<number, { callback: () => void; delay: number }>();
    return {
        timers,
        schedule(callback: () => void, delay: number) {
            timers.set(++id, { callback, delay });
            return id;
        },
        clear(timer: unknown) {
            timers.delete(timer as number);
        },
    };
}

test("SSE connecting 回调内 abort 外部 signal 后不创建请求或 timer", () => {
    const clock = scheduler();
    const controller = new AbortController();
    const requestSignals: AbortSignal[] = [];
    const handle = createSSETransport({
        ...clock,
        fetch: ((_url, init) => {
            requestSignals.push(init!.signal!);
            return new Promise<Response>(() => undefined);
        }) as typeof fetch,
    }).subscribe({
        url: "/events",
        signal: controller.signal,
        onMessage() {},
        onConnectionChange(state) {
            if (state === "connecting") controller.abort();
        },
    });

    expect(requestSignals.filter((signal) => !signal.aborted)).toHaveLength(0);
    expect(clock.timers.size).toBe(0);
    handle.close();
});

test("SSE reconnecting 回调内 close 后不创建 retry timer", async () => {
    const clock = scheduler();
    let handle: { close(): void } | undefined;
    handle = createSSETransport({
        ...clock,
        fetch: (async () => new Response("", { status: 500 })) as typeof fetch,
    }).subscribe({
        url: "/events",
        onMessage() {},
        onConnectionChange(state) {
            if (state === "reconnecting") handle?.close();
        },
    });

    await new Promise((resolve) => setTimeout(resolve, 10));
    expect(clock.timers.size).toBe(0);
    handle?.close();
});

test("WS reconnecting 回调内 close 后不创建 retry timer", () => {
    const clock = scheduler();
    const socket: WebSocketLike = {
        readyState: 0,
        send() {},
        close() {},
        onopen: null,
        onmessage: null,
        onclose: null,
        onerror: null,
    };
    let handle: { close(): void } | undefined;
    handle = createWSTransport({ ...clock, createSocket: () => socket }).connect({
        url: "wss://example.test",
        onMessage() {},
        onConnectionChange(state) {
            if (state === "reconnecting") handle?.close();
        },
    });

    const timeout = [...clock.timers.entries()][0];
    expect(timeout).toBeDefined();
    if (!timeout) throw new Error("connect timeout missing");
    clock.timers.delete(timeout[0]);
    timeout[1].callback();
    expect(clock.timers.size).toBe(0);
    handle?.close();
});
