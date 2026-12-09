import { EVENT_BUS_BACKOFF_BASE_MS, EVENT_BUS_BACKOFF_MAX_MS, EVENT_BUS_CONNECT_TIMEOUT_MS, EVENT_BUS_JITTER, EVENT_BUS_RETRY_AFTER_CAP_MS, EVENT_BUS_SSE_HEARTBEAT_TIMEOUT_MS } from "./constants";
import { createSSEParser, type SSEMessage } from "./sse-parser";

export type SSEConnectionState = "connecting" | "connected" | "reconnecting" | "disconnected";

export type SSETransportOptions = {
    fetch?: typeof fetch;
    heartbeatTimeoutMs?: number;
    connectTimeoutMs?: number;
    maxRetries?: number;
    backoffBaseMs?: number;
    backoffMaxMs?: number;
    jitter?: number;
    retryAfterCapMs?: number;
    schedule?: (callback: () => void, delay: number) => unknown;
    clear?: (timer: unknown) => void;
    now?: () => number;
    random?: () => number;
};

export type SSESubscribeRequest = {
    url: string;
    cursor?: string;
    headers?: Record<string, string>;
    signal?: AbortSignal;
    onMessage(message: SSEMessage): void;
    onConnectionChange?(state: SSEConnectionState): void;
    onError?(error: unknown): void;
};

export type SSEHandle = { close(): void; cursor(): string | undefined };

type Attempt = {
    controller: AbortController;
    reader?: ReadableStreamDefaultReader<Uint8Array>;
    connectTimer?: unknown;
    watchdogTimer?: unknown;
};

class FatalStreamError extends Error {
    constructor(message: string) {
        super(message);
        this.name = "FatalStreamError";
    }
}

function appendAfter(url: string, cursor: string | undefined): string {
    if (!cursor) return url;
    const hashIndex = url.indexOf("#");
    const hash = hashIndex >= 0 ? url.slice(hashIndex) : "";
    const withoutHash = hashIndex >= 0 ? url.slice(0, hashIndex) : url;
    const queryIndex = withoutHash.indexOf("?");
    const path = queryIndex >= 0 ? withoutHash.slice(0, queryIndex) : withoutHash;
    const params = new URLSearchParams(queryIndex >= 0 ? withoutHash.slice(queryIndex + 1) : "");
    params.set("after", cursor);
    return `${path}?${params.toString()}${hash}`;
}

function parseRetryAfter(value: string | null, currentTime: number): number {
    if (!value) return 0;
    const trimmed = value.trim();
    if (/^\d+(?:\.\d+)?$/.test(trimmed)) return Math.max(0, Number(trimmed) * 1000);
    const timestamp = Date.parse(trimmed);
    return Number.isFinite(timestamp) ? Math.max(0, timestamp - currentTime) : 0;
}

function buildHeaders(request: SSESubscribeRequest, cursor: string | undefined): Record<string, string> {
    const headers: Record<string, string> = {};
    for (const [name, value] of Object.entries(request.headers ?? {})) {
        const lower = name.toLowerCase();
        if (lower === "accept" || lower === "last-event-id") continue;
        headers[name] = value;
    }
    headers.Accept = "text/event-stream";
    if (cursor) headers["Last-Event-ID"] = cursor;
    return headers;
}

async function cancelBody(response: Response): Promise<void> {
    try {
        await response.body?.cancel();
    } catch {
        // The body may already be locked or aborted; nothing else to clean up.
    }
}

