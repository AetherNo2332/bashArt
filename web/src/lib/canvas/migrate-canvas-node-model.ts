import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "@/types/canvas";

type CanvasDocument = { nodes: CanvasNodeData[]; connections: CanvasConnection[] };

/** 已退役的展示类节点：后端 v129 会改写库里存的画布，但浏览器缓存与工程导入是另一条边界。 */
const retiredTypes = new Set<string>([CanvasNodeType.Markdown, CanvasNodeType.Svg, CanvasNodeType.Html, CanvasNodeType.Compare, CanvasNodeType.Chart]);

/**
 * 把退役节点合并成统一文本节点。
 *
 * 仅在**本地文档恢复**与**工程导入**两个边界调用：运行时只应有统一后的节点模型。
 * 后端 v129 只处理库里已存在的画布，浏览器里缓存的旧画布不会被它改写，所以这条边界不能省。
 */
export function migrateCanvasNodeModel<T extends CanvasDocument>(document: T): T {
    if (!document.nodes.some((node) => retiredTypes.has(node.type))) return document;
    const byId = new Map(document.nodes.map((node) => [node.id, node]));
    const nodes = document.nodes.map((node) => {
        if (!retiredTypes.has(node.type)) return node;
        const metadata: Record<string, unknown> = { ...node.metadata };
        metadata.textFormat = node.type === CanvasNodeType.Markdown ? "markdown" : "plain";
        if (node.type === CanvasNodeType.Compare && !metadata.content) {
            const sources = document.connections
                .filter((edge) => edge.toNodeId === node.id)
                .map((edge) => ({
                    id: edge.fromNodeId,
                    title: byId.get(edge.fromNodeId)?.title || edge.fromNodeId,
                }));
            metadata.content = sources.length ? `对比参考：\n${sources.map((source) => `${source.title} @[node:${source.id}]`).join("\n")}` : "图片对比已移到预览：选中两张图片后使用“对比图片”。";
        }
        delete metadata.chartKind;
        return { ...node, type: CanvasNodeType.Text, metadata } as CanvasNodeData;
    });
    const migrated = { ...document, nodes } as T & Record<string, unknown>;
    delete migrated.remoteContentHash;
    return migrated;
}
