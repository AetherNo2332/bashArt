import assert from "node:assert/strict";
import test from "node:test";

// Bun 直接执行 TypeScript 测试时需要保留扩展名；生产 tsconfig 不包含 test/。
import { AUDIO_SPEED_LIMITS, defaultAudioCapabilityConfig, defaultModelCapabilityConfig, modelCapabilityConfigFor, normalizeAudioValue, normalizeModelCapabilityConfig, resolveAudioCapabilityConfig } from "../src/lib/model-capabilities.ts";
import { DOUBAO_AUDIO_VOICES, DOUBAO_DEFAULT_AUDIO_VOICE, OPENAI_AUDIO_FORMAT_VALUES, OPENAI_AUDIO_VOICE_IDS } from "../src/lib/canvas/generation-contract.generated.ts";
import { audioVoiceLabelForConfig, audioVoiceOptionsForConfig } from "../src/lib/audio-generation.ts";

// 后端 generation.IsCapabilityOptionFor("audio") 的白名单就是这四项；
// 语言、方言、情绪参数不在其中，因此能力契约也不能声明它们。
test("audio capability config declares exactly the four backend-routed fields", () => {
    for (const protocol of [undefined, "openai-audio", "doubao-streaming-tts"]) {
        const audio = defaultAudioCapabilityConfig(protocol);
        assert.deepEqual(Object.keys(audio).sort(), ["format", "instructions", "speed", "voice"]);
    }
});

test("audio defaults follow the channel protocol", () => {
    const openai = defaultAudioCapabilityConfig("openai-audio");
    assert.deepEqual(openai.format.values, ["mp3", "wav", "opus", "aac", "flac", "pcm"]);
    assert.equal(openai.format.default, "mp3");
    assert.equal(openai.voice.default, "alloy");
    assert.equal(openai.voice.allowCustom, true);
    assert.equal(openai.instructions.supported, true);

    const doubao = defaultAudioCapabilityConfig("doubao-streaming-tts");
    assert.deepEqual(doubao.format.values, ["mp3", "wav", "ogg_opus", "pcm"]);
    // 豆包音色是自由 ID：候选表只做输入提示，默认留空表示按提示词生成。
    assert.equal(doubao.voice.default, "");
    assert.ok(doubao.voice.options.length > 0);
    assert.ok(doubao.voice.options.includes("zh_female_shuangkuaisisi_moon_bigtts"));
    // 豆包协议没有独立映射声音指令参数，要求写进节点提示词。
    assert.equal(doubao.instructions.supported, false);
});

test("every audio profile keeps the same speed window", () => {
    for (const protocol of [undefined, "openai-audio", "doubao-streaming-tts"]) {
        const audio = defaultAudioCapabilityConfig(protocol);
        assert.deepEqual(audio.speed, AUDIO_SPEED_LIMITS);
        assert.equal(audio.speed.min, 0.25);
        assert.equal(audio.speed.max, 4);
        assert.equal(audio.speed.step, 0.05);
        assert.equal(audio.speed.default, 1);
    }
});

test("generated Doubao voices keep all four metadata fields and feed the protocol defaults", () => {
    assert.equal(DOUBAO_AUDIO_VOICES.length, 103);
    assert.equal(new Set(DOUBAO_AUDIO_VOICES.map((voice) => voice.value)).size, 103);
    for (const voice of DOUBAO_AUDIO_VOICES) {
        assert.ok(voice.value && voice.label && voice.scene && voice.language);
    }
    assert.ok(DOUBAO_AUDIO_VOICES.some((voice) => voice.value === DOUBAO_DEFAULT_AUDIO_VOICE));
    const doubao = defaultAudioCapabilityConfig("doubao-streaming-tts");
    assert.deepEqual(
        doubao.voice.options,
        DOUBAO_AUDIO_VOICES.map((voice) => voice.value),
    );
    const openai = defaultAudioCapabilityConfig("openai-audio");
    assert.deepEqual(openai.voice.options, [...OPENAI_AUDIO_VOICE_IDS]);
    assert.deepEqual(openai.format.values, [...OPENAI_AUDIO_FORMAT_VALUES]);
});

test("Doubao dropdown labels and scene grouping are read from the generated records", () => {
    const config = {
        provider: "custom",
        model: "tts",
        audioModel: "tts",
        apiKey: "",
        baseUrl: "",
        channels: [{ models: ["tts"], modelCosts: [], interfaceType: "doubao-streaming-tts", baseUrl: "", apiKey: "" }],
    } as any;
    const expected = DOUBAO_AUDIO_VOICES.find((voice) => voice.value === DOUBAO_DEFAULT_AUDIO_VOICE)!;
    const option = audioVoiceOptionsForConfig(config).find((item) => item.value === DOUBAO_DEFAULT_AUDIO_VOICE)!;
    assert.equal(option.label, expected.label);
    assert.equal(option.scene, expected.scene);
    assert.equal(option.language, expected.language);
    assert.equal(audioVoiceLabelForConfig(config, DOUBAO_DEFAULT_AUDIO_VOICE), expected.label);
});

