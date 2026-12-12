// 节点生成配置的默认值与补丁：按节点类型推导生成模式，合并全局模型配置。纯函数。

import { type CanvasNodeData, CanvasNodeType } from "@/types/canvas";
import { Video } from "lucide-react";
import { type AiConfig, defaultConfig } from "@/stores/use-config-store";
import { type ModelRequirements, resolveCompatibleModel, resolveModelGenerationDefaults } from "@/lib/model-selection";
import { canonicalGenerationMetadata, generationOptionString, nodeGenerationModel } from "@/lib/canvas/generation-contract";
import { resolveCanvasGenerationModel } from "@/lib/canvas/canvas-project-generation";
import { withReferenceImageSize, type ImageDimensions } from "@/lib/canvas/canvas-reference-image-size";
import { normalizeVideoDuration, normalizeVideoResolution } from "@/lib/video-generation-options";
import type { CanvasAudioSettingKey } from "./canvas-audio-settings-popover";
import type { CanvasNodeGenerationMode } from "./canvas-node-prompt-panel";

export function modeDisplayName(mode: CanvasNodeGenerationMode) {
    if (mode === "image") return "图片";
    if (mode === "video") return "视频";
    if (mode === "audio") return "音频";
    return "文本";
}

export function defaultMode(type: CanvasNodeData["type"]): CanvasNodeGenerationMode {
    return type === CanvasNodeType.Text || type === CanvasNodeType.Skill ? "text" : type === CanvasNodeType.Video ? "video" : type === CanvasNodeType.Audio ? "audio" : "image";
}

