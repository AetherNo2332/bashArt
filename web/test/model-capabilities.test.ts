import assert from "node:assert/strict";
import test from "node:test";

// Bun 直接执行 TypeScript 测试时需要保留扩展名；生产 tsconfig 不包含 test/。
import { AUDIO_SPEED_LIMITS, DOUBAO_AUDIO_FORMAT_VALUES, DOUBAO_AUDIO_VOICES, OPENAI_AUDIO_FORMAT_VALUES, OPENAI_AUDIO_VOICE_IDS } from "../src/lib/canvas/generation-contract.generated.ts";
import { normalizeGenerationCount } from "../src/lib/generation-batch-limit.ts";
import {
    DEFAULT_VIDEO_PROMPT_MAX_CHARS,
    AUDIO_SPEED_LIMITS as EXPORTED_SPEED_LIMITS,
    DOUBAO_AUDIO_FORMAT_VALUES as EXPORTED_DOUBAO_FORMATS,
    DOUBAO_AUDIO_VOICES as EXPORTED_DOUBAO_VOICES,
    OPENAI_AUDIO_FORMAT_VALUES as EXPORTED_OPENAI_FORMATS,
    OPENAI_AUDIO_VOICE_IDS as EXPORTED_OPENAI_VOICES,
    defaultModelCapabilityConfig,
    normalizeImageValue,
    normalizeVideoValue,
} from "../src/lib/model-capabilities.ts";

// 前端只从后端 codegen 产物读取渠道静态值域；model-capabilities 仅做再导出，
// 两份引用必须指向同一对象（出现本地拷贝时这里会失败）。
test("audio value domains are re-exported from the generation contract artifact", () => {
    assert.equal(EXPORTED_OPENAI_VOICES, OPENAI_AUDIO_VOICE_IDS);
    assert.equal(EXPORTED_OPENAI_FORMATS, OPENAI_AUDIO_FORMAT_VALUES);
    assert.equal(EXPORTED_DOUBAO_FORMATS, DOUBAO_AUDIO_FORMAT_VALUES);
    assert.equal(EXPORTED_DOUBAO_VOICES, DOUBAO_AUDIO_VOICES);
    assert.equal(EXPORTED_SPEED_LIMITS, AUDIO_SPEED_LIMITS);
    for (const field of ["value", "label", "scene", "language"]) {
        assert.ok(Object.hasOwn(DOUBAO_AUDIO_VOICES[0], field));
    }
});
import { imageTierAvailable, imageResolutionTiers } from "../src/lib/image-size-presets.ts";
import { workflowFieldIsRatioChoices } from "../src/lib/model-capabilities-workflow.ts";

test("workflow ratio choices use the direct selection control only for ratio values", () => {
    const field = { fieldName: "aspectRatio", fieldType: "SELECT", options: ["auto", "9:16", "16:9", "21:9"] };
    assert.equal(workflowFieldIsRatioChoices(field), true);
    assert.equal(workflowFieldIsRatioChoices({ ...field, options: ["fast", "quality"] }), false);
});

test("Kemei Seedream defaults retain official 1K/1.5K/2K sizes without a 4K preset", () => {
    for (const model of ["doubao-seedream-5-0-pro-260628", "doubao-seedream-5-0-flash-260915"]) {
        const image = defaultModelCapabilityConfig("km-kemei-seedream", model).image!;
        assert.equal(image.references.maxImages, 10);
        assert.equal(image.references.maskSupported, false);
        assert.equal(image.maxOutputs, 1);
        assert.equal(image.size.default, "2048x2048");
        assert.equal(image.quality.supported, false);
        assert.equal(image.size.presets!.length, 24);
        assert.deepEqual([...new Set(image.size.presets!.map((p) => p.tier))], ["1k", "1.5k", "2k"]);
        assert.equal(image.size.presets!.find((p) => p.size === "2816x1584")?.tier, "2k");
        assert.ok(imageResolutionTiers(image).includes("1.5k"));
    }
    assert.deepEqual(imageResolutionTiers(defaultModelCapabilityConfig("openai-image").image!), ["1k", "2k", "4k"]);
});