test("default capability config always carries the audio profile", () => {
    for (const protocol of [undefined, "openai-audio", "doubao-streaming-tts"]) {
        assert.ok(defaultModelCapabilityConfig(protocol).audio);
    }
    assert.equal(defaultModelCapabilityConfig("doubao-streaming-tts").audio!.format.default, "mp3");
});

test("normalizing an audio value keeps custom voices but rejects unknown formats", () => {
    const profile = defaultAudioCapabilityConfig("openai-audio");
    assert.deepEqual(normalizeAudioValue(profile, { voice: "alloy", format: "wav", speed: "1.25" }), { voice: "alloy", format: "wav", speed: "1.25" });
    // 音色允许自定义：不在候选表内的 ID 也要保留，不能回落默认音色。
    assert.equal(normalizeAudioValue(profile, { voice: "my-cloned-voice" }).voice, "my-cloned-voice");
    // 格式是封闭枚举：非法值回落协议默认值。
    assert.equal(normalizeAudioValue(profile, { format: "ogg_opus" }).format, "mp3");
    assert.equal(normalizeAudioValue(defaultAudioCapabilityConfig("doubao-streaming-tts"), { format: "ogg_opus" }).format, "ogg_opus");
});

test("normalizing an audio speed clamps to the declared window and rounds to two decimals", () => {
    const profile = defaultAudioCapabilityConfig("openai-audio");
    assert.equal(normalizeAudioValue(profile, { speed: "0" }).speed, "0.25");
    assert.equal(normalizeAudioValue(profile, { speed: "9" }).speed, "4");
    assert.equal(normalizeAudioValue(profile, { speed: "1.234" }).speed, "1.23");
    assert.equal(normalizeAudioValue(profile, { speed: "" }).speed, "1");
    assert.equal(normalizeAudioValue(profile, { speed: "abc" }).speed, "1");
});

test("a closed voice list falls back to its default when custom IDs are not allowed", () => {
    const closed = normalizeModelCapabilityConfig({ version: 1, audio: { ...defaultAudioCapabilityConfig("openai-audio"), voice: { options: ["alloy", "nova"], default: "nova", allowCustom: false } } }).audio!;
    assert.equal(normalizeAudioValue(closed, { voice: "my-cloned-voice" }).voice, "nova");
    assert.equal(normalizeAudioValue(closed, { voice: "alloy" }).voice, "alloy");
    // 封闭列表里越界的默认值必须收敛到首个候选，否则控件会显示空选中。
    const repaired = normalizeModelCapabilityConfig({ version: 1, audio: { ...defaultAudioCapabilityConfig("openai-audio"), voice: { options: ["alloy", "nova"], default: "missing", allowCustom: false } } }).audio!;
    assert.equal(repaired.voice.default, "alloy");
});

test("normalizing a persisted audio config repairs inconsistent bounds instead of dropping the section", () => {
    const audio = normalizeModelCapabilityConfig({
        version: 1,
        audio: {
            voice: { options: ["a", "a", " b "], default: "missing", allowCustom: true },
            format: { values: ["wav"], default: "mp3" },
            speed: { min: 2, max: 1, step: 0, default: 99 },
            instructions: { supported: true, multiline: false, default: "x" },
        },
    }).audio!;
    assert.deepEqual(audio.voice.options, ["a", "b"]);
    // 开放列表的默认值可以是候选表外的自定义音色，不能被静默改写。
    assert.equal(audio.voice.default, "missing");
    assert.equal(audio.format.default, "wav");
    assert.ok(audio.speed.max >= audio.speed.min);
    assert.ok(audio.speed.step > 0);
    assert.ok(audio.speed.default >= audio.speed.min && audio.speed.default <= audio.speed.max);
    assert.equal(audio.instructions.multiline, false);
});

test("model-level audio declarations merge over the protocol defaults field by field", () => {
    const profile = resolveAudioCapabilityConfig("doubao-streaming-tts", { ...defaultAudioCapabilityConfig("doubao-streaming-tts"), speed: { min: 0.5, max: 2, step: 0.1, default: 1.2 } });
    assert.equal(profile.speed.min, 0.5);
    // 未声明的字段继续沿用协议默认，不会被整段覆盖。
    assert.equal(profile.format.default, "mp3");
    assert.equal(profile.voice.default, "");
});

test("a channel without a configured capability config still exposes audio defaults", () => {
    const config = { channels: [{ id: "default", models: ["tts-1"], modelCosts: [{ model: "tts-1", protocol: "doubao-streaming-tts" }] }] };
    const profile = modelCapabilityConfigFor(config, "default::tts-1");
    assert.equal(profile.audio!.format.values.includes("ogg_opus"), true);
    assert.equal(profile.audio!.instructions.supported, false);
});
