import { cursorFromEnvelope, mergeCursorMax, normalizeCursor } from "@/lib/event-bus/cursor";
import { DedupWindow } from "@/lib/event-bus/dedup";
import { isSameScope, scopeKey, type EpochGuard } from "@/lib/event-bus/scope";
import type { EventBusClient, EventCursor, EventEnvelope, EventHandler, EventScope } from "@/lib/event-bus/contracts";

export * from "@/lib/event-bus/contracts";
export * from "@/lib/event-bus/scope";
export * from "@/lib/event-bus/cursor";
export * from "@/lib/event-bus/dedup";
export * from "./constants";
export * from "./sse-parser";
export * from "./sse-transport";
export * from "./ws-transport";
export * from "./local-bus";

export type EventBusTransport = {
    kind: "sse" | "ws" | "local";
    subscribe(scope: EventScope, type: string, handler: EventHandler): { close(): void };
    replaySince?(scope: EventScope, cursor: EventCursor): Promise<void>;
};

export type EventBusClientOptions = {
    transport: EventBusTransport;
    epochGuard?: EpochGuard;
    dedupCapacity?: number;
};

type SubscriptionRecord = {
    key: string;
    type: string;
    handler: EventHandler;
    dedup: DedupWindow;
    state: { active: boolean };
    close: () => void;
};

function assertScope(scope: EventScope): void {
    if (!scope || typeof scope !== "object") throw new Error("event-bus: scope is required");
    if (typeof scope.user !== "string" || !scope.user.trim()) throw new Error("event-bus: scope.user is required");
    if (typeof scope.domain !== "string" || !scope.domain.trim()) throw new Error("event-bus: scope.domain is required");
    if (scope.id !== undefined && typeof scope.id !== "string") throw new Error("event-bus: scope.id must be a string");
    if (scope.epoch !== undefined && typeof scope.epoch !== "string") throw new Error("event-bus: scope.epoch must be a string");
}

function assertType(type: string): void {
    if (typeof type !== "string" || !type.trim()) throw new Error("event-bus: event type is required");
}

export function createEventBusClient(options: EventBusClientOptions): EventBusClient {
    const { transport, epochGuard, dedupCapacity } = options;
    const cursors = new Map<string, EventCursor>();
    const subscriptions = new Set<SubscriptionRecord>();
    let closed = false;

    const assertOpen = () => {
        if (closed) throw new Error("event-bus: client is closed");
    };

    const storeCursor = (key: string, cursor: EventCursor) => {
        cursors.set(key, mergeCursorMax(cursors.get(key) ?? { seq: 0 }, cursor));
    };

    return {
        subscribe<T>(scope: EventScope, type: string, handler: EventHandler<T>): () => void {
            assertOpen();
            assertScope(scope);
            assertType(type);
            if (typeof handler !== "function") throw new Error("event-bus: handler must be a function");
            const key = scopeKey(scope);
            const dedup = new DedupWindow(dedupCapacity);
            const state = { active: true };
            const deliver = (event: EventEnvelope) => {
                if (closed || !state.active) return;
                if (!isSameScope(scope, event.scope)) return;
                if (!dedup.accept(event.eventId)) return;
                storeCursor(key, cursorFromEnvelope(event));
                handler(event as EventEnvelope<T>);
            };
            const guarded = epochGuard ? epochGuard.wrap(deliver) : deliver;
            const subscription = transport.subscribe(scope, type, guarded);
            const record: SubscriptionRecord = {
                key,
                type,
                handler: handler as EventHandler,
                dedup,
                state,
                close: () => subscription.close(),
            };
            subscriptions.add(record);
            return () => {
                if (!record.state.active) return;
                record.state.active = false;
                subscriptions.delete(record);
                record.close();
            };
        },
        unsubscribe<T>(scope: EventScope, type: string, handler: EventHandler<T>): void {
            assertScope(scope);
            assertType(type);
            const key = scopeKey(scope);
            const target = handler as EventHandler;
            for (const record of [...subscriptions]) {
                if (record.key !== key || record.type !== type || record.handler !== target) continue;
                if (!record.state.active) continue;
                record.state.active = false;
                subscriptions.delete(record);
                record.close();
            }
        },
        async replaySince(scope: EventScope, cursor: EventCursor): Promise<void> {
            assertOpen();
            assertScope(scope);
            if (!transport.replaySince) throw new Error("event-bus: transport does not support replaySince");
            await transport.replaySince(scope, normalizeCursor(cursor));
        },
        getCursor(scope: EventScope): EventCursor {
            assertScope(scope);
            const cursor = cursors.get(scopeKey(scope));
            return cursor ? { ...cursor } : { seq: 0 };
        },
        close(): void {
            if (closed) return;
            closed = true;
            for (const record of subscriptions) record.state.active = false;
            for (const record of subscriptions) {
                record.dedup.clear();
                record.close();
            }
            subscriptions.clear();
            cursors.clear();
        },
    };
}
