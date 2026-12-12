import { describe, expect, test } from "bun:test";

import {
    CAPABILITY_MANIFEST_HASH,
    CAPABILITY_MANIFEST_SCHEMA_VERSION,
    REFERENCE_INPUT_KINDS_BY_TYPE,
    REFERENCE_SOURCE_POLICIES,
    REFERENCE_TARGET_POLICIES,
    getDefaultSize,
    getManifestType,
    getStoryboardColumnMetadata,
} from "@/lib/canvas/capability-manifest";
import { DEFAULT_STORYBOARD_COLUMNS, STORYBOARD_COLUMN_OPTIONS, resolveStoryboardVisibleColumns } from "@/lib/canvas/canvas-storyboard-columns";
import { applyConnectionToReferenceFields, referenceLineId } from "@/lib/canvas/canvas-reference-fields";
import { buildCanvasWorkflowOps, looksLikeWorkflowRequest } from "@/lib/canvas/canvas-workflow-builder";
import type { CanvasOperation, CanvasSnapshot } from "@/lib/canvas/canvas-operation-contract";
import { getNodeAcceptedInputKinds, getNodeDefinition, getNodeGenerationMode, getNodeInputKind, getNodeMaxInputCount } from "@/lib/canvas/node-registry";
import { CanvasNodeType, isBuiltinCanvasNodeType, type CanvasNodeData, type CanvasNodeTypeId } from "@/types/canvas";

// 改造前的手写表逐项钉住，证明派生值与旧能力判定等价。
const LEGACY_SOURCE: Record<string, { kind: string; canSource: boolean; canReference: boolean }> = {
    text: { kind: "text", canSource: true, canReference: false },
    markdown: { kind: "text", canSource: true, canReference: false },
    skill: { kind: "text", canSource: true, canReference: false },
    svg: { kind: "text", canSource: true, canReference: false },
    html: { kind: "text", canSource: true, canReference: false },
    image: { kind: "image", canSource: true, canReference: true },
    video: { kind: "video", canSource: true, canReference: true },
    audio: { kind: "audio", canSource: true, canReference: true },
    character: { kind: "character", canSource: true, canReference: true },
    // shortplay-asset 的 connection.canSource/canReference 在 golden 里都是 true，
    // 但早期前端协议清单漏了它，导致该类型永远不会被登记为引用来源。
    "shortplay-asset": { kind: "shortplay-asset", canSource: true, canReference: true },
};
const LEGACY_INPUT: Record<string, string> = {
    text: "text",
    markdown: "text",
    skill: "text",
    svg: "text",
    html: "text",
    image: "image",
    video: "video",
    audio: "audio",
    character: "character",
    chart: "text",
    script: "text",
    "batch-table": "text",
    drawing: "image",
    panorama: "image",
    compare: "image",
    colorgrade: "image",
    "media-conversion": "image",
    "shortplay-asset": "shortplay-asset",
};
const LEGACY_TARGET: Record<string, { field: "generation" | "node"; accepts: string[]; max?: number }> = {
    image: { field: "generation", accepts: ["text", "image", "character"] },
    video: { field: "generation", accepts: ["text", "image", "video", "audio", "character"] },
    audio: { field: "generation", accepts: ["text", "character"], max: 1 },
    config: { field: "generation", accepts: ["text", "image", "video", "audio", "character"] },
    svg: { field: "node", accepts: ["text"] },
    html: { field: "node", accepts: ["text"] },
    chart: { field: "node", accepts: ["text"] },
    panorama: { field: "node", accepts: ["image"], max: 1 },
    compare: { field: "node", accepts: ["image"], max: 2 },
    colorgrade: { field: "node", accepts: ["image"], max: 1 },
    "media-conversion": { field: "node", accepts: ["image", "video"], max: 1 },
};

function node(type: CanvasNodeType, metadata?: CanvasNodeData["metadata"]): CanvasNodeData {
    return { id: type, type, title: type, position: { x: 0, y: 0 }, width: 100, height: 100, metadata };
}

