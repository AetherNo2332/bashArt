import { describe, expect, test } from "bun:test";
import { createWSTransport, type WebSocketLike } from "@/services/event-bus/ws-transport";
import type { SSEConnectionState } from "@/services/event-bus/sse-transport";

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
        runNext(): ScheduledTask {
            const next = scheduler.pending()[0];
            if (!next) throw new Error("no scheduled task");
            tasks.delete(next.id);
            next.callback();
            return next;
        },
        run(id: number): void {
            const task = tasks.get(id);
            if (!task) throw new Error(`scheduled task ${id} is not pending`);
            tasks.delete(id);
            task.callback();
        },
    };
    return scheduler;
}

class FakeSocket implements WebSocketLike {
    readyState = 0;
    sent: string[] = [];
    closed = false;
    onopen: (() => void) | null = null;
    onmessage: ((event: { data: unknown }) => void) | null = null;
    onclose: ((event: { code?: number }) => void) | null = null;
    onerror: (() => void) | null = null;

    constructor(readonly url: string) {}

    send(data: string): void {
        if (this.readyState !== 1) throw new Error("socket is not open");
        this.sent.push(data);
    }

    close(): void {
        this.closed = true;
        this.readyState = 3;
    }

    open(): void {
        this.readyState = 1;
        this.onopen?.();
    }

    message(data: unknown): void {
        this.onmessage?.({ data });
    }

    serverClose(code?: number): void {
        this.readyState = 3;
        this.onclose?.({ code });
    }
}

function socketFactory() {
    const sockets: FakeSocket[] = [];
    return {
        sockets,
        createSocket(url: string): WebSocketLike {
            const socket = new FakeSocket(url);
            sockets.push(socket);
            return socket;
        },
    };
}