export function createSSETransport(options: SSETransportOptions = {}): { subscribe(request: SSESubscribeRequest): SSEHandle } {
    const fetchImpl = options.fetch ?? fetch;
    const heartbeatTimeoutMs = options.heartbeatTimeoutMs ?? EVENT_BUS_SSE_HEARTBEAT_TIMEOUT_MS;
    // 建连超时默认与 watchdog 同源；显式 heartbeat 覆盖时仍沿用该覆盖值。
    const connectTimeoutMs = options.connectTimeoutMs ?? (options.heartbeatTimeoutMs ?? EVENT_BUS_CONNECT_TIMEOUT_MS);
    const maxRetries = typeof options.maxRetries === "number" && options.maxRetries >= 0 ? options.maxRetries : Number.POSITIVE_INFINITY;
    const backoffBaseMs = options.backoffBaseMs ?? EVENT_BUS_BACKOFF_BASE_MS;
    const backoffMaxMs = options.backoffMaxMs ?? EVENT_BUS_BACKOFF_MAX_MS;
    const jitter = typeof options.jitter === "number" && Number.isFinite(options.jitter) ? Math.min(1, Math.max(0, options.jitter)) : EVENT_BUS_JITTER;
    const retryAfterCapMs = options.retryAfterCapMs ?? EVENT_BUS_RETRY_AFTER_CAP_MS;
    const schedule = options.schedule ?? ((callback, delay) => setTimeout(callback, delay));
    const clear = options.clear ?? ((timer) => clearTimeout(timer as ReturnType<typeof setTimeout>));
    const now = options.now ?? Date.now;
    const random = options.random ?? Math.random;

    return {
        subscribe(request: SSESubscribeRequest): SSEHandle {
            let closed = false;
            let cursor = request.cursor ? request.cursor : undefined;
            let failures = 0;
            let currentAttempt: Attempt | undefined;
            let retryTimer: unknown;

            const clearRetry = () => {
                if (retryTimer === undefined) return;
                clear(retryTimer);
                retryTimer = undefined;
            };
            const clearConnectTimer = (attempt: Attempt) => {
                if (attempt.connectTimer === undefined) return;
                clear(attempt.connectTimer);
                attempt.connectTimer = undefined;
            };
            const clearWatchdog = (attempt: Attempt) => {
                if (attempt.watchdogTimer === undefined) return;
                clear(attempt.watchdogTimer);
                attempt.watchdogTimer = undefined;
            };
            const cancelReader = (attempt: Attempt) => {
                const reader = attempt.reader;
                attempt.reader = undefined;
                if (reader) void reader.cancel().catch(() => undefined);
            };
            const isActive = (attempt: Attempt) => !closed && !request.signal?.aborted && currentAttempt === attempt && !attempt.controller.signal.aborted;

            function removeAbortListener() {
                request.signal?.removeEventListener("abort", onExternalAbort);
            }

            function onExternalAbort() {
                shutdown();
            }

            function shutdown() {
                if (closed) return;
                closed = true;
                clearRetry();
                const attempt = currentAttempt;
                currentAttempt = undefined;
                if (attempt) {
                    clearConnectTimer(attempt);
                    clearWatchdog(attempt);
                    attempt.controller.abort();
                    cancelReader(attempt);
                }
                removeAbortListener();
            }

            function disconnect(error: unknown) {
                if (closed) return;
                closed = true;
                clearRetry();
                const attempt = currentAttempt;
                currentAttempt = undefined;
                if (attempt) {
                    clearConnectTimer(attempt);
                    clearWatchdog(attempt);
                    attempt.controller.abort();
                    cancelReader(attempt);
                }
                removeAbortListener();
                request.onConnectionChange?.("disconnected");
                request.onError?.(error);
            }

            function scheduleReconnect(retryAfterMs: number) {
                if (closed) return;
                clearRetry();
                request.onConnectionChange?.("reconnecting");
                if (closed || request.signal?.aborted) return;
                const exponent = Math.min(Math.max(failures - 1, 0), 30);
                const base = Math.min(backoffMaxMs, backoffBaseMs * 2 ** exponent);
                const factor = 1 - jitter + random() * jitter * 2;
                const delay = Math.max(0, retryAfterMs, base * factor);
                retryTimer = schedule(() => {
                    retryTimer = undefined;
                    void connect();
                }, delay);
            }

            function failAttempt(attempt: Attempt, error: unknown, retryAfterMs: number) {
                if (!isActive(attempt)) return;
                clearConnectTimer(attempt);
                clearWatchdog(attempt);
                currentAttempt = undefined;
                attempt.controller.abort();
                cancelReader(attempt);
                failures += 1;
                if (failures > maxRetries) {
                    disconnect(error);
                    return;
                }
                scheduleReconnect(retryAfterMs);
            }

            function armConnectTimeout(attempt: Attempt) {
                clearConnectTimer(attempt);
                attempt.connectTimer = schedule(() => {
                    attempt.connectTimer = undefined;
                    if (!isActive(attempt)) return;
                    failAttempt(attempt, new Error("SSE connect timeout"), 0);
                }, connectTimeoutMs);
            }

            function armWatchdog(attempt: Attempt) {
                clearWatchdog(attempt);
                if (!isActive(attempt)) return;
                attempt.watchdogTimer = schedule(() => {
                    attempt.watchdogTimer = undefined;
                    if (!isActive(attempt)) return;
                    failAttempt(attempt, new Error("SSE heartbeat timeout"), 0);
                }, heartbeatTimeoutMs);
            }

            function dispatch(messages: SSEMessage[]) {
                for (const message of messages) {
                    if (closed || request.signal?.aborted) return;
                    if (message.id) cursor = message.id;
                    failures = 0;
                    request.onMessage(message);
                }
            }

            async function connect(): Promise<void> {
                if (closed || request.signal?.aborted) return;
                clearRetry();
                if (failures === 0) {
                    request.onConnectionChange?.("connecting");
                    // The callback may synchronously abort the external signal or close this handle.
                    if (closed || request.signal?.aborted) return;
                }
                const attempt: Attempt = { controller: new AbortController() };
                currentAttempt = attempt;
                let retryAfterMs = 0;
                armConnectTimeout(attempt);
                try {
                    const response = await fetchImpl(appendAfter(request.url, cursor), {
                        method: "GET",
                        headers: buildHeaders(request, cursor),
                        credentials: "include",
                        signal: attempt.controller.signal,
                    });
                    if (!isActive(attempt)) {
                        await cancelBody(response);
                        return;
                    }
                    clearConnectTimer(attempt);
                    if (!response.ok) {
                        retryAfterMs = parseRetryAfter(response.headers.get("retry-after"), now());
                        await cancelBody(response);
                        if (retryAfterMs > retryAfterCapMs) throw new FatalStreamError(`SSE retry-after exceeds ${retryAfterCapMs}ms`);
                        if (response.status !== 408 && response.status !== 429 && !(response.status >= 500 && response.status <= 599)) {
                            throw new FatalStreamError(`SSE request failed with status ${response.status}`);
                        }
                        throw new Error(`SSE request failed with status ${response.status}`);
                    }
                    const contentType = (response.headers.get("content-type") ?? "").toLowerCase();
                    if (!contentType.includes("text/event-stream")) {
                        await cancelBody(response);
                        throw new FatalStreamError("SSE response is not an event stream");
                    }
                    if (!response.body) {
                        await cancelBody(response);
                        throw new FatalStreamError("SSE response has no body");
                    }
                    const activeReader = response.body.getReader();
                    attempt.reader = activeReader;
                    const parser = createSSEParser();
                    const decoder = new TextDecoder();
                    request.onConnectionChange?.("connected");
                    armWatchdog(attempt);
                    for (;;) {
                        if (!isActive(attempt)) return;
                        const { value, done } = await activeReader.read();
                        if (!isActive(attempt)) return;
                        if (done) {
                            dispatch(parser.push(decoder.decode()));
                            dispatch(parser.flush());
                            break;
                        }
                        if (value?.length) {
                            armWatchdog(attempt);
                            dispatch(parser.push(decoder.decode(value, { stream: true })));
                        }
                    }
                    throw new Error("SSE stream ended");
                } catch (error) {
                    if (!isActive(attempt)) return;
                    if (error instanceof FatalStreamError) {
                        disconnect(error);
                        return;
                    }
                    failAttempt(attempt, error, retryAfterMs);
                } finally {
                    clearConnectTimer(attempt);
                    clearWatchdog(attempt);
                    if (currentAttempt === attempt) currentAttempt = undefined;
                    cancelReader(attempt);
                }
            }

            if (request.signal) {
                if (request.signal.aborted) closed = true;
                else request.signal.addEventListener("abort", onExternalAbort, { once: true });
            }
            if (!closed) void connect();

            return {
                close: shutdown,
                cursor: () => cursor,
            };
        },
    };
}