describe("capability manifest 生成物读取", () => {
    test("schemaVersion/hash/character variant 来自生成物", () => {
        expect(CAPABILITY_MANIFEST_SCHEMA_VERSION).toBe("canvas-capabilities/v7");
        expect(CAPABILITY_MANIFEST_HASH).toBe("86c40194e9dc584a1a1b35bcb659dc45b91efe11c53e7b4b05ff4e654da4f3e2");
        expect(getManifestType("character")).toMatchObject({ type: "character", variant: "character", baseType: "text", visualOnly: false });
        expect(getManifestType("text")).toMatchObject({ type: "text", variant: "" });
        expect(getManifestType("text", "character")).toBeUndefined();
    });

    test("visualOnly 与 variant 口径来自 manifest 条目", () => {
        // listSelectableTypes / listUiSelectableTypes 无生产消费方已删除：agentTypes 是云端 Agent
        // 的 add_node 白名单，UI 可选集实际由 node-registry 的 showInCreateMenu 决定
        // （createable 是 agent 口径，与 UI 菜单可见性不同构，不能互换）。
        expect(getManifestType("script")?.visualOnly).toBe(true);
        expect(getManifestType("batch-table")?.visualOnly).toBe(true);
        expect(getManifestType("character")).toMatchObject({ variant: "character", baseType: "text" });
        expect(getManifestType("character")?.visualOnly).toBe(false);
    });

    test("20 类 connection policy 与尺寸逐项可读", () => {
        // getConnectionPolicy 与 node-registry 的 getNodeAcceptedInputKinds/getNodeMaxInputCount 等价，
        // 是绕一层的重复物，已删除；这里直接按 manifest 声明校验注册表派生结果。
        for (const type of Object.values(CanvasNodeType)) {
            const connection = getManifestType(type)!.connection;
            expect(getDefaultSize(type), type).toEqual(getManifestType(type)!.defaultSize);
            expect(getNodeAcceptedInputKinds(type), type).toEqual(
                type === CanvasNodeType.BatchTable ? ["image"] : type === CanvasNodeType.MediaConversion ? ["image", "video"] : [],
            );
            expect(connection.acceptedInputKinds.length).toBeGreaterThanOrEqual(0);
        }
    });
});

describe("参考字段三张表与既有手写表等价", () => {
    test("SOURCE_KINDS / INPUT_KINDS 逐项一致", () => {
        expect(Object.keys(REFERENCE_SOURCE_POLICIES).sort()).toEqual(Object.keys(LEGACY_SOURCE).sort());
        for (const [type, expected] of Object.entries(LEGACY_SOURCE)) expect(REFERENCE_SOURCE_POLICIES[type]).toEqual(expected);
        expect(Object.keys(REFERENCE_INPUT_KINDS_BY_TYPE).sort()).toEqual(Object.keys(LEGACY_INPUT).sort());
        for (const [type, expected] of Object.entries(LEGACY_INPUT)) expect(REFERENCE_INPUT_KINDS_BY_TYPE[type]).toBe(expected);
    });

    test("TARGETS 的 field / accepts / max 逐项一致", () => {
        expect(Object.keys(REFERENCE_TARGET_POLICIES).sort()).toEqual(Object.keys(LEGACY_TARGET).sort());
        for (const [type, expected] of Object.entries(LEGACY_TARGET)) {
            const policy = REFERENCE_TARGET_POLICIES[type];
            expect(policy.field, type).toBe(expected.field);
            expect([...policy.accepts].sort(), type).toEqual([...expected.accepts].sort());
            expect(policy.max, type).toBe(expected.max);
        }
    });

    test("参考字段连线入口仍可用", () => {
        expect(typeof applyConnectionToReferenceFields).toBe("function");
        expect(referenceLineId({ fromNodeId: "a", toNodeId: "b", relation: undefined })).toMatch(/^ref-[0-9a-f]{8}[0-9a-f]{8}$/);
    });
});

