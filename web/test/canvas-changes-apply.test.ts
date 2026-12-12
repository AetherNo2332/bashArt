import { describe, expect, test } from "bun:test";

import { applyCanvasChangeSet, mergeCanvasChangeSets, type CanvasChangeSet } from "../src/lib/canvas/canvas-changes";
import type { CanvasProject } from "../src/stores/canvas/use-canvas-store";

// applyCanvasChangeSet 是纯函数：本节按设计 §4 的五类映射逐一钉住正例、幂等重放、
// 未知键防御计数与 delete 不复活；断言口径=服务端权威 changes 原样应用，前端不过滤。
function fixtureProject(): CanvasProject {
    return {
        id: "canvas-1",
        title: "原标题",
        createdAt: "2026-12-01T00:00:00.000Z",
        updatedAt: "2026-12-02T00:00:00.000Z",
        nodes: [
            { id: "node-1", type: "text", title: "节点一", position: { x: 0, y: 0 }, width: 320, height: 200, metadata: { prompt: "第一版" } },
            { id: "node-2", type: "image", title: "节点二", position: { x: 8, y: 8 }, width: 240, height: 160, metadata: { generationSettings: { id: "旧世代" } } },
        ],
        connections: [
            { id: "edge-1", fromNodeId: "node-1", toNodeId: "node-2" },
            { id: "edge-2", fromNodeId: "node-2", toNodeId: "node-1" },
        ],
        chatSessions: [],
        activeChatId: null,
        appearance: { preset: "warm" },
        backgroundMode: "dots",
        showImageInfo: false,
        viewport: { x: 0, y: 0, k: 1 },
        previsScenes: [],
    } as CanvasProject;
}

