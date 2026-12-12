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
    // 门面走 storedNodeGenerationSettings（类型无关），config 节点有合同就能读到选项。
    test("type=config 且 metadata 有 generationSettings → 能读到选项", () => {
        const config = node(CanvasNodeType.Config, { generationSettings: spec("video", { durationSeconds: 6, resolution: "1080p" }) });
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

describe("选项级门面：cutover 后没有 legacy 平铺回落", () => {
    test("只有平铺键、没有 generationSettings → 全部 undefined", () => {
        const video = node(CanvasNodeType.Video, { seconds: "6", generateAudio: "true", watermark: "true", vquality: "1080p" });
        expect(generationOption(video, "seconds")).toBeUndefined();
        expect(generationOption(video, "generateAudio")).toBeUndefined();
        expect(generationOptionString(video, "vquality")).toBeUndefined();
        expect(generationOptionNumber(video, "seconds")).toBeUndefined();
        expect(generationOptionBoolean(video, "generateAudio")).toBeUndefined();
    });

    test("合同里缺失的选项 → undefined，即使平铺键有值", () => {
        const video = node(CanvasNodeType.Video, { generationSettings: spec("video", { durationSeconds: 8 }), vquality: "1080p" });
        expect(generationOption(video, "seconds")).toBe(8);
        expect(generationOption(video, "vquality")).toBeUndefined();
    });

    // 反向约束：将来有人重新加回「spec 缺失/缺失选项就回落平铺键」，本用例会变红。
    test("陈旧平铺键与 spec 冲突时只认 spec：generateAudio=false / durationSeconds=60", () => {
        const video = node(CanvasNodeType.Video, {
            generateAudio: "true",
            durationSeconds: "0", // 合同名形平铺键也一并放入，确保绝不被读取
            seconds: "0", // 产物声明的真实镜像键
            generationSettings: spec("video", { generateAudio: false, durationSeconds: 60 }),
        });
        expect(generationOption(video, "generateAudio")).toBe(false);
        expect(generationOption(video, "seconds")).toBe(60);
        expect(generationOption(video, "durationSeconds")).toBe(60);
        expect(generationOptionBoolean(video, "generateAudio")).toBe(false);
        expect(generationOptionNumber(video, "seconds")).toBe(60);
    });
});

describe("选项级门面：显式 false / 0 不被陈旧镜像顶掉", () => {
    test('options.generateAudio = false 且平铺 generateAudio = "true" → false', () => {
        const video = node(CanvasNodeType.Video, {
            generationSettings: spec("video", { generateAudio: false }),
            generateAudio: "true",
        });
        expect(generationOption(video, "generateAudio")).toBe(false);
        expect(generationOptionBoolean(video, "generateAudio")).toBe(false);
        expect(generationOptionString(video, "generateAudio")).toBe("false");
    });

    test('options.durationSeconds = 0 且平铺 seconds = "6" → 0', () => {
        const video = node(CanvasNodeType.Video, {
            generationSettings: spec("video", { durationSeconds: 0 }),
            seconds: "6",
        });
        expect(generationOption(video, "seconds")).toBe(0);
        expect(generationOptionNumber(video, "seconds")).toBe(0);
    });

    test("已存合同显式字符串优先于平铺镜像", () => {
        const video = node(CanvasNodeType.Video, {
            generationSettings: spec("video", { resolution: "720p" }),
            vquality: "1080p",
        });
        expect(generationOption(video, "vquality")).toBe("720p");
    });
});

describe("选项级门面：平铺键 → 合同名反查", () => {
    test("seconds 读到 options.durationSeconds，vquality 读到 options.resolution", () => {
        const video = node(CanvasNodeType.Video, { generationSettings: spec("video", { durationSeconds: 10, resolution: "4k" }) });
        expect(generationOption(video, "seconds")).toBe(10);
        expect(generationOption(video, "vquality")).toBe("4k");
        expect(generationOption(video, "durationSeconds")).toBe(10);
        expect(generationOption(video, "resolution")).toBe("4k");
    });

    test("同名平铺键照常工作（size / quality / audioVoice）", () => {
        const image = node(CanvasNodeType.Image, { generationSettings: spec("image", { size: "16:9", quality: "high" }) });
        expect(generationOptionString(image, "size")).toBe("16:9");
        expect(generationOptionString(image, "quality")).toBe("high");
        const audio = node(CanvasNodeType.Audio, { generationSettings: spec("audio", { audioVoice: "" }) });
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

    test("平铺键上的空串/非法值都不被读取", () => {
        expect(generationOption(node(CanvasNodeType.Image, { size: "" }), "size")).toBeUndefined();
        expect(generationOption(node(CanvasNodeType.Video, { seconds: "abc" }), "seconds")).toBeUndefined();
        expect(generationOptionNumber(node(CanvasNodeType.Video, { seconds: "abc" }), "seconds")).toBeUndefined();
    });

    test("未知键 → undefined，不抛错", () => {
        const image = node(CanvasNodeType.Image, { generationSettings: spec("image", { size: "1:1" }) });
        expect(generationOption(image, "notAFlatKey")).toBeUndefined();
        expect(generationOptionString(image, "notAFlatKey")).toBeUndefined();
        expect(generationOptionBoolean(image, "notAFlatKey")).toBeUndefined();
        expect(generationOptionNumber(image, "notAFlatKey")).toBeUndefined();
    });

    test("损坏的 generationSettings 不抛错，按未设置处理（无 legacy 兜底）", () => {
        const malformed = { version: 1, mode: "video", prompt: "p", options: { bogus: 1 }, referenceBindings: [], textInputMode: "append-sources" };
        const video = node(CanvasNodeType.Video, { generationSettings: malformed, generateAudio: "true" });
        expect(() => generationOption(video, "generateAudio")).not.toThrow();
        expect(generationOption(video, "generateAudio")).toBeUndefined();
    });
});

describe("选项级门面：不越界", () => {
    test("不回落全局配置：节点没有值就是 undefined", () => {
        const image = node(CanvasNodeType.Image, {});
        expect(generationOption(image, "size")).toBeUndefined();
    });

    test("不改写节点 metadata", () => {
        const metadata = { generationSettings: spec("video", { durationSeconds: 6 }), seconds: "6" };
        const video = node(CanvasNodeType.Video, metadata);
        generationOption(video, "seconds");
        expect(video.metadata).toBe(metadata as never);
        expect(video.metadata?.seconds).toBe("6");
    });
});
