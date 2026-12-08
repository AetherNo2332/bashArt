import { describe, expect, test } from "bun:test";
import type { EventCursor, EventEnvelope, EventHandler, EventScope } from "@/lib/event-bus/contracts";
import { createEpochGuard, isSameScope } from "@/lib/event-bus/scope";
import { createEventBusClient, type EventBusTransport } from "@/services/event-bus";
import { createLocalBus } from "@/services/event-bus/local-bus";

const scope: EventScope = { user: "u", domain: "task", id: "t1", epoch: "e1" };

function envelope(seq: number, eventId = `event-${seq}`, revision?: number, eventScope: EventScope = scope): EventEnvelope {
    return { eventId, type: "delta", scope: eventScope, seq, ...(revision !== undefined ? { revision } : {}), payload: { seq } };
}

function createFakeTransport(replay?: (target: EventScope, cursor: EventCursor) => Promise<void>) {
    const subscriptions: Array<{ scope: EventScope; type: string; handler: EventHandler; closed: boolean }> = [];
    const transport: EventBusTransport = {
        kind: "local",
        subscribe(target, type, handler) {
            const subscription = { scope: target, type, handler, closed: false };
            subscriptions.push(subscription);
            return {
                close() {
                    if (subscription.closed) return;
                    subscription.closed = true;
                    const index = subscriptions.indexOf(subscription);
                    if (index >= 0) subscriptions.splice(index, 1);
                },
            };
        },
        ...(replay ? { replaySince: replay } : {}),
    };
    return {
        transport,
        subscriptions,
        emit(event: EventEnvelope) {
            for (const subscription of [...subscriptions]) {
                if (subscription.closed || !isSameScope(subscription.scope, event.scope) || subscription.type !== event.type) continue;
                subscription.handler(event);
            }
        },
    };
}

function createLocalClient() {
    const local = createLocalBus();
    const client = createEventBusClient({
        transport: {
            kind: "local",
            subscribe(target, type, handler) {
                return { close: local.subscribe(target, type, handler) };
            },
        },
    });
    return { local, client };
}

