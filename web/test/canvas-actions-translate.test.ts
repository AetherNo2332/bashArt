import { describe, expect, test } from "bun:test";

import { applyCanvasChangeSet, type CanvasChangeSet } from "../src/lib/canvas/canvas-changes";
import {
    applyCanvasActionsToProject,
    canvasActionToOperation,
    canvasActionsToOperations,
    canvasOperationToAction,
    changeSetToCanvasAction,
    canvasActionToChangeSet,
    orderToCanvasAction,
    type CanvasActionProject,
} from "../src/lib/canvas/canvas-actions/translate";
import { reduceActions } from "../src/lib/canvas/canvas-actions/reducer";
import type { CanvasAction, CanvasWireOperation } from "../src/lib/canvas/canvas-actions/types";

const lease = { nodeId: "n1", sessionId: "session-1", expiresAt: "2026-12-10T00:00:00.000Z" };

function fixtureProject(): CanvasActionProject {
    return {
        id: "c1",
        title: "原标题",
        createdAt: "2026-12-01T00:00:00.000Z",
        updatedAt: "2026-12-02T00:00:00.000Z",
        nodes: [{ id: "n1", type: "text", title: "节点一", position: { x: 0, y: 0 }, width: 320, height: 200, metadata: { prompt: "旧" } }],
        connections: [{ id: "e1", fromNodeId: "n1", toNodeId: "n2" }],
        chatSessions: [],
        activeChatId: null,
        appearance: { preset: "warm" },
        backgroundMode: "dots",
        showImageInfo: false,
        viewport: { x: 0, y: 0, k: 1 },
        previsScenes: [],
    } as CanvasActionProject;
}

describe("CanvasAction ↔ CanvasOperation[] 往返", () => {
    test("field / patch / before / expected 逐字段保留，键存在性不丢", () => {
        const project = fixtureProject();
        const operations: CanvasWireOperation[] = [
            { type: "patch_node", id: "n1", patch: { title: "新", x: 12 }, before: { title: "旧", x: 0 } },
            { type: "set_field", field: "title", value: "服务端字段", beforeValue: undefined },
            { type: "set_field", field: "previsScenes", value: [], beforeValue: null },
            { type: "update_connection", id: "e1", connection: project.connections[0], expected: project.connections[0] },
            { type: "remove_node", id: "n1", expected: project.nodes[0] },
            { type: "create_node", node: project.nodes[0] },
        ];
        for (const operation of operations) {
            const action = canvasOperationToAction(operation, { canvasId: "c1", origin: "editor", idempotencyKey: "mutation-keep", lease });
            expect(action.idempotencyKey).toBe("mutation-keep");
            expect(action.lease).toEqual(lease);
            const back = canvasActionToOperation(action);
            expect(back).toEqual(operation);
            if (operation.type === "patch_node" && back?.type === "patch_node") {
                expect(Object.hasOwn(back, "before")).toBe(true);
                expect(back.before).toEqual(operation.before);
            }
            if (operation.type === "set_field" && back?.type === "set_field") {
                expect(Object.hasOwn(back, "beforeValue")).toBe(true);
                expect(back.field).toBe(operation.field);
            }
        }
    });

    test("mutationId 经 reduce 与转译都不换键，也不生成 mutationId 别名字段", () => {
        const action = canvasOperationToAction({ type: "patch_node", id: "n1", patch: { title: "A" } }, { canvasId: "c1", idempotencyKey: "mutation-keep" });
        const reduced = reduceActions([action, action]);
        expect(reduced).toHaveLength(1);
        expect(reduced[0].idempotencyKey).toBe("mutation-keep");
        expect(reduced[0]).not.toHaveProperty("mutationId");
        expect(canvasActionsToOperations(reduced)[0]).toEqual({ type: "patch_node", id: "n1", patch: { title: "A" } });
    });

    test("interactionOnly 的 action 不产出 wire 操作，业务 action 正常转译", () => {
        const business = canvasOperationToAction({ type: "set_field", field: "title", value: "T", beforeValue: "旧" }, { canvasId: "c1" });
        const interaction: CanvasAction = { kind: "interaction", canvasId: "c1", origin: "drag", interactionOnly: true, payload: { interaction: "viewport", value: { x: 1, y: 2, k: 1 } } };
        expect(canvasActionToOperation(interaction)).toBeUndefined();
        expect(canvasActionsToOperations([business, interaction])).toEqual([{ type: "set_field", field: "title", value: "T", beforeValue: "旧" }]);
    });
});

describe("ChangeSet → CanvasAction → effect 应用", () => {
    test("applyCanvasActionsToProject 复用 applyCanvasChangeSet；applied/ignored 与直接调用一致", () => {
        const changes: CanvasChangeSet = {
            entities: [
                { key: "node:n1", value: { id: "n1", type: "text", title: "权威", position: { x: 0, y: 0 }, width: 320, height: 200 } },
                { key: "unknown:key", value: { id: "n1" } },
            ],
            fields: { title: { value: "权威标题" }, appearance: { delete: true } },
            nodeOrder: ["n1"],
        };
        const action = changeSetToCanvasAction(changes, { canvasId: "c1", idempotencyKey: "event-1" });
        expect(action.origin).toBe("event");
        expect(action.kind).toBe("apply_changes");
        expect(canvasActionToChangeSet(action)).toEqual(changes);

        const projected = applyCanvasActionsToProject(fixtureProject(), [action]);
        const direct = applyCanvasChangeSet(fixtureProject(), changes);
        expect(projected.project).toEqual(direct.project);
        expect(projected.applied).toBe(direct.applied);
        expect(projected.ignored).toBe(direct.ignored);
        expect(projected.ignored).toBeGreaterThan(0);
        expect(projected.changeSets).toBe(1);
        expect(projected.operations).toEqual([]);
    });

    test("order action 走同一 ChangeSet 路径，末尾统一 normalizeCanvasProject", () => {
        const raw = {
            id: "c1",
            title: "原",
            createdAt: "2026-12-01T00:00:00.000Z",
            updatedAt: "2026-12-02T00:00:00.000Z",
            nodes: [{ id: "n1", type: "text", title: "节点", position: { x: 0, y: 0 }, width: 100, height: 60 }],
        } as CanvasActionProject; // 故意缺 chatSessions / connections / viewport 等编辑器集合
        const order = orderToCanvasAction(["n1"], undefined, { canvasId: "c1", origin: "event" });
        const projected = applyCanvasActionsToProject(raw, [order]);
        expect(Array.isArray(projected.project.chatSessions)).toBe(true);
        expect(Array.isArray(projected.project.connections)).toBe(true);
        expect(projected.project.viewport).toEqual({ x: 0, y: 0, k: 1 });
        expect(projected.project.nodes.map((node) => node.id)).toEqual(["n1"]);
    });

    test("业务 wire 操作只转译不本地应用；ChangeSet 投影不回写 wire", () => {
        const business = canvasOperationToAction({ type: "patch_node", id: "n1", patch: { title: "仅提交" } }, { canvasId: "c1" });
        const projected = applyCanvasActionsToProject(fixtureProject(), [business]);
        expect(projected.project.nodes[0].title).toBe("节点一");
        expect(projected.changeSets).toBe(0);
        expect(projected.operations).toEqual([{ type: "patch_node", id: "n1", patch: { title: "仅提交" } }]);
    });
});
