// 配置快照规范化：从 stores/use-config-store.ts 下沉的纯规则。

import { normalizeVideoDuration, normalizeVideoResolution } from "@/lib/video-generation-options";
import { filterModelsByCapability } from "./capabilities";
import { normalizeApiFormat, normalizeChannels } from "./channels";
import { defaultConfig } from "./constants";
import { modelOptionsFromChannels, normalizeModelOptionValue } from "./model-options";
import { normalizeRunningHubCapability, normalizeRunningHubWorkflowKind, normalizeSavedWorkflowFields } from "./workflow-fields";
import type { AiConfig, ModelChannel, RunningHubWorkflow } from "./types";

export function normalizeConfigSnapshot(snapshot: { config?: Partial<AiConfig> } | undefined = {}) {
    // 坏存储/旧版本快照可能是 undefined 或缺 config，兜底为 defaultConfig，保证渲染不崩溃
    const persistedConfig = (snapshot?.config || {}) as Partial<AiConfig>;
    const persistedRunningHub = persistedConfig.runningHub;
    const runningHubCapability = normalizeRunningHubCapability(persistedRunningHub?.capability, defaultConfig.runningHub.capability);
    const runningHubWorkflows = Array.isArray(persistedRunningHub?.workflows)
        ? persistedRunningHub.workflows
              .filter((item): item is RunningHubWorkflow => Boolean(item && typeof item === "object" && String(item.workflowId || "").trim()))
              .map((item) => {
                  const capability = normalizeRunningHubCapability(item.capability, runningHubCapability);
                  return {
                      ...item,
                      kind: normalizeRunningHubWorkflowKind(item.kind),
                      workflowId: String(item.workflowId || "").trim(),
                      capability,
                      fields: normalizeSavedWorkflowFields(item, capability),
                  };
              })
        : [];
    const runningHubWorkflowID = String(persistedRunningHub?.workflowId || "").trim();
    const runningHubSelectedKind = persistedRunningHub?.selectedKind ? normalizeRunningHubWorkflowKind(persistedRunningHub.selectedKind) : normalizeRunningHubWorkflowKind(runningHubWorkflows.find((item) => item.workflowId === runningHubWorkflowID)?.kind);
    const config = {
        ...defaultConfig,
        ...persistedConfig,
        taskWorkflowProvider: "model" as const,
        runningHub: {
            ...defaultConfig.runningHub,
            ...(persistedRunningHub || {}),
            capability: runningHubCapability,
            selectedKind: runningHubSelectedKind,
            workflowId: runningHubWorkflowID,
            workflows: runningHubWorkflows,
        },
    };
    const hasPersistedChannels = Array.isArray(persistedConfig.channels);
    if (!hasPersistedChannels) config.channels = [];
    const channels = normalizeChannels(config, !hasPersistedChannels);
    const models = modelOptionsFromChannels(channels);
    const imageModels = filterModelsByCapability(models, "image", channels);
    const videoModels = filterModelsByCapability(models, "video", channels);
    const textModels = filterModelsByCapability(models, "text", channels);
    const audioModels = filterModelsByCapability(models, "audio", channels);
    const model = normalizeSelectedModel(config.model || config.imageModel || config.textModel, channels, models);
    return {
        config: {
            ...config,
            channelMode: "remote" as const,
            apiFormat: normalizeApiFormat(config.apiFormat),
            channels,
            models,
            model,
            imageModel: normalizeSelectedModel(config.imageModel || model, channels, imageModels),
            videoModel: normalizeSelectedModel(config.videoModel, channels, videoModels),
            textModel: normalizeSelectedModel(config.textModel || model, channels, textModels),
            audioModel: normalizeSelectedModel(config.audioModel || defaultConfig.audioModel, channels, audioModels),
            audioVoice: config.audioVoice || defaultConfig.audioVoice,
            audioFormat: config.audioFormat || defaultConfig.audioFormat,
            audioSpeed: config.audioSpeed || defaultConfig.audioSpeed,
            audioLanguage: config.audioLanguage || "",
            audioDialect: config.audioDialect || "",
            audioInstructions: config.audioInstructions || "",
            audioEmotionControlMethod: config.audioEmotionControlMethod || defaultConfig.audioEmotionControlMethod,
            audioEmotionRandom: config.audioEmotionRandom || defaultConfig.audioEmotionRandom,
            audioEmotionHappy: config.audioEmotionHappy || defaultConfig.audioEmotionHappy,
            audioEmotionAngry: config.audioEmotionAngry || defaultConfig.audioEmotionAngry,
            audioEmotionSad: config.audioEmotionSad || defaultConfig.audioEmotionSad,
            audioEmotionAfraid: config.audioEmotionAfraid || defaultConfig.audioEmotionAfraid,
            audioEmotionDisgusted: config.audioEmotionDisgusted || defaultConfig.audioEmotionDisgusted,
            audioEmotionMelancholic: config.audioEmotionMelancholic || defaultConfig.audioEmotionMelancholic,
            audioEmotionSurprised: config.audioEmotionSurprised || defaultConfig.audioEmotionSurprised,
            audioEmotionCalm: config.audioEmotionCalm || defaultConfig.audioEmotionCalm,
            // 旧版全局 systemPrompt 会跨任务污染请求；提示词定制现已按 operation 由服务端编译。
            systemPrompt: "",
            videoSeconds: normalizeVideoDuration(config.videoSeconds),
            vquality: normalizeVideoResolution(config.vquality),
            videoGenerateAudio: config.videoGenerateAudio || "true",
            videoWatermark: config.videoWatermark || "false",
            videoArkPrivateAssetUpload: config.videoArkPrivateAssetUpload || "true",
            transparentBackground: config.transparentBackground === "true" ? "true" : "false",
            canvasImageCount: config.canvasImageCount || defaultConfig.canvasImageCount,
            imageModels,
            videoModels,
            textModels,
            audioModels,
        },
    };
}

function normalizeSelectedModel(value: string, channels: ModelChannel[], options: string[]) {
    const model = normalizeModelOptionValue(value, channels);
    return model && options.includes(model) ? model : options[0] || "";
}

export function effectiveConfigForCustomChannels(config: AiConfig, customChannelsEnabled: boolean): AiConfig {
    if (customChannelsEnabled) return config;
    const channels = config.channels.filter((channel) => channel.scope === "system");
    return normalizeConfigSnapshot({ config: { ...config, channels } }).config;
}
