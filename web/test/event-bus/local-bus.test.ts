import { describe, expect, test } from "bun:test";
import { createLocalBus } from "@/services/event-bus/local-bus";
import type { EventEnvelope } from "@/lib/event-bus/contracts";

const scope = { user: "u", domain: "canvas", id: "c1", epoch: "1" };

describe("event-bus local bus", () => {
    test("按 scope 与 type 过滤，payload 原样传递", () => {
        const bus = createLocalBus();
        const received: EventEnvelope[] = [];
        const payload = { nodes: [1, 2] };
        bus.subscribe(scope, "delta", (event) => received.push(event));

        bus.publish({ ...scope, id: "other" }, "delta", payload);
        bus.publish({ ...scope, epoch: "2" }, "delta", payload);
        bus.publish(scope, "other", payload);
        expect(received).toHaveLength(0);

        bus.publish(scope, "delta", payload);
        expect(received).toHaveLength(1);
        expect(received[0].payload).toBe(payload);
        expect(received[0].type).toBe("delta");
        expect(received[0].seq).toBe(4);
    });

    test("idFactory 注入 eventId，seq 从 1 递增", () => {
        let nextId = 0;
        const bus = createLocalBus({ now: () => 1000, idFactory: () => `event-${++nextId}` });
        const received: EventEnvelope[] = [];
        bus.subscribe(scope, "delta", (event) => received.push(event));
        bus.publish(scope, "delta", "a");
        bus.publish(scope, "delta", "b");
        expect(received.map((event) => event.eventId)).toEqual(["event-1", "event-2"]);
        expect(received.map((event) => event.seq)).toEqual([1, 2]);
    });

    test("默认 eventId 含时间戳与递增序号", () => {
        const bus = createLocalBus({ now: () => 1234 });
        const received: EventEnvelope[] = [];
        bus.subscribe(scope, "delta", (event) => received.push(event));
        bus.publish(scope, "delta", 1);
        bus.publish(scope, "delta", 2);
        expect(received.map((event) => event.eventId)).toEqual(["local-1234-1", "local-1234-2"]);
    });

    test("取消订阅只移除对应 handler", () => {
        const bus = createLocalBus();
        const first: unknown[] = [];
        const second: unknown[] = [];
        const stopFirst = bus.subscribe(scope, "delta", (event) => first.push(event.payload));
        bus.subscribe(scope, "delta", (event) => second.push(event.payload));
        bus.publish(scope, "delta", 1);
        stopFirst();
        stopFirst();
        bus.publish(scope, "delta", 2);
        expect(first).toEqual([1]);
        expect(second).toEqual([1, 2]);
    });

    test("clear 清空全部监听", () => {
        const bus = createLocalBus();
        const received: unknown[] = [];
        bus.subscribe(scope, "delta", (event) => received.push(event.payload));
        bus.subscribe({ ...scope, id: "c2" }, "delta", (event) => received.push(event.payload));
        bus.clear();
        bus.publish(scope, "delta", 1);
        bus.publish({ ...scope, id: "c2" }, "delta", 2);
        expect(received).toEqual([]);
    });
});
