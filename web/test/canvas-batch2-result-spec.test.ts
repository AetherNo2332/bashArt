import { describe, expect, test } from "bun:test";

import { buildAudioGenerationMetadata, buildImageGenerationMetadata, buildVideoGenerationMetadata } from "../src/lib/canvas/canvas-project-generation";
import { GENERATION_OPTION_FIELDS, GENERATION_OPTION_MIRROR_KEYS } from "../src/lib/canvas/generation-contract.generated";
import { generationOption } from "../src/lib/canvas/generation-contract";
import { defaultConfig } from "../src/stores/use-config-store";
import { CanvasNodeType, type CanvasNodeData, type CanvasNodeMetadata } from "../src/types/canvas";

type Mode = "image" | "video" | "audio";

function expectMirrorConsistency(metadata: CanvasNodeMetadata, mode: Mode) {
    const spec = metadata.generationSettings!;
    for (const field of GENERATION_OPTION_FIELDS) {
        if (!(field.modes as readonly string[]).includes(mode)) continue;
        const expected = spec.options[field.name as keyof typeof spec.options];
        const mirrorKey = GENERATION_OPTION_MIRROR_KEYS[field.name].key as keyof CanvasNodeMetadata;
        if (expected === undefined) {
            expect(metadata[mirrorKey]).toBeUndefined();
            continue;
        }
        const wire = typeof expected === "boolean" || typeof expected === "number" ? String(expected) : expected;
        expect(metadata[mirrorKey]).toBe(wire);
    }
}

function videoNode(frameIds: string[] = []): CanvasNodeData {
    return {
        id: "video",
        type: CanvasNodeType.Video,
        title: "video",
        position: { x: 0, y: 0 },
        width: 320,
        height: 180,
        metadata: {
            videoStartFrameNodeId: frameIds[0],
            videoEndFrameNodeId: frameIds[1],
        },
    };
}

describe("批次2：结果节点写入 generationSettings", () => {
    test("image 结果带合同，count 是拆单数不进 options，平铺镜像与 options 一致", () => {
        const metadata = buildImageGenerationMetadata("generation", { ...defaultConfig, size: "16:9", quality: "high" }, 7, [], "final image prompt");
        expect(metadata.generationSettings?.mode).toBe("image");
        expect(metadata.generationSettings?.prompt).toBe("final image prompt");
        expect(metadata.generationSettings?.textInputMode).toBe("append-sources");
        expect(metadata.generationSettings?.options).not.toHaveProperty("count");
        expect(metadata.count).toBe(7);
        expect(metadata.composerContent).toBeUndefined();
        expectMirrorConsistency(metadata, "image");
    });

    test("audio 结果带合同且保留调用点专有平铺键", () => {
        const config = { ...defaultConfig, audioVoice: "alloy", audioFormat: "wav", audioSpeed: "1.5", audioInstructions: "calm" };
        const metadata = buildAudioGenerationMetadata(config, "final audio prompt");
        expect(metadata.generationSettings?.mode).toBe("audio");
        expect(metadata.generationSettings?.prompt).toBe("final audio prompt");
        expect(metadata.audioVoice).toBe("alloy");
        expect(metadata.audioFormat).toBe("wav");
        expectMirrorConsistency(metadata, "audio");
    });

    test("video 结果带合同，首尾帧转为带角色的 bindings，平铺首尾帧不丢", () => {
        const node = videoNode(["first", "last"]);
        const context = {
            referenceImages: [
                { id: "first", name: "first.png", type: "image/png", dataUrl: "data:image/png;base64,AA" },
                { id: "last", name: "last.png", type: "image/png", dataUrl: "data:image/png;base64,BB" },
            ],
            referenceVideos: [{ id: "clip", name: "clip.mp4", type: "video/mp4", url: "https://example.com/clip.mp4" }],
            referenceAudios: [],
        };
        const metadata = buildVideoGenerationMetadata(node, context, { ...defaultConfig, videoSeconds: "6" }, "final video prompt");
        expect(metadata.generationSettings?.mode).toBe("video");
        expect(metadata.generationSettings?.prompt).toBe("final video prompt");
        expect(metadata.generationSettings?.textInputMode).toBe("prompt-only");
        expect(metadata.generationSettings?.referenceBindings.map((binding) => [binding.nodeId, binding.role])).toEqual([
            ["first", "first-frame"],
            ["last", "last-frame"],
            ["clip", "reference"],
        ]);
        expect(metadata.videoStartFrameNodeId).toBe("first");
        expect(metadata.videoEndFrameNodeId).toBe("last");
        expectMirrorConsistency(metadata, "video");
    });

    test("显式 false / 0 不被陈旧平铺镜像顶掉", () => {
        const config = { ...defaultConfig, videoGenerateAudio: "false", videoWatermark: "false", videoSeconds: "0" };
        const metadata = buildVideoGenerationMetadata(videoNode(), undefined, config, "p");
        const stale = { ...metadata, generateAudio: "true", seconds: "9" };
        expect(generationOption({ metadata: stale }, "generateAudio")).toBe(false);
        expect(generationOption({ metadata: stale }, "seconds")).toBe(0);
        expect(generationOption({ metadata: stale }, "watermark")).toBe(false);
        expect(stale.generateAudio).toBe("true");
        expectMirrorConsistency(metadata, "video");
    });
});
