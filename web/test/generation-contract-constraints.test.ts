import { describe, expect, test } from "bun:test";

import { GENERATION_OPTION_FIELDS, GENERATION_OPTION_MIRROR_KEYS } from "../src/lib/canvas/generation-contract.generated";
import { canonicalGenerationMetadata, nodeGenerationPrompt, readNodeGenerationSettings, specFromConfig, synchronizeGenerationSettings, validateGenerationSettings } from "../src/lib/canvas/generation-contract";
import { defaultConfig } from "../src/stores/use-config-store";
import { CanvasNodeType, type CanvasNodeData } from "../src/types/canvas";

function spec(mode: "image" | "video" | "audio", options: Record<string, unknown>) {
    return { version: 1, mode, prompt: "p", options, referenceBindings: [], textInputMode: "append-sources" };
}

function node(type: CanvasNodeType, metadata: Record<string, unknown> = {}): CanvasNodeData {
    return { id: "n", type, title: "n", position: { x: 0, y: 0 }, width: 100, height: 100, metadata };
}

describe("生成合同校验来自产物 constraint，而不是手写字段知识", () => {
    test("allowEmpty 数据驱动：audioVoice 空串合法，其余字段空串被拒", () => {
        // audioVoice 在目录里声明 allowEmpty，空串表示走渠道默认音色。
        expect(validateGenerationSettings(spec("audio", { audioVoice: "" })).options.audioVoice).toBe("");
        for (const [mode, options] of [
            ["image", { size: "", quality: "", imageResolution: "" }],
            ["video", { resolution: "" }],
            ["audio", { audioFormat: "", audioInstructions: "" }],
        ] as const) {
            for (const name of Object.keys(options)) {
                expect(() => validateGenerationSettings(spec(mode, { [name]: "" })), name).toThrow("不能为空");
            }
        }
    });

    test("constraint.min 数据驱动：durationSeconds < 0 仍被拒", () => {
        expect(() => validateGenerationSettings(spec("video", { durationSeconds: -1 }))).toThrow("不能小于 0");
        expect(validateGenerationSettings(spec("video", { durationSeconds: 0 })).options.durationSeconds).toBe(0);
    });

    test("constraint.max 同样数据驱动，整数字段先被 kind 拦下非整数", () => {
        // step 校验按 min 锚点计算，但对 number kind 的整数字段，optionValue 已经先拒绝非整数，
        // 因此非法档位在这里表现为「必须是整数」；step 逻辑仍是数据驱动的兜底。
        expect(() => validateGenerationSettings(spec("video", { durationSeconds: 1.5 }))).toThrow("必须是整数");
        expect(validateGenerationSettings(spec("video", { durationSeconds: 86400 })).options.durationSeconds).toBe(86400);
    });

    test("count 不是合同字段：写进 options 会被拒，只留在节点 metadata.count", () => {
        // count 是画布拆单数（发 N 个独立任务），不是模型能力选项：产物字段表里没有它，
        // 因此严格校验按「不支持的字段」拒绝，而不是走 constraint 窗口。
        expect(() => validateGenerationSettings(spec("image", { count: 1 }))).toThrow("包含不支持的字段");
        expect(() => validateGenerationSettings(spec("image", { count: 101 }))).toThrow("包含不支持的字段");
    });

    test("合同里的空串判定读 allowEmpty，平铺键不再派生合同", () => {
        const audio = validateGenerationSettings(spec("audio", { audioVoice: "" }));
        expect(audio.options.audioVoice).toBe("");
        // cutover 后没有历史画布：只有平铺字段的节点读不到合同。
        expect(readNodeGenerationSettings(node(CanvasNodeType.Audio, { audioVoice: "" }))).toBeUndefined();
        expect(readNodeGenerationSettings(node(CanvasNodeType.Image, { size: "" }))).toBeUndefined();
    });

    test("同步空串同样读 allowEmpty", () => {
        const edited = synchronizeGenerationSettings({ ...node(CanvasNodeType.Audio), metadata: { audioVoice: "old" } }, { audioVoice: "" });
        expect(readNodeGenerationSettings(edited)?.options.audioVoice).toBe("");
        const cleared = synchronizeGenerationSettings({ ...node(CanvasNodeType.Video), metadata: { seconds: "6", generationSettings: spec("video", { durationSeconds: 6 }) } }, { seconds: "" });
        expect(readNodeGenerationSettings(cleared)?.options.durationSeconds).toBeUndefined();
    });
});

describe("选项名 → 画布平铺键来自产物", () => {
    test("覆盖全部合同字段，count 不在镜像键表里", () => {
        const names = GENERATION_OPTION_FIELDS.map((field) => field.name);
        expect(Object.keys(GENERATION_OPTION_MIRROR_KEYS).sort()).toEqual([...names].sort());
        // count 是画布拆单数，不是合同字段：它没有选项镜像键，画布也不从它派生合同值。
        expect(GENERATION_OPTION_MIRROR_KEYS).not.toHaveProperty("count");
        expect(names).not.toContain("count");
        expect(GENERATION_OPTION_MIRROR_KEYS.durationSeconds).toEqual({ key: "seconds", type: "string" });
        expect(GENERATION_OPTION_MIRROR_KEYS.resolution).toEqual({ key: "vquality", type: "string" });
    });

    test("画布写入器不再从 spec 派生平铺选项键", () => {
        const imageSpec = validateGenerationSettings(spec("image", { size: "16:9", transparentBackground: true }));
        const canonical = canonicalGenerationMetadata(node(CanvasNodeType.Image, { generationSettings: imageSpec }), "image");
        expect(canonical.generationSettings).toEqual(imageSpec);
        expect(nodeGenerationPrompt(node(CanvasNodeType.Image, { generationSettings: imageSpec }))).toBe(imageSpec.prompt);
        expect(canonical.size).toBeUndefined();
        expect(canonical.transparentBackground).toBeUndefined();
        expect(canonical.seconds).toBeUndefined();
        // count 是拆单数，不属于合同。
        expect(canonical.count).toBeUndefined();

        const videoSpecValue = validateGenerationSettings(spec("video", { durationSeconds: 6, generateAudio: false }));
        const synced = synchronizeGenerationSettings(node(CanvasNodeType.Video, { generationSettings: videoSpecValue }), { prompt: "changed" });
        expect(readNodeGenerationSettings(synced)?.options.durationSeconds).toBe(6);
        expect(synced.metadata?.seconds).toBeUndefined();
        expect(synced.metadata?.generateAudio).toBeUndefined();
    });
});

describe("specFromConfig 不再特判 audioVoice", () => {
    test("空音色仍进入合同，空尺寸不会进入", () => {
        const config = { ...defaultConfig, audioVoice: "", size: "" };
        expect(specFromConfig("audio", "你好", config).options.audioVoice).toBe("");
        expect(specFromConfig("image", "p", config).options.size).toBeUndefined();
    });
});
