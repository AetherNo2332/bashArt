import { describe, expect, test } from "bun:test";

import { partitionCanvasActions, reduceActions } from "../src/lib/canvas/canvas-actions/reducer";
import type { CanvasAction } from "../src/lib/canvas/canvas-actions/types";

// §7.1：写聚合/去重是前端保留的操作面，但去重前中间态不进日志；
// interactionOnly 只打标分流，reducer 绝不把交互态语义删掉。

const lease = { nodeId: "n1", sessionId: "session-1", expiresAt: "2026-12-10T00:00:00.000Z" };

function patchAction(overrides: Partial<CanvasAction> = {}): CanvasAction {
    return {
        kind: "patch_node",
        canvasId: "c1",
        nodeId: "n1",
        origin: "editor",
        idempotencyKey: "mutation-1",
        lease,
        payload: { id: "n1", patch: { title: "A" }, before: { title: "旧" } },
        ...overrides,
    } as CanvasAction;
}

describe("reduceActions 去重与幂等键", () => {
    test("同一幂等键 + 同一操作身份：合并为一条，patch 末次胜出 / before 首次胜出，键与租约原样透传", () => {
        const first = patchAction();
        const retry = patchAction({
            origin: "drag",
            payload: { id: "n1", patch: { x: 9, y: 4 }, before: { x: 0 } },
        });
        const reduced = reduceActions([first, retry]);
        expect(reduced).toHaveLength(1);
        const action = reduced[0];
        expect(action.kind).toBe("patch_node");
        expect(action.idempotencyKey).toBe("mutation-1");
        expect(action.lease).toEqual(lease);
        expect(action.origin).toBe("editor");
        expect(action.interactionOnly).toBeUndefined();
        if (action.kind !== "patch_node") throw new Error("kind 不应改变");
        expect(action.payload.patch).toEqual({ title: "A", x: 9, y: 4 });
        expect(action.payload.before).toEqual({ title: "旧", x: 0 });
    });

    test("同一 mutationId 下的不同操作不互相吞掉（一批多条 op 共用幂等键）", () => {
        const patch = patchAction();
        const field: CanvasAction = { kind: "set_field", canvasId: "c1", origin: "editor", idempotencyKey: "mutation-1", payload: { field: "title", value: "新标题", beforeValue: "旧标题" } };
        const reduced = reduceActions([patch, field]);
        expect(reduced).toHaveLength(2);
        expect(reduced.map((action) => action.idempotencyKey)).toEqual(["mutation-1", "mutation-1"]);
    });

    test("set_field 聚合：value 末次胜出、beforeValue 首次基线胜出；无键时不生成键", () => {
        const first: CanvasAction = { kind: "set_field", canvasId: "c1", origin: "editor", idempotencyKey: "m-field", payload: { field: "title", value: "v1", beforeValue: "old" } };
        const second: CanvasAction = { kind: "set_field", canvasId: "c1", origin: "editor", idempotencyKey: "m-field", payload: { field: "title", value: "v2", beforeValue: "intermediate" } };
        const noKey: CanvasAction = { kind: "set_field", canvasId: "c1", origin: "editor", payload: { field: "title", value: "v3", beforeValue: "old" } };
        const reduced = reduceActions([first, second, noKey, noKey]);
        expect(reduced).toHaveLength(2);
        expect(reduced[0].kind).toBe("set_field");
        if (reduced[0].kind !== "set_field") throw new Error("kind 不应改变");
        expect(reduced[0].payload).toEqual({ field: "title", value: "v2", beforeValue: "old" });
        expect(reduced[0].idempotencyKey).toBe("m-field");
        expect(reduced[1].idempotencyKey).toBeUndefined();
        expect(reduced[1]).not.toHaveProperty("mutationId");
    });

    test("画布隔离：相同幂等键但不同 canvasId 不合并", () => {
        const other = patchAction({ canvasId: "c2" });
        const reduced = reduceActions([patchAction(), other]);
        expect(reduced).toHaveLength(2);
        expect(reduced.map((action) => action.canvasId)).toEqual(["c1", "c2"]);
    });
});

describe("interactionOnly 打标与提交门禁", () => {
    test("纯交互态：reducer 保留该 action 与标记，仅在分流时进入 interactionOnly", () => {
        const drag: CanvasAction = { kind: "patch_node", canvasId: "c1", nodeId: "n1", origin: "drag", interactionOnly: true, payload: { id: "n1", patch: { x: 1 } } };
        const reduced = reduceActions([drag]);
        expect(reduced).toHaveLength(1);
        expect(reduced[0].interactionOnly).toBe(true);
        const partition = partitionCanvasActions(reduced);
        expect(partition.submittable).toHaveLength(0);
        expect(partition.interactionOnly).toHaveLength(1);
        expect(partition.localEffects).toHaveLength(0);
    });

    test("交互态 + 业务提交同身份：合并为一条业务 action，不产生第二条提交，也不丢字段", () => {
        const drag: CanvasAction = { kind: "patch_node", canvasId: "c1", nodeId: "n1", origin: "drag", interactionOnly: true, payload: { id: "n1", patch: { x: 1 }, before: { x: 0 } } };
        const commit = patchAction({ idempotencyKey: undefined, lease: undefined, origin: "editor", payload: { id: "n1", patch: { title: "最终" } } });
        const reduced = reduceActions([drag, commit]);
        expect(reduced).toHaveLength(1);
        expect(reduced[0].interactionOnly).toBeUndefined();
        if (reduced[0].kind !== "patch_node") throw new Error("kind 不应改变");
        expect(reduced[0].payload.patch).toEqual({ x: 1, title: "最终" });
        expect(partitionCanvasActions(reduced).submittable).toHaveLength(1);
    });

    test("interaction kind 即使漏标也按交互态分流，不被误提交", () => {
        const draft: CanvasAction = { kind: "interaction", canvasId: "c1", nodeId: "n1", origin: "editor", payload: { interaction: "draft", value: "未提交文本" } };
        const partition = partitionCanvasActions(reduceActions([draft]));
        expect(partition.submittable).toHaveLength(0);
        expect(partition.interactionOnly).toHaveLength(1);
    });

    test("order / apply_changes 归本地 ChangeSet 流水线，不进 wire 提交列", () => {
        const order: CanvasAction = { kind: "order", canvasId: "c1", origin: "event", payload: { nodeOrder: ["n1"] } };
        const changes: CanvasAction = { kind: "apply_changes", canvasId: "c1", origin: "event", payload: { changes: { entities: [] } } };
        const partition = partitionCanvasActions([order, changes]);
        expect(partition.submittable).toHaveLength(0);
        expect(partition.localEffects).toHaveLength(2);
    });
});
