import { describe, expect, test } from "bun:test";

import * as generationContract from "../src/lib/canvas/generation-contract";
import { canonicalGenerationMetadata, generationOptionString, nodeGenerationPrompt, synchronizeGenerationSettings } from "../src/lib/canvas/generation-contract";
import { buildImageGenerationMetadata } from "../src/lib/canvas/canvas-project-generation";
import { normalizeSharedCanvas } from "../src/lib/canvas/canvas-relation-normalize";
import { prepareBackendGenerationTask } from "../src/services/api/generation-task";
import { createModelChannel, defaultConfig, encodeChannelModel } from "../src/stores/use-config-store";
import { CanvasNodeType, type CanvasNodeData, type CanvasNodeMetadata } from "../src/types/canvas";

const imageSpec = (options: Record<string, unknown>): CanvasNodeMetadata["generationSettings"] =>
    ({ version: 1, mode: "image", prompt: "spec prompt", options, referenceBindings: [], textInputMode: "append-sources" }) as CanvasNodeMetadata["generationSettings"];

function imageNode(metadata: Record<string, unknown>, width = 400, height = 500): CanvasNodeData {
    return { id: "image", type: CanvasNodeType.Image, title: "图片", position: { x: 0, y: 0 }, width, height, metadata } as CanvasNodeData;
}

function submissionConfig() {
    const channel = createModelChannel({
        id: "test",
        interfaceType: "openai",
        models: ["opaque-model"],
        modelCosts: [{ model: "opaque-model", capability: "image", protocol: "opaque-plugin", billingMode: "fixed_request", unitPriceMicrocredits: 1 }],
    });
    const model = encodeChannelModel(channel.id, "opaque-model");
    return { ...defaultConfig, channels: [channel], model, imageModel: model, size: "16:9", quality: "high", imageResolution: "large", imageParameters: "{}" };
}

describe("批次4：删除 generationSettingsMetadata 派生平铺镜像", () => {
    test("函数已移除，写入器不再从 spec 派生平铺选项键", () => {
        expect("generationSettingsMetadata" in generationContract).toBe(false);
        const spec = imageSpec({ size: "16:9", quality: "high", transparentBackground: true });
        const canonical = canonicalGenerationMetadata(imageNode({ generationSettings: spec }), "image");
        expect(canonical.generationSettings).toEqual(spec);
        expect(nodeGenerationPrompt(imageNode({ generationSettings: spec }))).toBe("spec prompt");
        expect(canonical.size).toBeUndefined();
        expect(canonical.quality).toBeUndefined();
        expect(canonical.transparentBackground).toBeUndefined();

        const synced = synchronizeGenerationSettings(imageNode({ generationSettings: spec }), { prompt: "edited" });
        expect(synced.metadata?.size).toBeUndefined();
        expect(synced.metadata?.quality).toBeUndefined();
        // 门面仍从 spec 读到参数与提示词。
        expect(generationOptionString(synced, "size")).toBe("16:9");
        expect(nodeGenerationPrompt(synced)).toBe("edited");
    });

    test("提示词正文以画布草稿为准，设定域只在无草稿时回落", () => {
        const spec = imageSpec({});
        const draft = imageNode({ generationSettings: spec, prompt: "画布草稿" });
        expect(nodeGenerationPrompt(draft)).toBe("画布草稿");
        expect(canonicalGenerationMetadata(draft, "image").prompt).toBe("画布草稿");
        expect(nodeGenerationPrompt(imageNode({ generationSettings: spec }))).toBe("spec prompt");
    });

    test("结果节点提交参数只存设定域，不写平铺键、不携带编辑器原文", () => {
        const config = { ...defaultConfig, size: "16:9", quality: "high", imageResolution: "large", imageParameters: "{}" };
        const metadata = buildImageGenerationMetadata("generation", config, 1, [], "final image prompt");
        expect(metadata.generationSettings?.prompt).toBe("final image prompt");
        expect(metadata.generationSettings?.options.size).toBe("16:9");
        expect(metadata.generationSettings?.options.quality).toBe("high");
        expect(metadata.generationSettings?.options.imageResolution).toBe("large");
        expect(metadata.generationSettings?.options.imageParameters).toBe("{}");
        // 平铺键已从画布存储退役，只在 wire 层渲染（见下一条 payload 断言）。
        expect((metadata as Record<string, unknown>).size).toBeUndefined();
        expect((metadata as Record<string, unknown>).quality).toBeUndefined();
        expect(metadata.prompt).toBeUndefined();
    });

    test("image 提交 payload 仍带齐 size/quality/imageResolution/imageParameters 与合同本体", async () => {
        const config = submissionConfig();
        const metadata = buildImageGenerationMetadata("generation", config, 1, [], "p");
        const task = await prepareBackendGenerationTask({ mode: "image", prompt: "p", config, metadata });
        const input = task.input as Record<string, unknown>;
        const payloadMetadata = input.metadata as Record<string, unknown>;
        expect(payloadMetadata.size).toBe("16:9");
        expect(payloadMetadata.quality).toBe("high");
        expect(payloadMetadata.imageResolution).toBe("large");
        expect(payloadMetadata.imageParameters).toBe("{}");
        expect((payloadMetadata.generationSettings as { options: Record<string, unknown> }).options.size).toBe("16:9");
    });

    test("删镜像后 spec-only 节点首屏占位框比例与合同读取都稳定", () => {
        const node = imageNode({ generationSettings: imageSpec({ size: "9:16" }) });
        const normalized = normalizeSharedCanvas({ nodes: [node] });
        expect(normalized.nodes[0]!.width).toBeCloseTo(node.width, 0);
        expect(normalized.nodes[0]!.height).toBeCloseTo(node.height, 0);
        expect(generationOptionString(normalized.nodes[0]!, "size")).toBe("9:16");
        expect(normalized.nodes[0]!.metadata?.size).toBeUndefined();
    });
});
