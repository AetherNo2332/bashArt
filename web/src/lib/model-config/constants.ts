// 模型配置常量与默认快照：从 stores/use-config-store.ts 下沉，逐字保留原值。

import type { AiConfig } from "./types";

// 兼容仍在使用旧目录标识的会话恢复和模型选择器。
export const PUBLIC_MODEL_CATALOG_ID = "managed";

export const CONFIG_STORE_KEY = "open_ai_canvas:ai_config_store";

export const OPENAI_BASE_URL = "https://api.openai.com";
export const GEMINI_BASE_URL = "https://generativelanguage.googleapis.com";
export const LEGACY_DEFAULT_MODEL_NAMES = new Set(["gpt-image-2", "grok-imagine-video", "gpt-5.5", "gpt-4o-mini-tts"]);

export const defaultConfig: AiConfig = {
    channelMode: "remote",
    baseUrl: OPENAI_BASE_URL,
    apiKey: "",
    apiFormat: "openai",
    // 创作端模型目录只能来自后台公开逻辑模型和用户自定义渠道，不能内置供应商模型。
    channels: [],
    runningHub: { enabled: false, baseUrl: "https://www.runninghub.cn", apiKey: "", walletApiKey: "", uploadApiKey: "", useWallet: false, capability: "image", selectedKind: "workflow", workflowId: "", workflows: [] },
    taskWorkflowProvider: "model",
    model: "",
    imageModel: "",
    videoModel: "",
    textModel: "",
    audioModel: "",
    audioVoice: "alloy",
    audioFormat: "mp3",
    audioSpeed: "1",
    audioLanguage: "",
    audioDialect: "",
    audioInstructions: "",
    audioEmotionControlMethod: "与音色参考音频相同",
    audioEmotionRandom: "false",
    audioEmotionHappy: "0",
    audioEmotionAngry: "0",
    audioEmotionSad: "0",
    audioEmotionAfraid: "0",
    audioEmotionDisgusted: "0",
    audioEmotionMelancholic: "0",
    audioEmotionSurprised: "0",
    audioEmotionCalm: "0",
    videoSeconds: "6",
    vquality: "720",
    videoGenerateAudio: "true",
    videoWatermark: "false",
    videoArkPrivateAssetUpload: "true",
    systemPrompt: "",
    models: [],
    imageModels: [],
    videoModels: [],
    textModels: [],
    audioModels: [],
    quality: "auto",
    imageResolution: "auto",
    size: "1:1",
    transparentBackground: "false",
    count: "1",
    canvasImageCount: "1",
};
