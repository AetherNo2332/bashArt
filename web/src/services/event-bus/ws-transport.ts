import { EVENT_BUS_BACKOFF_BASE_MS, EVENT_BUS_BACKOFF_MAX_MS, EVENT_BUS_CONNECT_TIMEOUT_MS, EVENT_BUS_JITTER, EVENT_BUS_WS_HEARTBEAT_TIMEOUT_MS } from "./constants";
import type { SSEConnectionState } from "./sse-transport";

export type WebSocketLike = {
    readonly readyState: number;
    send(data: string): void;
    close(code?: number, reason?: string): void;
    onopen: (() => void) | null;
    onmessage: ((event: { data: unknown }) => void) | null;
    onclose: ((event: { code?: number }) => void) | null;
    onerror: (() => void) | null;
};

export type WSTransportOptions = {
    createSocket?: (url: string) => WebSocketLike;
    onSocket?: (socket: WebSocketLike) => void;
    heartbeatTimeoutMs?: number;
    connectTimeoutMs?: number;
    backoffBaseMs?: number;
    backoffMaxMs?: number;
    jitter?: number;
    schedule?: (callback: () => void, delay: number) => unknown;
    clear?: (timer: unknown) => void;
    now?: () => number;
    random?: () => number;
};

export type WSConnectRequest = {
    url: string;
    cursor?: string;
    signal?: AbortSignal;
    onOpen?(): void;
    onMessage(data: unknown): void;
    onReconnect?(send: (data: unknown) => void, cursor: string | undefined): void;
    onConnectionChange?(state: SSEConnectionState): void;
    onError?(error: unknown): void;
};

export type WSHandle = {
    send(data: unknown): void;
    close(): void;
    cursor(): string | undefined;
    setCursor(cursor: string | undefined): void;
};

function defaultCreateSocket(url: string): WebSocketLike {
    return new WebSocket(url) as unknown as WebSocketLike;
}

function detach(socket: WebSocketLike): void {
    socket.onopen = null;
    socket.onmessage = null;
    socket.onclose = null;
    socket.onerror = null;
}

