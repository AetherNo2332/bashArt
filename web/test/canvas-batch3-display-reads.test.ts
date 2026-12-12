import { describe, expect, test } from "bun:test";

import { generationOption, generationOptionString } from "../src/lib/canvas/generation-contract";
import { normalizeSharedCanvas } from "../src/lib/canvas/canvas-relation-normalize";
import { CanvasNodeType, type CanvasNodeData, type CanvasNodeMetadata } from "../src/types/canvas";

const imageSpec = (options: Record<string, unknown>): CanvasNodeMetadata["generationSettings"] =>
    ({ version: 1, mode: "image", prompt: "p", options, referenceBindings: [], textInputMode: "append-sources" }) as CanvasNodeMetadata["generationSettings"];

const videoSpec = (options: Record<string, unknown>): CanvasNodeMetadata["generationSettings"] =>
    ({ version: 1, mode: "video", prompt: "p", options, referenceBindings: [], textInputMode: "prompt-only" }) as CanvasNodeMetadata["generationSettings"];

function imageNode(metadata: CanvasNodeData["metadata"]): CanvasNodeData {
    return { id: "image", type: CanvasNodeType.Image, title: "图片", position: { x: 0, y: 0 }, width: 320, height: 180, metadata };
}

describe("批次3：首屏载入含 generationSettings 节点时尺寸/展示不变", () => {
    test("同一份平铺 size，有无 spec 的 normalizeSharedCanvas 得到相同几何，spec 原样保留", () => {
        const mirrorOnly = normalizeSharedCanvas({ nodes: [imageNode({ size: "9:16" })] });
        const withSpec = normalizeSharedCanvas({ nodes: [imageNode({ size: "9:16", generationSettings: imageSpec({ size: "9:16", quality: "high" }) })] });
        expect(withSpec.nodes[0]!.width).toBe(mirrorOnly.nodes[0]!.width);
        expect(withSpec.nodes[0]!.height).toBe(mirrorOnly.nodes[0]!.height);
        expect(withSpec.nodes[0]!.position).toEqual(mirrorOnly.nodes[0]!.position);
        expect(withSpec.nodes[0]!.metadata?.generationSettings?.options.size).toBe("9:16");
    });

    test("情绪图式分歧：spec size 与平铺 size 不同时，载入几何仍按平铺 size，spec 不被覆盖", () => {
        // 提交按 provider 能力写进 spec.options.size；显示按实际产物尺寸写进平铺 size。
        // 两者语义不同，门面读 spec，首屏几何读平铺镜像，互不改写。
        const node = imageNode({ size: "1920x1080", generationSettings: imageSpec({ size: "1024x1024" }) });
        const normalized = normalizeSharedCanvas({ nodes: [node] });
        expect(generationOptionString(normalized.nodes[0]!, "size")).toBe("1024x1024");
        expect(normalized.nodes[0]!.metadata?.size).toBe("1920x1080");
        expect(normalized.nodes[0]!.width / normalized.nodes[0]!.height).toBeCloseTo(1920 / 1080, 2);
    });
});

describe("批次3：展示读点门面不破坏三态语义", () => {
    test("合同显式 false / 0 不被陈旧平铺镜像回落", () => {
        const metadata: CanvasNodeMetadata = {
            generateAudio: "true",
            seconds: "9",
            watermark: "true",
            generationSettings: videoSpec({ generateAudio: false, durationSeconds: 0, watermark: false }),
        };
        expect(generationOption({ metadata }, "generateAudio")).toBe(false);
        expect(generationOption({ metadata }, "seconds")).toBe(0);
        expect(generationOption({ metadata }, "watermark")).toBe(false);
        expect(generationOptionString({ metadata }, "generateAudio")).toBe("false");
    });
});
