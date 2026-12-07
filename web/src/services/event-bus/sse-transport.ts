import { createSSEParser, type SSEMessage } from "./sse-parser";

export type SSEConnectionState = "connecting" | "connected" | "reconnecting" | "disconnected";

export type SSETransportOptions = {
    fetch?: typeof fetch;
    heartbeatTimeoutMs?: number;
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
    const heartbeatTimeoutMs = options.heartbeatTimeoutMs ?? 45_000;
    const maxRetries = typeof options.maxRetries === "number" && options.maxRetries >= 0 ? options.maxRetries : Number.POSITIVE_INFINITY;
    const backoffBaseMs = options.backoffBaseMs ?? 500;
    const backoffMaxMs = options.backoffMaxMs ?? 30_000;
    const jitter = typeof options.jitter === "number" && Number.isFinite(options.jitter) ? Math.min(1, Math.max(0, options.jitter)) : 0.2;
    const retryAfterCapMs = options.retryAfterCapMs ?? 300_000;
    const schedule = options.schedule ?? ((callback, delay) => setTimeout(callback, delay));
    const clear = options.clear ?? ((timer) => clearTimeout(timer as ReturnType<typeof setTimeout>));
    const now = options.now ?? Date.now;
    const random = options.random ?? Math.random;

    return {
        subscribe(request: SSESubscribeRequest): SSEHandle {
            let closed = false;
            let cursor = request.cursor ? request.cursor : undefined;
            let failures = 0;
            let attemptController: AbortController | undefined;
            let reader: ReadableStreamDefaultReader<Uint8Array> | undefined;
            let watchdogTimer: unknown;
            let retryTimer: unknown;

            const clearWatchdog = () => {
                if (watchdogTimer === undefined) return;
                clear(watchdogTimer);
                watchdogTimer = undefined;
            };
            const clearRetry = () => {
                if (retryTimer === undefined) return;
                clear(retryTimer);
                retryTimer = undefined;
            };

            function onExternalAbort() {
                shutdown();
            }

            function shutdown() {
                if (closed) return;
                closed = true;
                clearWatchdog();
                clearRetry();
                request.signal?.removeEventListener("abort", onExternalAbort);
                attemptController?.abort();
                const activeReader = reader;
                reader = undefined;
                if (activeReader) void activeReader.cancel().catch(() => undefined);
            }

            function stop(error: unknown) {
                if (closed) return;
                clearWatchdog();
                clearRetry();
                request.signal?.removeEventListener("abort", onExternalAbort);
                closed = true;
                attemptController?.abort();
                const activeReader = reader;
                reader = undefined;
                if (activeReader) void activeReader.cancel().catch(() => undefined);
                request.onConnectionChange?.("disconnected");
                request.onError?.(error);
            }

            function armWatchdog() {
                clearWatchdog();
                if (closed) return;
                watchdogTimer = schedule(() => {
                    watchdogTimer = undefined;
                    if (closed) return;
                    // Abort the attempt and cancel the body so a blocked read cannot keep the loop alive.
                    attemptController?.abort();
                    const activeReader = reader;
                    reader = undefined;
                    if (activeReader) void activeReader.cancel().catch(() => undefined);
                }, heartbeatTimeoutMs);
            }

            function scheduleReconnect(retryAfterMs: number) {
                if (closed) return;
                clearRetry();
                request.onConnectionChange?.("reconnecting");
                const exponent = Math.min(Math.max(failures - 1, 0), 30);
                const base = Math.min(backoffMaxMs, backoffBaseMs * 2 ** exponent);
                const factor = 1 - jitter + random() * jitter * 2;
                const delay = Math.max(0, retryAfterMs, base * factor);
                retryTimer = schedule(() => {
                    retryTimer = undefined;
                    void connect();
                }, delay);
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
                if (failures === 0) request.onConnectionChange?.("connecting");
                const attempt = new AbortController();
                attemptController = attempt;
                let retryAfterMs = 0;
                try {
                    const response = await fetchImpl(appendAfter(request.url, cursor), {
                        method: "GET",
                        headers: buildHeaders(request, cursor),
                        credentials: "include",
                        signal: attempt.signal,
                    });
                    if (closed || request.signal?.aborted) {
                        await cancelBody(response);
                        return;
                    }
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
                    reader = activeReader;
                    const parser = createSSEParser();
                    const decoder = new TextDecoder();
                    request.onConnectionChange?.("connected");
                    armWatchdog();
                    for (;;) {
                        if (closed || request.signal?.aborted) return;
                        const { value, done } = await activeReader.read();
                        if (closed || request.signal?.aborted) return;
                        if (done) {
                            dispatch(parser.push(decoder.decode()));
                            dispatch(parser.flush());
                            break;
                        }
                        if (value?.length) {
                            armWatchdog();
                            dispatch(parser.push(decoder.decode(value, { stream: true })));
                        }
                    }
                    throw new Error("SSE stream ended");
                } catch (error) {
                    if (closed || request.signal?.aborted) return;
                    if (error instanceof FatalStreamError) {
                        stop(error);
                        return;
                    }
                    failures += 1;
                    if (failures > maxRetries) {
                        stop(error);
                        return;
                    }
                    scheduleReconnect(retryAfterMs);
                } finally {
                    clearWatchdog();
                    if (attemptController === attempt) attemptController = undefined;
                    const activeReader = reader;
                    reader = undefined;
                    if (activeReader) void activeReader.cancel().catch(() => undefined);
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