export function createWSTransport(options: WSTransportOptions = {}): { connect(request: WSConnectRequest): WSHandle } {
    const createSocket = options.createSocket ?? defaultCreateSocket;
    const onSocket = options.onSocket;
    const heartbeatTimeoutMs = options.heartbeatTimeoutMs ?? EVENT_BUS_WS_HEARTBEAT_TIMEOUT_MS;
    // 建连超时默认与 watchdog 同源；显式 heartbeat 覆盖时仍沿用该覆盖值。
    const connectTimeoutMs = options.connectTimeoutMs ?? (options.heartbeatTimeoutMs ?? EVENT_BUS_CONNECT_TIMEOUT_MS);
    const backoffBaseMs = options.backoffBaseMs ?? EVENT_BUS_BACKOFF_BASE_MS;
    const backoffMaxMs = options.backoffMaxMs ?? EVENT_BUS_BACKOFF_MAX_MS;
    const jitter = typeof options.jitter === "number" && Number.isFinite(options.jitter) ? Math.min(1, Math.max(0, options.jitter)) : EVENT_BUS_JITTER;
    const schedule = options.schedule ?? ((callback, delay) => setTimeout(callback, delay));
    const clear = options.clear ?? ((timer) => clearTimeout(timer as ReturnType<typeof setTimeout>));
    const random = options.random ?? Math.random;

    return {
        connect(request: WSConnectRequest): WSHandle {
            let closed = false;
            let socket: WebSocketLike | undefined;
            let cursor = request.cursor ? request.cursor : undefined;
            let failures = 0;
            let hadOpen = false;
            let connectTimer: unknown;
            let heartbeatTimer: unknown;
            let retryTimer: unknown;

            const clearConnectTimer = () => {
                if (connectTimer === undefined) return;
                clear(connectTimer);
                connectTimer = undefined;
            };
            const clearHeartbeat = () => {
                if (heartbeatTimer === undefined) return;
                clear(heartbeatTimer);
                heartbeatTimer = undefined;
            };
            const clearRetry = () => {
                if (retryTimer === undefined) return;
                clear(retryTimer);
                retryTimer = undefined;
            };

            function removeAbortListener() {
                request.signal?.removeEventListener("abort", onExternalAbort);
            }

            function onExternalAbort() {
                shutdown();
            }

            function shutdown() {
                if (closed) return;
                closed = true;
                clearConnectTimer();
                clearHeartbeat();
                clearRetry();
                removeAbortListener();
                const active = socket;
                socket = undefined;
                if (active) {
                    detach(active);
                    try {
                        active.close();
                    } catch {
                        // Closing an already closed socket is a no-op for the caller.
                    }
                }
            }

            function scheduleReconnect() {
                if (closed) return;
                clearConnectTimer();
                clearHeartbeat();
                clearRetry();
                request.onConnectionChange?.("reconnecting");
                if (closed || request.signal?.aborted) return;
                const exponent = Math.min(Math.max(failures - 1, 0), 30);
                const base = Math.min(backoffMaxMs, backoffBaseMs * 2 ** exponent);
                const factor = 1 - jitter + random() * jitter * 2;
                retryTimer = schedule(
                    () => {
                        retryTimer = undefined;
                        connect();
                    },
                    Math.max(0, base * factor),
                );
            }

            function dropSocket(current: WebSocketLike) {
                if (socket === current) socket = undefined;
                detach(current);
                try {
                    current.close();
                } catch {
                    // Ignore a socket that is already closing.
                }
            }

            function failSocket(current: WebSocketLike) {
                if (closed || socket !== current) return;
                dropSocket(current);
                clearConnectTimer();
                clearHeartbeat();
                failures += 1;
                scheduleReconnect();
            }

            function armConnectTimeout(current: WebSocketLike) {
                clearConnectTimer();
                connectTimer = schedule(() => {
                    connectTimer = undefined;
                    if (closed || socket !== current) return;
                    failSocket(current);
                }, connectTimeoutMs);
            }

            function armHeartbeat() {
                clearHeartbeat();
                if (closed) return;
                heartbeatTimer = schedule(() => {
                    heartbeatTimer = undefined;
                    if (closed) return;
                    const active = socket;
                    if (active) {
                        dropSocket(active);
                        failures += 1;
                        scheduleReconnect();
                    }
                }, heartbeatTimeoutMs);
            }

            function serialize(data: unknown): string | undefined {
                if (typeof data === "string") return data;
                try {
                    return JSON.stringify(data);
                } catch {
                    return undefined;
                }
            }

            const send = (data: unknown) => {
                if (closed || !socket || socket.readyState !== 1) return;
                const payload = serialize(data);
                if (payload === undefined) return;
                try {
                    socket.send(payload);
                } catch {
                    // Sending is best effort: presence-like frames may be dropped.
                }
            };

            function connect() {
                if (closed) return;
                clearRetry();
                let current: WebSocketLike;
                try {
                    current = createSocket(request.url);
                } catch (error) {
                    failures += 1;
                    request.onError?.(error);
                    scheduleReconnect();
                    return;
                }
                socket = current;
                onSocket?.(current);
                armConnectTimeout(current);
                current.onopen = () => {
                    if (closed || socket !== current) return;
                    clearConnectTimer();
                    const reconnecting = hadOpen;
                    hadOpen = true;
                    failures = 0;
                    request.onConnectionChange?.("connected");
                    if (closed || socket !== current) return;
                    request.onOpen?.();
                    if (closed || socket !== current) return;
                    armHeartbeat();
                    if (reconnecting) request.onReconnect?.(send, cursor);
                };
                current.onmessage = (event) => {
                    if (closed || socket !== current) return;
                    failures = 0;
                    armHeartbeat();
                    request.onMessage(event.data);
                };
                current.onerror = () => {
                    failSocket(current);
                };
                current.onclose = (event) => {
                    if (closed || socket !== current) return;
                    socket = undefined;
                    clearConnectTimer();
                    clearHeartbeat();
                    if (event?.code === 1008) {
                        closed = true;
                        clearRetry();
                        removeAbortListener();
                        request.onConnectionChange?.("disconnected");
                        return;
                    }
                    failures += 1;
                    scheduleReconnect();
                };
            }

            if (request.signal) {
                if (request.signal.aborted) closed = true;
                else request.signal.addEventListener("abort", onExternalAbort, { once: true });
            }
            if (!closed) {
                request.onConnectionChange?.("connecting");
                if (!closed) connect();
            }

            return {
                send,
                close: shutdown,
                cursor: () => cursor,
                setCursor(value: string | undefined) {
                    cursor = value ? value : undefined;
                },
            };
        },
    };
}
