// zustand store 门面：状态、hook 与 actions 留在本文件；纯模型配置规则统一 re-export 到 @/lib/model-config。
// 所有消费者的 import 路径与导出符号保持不变。

import { scopedLocalStorage } from "@/lib/user-scope";
import { useMemo } from "react";
import { create } from "zustand";
import { persist, createJSONStorage } from "zustand/middleware";
import { useUserStore } from "@/stores/use-user-store";
import {
    CONFIG_STORE_KEY,
    createModelChannel,
    defaultConfig,
    effectiveConfigForCustomChannels,
    isAiConfigReady as isAiConfigReadyRule,
    normalizeConfigSnapshot,
} from "@/lib/model-config";
import type { AiConfig, ModelChannel } from "@/lib/model-config";

export {
    CHANNEL_MODEL_SEPARATOR,
    CONFIG_STORE_KEY,
    PUBLIC_MODEL_CATALOG_ID,
    buildApiUrl,
    channelConnectionSignature,
    configuredModelMatchesCapability,
    createModelChannel,
    decodeChannelModel,
    defaultBaseUrlForApiFormat,
    defaultBaseUrlForChannelInterface,
    defaultConfig,
    effectiveConfigForCustomChannels,
    encodeChannelModel,
    filterModelsByCapability,
    hasSystemModelPrice,
    isChannelModelValue,
    isSystemProxyBaseUrl,
    logicalModelIDForConfig,
    mergeWorkflowFieldMappings,
    modelDisplayName,
    modelIcon,
    modelMatchesCapability,
    modelOptionLabel,
    modelOptionName,
    modelOptionsFromChannels,
    normalizeConfigSnapshot,
    normalizeModelOptionValue,
    normalizeRawModelName,
    normalizeRunningHubCapability,
    normalizeRunningHubWorkflowKind,
    normalizeWorkflowFieldMappings,
    resolveBackendApiUrl,
    resolveModelChannel,
    resolveModelRequestConfig,
    selectableModelsByCapability,
    systemProxyChannelId,
    uniqueModelOptions,
} from "@/lib/model-config";

export type {
    AiConfig,
    ApiCallFormat,
    ChannelHeader,
    ChannelInterfaceType,
    ModelCapability,
    ModelChannel,
    RunningHubCapability,
    RunningHubConfig,
    RunningHubWorkflow,
    RunningHubWorkflowKind,
    WorkflowFieldMapping,
    WorkflowGraphPreview,
} from "@/lib/model-config";

export type ConfigStoreSnapshot = {
    config?: Partial<AiConfig>;
};

type ConfigStore = {
    config: AiConfig;
    updateConfig: <K extends keyof AiConfig>(key: K, value: AiConfig[K]) => void;
    replaceConfig: (config: AiConfig) => void;
    mergeSystemChannels: (channels: ModelChannel[]) => void;
    isAiConfigReady: (config: AiConfig, model: string) => boolean;
};

export const useConfigStore = create<ConfigStore>()(
    persist(
        (set) => ({
            config: defaultConfig,
            updateConfig: (key, value) =>
                set((state) => ({
                    config: {
                        ...state.config,
                        [key]: value,
                    },
                })),
            replaceConfig: (config) => set({ config }),
            mergeSystemChannels: (channels) =>
                set((state) => {
                    const systemChannels = channels.map((channel, index) =>
                        createModelChannel({
                            ...channel,
                            id: channel.id || `system-${index + 1}`,
                            name: "系统模型",
                            scope: "system",
                            apiKey: channel.apiKey || "system",
                        }),
                    );
                    const userChannels = state.config.channels.filter((channel) => channel.scope !== "system");
                    return normalizeConfigSnapshot({ config: { ...state.config, channels: [...systemChannels, ...userChannels] } });
                }),
            isAiConfigReady: (config, model) => isAiConfigReadyRule(config, model),
        }),
        {
            name: CONFIG_STORE_KEY,
            storage: createJSONStorage(() => scopedLocalStorage),
            partialize: (state) => ({ config: state.config }),
            merge: (persisted, current) => {
                const persistedState = (persisted || {}) as Partial<ConfigStore>;
                return {
                    ...current,
                    ...normalizeConfigSnapshot({ config: persistedState.config }),
                };
            },
        },
    ),
);

export function useEffectiveConfig() {
    const config = useConfigStore((state) => state.config);
    const customChannelsEnabled = useUserStore((state) => state.features.customChannelsEnabled);
    return useMemo(() => effectiveConfigForCustomChannels(config, customChannelsEnabled), [config, customChannelsEnabled]);
}
