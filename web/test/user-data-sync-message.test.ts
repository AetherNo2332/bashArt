import { afterEach, beforeEach, describe, expect, test } from "bun:test";
import localforage from "localforage";

import { ApiError, apiClient } from "@/services/api/request";
import type { CanvasChangeSet } from "@/lib/canvas/canvas-changes";
import { setActiveUserScope } from "@/lib/user-scope";
import {
    configureCanvasPairLocks,
    disposeCanvasEventCatchUps,
    type CanvasEventPageDto,
    type CanvasPairLocks,
} from "@/services/canvas-event-consumer";
import {
    formatLocalSavedRemotePending,
    refreshCanvasAfterAgent,
    resetRemoteUserDataSync,
    runCanvasEventCatchUp,
    subscribeAgentCanvasRefresh,
    syncRemoteUserData,
} from "@/services/user-data-sync";
import { flushAssetStorePersistence, useAssetStore } from "@/stores/use-asset-store";
import { flushCanvasStorePersistence, useCanvasStore, type CanvasProject } from "@/stores/canvas/use-canvas-store";
import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";

describe("本地已保存时的可操作恢复提示", () => {
    test("连接未确认不伪报云端成功，不再要求用户处理同步", () => {
        const text = formatLocalSavedRemotePending("素材已在本地保存", new Error("网络中断"));
        expect(text).toContain("正在自动同步");
        expect(text).not.toContain("导出");
        expect(text).not.toContain("另存");
        expect(text).not.toContain("已保存到云端");
        expect(text).not.toContain("同步失败");
    });
    test("登录和权限问题有准确下一步，不无限承诺重试可写入", () => {
        expect(formatLocalSavedRemotePending("本地已保存", new ApiError("auth", { status: 401 }))).toContain("重新登录");
        expect(formatLocalSavedRemotePending("本地已保存", new ApiError("forbidden", { status: 403 }))).toContain("没有云端写入权限");
    });
});

