import { describe, expect, test } from "bun:test";

import { generationOption, generationOptionBoolean, generationOptionNumber, generationOptionString } from "../src/lib/canvas/generation-contract";
import { CanvasNodeType, type CanvasNodeData } from "../src/types/canvas";

function spec(mode: "image" | "video" | "audio", options: Record<string, unknown>) {
    return { version: 1, mode, prompt: "p", options, referenceBindings: [], textInputMode: "append-sources" };
}

function node(type: CanvasNodeType, metadata: Record<string, unknown> = {}): CanvasNodeData {
    return { id: "n", type, title: "n", position: { x: 0, y: 0 }, width: 100, height: 100, metadata } as CanvasNodeData;
}

describe("选项级门面：config 节点也读得到已存合同", () => {
    // 缺口 1 回归守卫：config 节点不是 image/video/audio，readNodeGenerationSpec 会按类型派生出
    // undefined；门面必须走 storedNodeGenerationSpec（类型无关），否则 config 节点的选项永远读空。
    test("type=config 且 metadata 有 generationSpec → 能读到选项", () => {
        const config = node(CanvasNodeType.Config, { generationSpec: spec("video", { durationSeconds: 6, resolution: "1080p" }) });
        expect(generationOption(config, "seconds")).toBe(6);
        expect(generationOption(config, "vquality")).toBe("1080p");
        expect(generationOptionNumber(config, "seconds")).toBe(6);
        expect(generationOptionString(config, "vquality")).toBe("1080p");
    });

    test("config 节点没有合同也没有平铺键 → undefined，不抛错", () => {
        const config = node(CanvasNodeType.Config, {});
        expect(generationOption(config, "seconds")).toBeUndefined();
    });
});

describe("选项级门面：legacy 平铺键兜底", () => {
    // 迁移期兜底：只有平铺键、没有 generationSpec 的历史节点仍要读得到。
    test('只有 metadata.seconds = "6"、无 generationSpec → 返回 6', () => {
        const video = node(CanvasNodeType.Video, { seconds: "6" });
        expect(generationOption(video, "seconds")).toBe(6);
        expect(generationOptionNumber(video, "seconds")).toBe(6);
        // 兼容现存 String(...) 读法：字符串 wire format 原样返回。
        expect(generationOptionString(video, "seconds")).toBe("6");
    });

    test('布尔平铺键 "true" 解析为 true，"false" 解析为 false', () => {
        const video = node(CanvasNodeType.Video, { generateAudio: "true", watermark: "false" });
        expect(generationOptionBoolean(video, "generateAudio")).toBe(true);
        expect(generationOptionBoolean(video, "watermark")).toBe(false);
    });
});

describe("选项级门面：显式 false / 0 不被陈旧镜像回落", () => {
    // 缺口 3 核心：现存代码写 metadata.generateAudio === "true"，且 "false" 是 truthy。
    // 合同已存 false 时，陈旧的 "true" 平铺镜像必须让位。
    test('options.generateAudio = false 且平铺 generateAudio = "true" → false', () => {
        const video = node(CanvasNodeType.Video, {
            generationSpec: spec("video", { generateAudio: false }),
            generateAudio: "true",
        });
        expect(generationOption(video, "generateAudio")).toBe(false);
        expect(generationOptionBoolean(video, "generateAudio")).toBe(false);
        // 现有 === "true" 比较会得到 true，这正是本门面要替换掉的错误行为。
        expect(generationOptionString(video, "generateAudio")).toBe("false");
    });

    test('options.durationSeconds = 0 且平铺 seconds = "6" → 0', () => {
        const video = node(CanvasNodeType.Video, {
            generationSpec: spec("video", { durationSeconds: 0 }),
            seconds: "6",
        });
        expect(generationOption(video, "seconds")).toBe(0);
        expect(generationOptionNumber(video, "seconds")).toBe(0);
    });

    test("已存合同显式字符串优先于平铺镜像", () => {
        const video = node(CanvasNodeType.Video, {
            generationSpec: spec("video", { resolution: "720p" }),
            vquality: "1080p",
        });
        expect(generationOption(video, "vquality")).toBe("720p");
    });

    test("合同里缺失的选项才回落平铺键（不是整体二选一）", () => {
        const video = node(CanvasNodeType.Video, {
            generationSpec: spec("video", { durationSeconds: 8 }),
            seconds: "6",
            vquality: "1080p",
        });
        expect(generationOption(video, "seconds")).toBe(8);
        expect(generationOption(video, "vquality")).toBe("1080p");
    });
});

