import { describe, expect, test } from "bun:test";
import type { SSEMessage } from "@/services/event-bus/sse-parser";
import { createSSETransport, type SSEConnectionState } from "@/services/event-bus/sse-transport";

type ScheduledTask = { id: number; callback: () => void; delay: number };

function createScheduler() {
    let nextId = 1;
    const tasks = new Map<number, ScheduledTask>();
    const scheduler = {
        schedule(callback: () => void, delay: number): number {
            const id = nextId++;
            tasks.set(id, { id, callback, delay });
            return id;
        },
        clear(timer: unknown): void {
            if (typeof timer === "number") tasks.delete(timer);
        },
        pending(): ScheduledTask[] {
            return [...tasks.values()].sort((left, right) => left.id - right.id);
        },
        run(id: number): void {
            const task = tasks.get(id);
            if (!task) throw new Error(`scheduled task ${id} is not pending`);
            tasks.delete(id);
            task.callback();
        },
        runNext(): ScheduledTask {
            const next = scheduler.pending()[0];
            if (!next) throw new Error("no scheduled task");
            scheduler.run(next.id);
            return next;
        },
    };
    return scheduler;
}

async function waitFor(predicate: () => boolean, label = "condition"): Promise<void> {
    for (let attempt = 0; attempt < 100; attempt += 1) {
        if (predicate()) return;
        await new Promise((resolve) => setTimeout(resolve, 1));
    }
    throw new Error(`timed out waiting for ${label}`);
}

function streamResponse(chunks: string[], options: { contentType?: string; onCancel?: () => void } = {}): Response {
    const encoder = new TextEncoder();
    let index = 0;
    const stream = new ReadableStream<Uint8Array>({
        pull(controller) {
            if (index >= chunks.length) return new Promise<void>(() => undefined);
            controller.enqueue(encoder.encode(chunks[index]));
            index += 1;
            return undefined;
        },
        cancel() {
            options.onCancel?.();
        },
    });
    return new Response(stream, { status: 200, headers: { "content-type": options.contentType ?? "text/event-stream; charset=utf-8" } });
}

function fetchRecorder(factory: (call: number) => Response | Promise<Response>) {
    const calls: Array<{ url: string; init: RequestInit }> = [];
    const fetchImpl = (async (input: string | URL | Request, init?: RequestInit) => {
        calls.push({ url: String(input), init: init ?? {} });
        return factory(calls.length);
    }) as unknown as typeof fetch;
    return { fetchImpl, calls };
}

function deferred<T>() {
    let resolve!: (value: T) => void;
    let reject!: (reason?: unknown) => void;
    const promise = new Promise<T>((resolvePromise, rejectPromise) => {
        resolve = resolvePromise;
        reject = rejectPromise;
    });
    return { promise, resolve, reject };
}

