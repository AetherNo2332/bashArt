import { DEFAULT_STORYBOARD_COLUMNS } from "@/lib/canvas/canvas-storyboard-column-defaults";
import { getNodeDefaultSize, getNodeLabel } from "@/lib/canvas/canvas-node-spec";
import { CanvasNodeType } from "@/types/canvas";
import type { CanvasNodeMetadata } from "@/types/canvas";

type CanvasNodeSpec = {
    width: number;
    height: number;
    title: string;
    metadata?: CanvasNodeMetadata;
};

type CanvasNodeDefaults = { width: number; height: number; title: string };

/**
 * 默认尺寸与标题的唯一来源是 capability manifest 的 label/defaultSize。
 *
 * 这里读的是同源投影的节点小表（`canvas-node-spec.ts`），不是全量 golden：
 * 常量层只渲染标题与默认尺寸，静态引入 540KB 字段表会把整张表拖进首屏模块图。
 * 小表缺条目时直接抛错：用字面量兜底等于把同一份数据在另一处再写一遍。
 */
function nodeDefaults(type: CanvasNodeType): CanvasNodeDefaults {
    const size = getNodeDefaultSize(type);
    const label = getNodeLabel(type);
    if (!size || !label) throw new Error(`canvas node spec 缺少内置节点类型：${type}`);
    return { width: size.width, height: size.height, title: label };
}

export const NODE_DEFAULT_SIZE: Record<CanvasNodeType, CanvasNodeDefaults> = {
    [CanvasNodeType.Image]: nodeDefaults(CanvasNodeType.Image),
    [CanvasNodeType.Text]: nodeDefaults(CanvasNodeType.Text),
    [CanvasNodeType.Drawing]: nodeDefaults(CanvasNodeType.Drawing),
    [CanvasNodeType.Submap]: nodeDefaults(CanvasNodeType.Submap),
    [CanvasNodeType.Script]: nodeDefaults(CanvasNodeType.Script),
    [CanvasNodeType.Skill]: nodeDefaults(CanvasNodeType.Skill),
    [CanvasNodeType.Config]: nodeDefaults(CanvasNodeType.Config),
    [CanvasNodeType.Video]: nodeDefaults(CanvasNodeType.Video),
    [CanvasNodeType.Audio]: nodeDefaults(CanvasNodeType.Audio),
    [CanvasNodeType.Frame]: nodeDefaults(CanvasNodeType.Frame),
    [CanvasNodeType.Markdown]: nodeDefaults(CanvasNodeType.Markdown),
    [CanvasNodeType.Svg]: nodeDefaults(CanvasNodeType.Svg),
    [CanvasNodeType.Html]: nodeDefaults(CanvasNodeType.Html),
    [CanvasNodeType.Panorama]: nodeDefaults(CanvasNodeType.Panorama),
    [CanvasNodeType.Compare]: nodeDefaults(CanvasNodeType.Compare),
    [CanvasNodeType.Chart]: nodeDefaults(CanvasNodeType.Chart),
    [CanvasNodeType.ColorGrade]: nodeDefaults(CanvasNodeType.ColorGrade),
    [CanvasNodeType.MediaConversion]: nodeDefaults(CanvasNodeType.MediaConversion),
    [CanvasNodeType.BatchTable]: nodeDefaults(CanvasNodeType.BatchTable),
    [CanvasNodeType.ShortplayAsset]: nodeDefaults(CanvasNodeType.ShortplayAsset),
};

