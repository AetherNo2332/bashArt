export type EventScope = {
    user: string;
    domain: string;
    id?: string;
    epoch?: string;
};

export type EventEnvelope<T = unknown> = {
    eventId: string;
    type: string;
    scope: EventScope;
    seq: number;
    revision?: number;
    payload: T;
};

export type EventCursor = {
    seq: number;
    revision?: number;
    eventId?: string;
};

export type EventHandler<T = unknown> = (event: EventEnvelope<T>) => void;

export interface EventBusClient {
    subscribe<T>(scope: EventScope, type: string, handler: EventHandler<T>): () => void;
    unsubscribe<T>(scope: EventScope, type: string, handler: EventHandler<T>): void;
    replaySince(scope: EventScope, cursor: EventCursor): Promise<void>;
    getCursor(scope: EventScope): EventCursor;
    close(): void;
}
