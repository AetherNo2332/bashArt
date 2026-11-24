import assert from "node:assert/strict";
import test from "node:test";

import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "@/types/canvas";

import { migrateCanvasNodeModel } from "./migrate-canvas-node-model";

function node(partial: Partial<CanvasNodeData> & { id: string; type: string }): CanvasNodeData {
    return { ...partial } as CanvasNodeData;
}

function documentOf(nodes: CanvasNodeData[], connections: CanvasConnection[] = []) {
    return { nodes, connections };
}

test("migrateCanvasNodeModel 没有退役节点时原样返回同一个对象", () => {
    const document = documentOf([node({ id: "a", type: CanvasNodeType.Image })]);
    assert.equal(migrateCanvasNodeModel(document), document);
});

test("migrateCanvasNodeModel 把 markdown 变成带 markdown 格式的文本节点", () => {
    const migrated = migrateCanvasNodeModel(documentOf([node({ id: "a", type: CanvasNodeType.Markdown, metadata: { content: "# 标题" } })]));
    assert.equal(migrated.nodes[0].type, CanvasNodeType.Text);
    assert.equal(migrated.nodes[0].metadata?.textFormat, "markdown");
    assert.equal(migrated.nodes[0].metadata?.content, "# 标题");
});

test("migrateCanvasNodeModel 把 svg/html/chart 变成 plain 并移除 chartKind", () => {
    const migrated = migrateCanvasNodeModel(documentOf([node({ id: "svg", type: CanvasNodeType.Svg }), node({ id: "html", type: CanvasNodeType.Html }), node({ id: "chart", type: CanvasNodeType.Chart, metadata: { chartKind: "bar" } })]));
    for (const migratedNode of migrated.nodes) {
        assert.equal(migratedNode.type, CanvasNodeType.Text);
        assert.equal(migratedNode.metadata?.textFormat, "plain");
    }
    assert.equal(Object.hasOwn(migrated.nodes[2].metadata ?? {}, "chartKind"), false);
});

test("migrateCanvasNodeModel 把空对比节点的连线合成为参考正文", () => {
    const migrated = migrateCanvasNodeModel(
        documentOf([node({ id: "src1", type: CanvasNodeType.Image, title: "左图" }), node({ id: "src2", type: CanvasNodeType.Image }), node({ id: "cmp", type: CanvasNodeType.Compare, metadata: {} })], [
            { id: "e1", fromNodeId: "src1", toNodeId: "cmp" },
            { id: "e2", fromNodeId: "src2", toNodeId: "cmp" },
            { id: "e3", fromNodeId: "src1", toNodeId: "other" },
        ] as CanvasConnection[]),
    );
    const compare = migrated.nodes.find((item) => item.id === "cmp");
    const content = String(compare?.metadata?.content ?? "");
    assert.ok(content.includes("对比参考"));
    // 有标题用标题，没标题回落到节点 ID，无关连线不串入。
    assert.ok(content.includes("左图 @[node:src1]"));
    assert.ok(content.includes("src2 @[node:src2]"));
    assert.ok(!content.includes("other"));
});

test("migrateCanvasNodeModel 给没有连线的对比节点写占位文案", () => {
    const migrated = migrateCanvasNodeModel(documentOf([node({ id: "cmp", type: CanvasNodeType.Compare, metadata: {} })]));
    assert.equal(migrated.nodes[0].metadata?.content, "图片对比已移到预览：选中两张图片后使用“对比图片”。");
});

test("migrateCanvasNodeModel 清理浏览器缓存确认值 remoteContentHash", () => {
    const migrated = migrateCanvasNodeModel({
        ...documentOf([node({ id: "a", type: CanvasNodeType.Markdown })]),
        remoteContentHash: "abc",
    });
    assert.equal(Object.hasOwn(migrated, "remoteContentHash"), false);
});

test("migrateCanvasNodeModel 不改动范围之外的节点", () => {
    const image = node({ id: "img", type: CanvasNodeType.Image, metadata: { content: "x" } });
    const migrated = migrateCanvasNodeModel(documentOf([image, node({ id: "md", type: CanvasNodeType.Markdown })]));
    assert.equal(migrated.nodes[0], image);
});