describe("event-bus client", () => {
    test("同一 eventId 只投递一次，空 eventId 不去重", () => {
        const fake = createFakeTransport();
        const client = createEventBusClient({ transport: fake.transport });
        const received: EventEnvelope[] = [];
        client.subscribe(scope, "delta", (event) => received.push(event));

        fake.emit(envelope(1, "evt-1"));
        fake.emit(envelope(1, "evt-1"));
        expect(received).toHaveLength(1);
        fake.emit(envelope(2, ""));
        fake.emit(envelope(2, ""));
        expect(received).toHaveLength(3);
    });

    test("按 scope 推进游标且不倒退", () => {
        const fake = createFakeTransport();
        const client = createEventBusClient({ transport: fake.transport });
        client.subscribe(scope, "delta", () => undefined);

        expect(client.getCursor(scope)).toEqual({ seq: 0 });
        fake.emit(envelope(5, "evt-5", 2));
        expect(client.getCursor(scope)).toEqual({ seq: 5, revision: 2, eventId: "evt-5" });
        fake.emit(envelope(3, "evt-3", 9));
        expect(client.getCursor(scope)).toEqual({ seq: 5, revision: 2, eventId: "evt-5" });
        fake.emit(envelope(6, "evt-6"));
        expect(client.getCursor(scope)).toEqual({ seq: 6, eventId: "evt-6" });
        expect(client.getCursor({ ...scope, id: "other" })).toEqual({ seq: 0 });

        const copy = client.getCursor(scope);
        copy.seq = 999;
        expect(client.getCursor(scope).seq).toBe(6);
    });

    test("epoch 切换后旧 handler 不触发", () => {
        const guard = createEpochGuard();
        const fake = createFakeTransport();
        const client = createEventBusClient({ transport: fake.transport, epochGuard: guard });
        const received: number[] = [];
        client.subscribe(scope, "delta", (event) => received.push(event.seq));

        fake.emit(envelope(1));
        guard.rotate();
        fake.emit(envelope(2));
        expect(received).toEqual([1]);
    });

    test("unsubscribe 精确移除同一 handler", () => {
        const fake = createFakeTransport();
        const client = createEventBusClient({ transport: fake.transport });
        const first: number[] = [];
        const second: number[] = [];
        const firstHandler = (event: EventEnvelope) => first.push(event.seq);
        const secondHandler = (event: EventEnvelope) => second.push(event.seq);
        client.subscribe(scope, "delta", firstHandler);
        client.subscribe(scope, "delta", secondHandler);
        fake.emit(envelope(1));
        client.unsubscribe(scope, "delta", firstHandler);
        fake.emit(envelope(2));
        expect(first).toEqual([1]);
        expect(second).toEqual([1, 2]);
        expect(fake.subscriptions).toHaveLength(1);

        client.unsubscribe({ ...scope, id: "other" }, "delta", secondHandler);
        expect(fake.subscriptions).toHaveLength(1);
    });

    test("subscribe 返回的取消函数只关闭自己的订阅", () => {
        const fake = createFakeTransport();
        const client = createEventBusClient({ transport: fake.transport });
        const first: number[] = [];
        const second: number[] = [];
        const stopFirst = client.subscribe(scope, "delta", (event) => first.push(event.seq));
        client.subscribe(scope, "delta", (event) => second.push(event.seq));
        stopFirst();
        stopFirst();
        fake.emit(envelope(1));
        expect(first).toEqual([]);
        expect(second).toEqual([1]);
    });

    test("close 关闭全部订阅并清空游标", () => {
        const fake = createFakeTransport();
        const client = createEventBusClient({ transport: fake.transport });
        const received: number[] = [];
        client.subscribe(scope, "delta", (event) => received.push(event.seq));
        fake.emit(envelope(4));
        expect(client.getCursor(scope).seq).toBe(4);

        client.close();
        client.close();
        expect(fake.subscriptions).toHaveLength(0);
        fake.emit(envelope(5));
        expect(received).toEqual([4]);
        expect(client.getCursor(scope)).toEqual({ seq: 0 });
        expect(() => client.subscribe(scope, "delta", () => undefined)).toThrow("client is closed");
    });

    test("replaySince 在不支持的 transport 上明确 reject", async () => {
        const fake = createFakeTransport();
        const client = createEventBusClient({ transport: fake.transport });
        await expect(client.replaySince(scope, { seq: 3 })).rejects.toThrow("does not support replaySince");
    });

    test("replaySince 归一化游标后委托 transport", async () => {
        const calls: Array<{ scope: EventScope; cursor: EventCursor }> = [];
        const fake = createFakeTransport(async (target, cursor) => {
            calls.push({ scope: target, cursor });
        });
        const client = createEventBusClient({ transport: fake.transport });
        await client.replaySince(scope, { seq: -9 } as EventCursor);
        expect(calls).toEqual([{ scope, cursor: { seq: 0 } }]);
    });

    test("scope 校验拒绝空用户、空 domain 和非法字段", () => {
        const fake = createFakeTransport();
        const client = createEventBusClient({ transport: fake.transport });
        expect(() => client.subscribe({ user: "", domain: "task" }, "delta", () => undefined)).toThrow("scope.user");
        expect(() => client.subscribe({ user: "u", domain: " " }, "delta", () => undefined)).toThrow("scope.domain");
        expect(() => client.subscribe({ user: "u", domain: "task", id: 1 as unknown as string }, "delta", () => undefined)).toThrow("scope.id");
        expect(() => client.subscribe(scope, "", () => undefined)).toThrow("event type");
    });

    test("dedupCapacity 限制每个订阅的去重窗口", () => {
        const fake = createFakeTransport();
        const client = createEventBusClient({ transport: fake.transport, dedupCapacity: 2 });
        const received: string[] = [];
        client.subscribe(scope, "delta", (event) => received.push(event.eventId));
        fake.emit(envelope(1, "a"));
        fake.emit(envelope(2, "b"));
        fake.emit(envelope(3, "c"));
        fake.emit(envelope(1, "a"));
        expect(received).toEqual(["a", "b", "c", "a"]);
    });

    test("handler 内 client.close 使快照中的后续订阅失效且游标清空", () => {
        const { local, client } = createLocalClient();
        let lateCalls = 0;
        client.subscribe(scope, "delta", () => client.close());
        client.subscribe(scope, "delta", () => {
            lateCalls += 1;
        });
        local.publish(scope, "delta", {});
        expect(lateCalls).toBe(0);
        expect(client.getCursor(scope)).toEqual({ seq: 0 });
    });

    test("handler 内 unsubscribe 使快照中的目标订阅失效且不推进游标", () => {
        const { local, client } = createLocalClient();
        let lateCalls = 0;
        const secondHandler = () => {
            lateCalls += 1;
        };
        client.subscribe(scope, "delta", () => client.unsubscribe(scope, "delta", secondHandler));
        client.subscribe(scope, "delta", secondHandler);
        local.publish(scope, "delta", {});
        expect(lateCalls).toBe(0);
        expect(client.getCursor(scope).seq).toBe(1);
        client.close();
    });

    test("handler 内调用返回的取消函数使快照中的目标订阅失效", () => {
        const { local, client } = createLocalClient();
        let lateCalls = 0;
        let stopSecond = () => undefined;
        client.subscribe(scope, "delta", () => stopSecond());
        stopSecond = client.subscribe(scope, "delta", () => {
            lateCalls += 1;
        });
        local.publish(scope, "delta", {});
        expect(lateCalls).toBe(0);
        expect(client.getCursor(scope).seq).toBe(1);
        client.close();
    });
});