describe("选项级门面：平铺键 → 合同名反查", () => {
    // 缺口 2：合同名与平铺键不同名（durationSeconds ↔ seconds、resolution ↔ vquality），
    // 反查表从产物 GENERATION_OPTION_MIRROR_KEYS 派生，前端不另手写一份。
    test("seconds 读到 options.durationSeconds，vquality 读到 options.resolution", () => {
        const video = node(CanvasNodeType.Video, { generationSpec: spec("video", { durationSeconds: 10, resolution: "4k" }) });
        expect(generationOption(video, "seconds")).toBe(10);
        expect(generationOption(video, "vquality")).toBe("4k");
        // 合同名本身也接受，调用点迁移期间两种写法并存不会读空。
        expect(generationOption(video, "durationSeconds")).toBe(10);
        expect(generationOption(video, "resolution")).toBe("4k");
    });

    test("同名平铺键照常工作（size / quality / audioVoice）", () => {
        const image = node(CanvasNodeType.Image, { generationSpec: spec("image", { size: "16:9", quality: "high" }) });
        expect(generationOptionString(image, "size")).toBe("16:9");
        expect(generationOptionString(image, "quality")).toBe("high");
        const audio = node(CanvasNodeType.Audio, { generationSpec: spec("audio", { audioVoice: "" }) });
        // allowEmpty 字段的空串是显式值，不是「未设置」。
        expect(generationOptionString(audio, "audioVoice")).toBe("");
    });
});

describe("选项级门面：三态语义", () => {
    test("都没有 → undefined，不是空串、不是 0、不是 false", () => {
        const image = node(CanvasNodeType.Image, {});
        const value = generationOption(image, "size");
        expect(value).toBeUndefined();
        expect(value).not.toBe("");
        expect(value).not.toBe(0);
        expect(value).not.toBe(false);
        expect(generationOptionString(image, "size")).toBeUndefined();
        expect(generationOptionBoolean(image, "transparentBackground")).toBeUndefined();
        expect(generationOptionNumber(image, "seconds")).toBeUndefined();
    });

    test("空串在 allowEmpty=false 字段上等同未设置", () => {
        const image = node(CanvasNodeType.Image, { size: "" });
        expect(generationOption(image, "size")).toBeUndefined();
    });

    test("未知键 → undefined，不抛错", () => {
        const image = node(CanvasNodeType.Image, { generationSpec: spec("image", { size: "1:1" }) });
        expect(generationOption(image, "notAFlatKey")).toBeUndefined();
        expect(generationOptionString(image, "notAFlatKey")).toBeUndefined();
        expect(generationOptionBoolean(image, "notAFlatKey")).toBeUndefined();
        expect(generationOptionNumber(image, "notAFlatKey")).toBeUndefined();
    });

    test("非法历史平铺值按未设置处理，不让渲染路径抛错", () => {
        const video = node(CanvasNodeType.Video, { seconds: "abc" });
        expect(generationOption(video, "seconds")).toBeUndefined();
        expect(generationOptionNumber(video, "seconds")).toBeUndefined();
    });

    test("损坏的 generationSpec 不抛错，迁移期仍走 legacy 平铺兜底", () => {
        // 合同存在但非法（未知字段）：按「没有合同」处理，而不是让渲染路径抛错。
        // 今天这些读点只读平铺镜像、完全不看合同，所以迁移期行为不变要求继续走 legacy 兜底。
        const video = node(CanvasNodeType.Video, {
            generationSpec: { version: 1, mode: "video", prompt: "p", options: { bogus: 1 }, referenceBindings: [], textInputMode: "append-sources" },
            generateAudio: "true",
        });
        expect(() => generationOption(video, "generateAudio")).not.toThrow();
        expect(generationOption(video, "generateAudio")).toBe(true);
        const bare = node(CanvasNodeType.Video, {
            generationSpec: { version: 1, mode: "video", prompt: "p", options: { bogus: 1 }, referenceBindings: [], textInputMode: "append-sources" },
        });
        expect(generationOption(bare, "generateAudio")).toBeUndefined();
    });
});

describe("选项级门面：不越界", () => {
    test("不回落全局配置：节点没有值就是 undefined", () => {
        const image = node(CanvasNodeType.Image, {});
        // 全局默认值属于调用点，门面只回答「节点上取到了什么」。
        expect(generationOption(image, "size")).toBeUndefined();
    });

    test("不改写节点 metadata", () => {
        const metadata = { generationSpec: spec("video", { durationSeconds: 6 }), seconds: "6" };
        const video = node(CanvasNodeType.Video, metadata);
        generationOption(video, "seconds");
        expect(video.metadata).toBe(metadata as never);
        expect(video.metadata?.seconds).toBe("6");
    });
});