describe("applyCanvasChangeSet", () => {
    test("entities：node:/connection: 前缀路由，upsert 原位替换或缺省追加，delete 按 id 移除", () => {
        const project = fixtureProject();
        const result = applyCanvasChangeSet(project, {
            entities: [
                { key: "node:node-2", value: { id: "node-2", type: "text", title: "已改", position: { x: 8, y: 8 }, width: 240, height: 160 } },
                { key: "node:node-9", value: { id: "node-9", type: "text", title: "新节点", position: { x: 0, y: 0 }, width: 120, height: 80 } },
                { key: "connection:edge-2", delete: true },
                { key: "connection:edge-x", delete: true }, // 不在本地投影中：权威删除幂等空操作。
            ],
        });
        expect(result.project.nodes.map((node) => node.id)).toEqual(["node-1", "node-2", "node-9"]);
        expect(result.project.nodes[1].title).toBe("已改");
        expect(result.project.connections.map((connection) => connection.id)).toEqual(["edge-1"]);
        expect(result.applied).toBe(4);
        expect(result.ignored).toBe(0);
    });

    test("fields：同名属性覆盖；delete 或值缺省置 null；实体数组名防御忽略", () => {
        const project = fixtureProject();
        const result = applyCanvasChangeSet(project, {
            entities: [],
            fields: {
                title: { value: "服务端新标题" },
                appearance: { delete: true },
                projectId: {}, // 值缺省 ≡ 服务端 null 语义（omitempty 往返后的空对象）。
                nodes: { value: [] }, // 非法变更字段：后端同判，投影不得被污染。
            },
        });
        expect(result.project.title).toBe("服务端新标题");
        expect(result.project.appearance).toBeNull(); // 置空而非删键：与前端 null 语义口径一致。
        expect("appearance" in result.project).toBe(true);
        expect(result.project.projectId).toBeNull();
        expect(result.project.nodes).toBe(project.nodes); // 未触达的数组按浅拷贝约定原引用透传。
        expect(result.applied).toBe(3);
        expect(result.ignored).toBe(1);
    });

    test("nodeOrder/connectionOrder：按序重排，未知 ID 与重复项计数，缺项缀后不丢", () => {
        const result = applyCanvasChangeSet(fixtureProject(), {
            entities: [],
            nodeOrder: ["node-2", "ghost", "node-1", "node-1"],
            connectionOrder: ["edge-2"],
        });
        expect(result.project.nodes.map((node) => node.id)).toEqual(["node-2", "node-1"]);
        expect(result.project.connections.map((connection) => connection.id)).toEqual(["edge-2", "edge-1"]);
        expect(result.applied).toBe(2);
        expect(result.ignored).toBe(2); // ghost 未知 + node-1 重复；connectionOrder 全命中。
    });

    test("recreatedEntities：同 ID 重建=整体替换而非字段修补", () => {
        const result = applyCanvasChangeSet(fixtureProject(), {
            entities: [{ key: "node:node-2", value: { id: "node-2", type: "image", title: "重建", position: { x: 8, y: 8 }, width: 240, height: 160 } }],
            recreatedEntities: { "node:node-2": true, "node:node-9": true, "connection:edge-2": false },
        });
        // 旧对象的写入面世代状态不得泄漏进新对象（字段修补会带过来，整体替换不会）。
        expect(result.project.nodes[1].id).toBe("node-2");
        expect(result.project.nodes[1].metadata).toBeUndefined();
        expect(result.applied).toBe(3); // 实体 1 + 生效标记 2（node:node-9 为合法前缀标记）。
        expect(result.ignored).toBe(1); // false 值不构成标记。
    });

    test("幂等重放：同一变更集二次应用投影等价；delete 重放不复活", () => {
        const project = fixtureProject();
        const changes: CanvasChangeSet = {
            entities: [
                { key: "node:node-2", value: { id: "node-2", type: "text", title: "已改", position: { x: 8, y: 8 }, width: 240, height: 160 } },
                { key: "connection:edge-1", delete: true },
            ],
            fields: { title: { value: "服务端新标题" }, appearance: { delete: true } },
            nodeOrder: ["node-2", "node-1"],
            connectionOrder: ["edge-2"],
            recreatedEntities: { "node:node-2": true },
        };
        const once = applyCanvasChangeSet(project, changes);
        const twice = applyCanvasChangeSet(once.project, changes);
        expect(twice.project).toEqual(once.project);
        expect(twice.applied).toBe(once.applied);
        expect(twice.ignored).toBe(once.ignored);

        const deleted = applyCanvasChangeSet(project, { entities: [{ key: "connection:edge-1", delete: true }] });
        const replayed = applyCanvasChangeSet(deleted.project, { entities: [{ key: "connection:edge-1", delete: true }] });
        expect(replayed.project.connections.map((connection) => connection.id)).toEqual(["edge-2"]);
        expect(replayed.project.connections).toEqual(deleted.project.connections);
    });

    test("未知键一律计数不抛：前缀/形态/ID 不一致与实体数组名都进 ignored", () => {
        const project = fixtureProject();
        const result = applyCanvasChangeSet(project, {
            entities: [
                { key: "project:appearance", value: { id: "x" } }, // 非实体前缀。
                { key: "node:", value: { id: "" } }, // 空 ID。
                { key: "appearance", value: { id: "y" } }, // 无冒号。
                { key: "node:node-1" }, // 非 delete 且缺 value。
                { key: "node:node-1", value: { id: "node-9", type: "text", title: "ID 不一致", position: { x: 0, y: 0 }, width: 1, height: 1 } },
            ],
            fields: { nodes: { value: [] } },
        });
        expect(result.ignored).toBe(6);
        expect(result.applied).toBe(0);
        expect(result.project).toEqual(project); // 内容等价。
        expect(result.project).not.toBe(project); // 仍返回新顶层对象（浅拷贝约定）。
        expect(project.nodes).toHaveLength(2);
        expect(project.connections).toHaveLength(2);
    });

    test("输入不被改动：无映射时等价拷贝，应用后原对象快照不变", () => {
        const project = fixtureProject();
        const snapshot = JSON.parse(JSON.stringify(project));
        applyCanvasChangeSet(project, { entities: [] });
        applyCanvasChangeSet(project, {
            entities: [{ key: "node:node-1", value: { id: "node-1", type: "text", title: "改", position: { x: 0, y: 0 }, width: 1, height: 1 } }],
            fields: { title: { value: "改" } },
            nodeOrder: ["node-2", "node-1"],
        });
        expect(project).toEqual(snapshot);
    });

    test("实体值整体替换与全量文档 JSON 同构：前端零过滤零修补（D2-13 口径）", () => {
        const project = fixtureProject();
        // 全量 GET document 形态的节点（含全部可选字段）必须逐字段原样落位。
        const authoritativeNode = {
            id: "node-1",
            type: "text",
            title: "全量形态",
            createdAt: "2026-12-03T00:00:00.000Z",
            updatedAt: "2026-12-06T00:00:00.000Z",
            position: { x: 16, y: 32 },
            width: 400,
            height: 260,
            metadata: { prompt: "完整版", richText: { type: "doc", content: [{ type: "paragraph" }] } },
        };
        const result = applyCanvasChangeSet(project, { entities: [{ key: "node:node-1", value: authoritativeNode }] });
        expect(result.project.nodes[0]).toEqual(authoritativeNode);
    });
});