// S4/E3：listener 第 4 参 changes 仅 source="event" 由 consumer 投影缝透传；旧链三参广播不变。
// 外部边界仅替身 HTTP / localforage / window / 配对锁；user-data-sync 与 consumer 均为真实实现。
describe("agentCanvasListeners 第 4 参 changes 透传纪律", () => {
    class BarrierMutex implements CanvasPairLocks {
        private tail: Promise<unknown> = Promise.resolve();
        request<T>(name: string, callback: () => Promise<T>): Promise<T> {
            void name;
            const run = this.tail.then(callback) as Promise<T>;
            this.tail = run.then(
                () => undefined,
                () => undefined,
            );
            return run;
        }
    }

    type ListenerArgs = Parameters<Parameters<typeof subscribeAgentCanvasRefresh>[0]>;
    const node = (id: string, title = id): CanvasNodeData => ({ id, type: CanvasNodeType.Text, title, position: { x: 0, y: 0 }, width: 100, height: 80 });
    const project = (patch: Partial<CanvasProject> = {}): CanvasProject => ({
        id: "canvas",
        revision: 1,
        title: "Canvas",
        createdAt: "2026-12-06",
        updatedAt: "2026-12-06",
        nodes: [node("a", "A")],
        connections: [],
        chatSessions: [],
        activeChatId: null,
        viewport: { x: 0, y: 0, k: 1 },
        previsScenes: [],
        ...patch,
    });

    const originalWindow = globalThis.window;
    const originalAdapter = apiClient.defaults.adapter;
    const originalGet = localforage.getItem;
    const originalSet = localforage.setItem;
    const originalRemove = localforage.removeItem;
    const disk = new Map<string, unknown>();
    let scope: string;
    let sequence = 0;
    let remote: CanvasProject;
    let eventPage: CanvasEventPageDto;
    let calls: ListenerArgs[] = [];
    let unsubscribe: (() => void) | undefined;

    beforeEach(async () => {
        resetRemoteUserDataSync();
        disposeCanvasEventCatchUps("canvas");
        disk.clear();
        scope = `listener-args-${++sequence}`;
        Object.defineProperty(globalThis, "window", {
            configurable: true,
            value: {
                setTimeout: () => 1,
                clearTimeout: () => {},
                localStorage: { getItem: (key: string) => (disk.has(key) ? String(disk.get(key)) : null), setItem: (key: string, value: string) => disk.set(key, value) },
                addEventListener: () => {},
                removeEventListener: () => {},
            },
        });
        localforage.getItem = (async (key: string) => disk.get(key) ?? null) as typeof localforage.getItem;
        localforage.setItem = (async (key: string, value: unknown) => {
            disk.set(key, value);
            return value;
        }) as typeof localforage.setItem;
        localforage.removeItem = async (key: string) => {
            disk.delete(key);
        };
        configureCanvasPairLocks(new BarrierMutex());
        setActiveUserScope(scope);
        remote = project();
        eventPage = { canvasId: "canvas", documentEpoch: "e1", revision: 0, eventSeq: 0, events: [], nextCursor: null, catchUpState: "contiguous" };
        useCanvasStore.setState({ projects: [] });
        useAssetStore.setState({ assets: [] });
        apiClient.defaults.adapter = async (config) => {
            const url = String(config.url);
            let data: unknown;
            if (url === "/user-data/snapshot") data = { projects: [structuredClone(remote)], assets: [] };
            else if (url === "/canvas-projects/canvas" && config.method === "get") data = { project: structuredClone(remote) };
            else if (url === "/canvas-projects/canvas/events" && config.method === "get") data = structuredClone(eventPage);
            else throw new Error(`Unexpected request: ${config.method} ${url}`);
            return { config, status: 200, statusText: "", headers: {}, data: { code: 0, data, msg: "ok" } };
        };
        await syncRemoteUserData(scope);
        calls = [];
        unsubscribe = subscribeAgentCanvasRefresh((...args: ListenerArgs) => {
            calls.push(args);
        });
    });

    afterEach(async () => {
        unsubscribe?.();
        unsubscribe = undefined;
        disposeCanvasEventCatchUps("canvas");
        await flushCanvasStorePersistence();
        await flushAssetStorePersistence();
        resetRemoteUserDataSync();
        configureCanvasPairLocks(undefined);
        apiClient.defaults.adapter = originalAdapter;
        localforage.getItem = originalGet;
        localforage.setItem = originalSet;
        localforage.removeItem = originalRemove;
        if (originalWindow === undefined) delete (globalThis as { window?: unknown }).window;
        else Object.defineProperty(globalThis, "window", { configurable: true, value: originalWindow });
    });

    test("source=event：acceptProjection 广播把本页 changes 作为第 4 参透传", async () => {
        const changes: CanvasChangeSet = {
            entities: [{ key: "node:event-node", value: { ...node("event-node", "From event") } }],
            fields: { backgroundMode: { value: "lines" } },
        };
        eventPage = {
            canvasId: "canvas",
            documentEpoch: "e1",
            revision: 2,
            eventSeq: 1,
            events: [{ eventSeq: 1, documentEpoch: "e1", revision: 2, operationId: "op-1", changes, occurredAt: "2026-12-06T00:00:00.000Z" }],
            nextCursor: null,
            catchUpState: "contiguous",
        };
        await runCanvasEventCatchUp("canvas");
        const eventCalls = calls.filter((call) => call[2] === "event");
        expect(eventCalls.length).toBeGreaterThan(0);
        const last = eventCalls.at(-1)!;
        expect(last).toHaveLength(4);
        expect(last[3]).toEqual(changes);
    });

    test("source=sync/agent/restore：旧链广播保持三参，不传 delta", async () => {
        for (const source of ["sync", "agent", "restore"] as const) {
            remote = { ...remote, revision: remote.revision + 1, nodes: [...remote.nodes, node(`from-${source}`, source)] };
            await refreshCanvasAfterAgent("canvas", source);
        }
        for (const source of ["sync", "agent", "restore"] as const) {
            const call = calls.find((item) => item[2] === source);
            expect(call, `source=${source} 应触发 listener`).toBeDefined();
            expect(call).toHaveLength(3);
            expect(call![3]).toBeUndefined();
        }
        expect(calls.some((call) => call[2] === "event")).toBe(false);
    });
});
