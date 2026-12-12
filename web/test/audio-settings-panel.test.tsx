import { describe, expect, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";
import { AudioSettingsPanel } from "../src/components/audio-settings-panel";
import { buildNodeConfig } from "../src/components/canvas/canvas-node-prompt-config";
import { canvasThemes } from "../src/lib/canvas-theme";
import { createModelChannel, defaultConfig } from "../src/stores/use-config-store";
import { readNodeGenerationSettings, specFromConfig, synchronizeGenerationSettings } from "../src/lib/canvas/generation-contract";
import { CanvasNodeType, type CanvasNodeData } from "../src/types/canvas";

const theme = Object.values(canvasThemes)[0];
const config = { ...defaultConfig, interfaceType: "doubao-streaming-tts", model: "seed-audio-1.0", audioModel: "seed-audio-1.0", channels: [createModelChannel({ id: "doubao", models: ["seed-audio-1.0"], interfaceType: "doubao-streaming-tts" })], audioVoice: "", audioSpeed: "" };

describe("canvas audio settings", () => {
    test("renders Doubao voice input and prompt guidance without unsupported controls", () => {
        const html = renderToStaticMarkup(<AudioSettingsPanel config={config} theme={theme} onConfigChange={() => {}} />);
        expect(html).toContain('aria-label="豆包音色 ID"');
        expect(html).toContain("豆包提示词写法");
        expect(html).toContain("@Audio1");
        expect(html).toContain("1x 为正常语速");
        expect(html).not.toContain('aria-label="声音指令"');
    });

    test("renders the four routed audio fields for a channel audio model", () => {
        const openai = { ...defaultConfig, interfaceType: "openai-audio", model: "tts-1", audioModel: "tts-1", channels: [createModelChannel({ id: "openai", models: ["tts-1"], interfaceType: "openai-audio" })], audioVoice: "", audioFormat: "", audioSpeed: "" };
        const html = renderToStaticMarkup(<AudioSettingsPanel config={openai} theme={theme} onConfigChange={() => {}} />);
        // 音色是可输入 + 候选提示，不能退化成封闭下拉。
        expect(html).toContain('aria-label="渠道音色 ID"');
        expect(html).toContain("<datalist");
        expect(html).toContain('aria-label="音频格式"');
        expect(html).toContain('aria-label="语速"');
        expect(html).toContain('aria-label="声音指令"');
        expect(html).toContain("1x 为正常语速");
        // 豆包专属文案不应出现在普通渠道音频模型上。
        expect(html).not.toContain("豆包提示词写法");
        expect(html).not.toContain("@Audio1");
    });

    test("keeps explicit empty node voice instead of inheriting global voice", () => {
        const global = { ...config, audioVoice: "global-speaker" };
        const node = { id: "audio", type: CanvasNodeType.Audio, metadata: { generationSettings: { version: 1, mode: "audio", prompt: "", options: { audioVoice: "" }, referenceBindings: [], textInputMode: "prompt-only" } } } as CanvasNodeData;
        expect(buildNodeConfig(global, node, "audio", { capability: "audio" }).audioVoice).toBe("");
        expect(buildNodeConfig(global, { ...node, metadata: {} }, "audio", { capability: "audio" }).audioVoice).toBe("global-speaker");
        const edited = synchronizeGenerationSettings({ ...node, metadata: { audioVoice: "old-speaker" } }, { audioVoice: "" });
        expect(readNodeGenerationSettings(edited)?.options.audioVoice).toBe("");
        expect(buildNodeConfig(global, edited, "audio", { capability: "audio" }).audioVoice).toBe("");
        expect(specFromConfig("audio", "你好", config).options.audioVoice).toBe("");
    });
});