test("text multimodal capability is not guessed from a model name", () => {
    for (const model of ["gpt-4o", "gemini-2.5-pro", "doubao-seed"]) {
        const text = defaultModelCapabilityConfig(undefined, model).text!;
        assert.equal(text.references.maxImages, 0);
        assert.equal(text.references.maxVideos, 0);
    }
});

test("MiniMax H3 and METASO offer every duration from 4 to 30 seconds", () => {
    for (const protocol of ["minimax-video", "metaso-h3"]) {
        const profile = defaultModelCapabilityConfig(protocol, "MiniMax-H3").video!;
        assert.deepEqual(
            profile.duration.values,
            Array.from({ length: 27 }, (_, index) => index + 4),
        );
        assert.equal(profile.duration.default, 5);
        for (const seconds of ["4", "15", "16", "20", "30"]) {
            assert.equal(normalizeVideoValue(profile, { seconds, ratio: "16:9", resolution: "768P" }).seconds, seconds);
        }
    }
});

test("switching to MiniMax H3 replaces an unsupported 720p value with 768P", () => {
    const profile = defaultModelCapabilityConfig("minimax-video", "MiniMax-H3").video!;

    assert.deepEqual(normalizeVideoValue(profile, { seconds: "11", ratio: "16:9", resolution: "720" }), {
        seconds: "11",
        ratio: "16:9",
        resolution: "768P",
    });
});

// 视频提示词由「输入框文本 + 连线内容 + 技能上下文」合成，技能上下文预算为 32000，
// 合成结果远长于用户手输内容。默认上限过小会把正常可用的画布工作流拦在本地预检。
// 这里锁定默认值本身，避免被改回偏小值（前端放行/后端拒绝的判定必须同源）。
test("video prompt default allows a composed canvas prompt", () => {
    assert.equal(DEFAULT_VIDEO_PROMPT_MAX_CHARS, 8000);
    for (const protocol of [undefined, "seedance-videos-compatible", "agnes-video", "volcengine-ark-video"]) {
        const profile = defaultModelCapabilityConfig(protocol, "test-model");
        assert.equal(profile.video!.references.promptMaxChars, DEFAULT_VIDEO_PROMPT_MAX_CHARS);
    }
});

test("raising the video default leaves text and image limits untouched", () => {
    // 只放宽视频默认值，避免顺带改变其它能力的判定口径。
    const profile = defaultModelCapabilityConfig("seedance-videos-compatible", "sd-2.5");
    assert.equal(profile.text!.references.promptMaxChars, 32000);
    assert.equal(profile.image!.references.promptMaxChars, 32000);
});

test("Midjourney protocol defaults expose only supported controls and one submission", () => {
    for (const [protocol, model, tier, maxImages, mask, promptMaxChars, ratios] of [
        ["cangyuan-midjourney-v7", "midjourney-v7", "1k", 5, false, 4000, 10],
        ["cangyuan-midjourney-v82", "midjourney-1k", "1k", 1, true, 32000, 15],
        ["cangyuan-midjourney-v82", "midjourney-2k", "2k", 1, true, 32000, 15],
        ["cangyuan-midjourney-v82", "", "1k", 1, true, 32000, 15],
    ] as const) {
        const image = defaultModelCapabilityConfig(protocol, model).image!;
        assert.equal(image.references.maxImages, maxImages);
        assert.equal(image.references.maskSupported, mask);
        assert.equal(image.references.promptMaxChars, promptMaxChars);
        assert.equal(image.maxOutputs, 1);
        assert.equal(image.quality.supported, false);
        assert.equal(image.transparentBackground.supported, false);
        assert.equal(image.responseFormat.supported, false);
        assert.equal(image.outputFormat.supported, false);
        assert.equal(image.size.parameter, "aspect_ratio");
        assert.equal(image.size.default, "auto");
        assert.equal(image.size.allowCustom, false);
        assert.equal(image.size.presets!.length, ratios);
        assert.equal(image.size.values.length, ratios + 1);
        assert.equal(imageTierAvailable(image, tier), true);
        assert.equal(imageTierAvailable(image, tier === "1k" ? "2k" : "1k"), false);
        assert.equal(imageTierAvailable(image, "4k"), false);
        assert.deepEqual(normalizeImageValue(image, { size: "16:9", quality: "high", transparentBackground: "true", count: "4" }), { size: "16:9", quality: tier, transparentBackground: "false", count: "1" });
    }
});