// ===== ignoredDetails 分类明细（D2-24 加法扩展：仅追加，不改既有断言）=====
// 消费者按类别处置「数据承载未安装 vs 可证明可忽略顺序项」的判定原料；
// 义务=分类计数与 ignored 汇总恒等、逐类语义与上方既有防御计数用例一一对应。
describe("applyCanvasChangeSet.ignoredDetails", () => {
    test("数据承载类：未知前缀/无冒号/空 ID/缺 value/id 不一致计入 entities，数组名误作字段计入 fields", () => {
        const result = applyCanvasChangeSet(fixtureProject(), {
            entities: [
                { key: "project:appearance", value: { id: "x" } }, // 非实体前缀。
                { key: "node:", value: { id: "" } }, // 空 ID。
                { key: "appearance", value: { id: "y" } }, // 无冒号。
                { key: "node:node-1" }, // 非 delete 且缺 value。
                { key: "node:node-1", value: { id: "node-9", type: "text", title: "ID 不一致", position: { x: 0, y: 0 }, width: 1, height: 1 } },
            ],
            fields: { nodes: { value: [] } }, // 实体数组名误作字段名。
        });
        expect(result.ignoredDetails).toEqual({ entities: 5, fields: 1, order: 0, recreated: 0 });
        expect(result.ignored).toBe(result.ignoredDetails.entities + result.ignoredDetails.fields + result.ignoredDetails.order + result.ignoredDetails.recreated);
        expect(result.ignored).toBe(6);
    });

    test("顺序项类：nodeOrder/connectionOrder 未知与重复引用计入 order（可证明无数据承载）", () => {
        const result = applyCanvasChangeSet(fixtureProject(), {
            entities: [],
            nodeOrder: ["node-2", "ghost", "node-1", "node-1"],
            connectionOrder: ["edge-ghost", "edge-1", "edge-1"],
        });
        expect(result.ignoredDetails).toEqual({ entities: 0, fields: 0, order: 4, recreated: 0 });
        expect(result.ignored).toBe(4);
        // 顺序重排本身照常生效（放置成功项按序、缺项缀后）。
        expect(result.project.nodes.map((node) => node.id)).toEqual(["node-2", "node-1"]);
    });

    test("recreated 类：false 值与未知前缀标记计入 recreated", () => {
        const result = applyCanvasChangeSet(fixtureProject(), {
            entities: [],
            recreatedEntities: { "node:node-1": false, "project:x": true },
        });
        expect(result.ignoredDetails).toEqual({ entities: 0, fields: 0, order: 0, recreated: 2 });
        expect(result.ignored).toBe(2);
    });

    test("全消费路径：无任何忽略时四类明细全零", () => {
        const result = applyCanvasChangeSet(fixtureProject(), {
            entities: [{ key: "node:node-1", value: { id: "node-1", type: "text", title: "改", position: { x: 0, y: 0 }, width: 1, height: 1 } }],
            fields: { title: { value: "改" } },
            nodeOrder: ["node-1", "node-2"],
            connectionOrder: ["edge-1", "edge-2"],
            recreatedEntities: { "node:node-1": true },
        });
        expect(result.ignoredDetails).toEqual({ entities: 0, fields: 0, order: 0, recreated: 0 });
        expect(result.ignored).toBe(0);
    });
});