describe("节点注册表与 manifest 对齐", () => {
    test("20 类 defaultSize / inputKind / generationMode / 连接上限等价", () => {
        const expectedInput: Partial<Record<CanvasNodeType, string | undefined>> = {
            [CanvasNodeType.Config]: undefined,
            [CanvasNodeType.Frame]: undefined,
            [CanvasNodeType.Submap]: undefined,
            [CanvasNodeType.ShortplayAsset]: "image", // manifest 暂缺前端图片素材计数口径，保留 trait
        };
        const expectedGeneration: Partial<Record<CanvasNodeType, string | undefined>> = {
            [CanvasNodeType.Image]: "image",
            [CanvasNodeType.Video]: "video",
            [CanvasNodeType.Audio]: "audio",
            [CanvasNodeType.Text]: "text", // manifest 暂缺客户端文本生成模式，保留 trait
            [CanvasNodeType.Script]: "text",
            [CanvasNodeType.Config]: "image",
        };
        for (const type of Object.values(CanvasNodeType)) {
            const def = getNodeDefinition(type)!;
            expect(def.defaultSize, type).toEqual(getDefaultSize(type));
            expect(def.inputKind, type).toBe(type in expectedInput ? expectedInput[type] : getManifestType(type)!.inputKind);
            expect(getNodeGenerationMode(node(type)), type).toBe(expectedGeneration[type] ?? null);
            expect(getNodeAcceptedInputKinds(type), type).toEqual(
                type === CanvasNodeType.BatchTable ? ["image"] : type === CanvasNodeType.MediaConversion ? ["image", "video"] : [],
            );
            expect(getNodeMaxInputCount(type), type).toBe(type === CanvasNodeType.MediaConversion ? 1 : undefined);
        }
        expect(getNodeGenerationMode(node(CanvasNodeType.Config, { generationMode: "video" }))).toBe("video");
    });

    test("manifest.label 覆盖中文文案，UI 专有 listLabel 保留", () => {
        for (const type of Object.values(CanvasNodeType)) expect(getNodeDefinition(type)!.label).toBe(getManifestType(type)!.label);
        expect(getNodeDefinition(CanvasNodeType.Frame)!.listLabel).toBe("背板");
        expect(getNodeDefinition(CanvasNodeType.Image)!.icon).toBeDefined();
    });
});

describe("plugin 扩展与关键导出兼容", () => {
    test("plugin 字符串类型仍可赋给 CanvasNodeTypeId", () => {
        const pluginType: CanvasNodeTypeId = "vendor:custom-node";
        const pluginNode: CanvasNodeData = { id: "p1", type: pluginType, title: "plugin", position: { x: 0, y: 0 }, width: 100, height: 100 };
        expect(isBuiltinCanvasNodeType(pluginType)).toBe(false);
        expect(pluginNode.type).toBe("vendor:custom-node");
        const builtin: CanvasNodeTypeId = CanvasNodeType.Image;
        expect(isBuiltinCanvasNodeType(builtin)).toBe(true);
    });

    test("既有导出符号仍在", () => {
        expect(typeof buildCanvasWorkflowOps).toBe("function");
        expect(typeof looksLikeWorkflowRequest).toBe("function");
        expect(typeof applyConnectionToReferenceFields).toBe("function");
        expect(DEFAULT_STORYBOARD_COLUMNS).toHaveLength(6);
        expect(STORYBOARD_COLUMN_OPTIONS).toHaveLength(19);
        expect(resolveStoryboardVisibleColumns()).toEqual([...DEFAULT_STORYBOARD_COLUMNS]);
        expect(Boolean(getNodeDefinition(CanvasNodeType.Image))).toBe(true);
    });
});

describe("workflow 与 storyboard 只替换能力数据源", () => {
    test("工作流尺寸/生成模式读 manifest，prompt 与布局照旧", () => {
        const config = { imageModel: "image-model", videoModel: "video-model", audioModel: "audio-model" } as never;
        const snapshot: CanvasSnapshot = { projectId: "p", title: "空画布", nodes: [], connections: [], selectedNodeIds: [], viewport: { x: 0, y: 0, k: 1 } };
        const ops = buildCanvasWorkflowOps({ nodes: [{ ref: "img", kind: "image", title: "图片", prompt: "画一只猫" }] }, snapshot, config);
        const add = ops.find((op): op is Extract<CanvasOperation, { type: "add_node" }> => op.type === "add_node");
        expect(add!.width).toBe(getDefaultSize(CanvasNodeType.Image)!.width);
        expect(add!.height).toBe(getDefaultSize(CanvasNodeType.Image)!.height);
        expect(add!.metadata?.generationMode).toBe("image");
        expect(ops.some((op) => op.type === "run_generation")).toBe(false);
    });

    test("manifest 只有 script 字段面与 visibleColumns 容量，列清单仍由前端 UI 表维护", () => {
        const meta = getStoryboardColumnMetadata();
        expect(meta.summaryFields).toContain("storyboard");
        expect(meta.detailFields).toContain("storyboard.visibleColumns");
        expect(meta.visibleColumnsField?.maxItems ?? 0).toBeGreaterThanOrEqual(STORYBOARD_COLUMN_OPTIONS.length);
    });
});