test("Kacang protocol selection uses the supplier ratio and reference contracts", () => {
    for (const [protocol, ratio, maxImages, presets, auto] of [
        ["kacang-midjourney-special", "16:9", 1, 10, false],
        ["kacang-midjourney-v7", "16:9", 1, 11, true],
        ["kacang-midjourney", "9:16", 5, 11, true],
    ] as const) {
        const image = defaultModelCapabilityConfig(protocol).image!;
        assert.equal(image.references.maxImages, maxImages);
        assert.equal(image.references.maskSupported, false);
        assert.equal(image.size.default, ratio);
        assert.equal(image.size.values.includes("auto"), auto);
        assert.equal(image.size.presets!.length, presets);
        for (const preset of image.size.presets!) assert.ok(image.size.values.includes(preset.ratio), `${protocol}: preset ${preset.ratio} must be an upstream-supported value`);
        if (auto) assert.ok(image.size.presets!.some((preset) => preset.ratio === "9:21"));
        assert.equal(image.maxOutputs, 1);
        assert.equal(image.size.allowCustom, false);
        assert.equal(image.quality.supported, false);
        assert.equal(image.responseFormat.supported, false);
        assert.equal(image.transparentBackground.supported, false);
        assert.equal(image.outputFormat.supported, false);
        assert.equal(imageTierAvailable(image, "1k"), true);
        assert.equal(imageTierAvailable(image, "2k"), false);
        assert.equal(imageTierAvailable(image, "4k"), false);
        assert.deepEqual(normalizeImageValue(image, { size: "bad", quality: "high", transparentBackground: "true", count: "4" }), { size: ratio, quality: "1k", transparentBackground: "false", count: "1" });
    }
});

// count 是拆单数：负数、0、非数字一律回落 1，绝不取绝对值（否则 -3 会被静默当成「生成 3 张」）。
// 上限是模型单次出图上限 profile.maxOutputs，与画布拆单上限 MAX_GENERATION_BATCH 是两套语义。
test("normalizeImageValue clamps count to model maxOutputs and never abs-negates invalid input", () => {
    const profile = defaultModelCapabilityConfig("gemini-image").image!;
    assert.equal(profile.maxOutputs, 4);

    // 负数回落 1。
    assert.equal(normalizeImageValue(profile, { count: "-3" }).count, "1");
    // 上限是模型单次出图上限，不是画布拆单上限 15。
    assert.equal(normalizeImageValue(profile, { count: "99" }).count, "4");
    // 非数字回落 1（NaN 分支不受去掉 Math.abs 影响）。
    assert.equal(normalizeImageValue(profile, { count: "abc" }).count, "1");
    // 至少 1 张，0 回落 1。
    assert.equal(normalizeImageValue(profile, { count: "0" }).count, "1");
    // 小数向下取整。
    assert.equal(normalizeImageValue(profile, { count: "2.9" }).count, "2");
    // 缺省回落 1。
    assert.equal(normalizeImageValue(profile, {}).count, "1");
});

// 这一条是本批核心守卫：锁住 normalizeImageValue 与 normalizeGenerationCount 不再分叉。
test("normalizeImageValue count agrees with normalizeGenerationCount for every input shape", () => {
    for (const protocol of ["openai-image", "gemini-image"] as const) {
        const profile = defaultModelCapabilityConfig(protocol).image!;
        for (const input of ["-3", "-1", "0", "1", "2", "2.9", "4", "15", "99", "abc", "", undefined]) {
            assert.equal(Number(normalizeImageValue(profile, { count: input }).count), normalizeGenerationCount(input, profile.maxOutputs), `${protocol} count=${String(input)} must match normalizeGenerationCount`);
        }
    }
});