// ===== 页内多事件折叠（S3/E1）：顺序语义与 applyCanvasChangeSet 逐事件应用一一对应 =====
describe("mergeCanvasChangeSets", () => {
    test("零输入=空 ChangeSet，且每次返回独立容器", () => {
        expect(mergeCanvasChangeSets([])).toEqual({ entities: [] });
        expect(mergeCanvasChangeSets([]).entities).not.toBe(mergeCanvasChangeSets([]).entities);
    });

    test("按事件顺序折叠：entities 原样拼接，fields/顺序数组/recreated 取终态", () => {
        const first: CanvasChangeSet = {
            entities: [{ key: "node:node-2", value: { id: "node-2", type: "image", title: "B1", position: { x: 8, y: 8 }, width: 240, height: 160 } }],
            fields: { title: { value: "A" }, backgroundMode: { value: "grid" }, projectId: {} },
            nodeOrder: ["node-1", "node-2"],
            recreatedEntities: { "node:node-2": true },
        };
        const second: CanvasChangeSet = {
            entities: [
                { key: "node:node-1", value: { id: "node-1", type: "text", title: "A2", position: { x: 0, y: 0 }, width: 320, height: 200 } },
                { key: "connection:edge-2", delete: true },
            ],
            fields: { title: { value: "B" }, appearance: { delete: true } },
            connectionOrder: ["edge-1", "edge-2"],
            recreatedEntities: { "node:node-1": true },
        };
        const third: CanvasChangeSet = {
            entities: [{ key: "node:node-2", delete: true }],
            fields: { title: { value: "C" }, projectId: { value: "kept" } },
            nodeOrder: ["node-1"],
            recreatedEntities: { "node:node-2": false, "node:node-3": true },
        };
        const list = [first, second, third];
        const merged = mergeCanvasChangeSets(list);

        expect(merged.entities).toEqual([...first.entities, ...second.entities, ...third.entities]);
        expect(merged.fields).toEqual({ title: { value: "C" }, backgroundMode: { value: "grid" }, projectId: { value: "kept" }, appearance: { delete: true } });
        expect(merged.nodeOrder).toEqual(["node-1"]); // 最后一个定义值（含空数组），不是首次定义值。
        expect(merged.connectionOrder).toEqual(["edge-1", "edge-2"]); // 未再定义的通道保留既有值。
        expect(merged.recreatedEntities).toEqual({ "node:node-2": false, "node:node-1": true, "node:node-3": true });

        const project = fixtureProject();
        const sequential = list.reduce((current, changes) => applyCanvasChangeSet(current, changes).project, project);
        expect(applyCanvasChangeSet(project, merged).project).toEqual(sequential);
        expect(applyCanvasChangeSet(project, merged).project.title).toBe("C");
    });

    test("delete 后到生效：同 key 删除→新建按序保留，折叠结果与逐事件应用终态一致", () => {
        const deleting: CanvasChangeSet = {
            entities: [{ key: "connection:edge-1", delete: true }, { key: "node:node-1", delete: true }],
            fields: { title: { delete: true } },
        };
        const recreating: CanvasChangeSet = {
            entities: [{ key: "node:node-1", delete: true }, { key: "node:node-1", value: { id: "node-1", type: "text", title: "重建", position: { x: 0, y: 0 }, width: 100, height: 80 } }],
        };
        const merged = mergeCanvasChangeSets([deleting, recreating]);
        expect(merged.entities.map((item) => [item.key, item.delete === true])).toEqual([
            ["connection:edge-1", true],
            ["node:node-1", true],
            ["node:node-1", true],
            ["node:node-1", false],
        ]);
        const project = fixtureProject();
        const sequential = applyCanvasChangeSet(applyCanvasChangeSet(project, deleting).project, recreating).project;
        const folded = applyCanvasChangeSet(project, merged).project;
        expect(folded).toEqual(sequential);
        expect(folded.nodes.map((item) => item.id)).toEqual(["node-2", "node-1"]);
        expect(folded.nodes[1]!.title).toBe("重建");
        expect(folded.connections.map((item) => item.id)).toEqual(["edge-2"]);
        expect(folded.title).toBeNull();
    });

    test("不引入过滤/补字段：未知键、delete、false 标记原样保留，入参容器不被改动", () => {
        const first: CanvasChangeSet = {
            entities: [{ key: "project:x", value: { id: "x" } }, { key: "connection:edge-2", delete: true }],
            fields: { title: { value: "A" } },
            nodeOrder: ["node-1"],
            recreatedEntities: { "project:x": true, "node:node-1": false },
        };
        const snapshot = structuredClone(first);
        const merged = mergeCanvasChangeSets([first]);
        expect(merged).toEqual(first);
        expect(merged.entities[0]).toBe(first.entities[0]); // 条目原引用透传，不复制/不规范化。
        expect(first).toEqual(snapshot);
    });
});