describe("event-bus WS transport", () => {
    test("onopen/onmessage/send 与 close 幂等", () => {
        const scheduler = createScheduler();
        const factory = socketFactory();
        const states: SSEConnectionState[] = [];
        const received: unknown[] = [];
        const transport = createWSTransport({ createSocket: factory.createSocket, schedule: scheduler.schedule, clear: scheduler.clear });
        const handle = transport.connect({
            url: "wss://example.test/realtime",
            onMessage: (data) => received.push(data),
            onConnectionChange: (state) => states.push(state),
        });

        expect(factory.sockets).toHaveLength(1);
        expect(factory.sockets[0].url).toBe("wss://example.test/realtime");
        expect(states).toEqual(["connecting"]);
        handle.send("before-open");
        expect(factory.sockets[0].sent).toHaveLength(0);

        factory.sockets[0].open();
        expect(states).toEqual(["connecting", "connected"]);
        handle.send({ type: "presence", x: 1 });
        expect(factory.sockets[0].sent).toEqual([JSON.stringify({ type: "presence", x: 1 })]);
        factory.sockets[0].message('{"type":"peer"}');
        expect(received).toEqual(['{"type":"peer"}']);

        handle.setCursor("12");
        expect(handle.cursor()).toBe("12");
        handle.close();
        handle.close();
        expect(factory.sockets[0].closed).toBe(true);
        expect(factory.sockets[0].onclose).toBeNull();
        expect(scheduler.pending()).toHaveLength(0);
    });

    test("心跳超时主动关闭并按退避重连", () => {
        const scheduler = createScheduler();
        const factory = socketFactory();
        const states: SSEConnectionState[] = [];
        const transport = createWSTransport({
            createSocket: factory.createSocket,
            schedule: scheduler.schedule,
            clear: scheduler.clear,
            heartbeatTimeoutMs: 1000,
            backoffBaseMs: 500,
            random: () => 0,
        });
        const handle = transport.connect({ url: "wss://example.test/realtime", onMessage: () => undefined, onConnectionChange: (state) => states.push(state) });
        factory.sockets[0].open();
        expect(scheduler.pending().some((task) => task.delay === 1000)).toBe(true);

        scheduler.runNext();
        expect(factory.sockets[0].closed).toBe(true);
        expect(states).toContain("reconnecting");
        const retry = scheduler.pending().find((task) => task.delay === 400);
        if (!retry) throw new Error("retry timer missing");
        scheduler.run(retry.id);
        expect(factory.sockets).toHaveLength(2);
        factory.sockets[1].open();
        expect(states.filter((state) => state === "connected")).toHaveLength(2);
        handle.close();
        expect(scheduler.pending()).toHaveLength(0);
    });

    test("重连成功后调用 replay 钩子并带上最新 cursor", () => {
        const scheduler = createScheduler();
        const factory = socketFactory();
        const replayCalls: Array<{ send: (data: unknown) => void; cursor: string | undefined }> = [];
        const transport = createWSTransport({ createSocket: factory.createSocket, schedule: scheduler.schedule, clear: scheduler.clear, random: () => 0 });
        const handle = transport.connect({
            url: "wss://example.test/realtime",
            onMessage: () => undefined,
            onReconnect: (send, cursor) => replayCalls.push({ send, cursor }),
        });
        factory.sockets[0].open();
        handle.setCursor("42");
        expect(replayCalls).toHaveLength(0);

        factory.sockets[0].serverClose(1006);
        scheduler.runNext();
        expect(factory.sockets).toHaveLength(2);
        factory.sockets[1].open();
        expect(replayCalls).toHaveLength(1);
        expect(replayCalls[0].cursor).toBe("42");
        replayCalls[0].send({ type: "replay", after: "42" });
        expect(factory.sockets[1].sent).toEqual([JSON.stringify({ type: "replay", after: "42" })]);
        handle.close();
    });

    test("code 1008 停止重连", () => {
        const scheduler = createScheduler();
        const factory = socketFactory();
        const states: SSEConnectionState[] = [];
        const errors: unknown[] = [];
        const transport = createWSTransport({ createSocket: factory.createSocket, schedule: scheduler.schedule, clear: scheduler.clear });
        const handle = transport.connect({
            url: "wss://example.test/realtime",
            onMessage: () => undefined,
            onConnectionChange: (state) => states.push(state),
            onError: (error) => errors.push(error),
        });
        factory.sockets[0].open();
        factory.sockets[0].serverClose(1008);
        expect(states).toEqual(["connecting", "connected", "disconnected"]);
        expect(errors).toHaveLength(0);
        expect(scheduler.pending()).toHaveLength(0);
        handle.close();
        expect(scheduler.pending()).toHaveLength(0);
    });

    test("外部 signal abort 关闭 socket 且不重连", () => {
        const scheduler = createScheduler();
        const factory = socketFactory();
        const controller = new AbortController();
        const transport = createWSTransport({ createSocket: factory.createSocket, schedule: scheduler.schedule, clear: scheduler.clear });
        transport.connect({ url: "wss://example.test/realtime", signal: controller.signal, onMessage: () => undefined });
        factory.sockets[0].open();
        controller.abort();
        expect(factory.sockets[0].closed).toBe(true);
        expect(factory.sockets[0].onclose).toBeNull();
        expect(scheduler.pending()).toHaveLength(0);
    });

    test("socket 未 OPEN 时 send 直接丢弃", () => {
        const scheduler = createScheduler();
        const factory = socketFactory();
        const transport = createWSTransport({ createSocket: factory.createSocket, schedule: scheduler.schedule, clear: scheduler.clear });
        const handle = transport.connect({ url: "wss://example.test/realtime", onMessage: () => undefined });
        factory.sockets[0].open();
        factory.sockets[0].readyState = 2;
        handle.send("closing");
        expect(factory.sockets[0].sent).toHaveLength(0);
        factory.sockets[0].readyState = 3;
        handle.send("closed");
        expect(factory.sockets[0].sent).toHaveLength(0);
        handle.close();
    });

    test("CONNECTING 建连超时关闭旧 socket 并退避重连", () => {
        const scheduler = createScheduler();
        const factory = socketFactory();
        const states: SSEConnectionState[] = [];
        const transport = createWSTransport({
            createSocket: factory.createSocket,
            schedule: scheduler.schedule,
            clear: scheduler.clear,
            connectTimeoutMs: 1000,
            heartbeatTimeoutMs: 5000,
            backoffBaseMs: 500,
            random: () => 0,
        });
        const handle = transport.connect({ url: "wss://example.test/realtime", onMessage: () => undefined, onConnectionChange: (state) => states.push(state) });

        expect(factory.sockets).toHaveLength(1);
        expect(scheduler.pending().some((task) => task.delay === 1000)).toBe(true);
        scheduler.runNext();
        expect(factory.sockets[0].closed).toBe(true);
        expect(factory.sockets[0].onopen).toBeNull();
        expect(states).toContain("reconnecting");

        const retry = scheduler.pending().find((task) => task.delay === 400);
        if (!retry) throw new Error("retry timer missing");
        scheduler.run(retry.id);
        expect(factory.sockets).toHaveLength(2);
        expect(scheduler.pending().some((task) => task.delay === 1000)).toBe(true);

        factory.sockets[1].open();
        expect(states.filter((state) => state === "connected")).toHaveLength(1);
        expect(scheduler.pending().some((task) => task.delay === 5000)).toBe(true);
        handle.close();
        expect(scheduler.pending()).toHaveLength(0);
    });

    test("迟到的旧 socket onopen 不得生效", () => {
        const scheduler = createScheduler();
        const factory = socketFactory();
        const states: SSEConnectionState[] = [];
        const transport = createWSTransport({
            createSocket: factory.createSocket,
            schedule: scheduler.schedule,
            clear: scheduler.clear,
            connectTimeoutMs: 1000,
            heartbeatTimeoutMs: 5000,
            backoffBaseMs: 500,
            random: () => 0,
        });
        const handle = transport.connect({ url: "wss://example.test/realtime", onMessage: () => undefined, onConnectionChange: (state) => states.push(state) });
        const lateOpen = factory.sockets[0].onopen;

        scheduler.runNext();
        const retry = scheduler.pending().find((task) => task.delay === 400);
        if (!retry) throw new Error("retry timer missing");
        scheduler.run(retry.id);
        expect(factory.sockets).toHaveLength(2);

        lateOpen?.();
        expect(states.filter((state) => state === "connected")).toHaveLength(0);
        expect(scheduler.pending().some((task) => task.delay === 5000)).toBe(false);

        factory.sockets[1].open();
        expect(states.filter((state) => state === "connected")).toHaveLength(1);
        handle.close();
    });

    test("close 在 CONNECTING 阶段清理 timer 且不重连、不报错", () => {
        const scheduler = createScheduler();
        const factory = socketFactory();
        const errors: unknown[] = [];
        const states: SSEConnectionState[] = [];
        const transport = createWSTransport({ createSocket: factory.createSocket, schedule: scheduler.schedule, clear: scheduler.clear, connectTimeoutMs: 1000 });
        const handle = transport.connect({
            url: "wss://example.test/realtime",
            onMessage: () => undefined,
            onError: (error) => errors.push(error),
            onConnectionChange: (state) => states.push(state),
        });

        expect(scheduler.pending()).toHaveLength(1);
        handle.close();
        handle.close();
        expect(scheduler.pending()).toHaveLength(0);
        expect(factory.sockets[0].closed).toBe(true);
        expect(factory.sockets[0].onopen).toBeNull();
        expect(errors).toHaveLength(0);
        expect(states).toEqual(["connecting"]);
    });

    test("外部 abort 在 CONNECTING 阶段清理 timer 且不重连", () => {
        const scheduler = createScheduler();
        const factory = socketFactory();
        const controller = new AbortController();
        const transport = createWSTransport({ createSocket: factory.createSocket, schedule: scheduler.schedule, clear: scheduler.clear, connectTimeoutMs: 1000 });
        transport.connect({ url: "wss://example.test/realtime", signal: controller.signal, onMessage: () => undefined });

        expect(scheduler.pending()).toHaveLength(1);
        controller.abort();
        expect(scheduler.pending()).toHaveLength(0);
        expect(factory.sockets[0].closed).toBe(true);
        expect(factory.sockets[0].onopen).toBeNull();
    });

    test("close 后迟到的旧 onopen 不生效", () => {
        const scheduler = createScheduler();
        const factory = socketFactory();
        const states: SSEConnectionState[] = [];
        const transport = createWSTransport({ createSocket: factory.createSocket, schedule: scheduler.schedule, clear: scheduler.clear, connectTimeoutMs: 5000 });
        const handle = transport.connect({ url: "wss://example.test/realtime", onMessage: () => undefined, onConnectionChange: (state) => states.push(state) });
        const lateOpen = factory.sockets[0].onopen;

        handle.close();
        expect(scheduler.pending()).toHaveLength(0);
        lateOpen?.();
        expect(states).toEqual(["connecting"]);
        expect(scheduler.pending()).toHaveLength(0);
    });
});