export function buildNodeConfig(globalConfig: AiConfig, node: CanvasNodeData, mode: CanvasNodeGenerationMode, requirements: ModelRequirements, referenceImage?: ImageDimensions): AiConfig {
    node = { ...node, metadata: canonicalGenerationMetadata(node, mode) };
    const defaultModel = mode === "image" ? globalConfig.imageModel : mode === "video" ? globalConfig.videoModel : mode === "audio" ? globalConfig.audioModel : globalConfig.textModel;
    const fallbackModel = mode === "image" ? defaultConfig.imageModel : mode === "video" ? defaultConfig.videoModel : mode === "audio" ? defaultConfig.audioModel : defaultConfig.textModel;
    const preferredModel = resolveCanvasGenerationModel(globalConfig, nodeGenerationModel(globalConfig, node), mode) || resolveCanvasGenerationModel(globalConfig, defaultModel, mode) || fallbackModel;
    // 与 buildGenerationConfig 使用同一规则，面板显示的尺寸就是提交的尺寸。
    if (mode === "image") node = withReferenceImageSize(globalConfig, node, preferredModel, referenceImage);
    // 节点侧生成参数统一经 generation-contract 门面读取：真源是 generationSettings.options，
    // 模型选择走 nodeGenerationModel 门面；显式 false / 0 / 空串都算「已设置」，不会像 || 链那样回落。
    const option = (flatKey: string) => generationOptionString(node, flatKey);
    const model = resolveCompatibleModel(globalConfig, preferredModel, mode === "image" ? { ...requirements, imageSize: option("size") || globalConfig.size || defaultConfig.size } : requirements) || preferredModel;
    const defaults = resolveModelGenerationDefaults(
        globalConfig,
        model,
        mode === "image" ? "image" : mode === "video" ? "video" : undefined,
        mode === "image"
            ? {
                  size: option("size"),
                  imageResolution: option("imageResolution"),
                  imageParameters: option("imageParameters"),
                  quality: option("quality"),
                  transparentBackground: option("transparentBackground"),
                  videoWatermark: option("watermark"),
                  count: String(node.metadata?.count || globalConfig.canvasImageCount || globalConfig.count || defaultConfig.count),
              }
            : {
                  size: option("size"),
                  videoSeconds: option("seconds"),
                  vquality: option("vquality"),
                  videoGenerateAudio: option("generateAudio"),
                  videoWatermark: option("watermark"),
              },
        {
            size: globalConfig.size || defaultConfig.size,
            imageResolution: globalConfig.imageResolution || defaultConfig.imageResolution,
            imageParameters: globalConfig.imageParameters ?? "{}",
            quality: globalConfig.quality || defaultConfig.quality,
            transparentBackground: globalConfig.transparentBackground || defaultConfig.transparentBackground,
            count: String(globalConfig.canvasImageCount || globalConfig.count || defaultConfig.count),
            videoSeconds: globalConfig.videoSeconds || defaultConfig.videoSeconds,
            vquality: globalConfig.vquality || defaultConfig.vquality,
            videoGenerateAudio: globalConfig.videoGenerateAudio || defaultConfig.videoGenerateAudio,
            videoWatermark: globalConfig.videoWatermark || defaultConfig.videoWatermark,
        },
    );
    return {
        ...globalConfig,
        model,
        quality: defaults.quality ?? globalConfig.quality ?? defaultConfig.quality,
        imageResolution: defaults.imageResolution ?? globalConfig.imageResolution ?? defaultConfig.imageResolution,
        imageParameters: defaults.imageParameters ?? globalConfig.imageParameters ?? "{}",
        size: defaults.size ?? globalConfig.size ?? defaultConfig.size,
        transparentBackground: defaults.transparentBackground ?? "false",
        videoSeconds: defaults.videoSeconds ?? normalizeVideoDuration(globalConfig.videoSeconds ?? defaultConfig.videoSeconds),
        vquality: defaults.vquality ?? normalizeVideoResolution(globalConfig.vquality || defaultConfig.vquality),
        videoGenerateAudio: defaults.videoGenerateAudio ?? globalConfig.videoGenerateAudio ?? defaultConfig.videoGenerateAudio,
        videoWatermark: defaults.videoWatermark ?? globalConfig.videoWatermark ?? defaultConfig.videoWatermark,
        videoArkPrivateAssetUpload: node.metadata?.arkPrivateAssetUpload ?? globalConfig.videoArkPrivateAssetUpload ?? defaultConfig.videoArkPrivateAssetUpload,
        // 音频只产出后端白名单的 4 项；语言、方言、情绪参数后端不接收，不再写入节点配置。
        audioVoice: option("audioVoice") ?? globalConfig.audioVoice ?? defaultConfig.audioVoice,
        audioFormat: option("audioFormat") || globalConfig.audioFormat || defaultConfig.audioFormat,
        audioSpeed: option("audioSpeed") || globalConfig.audioSpeed || defaultConfig.audioSpeed,
        audioInstructions: option("audioInstructions") || globalConfig.audioInstructions || defaultConfig.audioInstructions,
        count: defaults.count ?? String(node.metadata?.count || (mode === "image" ? globalConfig.canvasImageCount || globalConfig.count : globalConfig.count) || defaultConfig.count),
    };
}

export function promptPlaceholder(mode: CanvasNodeGenerationMode, hasImageContent: boolean, hasTextContent: boolean) {
    if (mode === "video") return "描述要生成的视频内容";
    if (mode === "audio") return "描述要生成的音频内容";
    if (mode === "image") return hasImageContent ? "输入新提示词，重新生成当前图片" : "描述要生成的图片内容";
    return hasTextContent ? "请输入你想要将本段文本修改成什么" : "请输入你想要生成的文本内容";
}

export function audioConfigPatch(key: CanvasAudioSettingKey, value: string) {
    if (key === "audioVoice") return { audioVoice: value };
    if (key === "audioFormat") return { audioFormat: value };
    if (key === "audioSpeed") return { audioSpeed: value };
    if (key === "audioInstructions") return { audioInstructions: value };
    // 面板只渲染上面 4 项；语言/方言/情绪键不再有控件，返回空补丁而不是写入失效参数。
    return {};
}
