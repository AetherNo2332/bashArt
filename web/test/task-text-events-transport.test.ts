import { afterEach, beforeEach, describe, expect, test } from "bun:test";

import { apiClient } from "../src/services/api/request";
import { waitForGenerationTask, type GenerationTask } from "../src/services/api/task-center";

const originalWindow = globalThis.window;
const originalFetch = globalThis.fetch;
const originalAdapter = apiClient.defaults.adapter;

type FetchCall = { url: string; init: RequestInit };

function runningTask(overrides: Partial<GenerationTask> = {}): GenerationTask {
    return {
        id: "task-1",
        type: "canvas_text",
        status: "running",
        prompt: "",
        attempts: 1,
        createdAt: "2026-12-08T00:00:00.000Z",
        updatedAt: "2026-12-08T00:00:00.000Z",
        ...overrides,
    };
}

function sseResponse(body: string): Response {
    return new Response(body, { status: 200, headers: { "content-type": "text/event-stream" } });
}

function fetchRecorder(factory: (call: number) => Response | Promise<Response>) {
    const calls: FetchCall[] = [];
    const fetchImpl = (async (input: string | URL | Request, init?: RequestInit) => {
        calls.push({ url: String(input), init: init ?? {} });
        return factory(calls.length);
    }) as unknown as typeof fetch;
    return { fetchImpl, calls };
}

function header(init: RequestInit, name: string) {
    const headers = (init.headers ?? {}) as Record<string, string>;
    const key = Object.keys(headers).find((entry) => entry.toLowerCase() === name.toLowerCase());
    return key ? headers[key] : undefined;
}

function succeedWith(task: GenerationTask) {
    apiClient.defaults.adapter = async (config) => ({
        config,
        status: 200,
        statusText: "",
        headers: {},
        data: { code: 0, data: task, msg: "ok" },
    });
}

beforeEach(() => {
    Object.defineProperty(globalThis, "window", {
        configurable: true,
        value: Object.assign(new EventTarget(), {
            setTimeout,
            clearTimeout,
            localStorage: { getItem: () => "fixture" },
        }),
    });
});

afterEach(() => {
    globalThis.fetch = originalFetch;
    apiClient.defaults.adapter = originalAdapter;
    if (originalWindow === undefined) delete (globalThis as { window?: unknown }).window;
    else
        Object.defineProperty(globalThis, "window", {
            configurable: true,
            value: originalWindow,
        });
});

