import { afterEach, describe, expect, test } from "bun:test";

import { getCanvasEventPage, type CanvasEventPageDto } from "../src/services/api/canvas-events";
import { ApiError, apiClient } from "../src/services/api/request";
import type { CanvasChangeSet } from "../src/lib/canvas/canvas-changes";
import type { CanvasProject } from "../src/stores/canvas/use-canvas-store";

// 对照 canvas-conditional-get 先例用 apiClient adapter mock 模拟后端统一信封
// {code,data,msg,reason}：成功=HTTP 200+code 0，业务失败=真实 HTTP 状态+reason。
// 本模块必须经 http 解包（返回 data / 抛带 reason 的 ApiError），不得自行解析 msg。
const originalAdapter = apiClient.defaults.adapter;

afterEach(() => {
    apiClient.defaults.adapter = originalAdapter;
});

type CapturedRequest = { url?: string; params?: Record<string, unknown>; timeout?: number };

function installMock(respond: () => { status: number; data: unknown }) {
    const captured: CapturedRequest[] = [];
    apiClient.defaults.adapter = async (config) => {
        const { url, params, timeout } = config as CapturedRequest;
        captured.push({ url, params, timeout });
        const { status, data } = respond();
        return { config, status, statusText: "OK", headers: {}, data };
    };
    return captured;
}

const documentedProject = {
    id: "canvas-1",
    title: "分镜画布",
    createdAt: "2026-12-01T00:00:00.000Z",
    updatedAt: "2026-12-06T00:00:00.000Z",
    nodes: [{ id: "node-1", type: "text", title: "镜头一", position: { x: 0, y: 0 }, width: 320, height: 200 }],
    connections: [],
    chatSessions: [],
    activeChatId: null,
    backgroundMode: "dots",
    showImageInfo: false,
    viewport: { x: 0, y: 0, k: 1 },
    previsScenes: [],
} as CanvasProject;

const changeSet = {
    entities: [
        { key: "node:node-2", value: { id: "node-2", type: "image", title: "关键帧", position: { x: 40, y: 60 }, width: 240, height: 160 } },
        { key: "connection:edge-1", delete: true },
    ],
    fields: { title: { value: "服务端改名" }, appearance: { delete: true } },
    nodeOrder: ["node-1", "node-2"],
    connectionOrder: [],
    recreatedEntities: { "node:node-2": true },
} satisfies CanvasChangeSet;

const resetReference = { canvasId: "canvas-1", documentEpoch: "epoch-4", revision: 15, eventSeq: 20, document: documentedProject };

const agentEvent = {
    eventSeq: 7,
    documentEpoch: "epoch-3",
    revision: 12,
    operationId: "legacy:12:7",
    actorKind: "agent",
    changes: changeSet,
    occurredAt: "2026-12-06T08:30:00.000Z",
};

function pageFixture(overrides: Partial<CanvasEventPageDto> = {}): CanvasEventPageDto {
    return {
        canvasId: "canvas-1",
        documentEpoch: "epoch-3",
        revision: 12,
        eventSeq: 7,
        events: [agentEvent],
        nextCursor: "7",
        catchUpState: "contiguous",
        ...overrides,
    };
}

