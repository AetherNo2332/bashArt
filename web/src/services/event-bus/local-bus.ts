/**
 * Same-tab local bus for UI notifications only. It is not a reliable delivery
 * channel across tabs, workers or processes, and must never be presented as an
 * SSE/WS replacement. Durable state always belongs to the server.
 */
import type { EventEnvelope, EventHandler, EventScope } from "@/lib/event-bus/contracts";
import { scopeKey } from "@/lib/event-bus/scope";

export type LocalBusOptions = {
    now?: () => number;
    idFactory?: () => string;
};

export type LocalBus = {
    publish<T>(scope: EventScope, type: string, payload: T): void;
    subscribe<T>(scope: EventScope, type: string, handler: EventHandler<T>): () => void;
    clear(): void;
};

function listenerKey(scope: EventScope, type: string): string {
    return JSON.stringify([scopeKey(scope), type]);
}

export function createLocalBus(options: LocalBusOptions = {}): LocalBus {
    const now = options.now ?? Date.now;
    const listeners = new Map<string, Set<EventHandler>>();
    let sequence = 0;

    return {
        publish<T>(scope: EventScope, type: string, payload: T): void {
            sequence += 1;
            const event: EventEnvelope<T> = {
                eventId: options.idFactory ? options.idFactory() : `local-${now()}-${sequence}`,
                type,
                scope,
                seq: sequence,
                payload,
            };
            const handlers = listeners.get(listenerKey(scope, type));
            if (!handlers) return;
            for (const handler of [...handlers]) handler(event as EventEnvelope);
        },
        subscribe<T>(scope: EventScope, type: string, handler: EventHandler<T>): () => void {
            const key = listenerKey(scope, type);
            let handlers = listeners.get(key);
            if (!handlers) {
                handlers = new Set<EventHandler>();
                listeners.set(key, handlers);
            }
            const entry = handler as EventHandler;
            handlers.add(entry);
            return () => {
                const current = listeners.get(key);
                if (!current) return;
                current.delete(entry);
                if (current.size === 0) listeners.delete(key);
            };
        },
        clear(): void {
            listeners.clear();
        },
    };
}