describe("task text SSE via event-bus transport", () => {
    test("keeps the ?after cursor contract, strips Last-Event-ID and deduplicates replayed deltas", async () => {
        const task = runningTask();
        const texts: string[] = [];
        const updates: string[] = [];
        const wallet: string[] = [];
        window.addEventListener("wallet:updated", () => wallet.push("updated"));
        succeedWith({ ...task, status: "succeeded" });
        const { fetchImpl, calls } = fetchRecorder((call) =>
            sseResponse(
                call === 1
                    ? 'id: 1\nevent: delta\ndata: {"sequence":1,"content":"你"}\n\nevent: progress\ndata: {"status":"running","stage":"生成中","progress":40}\n\n'
                    : 'id: 1\nevent: delta\ndata: {"sequence":1,"content":"你"}\n\nid: 2\nevent: delta\ndata: {"sequence":2,"content":"好"}\n\nevent: terminal\ndata: {"finalText":"你好"}\n\n',
            ),
        );
        globalThis.fetch = fetchImpl;

        const result = await waitForGenerationTask(task.id, {
            initialTask: task,
            useTextEvents: true,
            intervalMs: 5,
            timeoutMs: 1000,
            onTextDelta: (text) => texts.push(text),
            onTaskUpdate: (next) => updates.push(`${next.status}:${next.stage ?? ""}:${next.progress ?? ""}`),
        });

        expect(result.status).toBe("succeeded");
        expect(calls.map((call) => call.url)).toEqual(["/api/tasks/task-1/text-events", "/api/tasks/task-1/text-events?after=1"]);
        for (const call of calls) {
            expect(header(call.init, "Accept")).toBe("text/event-stream");
            expect(header(call.init, "Last-Event-ID")).toBeUndefined();
            expect(call.init.credentials).toBe("include");
        }
        expect(texts).toEqual(["你", "你好"]);
        expect(updates).toContain("running:生成中:40");
        expect(wallet).toEqual(["updated"]);
    });

    test("terminal closes the stream before the authoritative task GET completes", async () => {
        const task = runningTask();
        let streamCalls = 0;
        let queryCalls = 0;
        apiClient.defaults.adapter = async (config) => {
            queryCalls += 1;
            await new Promise((resolve) => setTimeout(resolve, 40));
            return { config, status: 200, statusText: "", headers: {}, data: { code: 0, data: { ...task, status: "succeeded" }, msg: "ok" } };
        };
        globalThis.fetch = (async () => {
            streamCalls += 1;
            return streamCalls === 1 ? sseResponse('event: terminal\ndata: {"finalText":"done"}\n\n') : new Response("temporarily unavailable", { status: 503 });
        }) as typeof fetch;

        const result = await waitForGenerationTask(task.id, { initialTask: task, useTextEvents: true, intervalMs: 5, timeoutMs: 1000 });

        expect(result.status).toBe("succeeded");
        expect(streamCalls).toBe(1);
        expect(queryCalls).toBe(1);
    });

    test("a terminal frame whose authoritative task is still running resumes listening", async () => {
        const task = runningTask();
        let streamCalls = 0;
        let queryCalls = 0;
        apiClient.defaults.adapter = async (config) => {
            queryCalls += 1;
            return { config, status: 200, statusText: "", headers: {}, data: { code: 0, data: queryCalls === 1 ? task : { ...task, status: "succeeded" }, msg: "ok" } };
        };
        globalThis.fetch = (async () => {
            streamCalls += 1;
            return sseResponse('event: terminal\ndata: {"finalText":"done"}\n\n');
        }) as typeof fetch;

        const result = await waitForGenerationTask(task.id, { initialTask: task, useTextEvents: true, intervalMs: 5, timeoutMs: 1000 });

        expect(result.status).toBe("succeeded");
        expect(streamCalls).toBe(2);
        expect(queryCalls).toBe(2);
    });

    test("abort triggered by the initial task update never opens a stream", async () => {
        const controller = new AbortController();
        let streamCalls = 0;
        apiClient.defaults.adapter = async (config) => ({ config, status: 200, statusText: "", headers: {}, data: { code: 0, data: runningTask(), msg: "ok" } });
        globalThis.fetch = (async () => {
            streamCalls += 1;
            return sseResponse("");
        }) as typeof fetch;

        const error = await waitForGenerationTask("task-1", {
            signal: controller.signal,
            useTextEvents: true,
            intervalMs: 5,
            timeoutMs: 50,
            onTaskUpdate() {
                controller.abort();
            },
        }).catch((reason: unknown) => reason);

        expect(error).toMatchObject({ name: "AbortError" });
        expect(streamCalls).toBe(0);
    });

    test("agent text streams replay from an empty text even when the task carries a draft", async () => {
        const task = runningTask({ type: "agent_text", textDraft: "旧草稿" });
        const texts: string[] = [];
        succeedWith({ ...task, status: "succeeded" });
        const { fetchImpl, calls } = fetchRecorder(() => sseResponse('event: delta\ndata: {"sequence":1,"content":"新"}\n\nevent: terminal\ndata: {"finalText":"新"}\n\n'));
        globalThis.fetch = fetchImpl;

        await waitForGenerationTask(task.id, {
            initialTask: task,
            textEventsSource: "agent",
            useTextEvents: true,
            timeoutMs: 1000,
            onTextDelta: (text) => texts.push(text),
        });

        expect(calls.map((call) => call.url)).toEqual(["/api/agent/runs/task-1/events"]);
        expect(texts).toEqual(["新"]);
    });

    test("non-2xx responses stay fatal and keep the backend message", async () => {
        const { fetchImpl, calls } = fetchRecorder(() => new Response(JSON.stringify({ msg: "登录已过期" }), { status: 401, headers: { "content-type": "application/json" } }));
        globalThis.fetch = fetchImpl;

        const error = await waitForGenerationTask("task-1", { initialTask: runningTask(), useTextEvents: true, intervalMs: 5, timeoutMs: 1000 }).catch((reason: unknown) => reason);

        expect(error).toMatchObject({ name: "TaskTextStreamFatalError", message: "登录已过期" });
        expect(calls).toHaveLength(1);
    });

    test("retryable-looking 5xx responses are fatal for task text streams", async () => {
        const { fetchImpl, calls } = fetchRecorder(() => new Response("upstream unavailable", { status: 503 }));
        globalThis.fetch = fetchImpl;

        const error = await waitForGenerationTask("task-1", { initialTask: runningTask(), useTextEvents: true, intervalMs: 5, timeoutMs: 1000 }).catch((reason: unknown) => reason);

        expect(error).toMatchObject({ name: "TaskTextStreamFatalError", message: "任务文本流请求失败（HTTP 503）" });
        expect(calls).toHaveLength(1);
    });

    test("a JSON response on the stream path is fatal", async () => {
        const { fetchImpl, calls } = fetchRecorder(() => new Response("{}", { status: 200, headers: { "content-type": "application/json" } }));
        globalThis.fetch = fetchImpl;

        const error = await waitForGenerationTask("task-1", { initialTask: runningTask(), useTextEvents: true, intervalMs: 5, timeoutMs: 1000 }).catch((reason: unknown) => reason);

        expect(error).toMatchObject({ name: "TaskTextStreamFatalError", message: "任务文本流接口未返回事件流，请检查后端地址和反向代理配置" });
        expect(calls).toHaveLength(1);
    });

    test("streams that keep ending without terminal retry until the overall timeout", async () => {
        const { fetchImpl, calls } = fetchRecorder(() => sseResponse(""));
        globalThis.fetch = fetchImpl;

        const error = await waitForGenerationTask("task-1", { initialTask: runningTask(), useTextEvents: true, intervalMs: 5, timeoutMs: 200 }).catch((reason: unknown) => reason);

        expect(error).toMatchObject({ message: "任务文本流同步失败：任务文本流连接提前结束" });
        expect(calls.length).toBeGreaterThanOrEqual(2);
    });

    test("a late failure from an aborted attempt cannot replace the current attempt message", async () => {
        const nativeSetTimeout = globalThis.setTimeout;
        let acceleratedConnectTimeout = false;
        let rejectLate!: (error: Error) => void;
        const late = new Promise<Response>((_resolve, reject) => {
            rejectLate = reject;
        });
        let streamCalls = 0;
        // Accelerate only the first transport connect timeout so attempt 2 can start
        // before attempt 1's fetch settles.
        globalThis.setTimeout = ((fn: TimerHandler, ms?: number, ...args: unknown[]) => {
            if (ms === 45_000 && !acceleratedConnectTimeout) {
                acceleratedConnectTimeout = true;
                return nativeSetTimeout(fn, 0, ...args);
            }
            return nativeSetTimeout(fn, ms, ...args);
        }) as typeof setTimeout;
        globalThis.fetch = (async () => {
            streamCalls += 1;
            if (streamCalls === 1) return late;
            if (streamCalls === 2) nativeSetTimeout(() => rejectLate(new Error("late network failure")), 1);
            return sseResponse("");
        }) as typeof fetch;
        try {
            const error = await waitForGenerationTask("task-1", { initialTask: runningTask(), useTextEvents: true, intervalMs: 5, timeoutMs: 200 }).catch((reason: unknown) => reason);

            expect(error).toMatchObject({ message: "任务文本流同步失败：任务文本流连接提前结束" });
            expect(streamCalls).toBeGreaterThanOrEqual(2);
        } finally {
            globalThis.setTimeout = nativeSetTimeout;
        }
    });

    test("network failures keep their own message until the overall timeout", async () => {
        globalThis.fetch = (async () => {
            throw new Error("network down");
        }) as typeof fetch;

        const error = await waitForGenerationTask("task-1", { initialTask: runningTask(), useTextEvents: true, intervalMs: 5, timeoutMs: 200 }).catch((reason: unknown) => reason);

        expect(error).toMatchObject({ message: "任务文本流同步失败：network down" });
    });

    test("backend error events survive reconnects in the timeout message", async () => {
        const { fetchImpl } = fetchRecorder(() => sseResponse('event: error\ndata: {"message":"后台文本流不可用"}\n\n'));
        globalThis.fetch = fetchImpl;

        const error = await waitForGenerationTask("task-1", { initialTask: runningTask(), useTextEvents: true, intervalMs: 5, timeoutMs: 200 }).catch((reason: unknown) => reason);

        expect(error).toMatchObject({ message: "任务文本流同步失败：后台文本流不可用" });
    });

    test("aborting the wait stops the stream without cancelling the task", async () => {
        const controller = new AbortController();
        let fetched!: () => void;
        const started = new Promise<void>((resolve) => {
            fetched = resolve;
        });
        globalThis.fetch = (async () => {
            fetched();
            return new Response(new ReadableStream<Uint8Array>({ start() {} }), { status: 200, headers: { "content-type": "text/event-stream" } });
        }) as typeof fetch;

        const pending = waitForGenerationTask("task-1", { initialTask: runningTask(), useTextEvents: true, signal: controller.signal, intervalMs: 5, timeoutMs: 1000 });
        await started;
        controller.abort();

        expect(await pending.catch((reason: unknown) => reason)).toMatchObject({ name: "AbortError" });
    });
});