export const NODE_SPECS = {
    [CanvasNodeType.Image]: {
        ...NODE_DEFAULT_SIZE[CanvasNodeType.Image],
        metadata: { content: "", status: "idle" },
    },
    [CanvasNodeType.Text]: {
        ...NODE_DEFAULT_SIZE[CanvasNodeType.Text],
        metadata: { content: "", status: "idle", fontSize: 14 },
    },
    [CanvasNodeType.Drawing]: {
        ...NODE_DEFAULT_SIZE[CanvasNodeType.Drawing],
        metadata: { status: "success" },
    },
    [CanvasNodeType.Submap]: {
        ...NODE_DEFAULT_SIZE[CanvasNodeType.Submap],
        metadata: { status: "idle", collapsed: false },
    },
    [CanvasNodeType.Script]: {
        ...NODE_DEFAULT_SIZE[CanvasNodeType.Script],
        metadata: {
            status: "idle",
            workflowKind: "script",
            storyboard: {
                rows: [],
                visibleColumns: [...DEFAULT_STORYBOARD_COLUMNS],
                referenceNodeIds: [],
            },
        },
    },
    [CanvasNodeType.Skill]: {
        ...NODE_DEFAULT_SIZE[CanvasNodeType.Skill],
        metadata: { status: "success" },
    },
    [CanvasNodeType.Config]: {
        ...NODE_DEFAULT_SIZE[CanvasNodeType.Config],
        metadata: { content: "", status: "idle", generationMode: "image" },
    },
    [CanvasNodeType.Video]: {
        ...NODE_DEFAULT_SIZE[CanvasNodeType.Video],
        metadata: { content: "", status: "idle" },
    },
    [CanvasNodeType.Audio]: {
        ...NODE_DEFAULT_SIZE[CanvasNodeType.Audio],
        metadata: { content: "", status: "idle" },
    },
    [CanvasNodeType.Frame]: {
        ...NODE_DEFAULT_SIZE[CanvasNodeType.Frame],
        metadata: { frame: { collapsed: false, expandedWidth: NODE_DEFAULT_SIZE[CanvasNodeType.Frame].width, expandedHeight: NODE_DEFAULT_SIZE[CanvasNodeType.Frame].height } },
    },
    [CanvasNodeType.Markdown]: {
        ...NODE_DEFAULT_SIZE[CanvasNodeType.Markdown],
        metadata: { content: "", status: "idle" },
    },
    [CanvasNodeType.Svg]: {
        ...NODE_DEFAULT_SIZE[CanvasNodeType.Svg],
        metadata: { content: "", status: "idle" },
    },
    [CanvasNodeType.Html]: {
        ...NODE_DEFAULT_SIZE[CanvasNodeType.Html],
        metadata: { content: "", status: "idle" },
    },
    [CanvasNodeType.Panorama]: {
        ...NODE_DEFAULT_SIZE[CanvasNodeType.Panorama],
        metadata: { content: "", status: "idle" },
    },
    [CanvasNodeType.Compare]: {
        ...NODE_DEFAULT_SIZE[CanvasNodeType.Compare],
        metadata: { status: "idle" },
    },
    [CanvasNodeType.Chart]: {
        ...NODE_DEFAULT_SIZE[CanvasNodeType.Chart],
        metadata: { content: "", status: "idle" },
    },
    [CanvasNodeType.ColorGrade]: {
        ...NODE_DEFAULT_SIZE[CanvasNodeType.ColorGrade],
        metadata: { status: "idle" },
    },
    [CanvasNodeType.MediaConversion]: { ...NODE_DEFAULT_SIZE[CanvasNodeType.MediaConversion], metadata: { status: "idle" } },
    [CanvasNodeType.ShortplayAsset]: {
        ...NODE_DEFAULT_SIZE[CanvasNodeType.ShortplayAsset],
        metadata: { status: "success", fontSize: 14 },
    },
    [CanvasNodeType.BatchTable]: {
        ...NODE_DEFAULT_SIZE[CanvasNodeType.BatchTable],
        metadata: {
            status: "idle",
            batchTable: {
                referenceMode: "cells",
                operation: "try_on",
                concurrency: 10,
                referenceColumns: [
                    { id: "reference-1", label: "参考图 1" },
                    { id: "reference-2", label: "参考图 2" },
                    { id: "reference-3", label: "参考图 3" },
                ],
                rows: [],
            },
        },
    },
} satisfies Record<CanvasNodeType, CanvasNodeSpec>;

export function getNodeSpec(type: CanvasNodeType) {
    return NODE_SPECS[type];
}