describe("canvas events public read", () => {
    test("请求形态：events 路径、参数过滤、15s 超时与 URL 编码", async () => {
        const captured = installMock(() => ({ status: 200, data: { code: 0, data: pageFixture(), msg: "ok" } }));
        await getCanvasEventPage("canvas-1", { after: 7, epoch: "epoch-3", limit: 50 });
        expect(captured).toHaveLength(1);
        expect(captured[0].url).toBe("/canvas-projects/canvas-1/events");
        expect(captured[0].params).toEqual({ after: 7, epoch: "epoch-3", limit: 50 });
        expect(captured[0].timeout).toBe(15_000);

        // 初始全量投影：after=0 显式保留，epoch/limit 缺省不发（服务端默认 200）。
        const initial = installMock(() => ({ status: 200, data: { code: 0, data: pageFixture({ events: [] }), msg: "ok" } }));
        await getCanvasEventPage("canvas 1", { after: 0 });
        expect(initial[0].url).toBe("/canvas-projects/canvas%201/events");
        expect(initial[0].params).toEqual({ after: 0 });
    });

    test("事件页 DTO：顶层四要素、事件白名单字段可达、contiguous 无 reset", async () => {
        installMock(() => ({ status: 200, data: { code: 0, data: pageFixture(), msg: "ok" } }));
        const page = await getCanvasEventPage("canvas-1", { after: 0 });
        expect(page.canvasId).toBe("canvas-1");
        expect(page.documentEpoch).toBe("epoch-3");
        expect(page.revision).toBe(12);
        expect(page.eventSeq).toBe(7);
        expect(page.nextCursor).toBe("7");
        expect(page.catchUpState).toBe("contiguous");
        expect("reset" in page).toBe(false);
        const [event] = page.events;
        expect(event.eventSeq).toBe(7);
        expect(event.documentEpoch).toBe("epoch-3");
        expect(event.revision).toBe(12);
        expect(event.operationId).toBe("legacy:12:7");
        expect(event.actorKind).toBe("agent");
        expect(event.occurredAt).toBe("2026-12-06T08:30:00.000Z");
        expect(event.changes.entities[0].key).toBe("node:node-2");
        expect(event.changes.fields?.title.value).toBe("服务端改名");
        expect("reset" in event).toBe(false);
    });

    test("catchUpState 四值可按合同解析；非 contiguous 必含 reset 参照", async () => {
        const states = ["contiguous", "epochMismatch", "missingOrStale", "resetRequired"] as const;
        for (const state of states) {
            const reset = state === "contiguous" ? undefined : resetReference;
            installMock(() => ({
                status: 200,
                data: { code: 0, data: pageFixture({ catchUpState: state, reset, events: state === "contiguous" ? [agentEvent] : [], nextCursor: state === "contiguous" ? "7" : null }), msg: "ok" },
            }));
            const page = await getCanvasEventPage("canvas-1", { after: 0 });
            expect(page.catchUpState).toBe(state);
            if (state === "contiguous") {
                expect(page.reset).toBeUndefined();
                expect(page.events).toHaveLength(1);
            } else {
                expect(page.events).toEqual([]);
                expect(page.nextCursor).toBeNull();
                expect(page.reset?.canvasId).toBe("canvas-1");
            }
        }
    });

    test("reset 参照 DTO 可达：四要素+整文档；事件内嵌 reset（墓碑）同样可达", async () => {
        installMock(() => ({ status: 200, data: { code: 0, data: pageFixture({ catchUpState: "epochMismatch", reset: resetReference, events: [], nextCursor: null }), msg: "ok" } }));
        const page = await getCanvasEventPage("canvas-1", { after: 9 });
        expect(page.reset?.documentEpoch).toBe("epoch-4");
        expect(page.reset?.revision).toBe(15);
        expect(page.reset?.eventSeq).toBe(20);
        expect(page.reset?.document.nodes[0].id).toBe("node-1");
        expect(page.reset?.document.title).toBe("分镜画布");

        const tombstoned = { ...agentEvent, reset: resetReference };
        installMock(() => ({ status: 200, data: { code: 0, data: pageFixture({ events: [tombstoned] }), msg: "ok" } }));
        const withEventReset = await getCanvasEventPage("canvas-1", { after: 6 });
        expect(withEventReset.events[0].reset?.document.id).toBe("canvas-1");
    });

    test("浏览器写事件 actorKind 缺省可达（二值语义）", async () => {
        const { actorKind: _actorKind, ...browserEvent } = agentEvent;
        installMock(() => ({ status: 200, data: { code: 0, data: pageFixture({ events: [browserEvent] }), msg: "ok" } }));
        const page = await getCanvasEventPage("canvas-1", { after: 6 });
        expect("actorKind" in page.events[0]).toBe(false);
    });

    test("越权读/已删除画布=404 entity_deleted 如实抛出，reason 可分支", async () => {
        installMock(() => ({ status: 404, data: { code: 404, data: null, msg: "画布不存在", reason: "entity_deleted" } }));
        const error = await getCanvasEventPage("gone", { after: 0 }).then(
            () => undefined,
            (candidate: unknown) => candidate,
        );
        expect(error).toBeInstanceOf(ApiError);
        expect((error as ApiError).status).toBe(404);
        expect((error as ApiError).reason).toBe("entity_deleted");
        expect((error as ApiError).retryable).toBe(false);
    });

    test("游标续传缺世代=400 canvas_events_epoch_required 透传不吞", async () => {
        installMock(() => ({ status: 400, data: { code: 400, data: null, msg: "游标续传必须携带当前文档世代", reason: "canvas_events_epoch_required" } }));
        const error = await getCanvasEventPage("canvas-1", { after: 7 }).then(
            () => undefined,
            (candidate: unknown) => candidate,
        );
        expect(error).toBeInstanceOf(ApiError);
        expect((error as ApiError).reason).toBe("canvas_events_epoch_required");
    });
});
