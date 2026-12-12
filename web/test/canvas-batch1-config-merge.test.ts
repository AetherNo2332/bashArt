import { describe, expect, test } from "bun:test";

import * as configPanel from "../src/components/canvas/canvas-config-node-panel";
import { buildNodeConfig } from "../src/components/canvas/canvas-node-prompt-config";
import { buildNodeConfig as reExportedBuildNodeConfig } from "../src/components/canvas/canvas-node-prompt-panel";
import { nodeGenerationRows } from "../src/components/canvas/canvas-node-toolbar";
import { inferVideoHasAudio } from "../src/components/canvas/canvas-node-media-content";
import { applyNodeConfigPatch } from "../src/lib/canvas/canvas-project-domain";
import { buildGenerationConfig } from "../src/lib/canvas/canvas-project-generation";
import { generationOptionString } from "../src/lib/canvas/generation-contract";
import { followsReferenceImageSize } from "../src/lib/canvas/canvas-reference-image-size";
import { defaultConfig } from "../src/stores/use-config-store";
import { CanvasNodeType, type CanvasNodeData } from "../src/types/canvas";

function spec(mode: "image" | "video", options: Record<string, unknown>) {
    return { version: 1, mode, prompt: "p", options, referenceBindings: [], textInputMode: "prompt-only" };
}

function node(type: CanvasNodeType.Video | CanvasNodeType.Image, metadata: Record<string, unknown> = {}): CanvasNodeData {
    return { id: "n", type, title: "n", position: { x: 0, y: 0 }, width: 320, height: 180, metadata } as CanvasNodeData;
}

describe("批次1：A 落档删除后 B 是唯一 buildNodeConfig", () => {
    test("config-node-panel 不再定义/导出私有 builder，prompt-panel 的 re-export 指向 B", () => {
        expect(Object.keys(configPanel)).not.toContain("buildNodeConfig");
        expect(reExportedBuildNodeConfig).toBe(buildNodeConfig);
    });

    test("B 版按合同读取节点显式值（含 Ark 私有素材平铺键）", () => {
        const video = node(CanvasNodeType.Video, {
            arkPrivateAssetUpload: "true",
            generationSettings: spec("video", { generateAudio: false }),
            generateAudio: "true",
        });
        const config = buildNodeConfig({ ...defaultConfig, videoGenerateAudio: "true" }, video, "video", { capability: "video" });
        expect(config.videoArkPrivateAssetUpload).toBe("true");
        expect(config.videoGenerateAudio).toBe("false");
    });
});

describe("批次1：视频设置补丁写合同", () => {
    test("videoSeconds/videoGenerateAudio/videoWatermark 映射为镜像键后进入 generationSettings", () => {
        const patched = applyNodeConfigPatch(node(CanvasNodeType.Video), { seconds: "0", generateAudio: "false", watermark: "true" });
        expect(generationOptionString(patched, "seconds")).toBe("0");
        expect(generationOptionString(patched, "generateAudio")).toBe("false");
        expect(generationOptionString(patched, "watermark")).toBe("true");
    });
});

describe("批次1：全部读点走门面后保持显式值优先", () => {
    test("工具栏：显式 false 显示关闭，显式 true 不被陈旧镜像翻掉，未设置才省略", () => {
        const video = node(CanvasNodeType.Video, {
            generationSettings: spec("video", { durationSeconds: 6, resolution: "1080p", generateAudio: false, watermark: true }),
            generateAudio: "true",
            watermark: "false",
        });
        const rows = nodeGenerationRows(video, "model");
        expect(rows).toContainEqual({ label: "生成声音", value: "关闭" });
        expect(rows).toContainEqual({ label: "水印", value: "开启" });
        expect(rows).toContainEqual({ label: "秒数", value: "6 秒" });
        expect(nodeGenerationRows(node(CanvasNodeType.Video), "model").some((row) => row.label === "生成声音")).toBe(false);
    });

    test("生成配置：合同显式 false / 0 优先于全局默认值与陈旧平铺键", () => {
        const video = node(CanvasNodeType.Video, {
            generationSettings: spec("video", { durationSeconds: 0, generateAudio: false }),
            generateAudio: "true",
            seconds: "6",
        });
        const config = buildGenerationConfig({ ...defaultConfig, videoGenerateAudio: "true", videoSeconds: "6" }, video, "video", { capability: "video" });
        expect(config.videoGenerateAudio).toBe("false");
        // normalizeVideoDuration(0) 会归一化到最小档，但绝不会回落到全局的 6 秒。
        expect(config.videoSeconds).not.toBe("6");
    });

    test("参考图尺寸与视频音频推断也读合同", () => {
        const image = node(CanvasNodeType.Image, { generationSettings: spec("image", { size: "16:9" }), size: "1:1" });
        expect(followsReferenceImageSize(image)).toBe(false);
        expect(inferVideoHasAudio({ generationSettings: spec("video", { generateAudio: false }), generateAudio: "true" })).toBe(false);
        // 平铺键（含 on/off 等遗留写法）不再被读取，没有合同就是未知。
        expect(inferVideoHasAudio({ generateAudio: "on" })).toBeUndefined();
    });
});
