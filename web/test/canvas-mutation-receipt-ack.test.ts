import { expect, mock, spyOn, test } from "bun:test";
import { matchCanvasReceiptSelfAck } from "@/services/canvas-mutation-batches";
import { acknowledgeCanvasWriteReceipt } from "@/services/user-data-sync";
import { http } from "@/services/api/request";
import type { CanvasEventDto } from "@/services/api/canvas-events";
import { useCanvasStore, type CanvasProject } from "@/stores/canvas/use-canvas-store";

function receipt(overrides: Partial<CanvasEventDto> = {}): CanvasEventDto {
    return {
        eventSeq: 7,
        documentEpoch: "epoch-a",
        revision: 2,
        operationId: "mut-1",
        // 毒药数据：若实现误把 receipt.changes 当安装源，下面两条断言会失败。
        changes: { entities: [{ key: "node:n1", value: { id: "n1", title: "receipt 标题" } }], fields: { title: { value: "receipt 标题" } } },
        occurredAt: "2026-12-10T00:00:00.000Z",
        ...overrides,
    };
}

const localProject = {
    id: "canvas-1",
    title: "本地草稿",
    revision: 1,
    createdAt: "",
    updatedAt: "",
    nodes: [],
    connections: [],
    chatSessions: [],
    activeChatId: null,
    backgroundMode: "grid",
    showImageInfo: false,
    viewport: { x: 0, y: 0, k: 1 },
    previsScenes: [],
} as unknown as CanvasProject;

test("非空 receipt + 同 operationId/epoch → 触发 journal 收尾，且不走事件页回读、不安装 changes", () => {
    useCanvasStore.setState({ projects: [localProject] });
    const before = useCanvasStore.getState().projects;
    const acks: Array<{ canvasId: string; ids: readonly string[] }> = [];
    const get = spyOn(http, "get").mockImplementation(async () => {
        throw new Error("receipt ACK 不应回读事件页");
    });
    try {
        const acked = acknowledgeCanvasWriteReceipt("canvas-1", receipt(), ["old-batch", "mut-1"], {
            assertSession: () => {},
            baselineDocumentEpoch: "epoch-a",
            onSelfAck: (canvasId, ids) => acks.push({ canvasId, ids: [...ids] }),
        });
        expect(acked).toBe(true);
        expect(acks).toEqual([{ canvasId: "canvas-1", ids: ["mut-1"] }]);
        expect(get).toHaveBeenCalledTimes(0);
        expect(useCanvasStore.getState().projects).toBe(before);
        expect(useCanvasStore.getState().projects[0]?.title).toBe("本地草稿");
        expect(useCanvasStore.getState().projects[0]?.nodes).toEqual([]);
    } finally {
        get.mockRestore();
    }
});

test("receipt 为 null/undefined（幂等重放）→ 退回既有事件页 ACK，不伪造、不触发收尾", () => {
    const onSelfAck = mock((_canvasId: string, _ids: readonly string[]) => {});
    expect(acknowledgeCanvasWriteReceipt("canvas-1", null, ["mut-1"], { assertSession: () => {}, onSelfAck })).toBe(false);
    expect(acknowledgeCanvasWriteReceipt("canvas-1", undefined, ["mut-1"], { assertSession: () => {}, onSelfAck })).toBe(false);
    expect(matchCanvasReceiptSelfAck(null, ["mut-1"], "epoch-a")).toBeNull();
    expect(onSelfAck).not.toHaveBeenCalled();
});

test("operationId 不匹配或 documentEpoch 不一致 → 不据 receipt 收尾", () => {
    const onSelfAck = mock((_canvasId: string, _ids: readonly string[]) => {});
    expect(matchCanvasReceiptSelfAck(receipt({ operationId: "other" }), ["mut-1"], "epoch-a")).toBeNull();
    expect(matchCanvasReceiptSelfAck(receipt(), ["mut-1"], "epoch-b")).toBeNull();
    expect(acknowledgeCanvasWriteReceipt("canvas-1", receipt({ documentEpoch: "epoch-b" }), ["mut-1"], { assertSession: () => {}, baselineDocumentEpoch: "epoch-a", onSelfAck })).toBe(false);
    expect(onSelfAck).not.toHaveBeenCalled();
});

test("切号/超时后 assertSession 失败 → 不排程保存，不写旧代内存", () => {
    const onSelfAck = mock((_canvasId: string, _ids: readonly string[]) => {});
    expect(() =>
        acknowledgeCanvasWriteReceipt("canvas-1", receipt(), ["mut-1"], {
            assertSession: () => {
                throw new Error("账号已切换，已停止旧会话保存");
            },
            baselineDocumentEpoch: "epoch-a",
            onSelfAck,
        }),
    ).toThrow("账号已切换");
    expect(onSelfAck).not.toHaveBeenCalled();
});