describe("event-bus SSE transport", () => {
    test("正常帧、id 游标、after 与 Last-Event-ID 同发", async () => {
        const scheduler = createScheduler();
        const response = streamResponse(['id: 7\nevent: delta\ndata: {"n":1}\n\n', "id: 8\ndata: hi\n\n"]);
        const { fetchImpl, calls } = fetchRecorder(() => response);
        const messages: SSEMessage[] = [];
        const states: SSEConnectionState[] = [];
        const transport = createSSETransport({ fetch: fetchImpl, schedule: scheduler.schedule, clear: scheduler.clear });
        const handle = transport.subscribe({
            url: "/api/events?scope=canvas&x=1#frag",
            cursor: "3",
            headers: { "X-Test": "1", Accept: "application/json", "last-event-id": "old" },
            onMessage: (message) => messages.push(message),
            onConnectionChange: (state) => states.push(state),
        });

        await waitFor(() => messages.length === 2, "two SSE messages");
        expect(messages).toEqual([
            { id: "7", event: "delta", data: '{"n":1}' },
            { id: "8", event: "message", data: "hi" },
        ]);
        expect(handle.cursor()).toBe("8");
        expect(calls).toHaveLength(1);
        expect(calls[0].url).toBe("/api/events?scope=canvas&x=1&after=3#frag");
        const headers = calls[0].init.headers as Record<string, string>;
        expect(headers.Accept).toBe("text/event-stream");
        expect(headers["Last-Event-ID"]).toBe("3");
        expect(headers["X-Test"]).toBe("1");
        expect(calls[0].init.credentials).toBe("include");
        expect(states[0]).toBe("connecting");
        expect(states).toContain("connected");
        handle.close();
        expect(scheduler.pending()).toHaveLength(0);
    });

    test("45s watchdog 超时后取消本次尝试并按退避重连", async () => {
        const scheduler = createScheduler();
        let canceled = 0;
        const { fetchImpl, calls } = fetchRecorder(() => streamResponse([], { onCancel: () => (canceled += 1) }));
        const states: SSEConnectionState[] = [];
        const transport = createSSETransport({
            fetch: fetchImpl,
            schedule: scheduler.schedule,
            clear: scheduler.clear,
            heartbeatTimeoutMs: 1000,
            connectTimeoutMs: 5000,
            backoffBaseMs: 500,
            random: () => 0,
        });
        const handle = transport.subscribe({ url: "/events", onMessage: () => undefined, onConnectionChange: (state) => states.push(state) });

        await waitFor(() => calls.length === 1 && states.includes("connected") && scheduler.pending().some((task) => task.delay === 1000), "watchdog");
        const watchdog = scheduler.pending().find((task) => task.delay === 1000);
        if (!watchdog) throw new Error("watchdog missing");
        scheduler.run(watchdog.id);
        await waitFor(() => scheduler.pending().some((task) => task.delay === 400), "retry timer");
        expect(states).toContain("reconnecting");

        const retry = scheduler.pending().find((task) => task.delay === 400);
        if (!retry) throw new Error("retry missing");
        scheduler.run(retry.id);
        await waitFor(() => calls.length === 2, "reconnect fetch");
        expect(canceled).toBeGreaterThan(0);
        expect(states.filter((state) => state === "connected").length).toBeGreaterThanOrEqual(2);
        handle.close();
        expect(scheduler.pending()).toHaveLength(0);
    });

    test("非 408/429 的 4xx 立即停止并报错", async () => {
        const scheduler = createScheduler();
        const { fetchImpl, calls } = fetchRecorder(() => new Response("denied", { status: 401 }));
        const states: SSEConnectionState[] = [];
        const errors: unknown[] = [];
        const transport = createSSETransport({ fetch: fetchImpl, schedule: scheduler.schedule, clear: scheduler.clear });
        transport.subscribe({
            url: "/events",
            onMessage: () => undefined,
            onConnectionChange: (state) => states.push(state),
            onError: (error) => errors.push(error),
        });
        await waitFor(() => errors.length === 1, "fatal error");
        expect(calls).toHaveLength(1);
        expect(states).toEqual(["connecting", "disconnected"]);
        expect(scheduler.pending()).toHaveLength(0);
    });

    test("429 的 Retry-After 秒数参与退避", async () => {
        const scheduler = createScheduler();
        const { fetchImpl } = fetchRecorder(() => new Response("slow down", { status: 429, headers: { "retry-after": "2" } }));
        const transport = createSSETransport({ fetch: fetchImpl, schedule: scheduler.schedule, clear: scheduler.clear, random: () => 0 });
        const handle = transport.subscribe({ url: "/events", onMessage: () => undefined });
        await waitFor(() => scheduler.pending().some((task) => task.delay === 2000), "retry-after delay");
        handle.close();
        expect(scheduler.pending()).toHaveLength(0);
    });

    test("429 的 Retry-After HTTP date 参与退避", async () => {
        const scheduler = createScheduler();
        const base = Date.parse("2026-12-08T00:00:00Z");
        const { fetchImpl } = fetchRecorder(() => new Response("slow down", { status: 429, headers: { "retry-after": new Date(base + 5000).toUTCString() } }));
        const transport = createSSETransport({ fetch: fetchImpl, schedule: scheduler.schedule, clear: scheduler.clear, now: () => base, random: () => 0 });
        const handle = transport.subscribe({ url: "/events", onMessage: () => undefined });
        await waitFor(() => scheduler.pending().some((task) => task.delay === 5000), "http-date retry-after");
        handle.close();
    });

    test("Retry-After 超过上限直接停止", async () => {
        const scheduler = createScheduler();
        const { fetchImpl } = fetchRecorder(() => new Response("later", { status: 429, headers: { "retry-after": "301" } }));
        const errors: unknown[] = [];
        const states: SSEConnectionState[] = [];
        const transport = createSSETransport({ fetch: fetchImpl, schedule: scheduler.schedule, clear: scheduler.clear });
        transport.subscribe({ url: "/events", onMessage: () => undefined, onError: (error) => errors.push(error), onConnectionChange: (state) => states.push(state) });
        await waitFor(() => errors.length === 1, "retry-after cap stop");
        expect(states).toContain("disconnected");
        expect(scheduler.pending()).toHaveLength(0);
    });

    test("指数退避带抖动", async () => {
        const scheduler = createScheduler();
        const { fetchImpl, calls } = fetchRecorder(() => new Response("fail", { status: 500 }));
        const transport = createSSETransport({ fetch: fetchImpl, schedule: scheduler.schedule, clear: scheduler.clear, backoffBaseMs: 500, random: () => 0 });
        const handle = transport.subscribe({ url: "/events", onMessage: () => undefined });

        await waitFor(() => scheduler.pending().some((task) => task.delay === 400), "first backoff");
        scheduler.runNext();
        await waitFor(() => calls.length === 2 && scheduler.pending().some((task) => task.delay === 800), "second backoff");
        handle.close();
        expect(scheduler.pending()).toHaveLength(0);
    });

    test("maxRetries 耗尽后 disconnected", async () => {
        const scheduler = createScheduler();
        const { fetchImpl, calls } = fetchRecorder(() => new Response("fail", { status: 500 }));
        const errors: unknown[] = [];
        const states: SSEConnectionState[] = [];
        const transport = createSSETransport({ fetch: fetchImpl, schedule: scheduler.schedule, clear: scheduler.clear, maxRetries: 1, random: () => 0 });
        transport.subscribe({ url: "/events", onMessage: () => undefined, onError: (error) => errors.push(error), onConnectionChange: (state) => states.push(state) });

        await waitFor(() => scheduler.pending().some((task) => task.delay === 400), "retry before exhaustion");
        scheduler.runNext();
        await waitFor(() => errors.length === 1, "retry exhaustion");
        expect(calls).toHaveLength(2);
        expect(states.filter((state) => state === "disconnected")).toHaveLength(1);
        expect(scheduler.pending()).toHaveLength(0);
    });

    test("content-type 不是 text/event-stream 时不可重试", async () => {
        const scheduler = createScheduler();
        const { fetchImpl, calls } = fetchRecorder(() => new Response("{}", { status: 200, headers: { "content-type": "application/json" } }));
        const errors: unknown[] = [];
        const transport = createSSETransport({ fetch: fetchImpl, schedule: scheduler.schedule, clear: scheduler.clear });
        transport.subscribe({ url: "/events", onMessage: () => undefined, onError: (error) => errors.push(error) });
        await waitFor(() => errors.length === 1, "content-type error");
        expect(calls).toHaveLength(1);
        expect(scheduler.pending()).toHaveLength(0);
    });

    test("close 中断读取、清理 timer 且不报错", async () => {
        const scheduler = createScheduler();
        let canceled = 0;
        const states: SSEConnectionState[] = [];
        const { fetchImpl, calls } = fetchRecorder(() => streamResponse([], { onCancel: () => (canceled += 1) }));
        const errors: unknown[] = [];
        const transport = createSSETransport({ fetch: fetchImpl, schedule: scheduler.schedule, clear: scheduler.clear, heartbeatTimeoutMs: 1000, connectTimeoutMs: 5000 });
        const handle = transport.subscribe({ url: "/events", onMessage: () => undefined, onError: (error) => errors.push(error), onConnectionChange: (state) => states.push(state) });

        await waitFor(() => calls.length === 1 && states.includes("connected") && scheduler.pending().length > 0, "connected stream");
        handle.close();
        handle.close();
        await waitFor(() => canceled === 1, "reader cancellation");
        await new Promise((resolve) => setTimeout(resolve, 5));
        expect(errors).toHaveLength(0);
        expect(scheduler.pending()).toHaveLength(0);
        expect(calls).toHaveLength(1);
    });

    test("外部 signal abort 中断已建立连接且不重连、不报错", async () => {
        const scheduler = createScheduler();
        let canceled = 0;
        const states: SSEConnectionState[] = [];
        const { fetchImpl, calls } = fetchRecorder(() => streamResponse([], { onCancel: () => (canceled += 1) }));
        const controller = new AbortController();
        const errors: unknown[] = [];
        const transport = createSSETransport({ fetch: fetchImpl, schedule: scheduler.schedule, clear: scheduler.clear, heartbeatTimeoutMs: 1000, connectTimeoutMs: 5000 });
        transport.subscribe({ url: "/events", signal: controller.signal, onMessage: () => undefined, onError: (error) => errors.push(error), onConnectionChange: (state) => states.push(state) });

        await waitFor(() => calls.length === 1 && states.includes("connected") && scheduler.pending().length > 0, "stream started");
        controller.abort();
        await waitFor(() => canceled === 1, "reader cancellation after abort");
        await new Promise((resolve) => setTimeout(resolve, 5));
        expect(errors).toHaveLength(0);
        expect(scheduler.pending()).toHaveLength(0);
        expect(calls).toHaveLength(1);
    });

    test("建连 watchdog：等待响应头超时进入退避", async () => {
        const scheduler = createScheduler();
        const { fetchImpl, calls } = fetchRecorder(() => new Promise<Response>(() => undefined));
        const states: SSEConnectionState[] = [];
        const transport = createSSETransport({
            fetch: fetchImpl,
            schedule: scheduler.schedule,
            clear: scheduler.clear,
            connectTimeoutMs: 1000,
            heartbeatTimeoutMs: 5000,
            backoffBaseMs: 500,
            random: () => 0,
        });
        const handle = transport.subscribe({ url: "/events", onMessage: () => undefined, onConnectionChange: (state) => states.push(state) });

        expect(scheduler.pending().some((task) => task.delay === 1000)).toBe(true);
        scheduler.runNext();
        await waitFor(() => scheduler.pending().some((task) => task.delay === 400), "retry after connect timeout");
        expect(states).toContain("reconnecting");

        scheduler.runNext();
        await waitFor(() => calls.length === 2, "second connect attempt");
        expect(scheduler.pending().some((task) => task.delay === 1000)).toBe(true);
        handle.close();
        expect(scheduler.pending()).toHaveLength(0);
    });

    test("建连超时后迟到的响应不得重新生效", async () => {
        const scheduler = createScheduler();
        let lateCanceled = 0;
        const first = deferred<Response>();
        const lateResponse = streamResponse(["data: late\n\n"], { onCancel: () => (lateCanceled += 1) });
        const { fetchImpl, calls } = fetchRecorder((call) => (call === 1 ? first.promise : streamResponse([])));
        const messages: SSEMessage[] = [];
        const states: SSEConnectionState[] = [];
        const transport = createSSETransport({
            fetch: fetchImpl,
            schedule: scheduler.schedule,
            clear: scheduler.clear,
            connectTimeoutMs: 1000,
            heartbeatTimeoutMs: 5000,
            backoffBaseMs: 500,
            random: () => 0,
        });
        const handle = transport.subscribe({ url: "/events", onMessage: (message) => messages.push(message), onConnectionChange: (state) => states.push(state) });

        scheduler.runNext();
        await waitFor(() => scheduler.pending().some((task) => task.delay === 400), "retry after connect timeout");
        scheduler.runNext();
        await waitFor(() => calls.length === 2 && states.filter((state) => state === "connected").length === 1, "second attempt connected");
        expect(scheduler.pending().length).toBeGreaterThan(0);

        first.resolve(lateResponse);
        await waitFor(() => lateCanceled === 1, "late response cancellation");
        expect(messages).toEqual([]);
        expect(states.filter((state) => state === "connected")).toHaveLength(1);
        expect(scheduler.pending().length).toBeGreaterThan(0);
        handle.close();
        expect(scheduler.pending()).toHaveLength(0);
    });

    test("close 在建连等待期清理 timer 且不报错", () => {
        const scheduler = createScheduler();
        const { fetchImpl } = fetchRecorder(() => new Promise<Response>(() => undefined));
        const errors: unknown[] = [];
        const states: SSEConnectionState[] = [];
        const transport = createSSETransport({ fetch: fetchImpl, schedule: scheduler.schedule, clear: scheduler.clear, connectTimeoutMs: 1000 });
        const handle = transport.subscribe({ url: "/events", onMessage: () => undefined, onError: (error) => errors.push(error), onConnectionChange: (state) => states.push(state) });

        expect(scheduler.pending()).toHaveLength(1);
        handle.close();
        handle.close();
        expect(scheduler.pending()).toHaveLength(0);
        expect(errors).toHaveLength(0);
        expect(states).toEqual(["connecting"]);
    });

    test("外部 abort 在建连等待期清理 timer 且不报错", () => {
        const scheduler = createScheduler();
        const { fetchImpl } = fetchRecorder(() => new Promise<Response>(() => undefined));
        const controller = new AbortController();
        const errors: unknown[] = [];
        const transport = createSSETransport({ fetch: fetchImpl, schedule: scheduler.schedule, clear: scheduler.clear, connectTimeoutMs: 1000 });
        transport.subscribe({ url: "/events", signal: controller.signal, onMessage: () => undefined, onError: (error) => errors.push(error) });

        expect(scheduler.pending()).toHaveLength(1);
        controller.abort();
        expect(scheduler.pending()).toHaveLength(0);
        expect(errors).toHaveLength(0);
    });

    test("close 后迟到的响应被取消且不投递", async () => {
        const scheduler = createScheduler();
        let canceled = 0;
        const first = deferred<Response>();
        const lateResponse = streamResponse(["data: late\n\n"], { onCancel: () => (canceled += 1) });
        const { fetchImpl } = fetchRecorder(() => first.promise);
        const messages: SSEMessage[] = [];
        const transport = createSSETransport({ fetch: fetchImpl, schedule: scheduler.schedule, clear: scheduler.clear, connectTimeoutMs: 5000 });
        const handle = transport.subscribe({ url: "/events", onMessage: (message) => messages.push(message) });

        expect(scheduler.pending()).toHaveLength(1);
        handle.close();
        expect(scheduler.pending()).toHaveLength(0);
        first.resolve(lateResponse);
        await waitFor(() => canceled === 1, "late response cancellation after close");
        expect(messages).toEqual([]);
        expect(scheduler.pending()).toHaveLength(0);
    });

    test("cursorFrom 覆盖帧 id 并驱动 after 与 Last-Event-ID", async () => {
        const scheduler = createScheduler();
        const { fetchImpl, calls } = fetchRecorder((call) => (call === 1 ? new Response('id: 1\nevent: agent_event\ndata: {"seq":5}\n\n', { headers: { "content-type": "text/event-stream" } }) : new Response("", { status: 500 })));
        const transport = createSSETransport({ fetch: fetchImpl, schedule: scheduler.schedule, clear: scheduler.clear, backoffBaseMs: 500, random: () => 0 });
        const handle = transport.subscribe({
            url: "/api/agent/runs/run-1/events",
            cursorFrom: (message) => (message.event === "agent_event" ? String((JSON.parse(message.data) as { seq: number }).seq) : undefined),
            onMessage: () => undefined,
        });

        await waitFor(() => handle.cursor() === "5", "authoritative cursor from payload");
        await waitFor(() => scheduler.pending().some((task) => task.delay === 400), "retry timer");
        scheduler.runNext();
        await waitFor(() => calls.length === 2, "reconnect with the authoritative cursor");
        expect(new URL(calls[1].url, "http://local.invalid").searchParams.get("after")).toBe("5");
        expect((calls[1].init.headers as Record<string, string>)["Last-Event-ID"]).toBe("5");
        handle.close();
        expect(scheduler.pending()).toHaveLength(0);
    });

    test("cursorFrom 返回 undefined 或更旧的值时保留游标，不清零也不回退", async () => {
        const scheduler = createScheduler();
        let override: string | undefined;
        const { fetchImpl } = fetchRecorder(() => new Response("id: 20\ndata: one\n\n", { headers: { "content-type": "text/event-stream" } }));
        const transport = createSSETransport({ fetch: fetchImpl, schedule: scheduler.schedule, clear: scheduler.clear });
        const handle = transport.subscribe({
            url: "/api/events",
            cursor: "9",
            cursorFrom: () => override,
            onMessage: () => undefined,
        });

        await waitFor(() => scheduler.pending().length > 0, "stream consumed");
        expect(handle.cursor()).toBe("9");
        override = "3";
        scheduler.runNext();
        await waitFor(() => handle.cursor() === "9", "older override rejected");
        handle.close();
        expect(scheduler.pending()).toHaveLength(0);
    });
});
