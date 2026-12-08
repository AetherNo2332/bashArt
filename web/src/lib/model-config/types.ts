// 模型配置纯类型：从 stores/use-config-store.ts 下沉，供 lib 层规则与门面共同消费。

import type { ModelTag } from "@/lib/model-tags";
import type { ModelProtocol, TextWire } from "@/lib/model-protocols";
import type { ModelCapabilityConfig } from "@/lib/model-capabilities";
import type { CapabilitySpec, PublicChannelModelAvailability, PublicLogicalModelPriceTier } from "@/services/api/logical-models";
import type { WorkflowFieldMapping } from "./workflow-fields";

export type ApiCallFormat = "openai" | "gemini" | "claude";
export type ChannelInterfaceType = ModelProtocol;
export type ChannelHeader = { name: string; value: string };
export type RunningHubCapability = "image" | "video" | "audio";
export type RunningHubWorkflowKind = "workflow" | "app";
export type RunningHubWorkflow = {
    kind?: RunningHubWorkflowKind;
    capability?: RunningHubCapability;
    workflowId: string;
    webappId?: string;
    title?: string;
    description?: string;
    fields?: WorkflowFieldMapping[];
    workflowJson?: Record<string, unknown>;
    optionalImageMode?: string;
    raw?: Record<string, unknown>;
};

export type RunningHubConfig = {
    enabled: boolean;
    baseUrl: string;
    apiKey: string;
    walletApiKey: string;
    /** 仅用于 RunningHub 参考素材上传，通常填写企业级 API Key。 */
    uploadApiKey?: string;
    useWallet: boolean;
    capability: RunningHubCapability;
    selectedKind: RunningHubWorkflowKind;
    workflowId: string;
    workflows: RunningHubWorkflow[];
};

export type WorkflowGraphPreview = {
    nodes: Array<{ id: string; title?: string; classType?: string }>;
    edges: Array<{ from: string; to: string }>;
};

export type ModelChannel = {
    mediaTransport?: import("@/lib/media-transport").ReferenceMediaTransport;
    id: string;
    name: string;
    sortOrder?: number;
    baseUrl: string;
    apiKey: string;
    secretKey?: string;
    headers?: ChannelHeader[];
    apiFormat: ApiCallFormat;
    interfaceType?: ChannelInterfaceType;
    models: string[];
    // 仅平台目录使用：将已保存的旧 SKU 选择重定向到当前模型家族。
    modelAliases?: Record<string, string>;
    scope?: "system" | "user";
    enabled?: boolean;
    hasApiKey?: boolean;
    hasSecretKey?: boolean;
    concurrencyLimit?: number;
    proxyUrl?: string;
    // 仅管理端：渠道由哪个目录服务商一键接入，空表示自定义渠道。
    catalogProviderId?: string;
    modelCosts?: Array<{
        model: string;
        displayName?: string;
        channelLabel?: string;
        tags?: ModelTag[];
        description?: string;
        icon?: string;
        capability: ModelCapability;
        protocol?: ModelProtocol;
        /** 仅系统渠道：模型目录按插件 create 路径识别的文本请求格式。 */
        textWire?: TextWire;
        pricePolicy?: "channel" | "unified";
        billingMode: "fixed_request" | "per_second" | "token";
        unitPriceMicrocredits: number;
        inputTokenPriceMicrocredits?: number;
        outputTokenPriceMicrocredits?: number;
        cachedTokenPriceMicrocredits?: number;
        cacheWriteTokenPriceMicrocredits?: number;
        capabilityConfig?: ModelCapabilityConfig;
        logicalModelId?: string;
        logicalCapabilitySpec?: CapabilitySpec;
        logicalCapabilityProfiles?: CapabilitySpec[];
        logicalPriceTiers?: PublicLogicalModelPriceTier[];
        defaultOptions?: Record<string, unknown>;
        availability?: PublicChannelModelAvailability;
        available?: boolean;
        /** 仅视频模型：挂参考视频的请求是否另计费；用户侧据此标注“参考视频另计费 / 不计费”。 */
        referenceVideoBilling?: boolean;
        /** 系统目录里的渠道模型行 ID 与路由键：后台按行 ID 保存配置，前台据此找回对应的可选模型。 */
        channelModelId?: string;
        channelId?: string;
        modelKey?: string;
    }>;
};

export type AiConfig = {
    channelMode: "remote";
    baseUrl: string;
    apiKey: string;
    apiFormat: ApiCallFormat;
    channels: ModelChannel[];
    runningHub: RunningHubConfig;
    /** 仅用于单次生成任务路由，不属于全局渠道启用状态。 */
    taskWorkflowProvider?: "model" | "runninghub";
    model: string;
    imageModel: string;
    videoModel: string;
    textModel: string;
    audioModel: string;
    audioVoice: string;
    audioFormat: string;
    audioSpeed: string;
    audioLanguage: string;
    audioDialect: string;
    audioInstructions: string;
    audioEmotionControlMethod: string;
    audioEmotionRandom: string;
    audioEmotionHappy: string;
    audioEmotionAngry: string;
    audioEmotionSad: string;
    audioEmotionAfraid: string;
    audioEmotionDisgusted: string;
    audioEmotionMelancholic: string;
    audioEmotionSurprised: string;
    audioEmotionCalm: string;
    videoSeconds: string;
    vquality: string;
    videoGenerateAudio: string;
    videoWatermark: string;
    videoArkPrivateAssetUpload: string;
    systemPrompt: string;
    models: string[];
    imageModels: string[];
    videoModels: string[];
    textModels: string[];
    audioModels: string[];
    quality: string;
    imageResolution: string;
    imageParameters?: string;
    size: string;
    transparentBackground: string;
    count: string;
    canvasImageCount: string;
};

export type ModelCapability = "image" | "video" | "text" | "audio";
