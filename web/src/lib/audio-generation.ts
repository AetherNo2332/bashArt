import { AUDIO_SPEED_LIMITS, DOUBAO_AUDIO_FORMAT_VALUES, DOUBAO_AUDIO_VOICES, DOUBAO_DEFAULT_AUDIO_VOICE, OPENAI_AUDIO_FORMAT_VALUES, OPENAI_AUDIO_VOICE_IDS } from "@/lib/canvas/generation-contract.generated";
import { resolveAudioCapabilityConfig, type AudioCapabilityConfig } from "@/lib/model-capabilities";
import { resolveModelRequestConfig } from "@/stores/use-config-store";
import type { AiConfig } from "@/stores/use-config-store";

// 值域与豆包音色展示元数据都来自后端 codegen 产物；本地只保留通用格式化规则。
export { DOUBAO_AUDIO_VOICES as doubaoAudioVoiceOptions, DOUBAO_DEFAULT_AUDIO_VOICE as doubaoDefaultAudioVoice };

export type AudioVoiceOptionView = { value: string; label: string; scene?: string; language?: string };

export const openAIAudioVoiceOptions: AudioVoiceOptionView[] = OPENAI_AUDIO_VOICE_IDS.map((value) => ({ value, label: voiceLabelText(value) }));

export const openAIAudioFormatOptions = OPENAI_AUDIO_FORMAT_VALUES.map((value) => ({ value, label: formatLabelText(value) }));

/** 格式 ID 到展示名：opus 系列有独立写法，其余按大写 ID 展示。 */
function formatLabelText(value: string) {
    if (value === "ogg_opus") return "OGG Opus";
    return value.toUpperCase();
}

export const doubaoAudioFormatOptions = DOUBAO_AUDIO_FORMAT_VALUES.map((value) => ({ value, label: formatLabelText(value) }));

/** 豆包显示名、分组与语种直接取生成物记录；其他渠道没有展示元数据，按 ID 首字母大写展示。 */
function voiceLabelText(value: string) {
    return DOUBAO_AUDIO_VOICES.find((item) => item.value === value)?.label || value.charAt(0).toUpperCase() + value.slice(1);
}

export function isDoubaoAudioConfig(config: AiConfig) {
    return resolveModelRequestConfig(config, config.model || config.audioModel).interfaceType === "doubao-streaming-tts";
}

/** 音频能力配置只由协议决定；模型级持久化声明在 model-capabilities 内合并。 */
export function audioCapabilityForConfig(config: AiConfig): AudioCapabilityConfig {
    return resolveAudioCapabilityConfig(resolveModelRequestConfig(config, config.model || config.audioModel).interfaceType);
}

export function audioVoiceOptionsForConfig(config: AiConfig): AudioVoiceOptionView[] {
    const options = audioCapabilityForConfig(config).voice.options;
    if (!isDoubaoAudioConfig(config)) return options.map((value) => ({ value, label: voiceLabelText(value) }));
    // 豆包下拉框的场景分组与语种展示也由生成物提供，避免前端另存一份 value → 元数据映射。
    return options.map((value) => {
        const voice = DOUBAO_AUDIO_VOICES.find((item) => item.value === value);
        return { value, label: voice?.label || voiceLabelText(value), scene: voice?.scene || "", language: voice?.language || "" };
    });
}

export function audioFormatOptionsForConfig(config: AiConfig) {
    return audioCapabilityForConfig(config).format.values.map((value) => ({ value, label: formatLabelText(value) }));
}

export function normalizeAudioVoiceForConfig(config: AiConfig, value: string) {
    const profile = audioCapabilityForConfig(config);
    const normalized = String(value || "").trim();
    if (isDoubaoAudioConfig(config)) {
        if (!normalized || normalized === "alloy") return "";
        return normalized;
    }
    if (profile.voice.options.includes(normalized)) return normalized;
    return normalized || profile.voice.default;
}

export function normalizeAudioFormatForConfig(config: AiConfig, value: string) {
    const profile = audioCapabilityForConfig(config);
    return profile.format.values.includes(value) ? value : profile.format.default;
}

export function audioVoiceLabelForConfig(config: AiConfig, value: string) {
    const normalized = normalizeAudioVoiceForConfig(config, value);
    return normalized ? voiceLabelText(normalized) : normalized;
}

export function audioFormatLabelForConfig(config: AiConfig, value: string) {
    return formatLabelText(normalizeAudioFormatForConfig(config, value));
}

export function normalizeAudioVoiceValue(value: string) {
    const normalized = String(value || "").trim();
    return normalized || "alloy";
}

export function normalizeAudioFormatValue(value: string) {
    return (OPENAI_AUDIO_FORMAT_VALUES as readonly string[]).includes(value) ? value : "mp3";
}

/** 语速范围与步进来自能力配置；空值或非数值回落正常语速，不静默截断为极值。 */
export function normalizeAudioSpeedValue(value: string) {
    if (!String(value ?? "").trim()) return String(AUDIO_SPEED_LIMITS.default);
    const speed = Number(value);
    if (!Number.isFinite(speed)) return String(AUDIO_SPEED_LIMITS.default);
    return String(Math.max(AUDIO_SPEED_LIMITS.min, Math.min(AUDIO_SPEED_LIMITS.max, Number(speed.toFixed(2)))));
}

export function audioVoiceLabel(value: string) {
    return voiceLabelText(normalizeAudioVoiceValue(value));
}

export function audioFormatLabel(value: string) {
    return formatLabelText(normalizeAudioFormatValue(value));
}

export function audioSpeedLabel(value: string) {
    return `${normalizeAudioSpeedValue(value)}x`;
}

export function audioMimeType(format: string) {
    if (format === "wav") return "audio/wav";
    if (format === "opus") return "audio/opus";
    if (format === "ogg_opus") return "audio/ogg";
    if (format === "aac") return "audio/aac";
    if (format === "flac") return "audio/flac";
    if (format === "pcm") return "audio/pcm";
    return "audio/mpeg";
}
