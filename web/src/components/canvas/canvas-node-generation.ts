import type { AiTextMessage } from "@/services/api/image";
import { imageReferenceLabel } from "@/lib/image-reference-prompt";
import type { ReferenceImage } from "@/types/image";
import type { ReferenceAudio } from "@/types/media";
import type { CanvasGenerationMode, NodeGenerationContext, ResolvedCharacterVoice } from "@/types/canvas";
import { resolveCanvasDrawingReference } from "@/lib/canvas/canvas-drawing-reference";
import { resolveCanvasColorGradeReference } from "@/lib/canvas/canvas-color-grade";
import { compileCharacterReferencePrompt } from "@/lib/canvas/canvas-character-reference";
import { audioFileExtension } from "@/lib/character-voice-formats";
import { resourceIdFromStorageKey } from "@/services/api/resources";
import type { ModelReferenceLimits } from "@/lib/model-selection";
import { hasMentionBoundary } from "@/lib/canvas/canvas-generation-contract";

export type { CharacterGenerationReference, NodeGenerationContext, NodeGenerationInput, ResolvedCharacterVoice } from "@/types/canvas";
export { buildNodeGenerationContext, findPendingMediaConversionInput, generationInputMentionLabel, normalizeGenerationNodeMentionTokens, buildNodeGenerationInputs } from "@/lib/canvas/canvas-generation-contract";

export function buildNodeResponseMessages(context: NodeGenerationContext): AiTextMessage[] {
    if (!context.referenceImages.length) {
        return [{ role: "user", content: context.prompt }];
    }

    return [
        {
            role: "user",
            content: [{ type: "text" as const, text: context.prompt }, ...context.referenceImages.map((image) => ({ type: "image_url" as const, image_url: { url: image.dataUrl } }))],
        },
    ];
}

export async function hydrateNodeGenerationContext(
    context: NodeGenerationContext,
    projectId: string,
    domainProjectId?: string,
    mode?: CanvasGenerationMode,
    includeCharacterVoiceSamples = false,
    includeCharacterPrompt = true,
    referenceLimits?: ModelReferenceLimits,
    materializeStoredMedia = true,
) {
    const { imageToDataUrl } = await import("@/services/image-storage");
    let referenceImages = await Promise.all(
        context.referenceImages.map(async (image) => {
            if (image.source?.kind === "drawing") return resolveCanvasDrawingReference(projectId, image);
            if (image.source?.kind === "colorgrade") return resolveCanvasColorGradeReference(image);
            if (!materializeStoredMedia && resourceIdFromStorageKey(image.storageKey)) return image;
            return { ...image, dataUrl: await imageToDataUrl(image) };
        }),
    );
    if (!context.characterReferences.length) return { ...context, referenceImages };
    const { getCharacter } = await import("@/services/api/projects");
    const { getResource, resourceFileUrl, resourceIdFromStorageKey: getResourceIdFromStorageKey, resourceStorageKey } = await import("@/services/api/resources");
    const details = await Promise.all(context.characterReferences.map((reference) => getCharacter(reference.assetId)));
    const remainingBudget = Math.max(0, (referenceLimits?.maxImages ?? 9) - referenceImages.length);
    const selectedEntries = details.flatMap((detail, index) => {
        const reference = context.characterReferences[index];
        if (reference.requestedVersionId && reference.requestedVersionId !== detail.character.versionId) throw new Error(`角色「${detail.asset.title}」的固定版本已变化，请重新选择角色后生成`);
        const representation = preferredCharacterRepresentation(detail.character.representations);
        if (!representation && mode !== "audio" && mode !== "text") throw new Error(`角色「${detail.asset.title}」缺少可用的主参考图，请补充形象后再生成`);
        return representation ? [{ nodeId: reference.nodeId, representation }] : [];
    });
    if (selectedEntries.length > remainingBudget) throw new Error(`当前模型参考图容量不足：角色至少需要 ${selectedEntries.length} 张主参考图`);
    const usedResourceIds = new Set(selectedEntries.map((item) => item.representation.resourceId));
    const supplementEntries = details.flatMap((detail, index) => {
        const reference = context.characterReferences[index];
        if (!reference) return [];
        return detail.character.representations.flatMap((representation) => {
            if (!["front", "side", "back", "turnaround_sheet"].includes(representation.role) || !representation.resourceId || usedResourceIds.has(representation.resourceId)) return [];
            usedResourceIds.add(representation.resourceId);
            return [{ nodeId: reference.nodeId, representation }];
        });
    });
    const imageEntries = [...selectedEntries, ...supplementEntries].slice(0, Math.max(0, remainingBudget));
    const characterImages = imageEntries.map(
        (entry, index) =>
            ({
                id: `character-reference-${index + 1}`,
                name: `character-reference-${index + 1}.png`,
                type: "image/png",
                dataUrl: "",
                storageKey: resourceStorageKey(entry.representation.resourceId),
            }) satisfies ReferenceImage,
    );
    const hydratedCharacterImages = materializeStoredMedia ? await Promise.all(characterImages.map(async (image) => ({ ...image, dataUrl: await imageToDataUrl(image) }))) : characterImages;
    const primaryByNodeId = new Map<string, ReferenceImage>();
    selectedEntries.forEach((entry, index) => {
        const image = hydratedCharacterImages[index];
        if (image) primaryByNodeId.set(entry.nodeId, image);
    });
    const regularById = new Map(referenceImages.map((image) => [image.id, image]));
    const orderedIndexByNodeId = new Map<string, number>();
    const providerMentionBySlot = new Map<string, string>();
    const orderedImages: ReferenceImage[] = [];
    context.referenceImageSlots.forEach((slot, index) => {
        const image = slot.kind === "character" ? primaryByNodeId.get(slot.nodeId) : regularById.get(slot.imageId || slot.nodeId);
        if (!image) {
            const characterIndex = context.characterReferences.findIndex((reference) => reference.nodeId === slot.nodeId);
            const detail = details[characterIndex];
            if (slot.kind !== "character" || !detail || (mode !== "text" && mode !== "audio")) throw new Error("参考图片槽位无法解析，请重新选择引用后生成");
            providerMentionBySlot.set(`@图片${index + 1}`, detail.asset.title.replaceAll("@", "＠"));
            return;
        }
        orderedImages.push(image);
        orderedIndexByNodeId.set(slot.nodeId, orderedImages.length);
        providerMentionBySlot.set(`@图片${index + 1}`, `@图片${orderedImages.length}`);
    });
    const compiledPrompt = context.prompt.replace(/@图片[1-9]\d*/g, (token, offset: number) => (hasMentionBoundary(context.prompt, offset + token.length) ? providerMentionBySlot.get(token) || token : token));
    const supplementLabelsByNodeId = new Map<string, string[]>();
    supplementEntries.slice(0, Math.max(0, remainingBudget - selectedEntries.length)).forEach((entry, index) => {
        const label = imageReferenceLabel(orderedImages.length + index);
        supplementLabelsByNodeId.set(entry.nodeId, [...(supplementLabelsByNodeId.get(entry.nodeId) || []), `@${label}`]);
    });
    const supplementImages = hydratedCharacterImages.slice(selectedEntries.length);
    referenceImages = [...orderedImages, ...supplementImages];
    const characterBlocks = details.map((detail, index) => {
        const nodeId = context.characterReferences[index]?.nodeId;
        const primaryLabel = nodeId ? orderedIndexByNodeId.get(nodeId) : undefined;
        const supplementLabels = nodeId ? supplementLabelsByNodeId.get(nodeId) || [] : [];
        const referenceLine = primaryLabel ? `参考图片：@${imageReferenceLabel(primaryLabel - 1)}${supplementLabels.length ? `；补充视角：${supplementLabels.join("、")}` : ""}` : "";
        const heading = includeCharacterPrompt ? compileCharacterReferencePrompt(detail.asset.title, detail.character.definition) : `【角色卡：${detail.asset.title}】`;
        return [heading, referenceLine].filter(Boolean).join("\n");
    });
    const resolvedCharacterVersions = details.map((detail) => ({ assetId: detail.asset.id, versionId: detail.character.versionId }));
    const resolvedCharacterVoices = details.flatMap((detail): ResolvedCharacterVoice[] => {
        const voice = detail.character.voice;
        if (!voice) return [];
        const language = stringField(detail.character.definition.voiceLanguage) || stringField(voice.profile.language);
        const voiceAge = stringField(detail.character.definition.voiceAge);
        const timbre = stringField(detail.character.definition.voiceTimbre) || stringField(voice.profile.timbre);
        const deliveryInstructions = stringField(voice.instructions);
        const sampleResourceId = stringField(voice.profile.sampleResourceId);
        return [
            {
                assetId: detail.asset.id,
                versionId: detail.character.versionId,
                characterName: detail.asset.title,
                voiceKey: stringField(voice.profile.voiceKey),
                sampleResourceId: sampleResourceId || undefined,
                language: language || undefined,
                voiceAge: voiceAge || undefined,
                timbre: timbre || undefined,
                deliveryInstructions: deliveryInstructions || undefined,
                instructions: [language && `语言与口音：${language}`, voiceAge && `声音年龄感：${voiceAge}`, timbre && `音色气质：${timbre}`, deliveryInstructions].filter(Boolean).join("；"),
            },
        ];
    });
    const usedAudioResourceIds = new Set(context.referenceAudios.map((audio) => getResourceIdFromStorageKey(audio.storageKey)).filter(Boolean));
    const voiceSamples: ResolvedCharacterVoice[] = [];
    // 视频模型接收声音样本；独立配音任务仍通过 voiceKey 选音色，不能把两种协议混用。
    if (mode === "video" && includeCharacterVoiceSamples) {
        resolvedCharacterVoices.forEach((voice) => {
            if (!voice.sampleResourceId || usedAudioResourceIds.has(voice.sampleResourceId)) return;
            usedAudioResourceIds.add(voice.sampleResourceId);
            voiceSamples.push(voice);
        });
    }
    const maxAudios = referenceLimits?.maxAudios ?? 3;
    if (context.referenceAudios.length + voiceSamples.length > maxAudios) throw new Error(`当前模型参考音频容量不足：已连接 ${context.referenceAudios.length} 个音频，角色声音样本还需要 ${voiceSamples.length} 个名额`);
    const characterVoiceAudios = await Promise.all(
        voiceSamples.map(async (voice) => {
            const resource = await getResource(voice.sampleResourceId!);
            const extension = audioFileExtension(resource.mimeType, resource.objectKey);
            return {
                id: `character-voice-${voice.assetId}`,
                name: `${voice.characterName}-声音样本.${extension}`,
                type: resource.mimeType || "audio/mpeg",
                url: resourceFileUrl(voice.sampleResourceId!),
                storageKey: resourceStorageKey(voice.sampleResourceId!),
            } satisfies ReferenceAudio;
        }),
    );
    const referenceAudios = [...context.referenceAudios, ...characterVoiceAudios];
    const voiceBlocks =
        mode === "video"
            ? resolvedCharacterVoices.flatMap((voice) => {
                  const sampleIndex = voice.sampleResourceId ? referenceAudios.findIndex((audio) => getResourceIdFromStorageKey(audio.storageKey) === voice.sampleResourceId) : -1;
                  if (sampleIndex < 0 && !includeCharacterPrompt) return [];
                  return [[includeCharacterPrompt ? compileResolvedVoicePrompt(voice) : `【角色声音：${voice.characterName}】`, sampleIndex >= 0 ? `声音参考：@音频${sampleIndex + 1}` : ""].filter(Boolean).join("\n")];
              })
            : [];
    return {
        ...context,
        prompt: [compiledPrompt.trim(), ...characterBlocks, ...voiceBlocks].filter(Boolean).join("\n\n"),
        referenceImages,
        referenceAudios,
        resolvedCharacterVersions,
        resolvedCharacterVoices,
        imageCount: referenceImages.length,
        audioCount: referenceAudios.length,
    };
}

function preferredCharacterRepresentation(representations: Array<{ id: string; resourceId: string; role: string }>) {
    return ["turnaround_sheet", "primary", "front", "side", "back"].map((role) => representations.find((item) => item.role === role && item.resourceId.trim())).find(Boolean);
}

function compileResolvedVoicePrompt(voice: ResolvedCharacterVoice) {
    return [
        `【角色声音：${voice.characterName}】`,
        voice.language && `语言与口音：${voice.language}`,
        voice.voiceAge && `声音年龄感：${voice.voiceAge}`,
        voice.timbre && `音色气质：${voice.timbre}`,
        voice.deliveryInstructions && `表演与朗读要求：${voice.deliveryInstructions}`,
    ]
        .filter(Boolean)
        .join("\n");
}

function stringField(value: unknown) {
    return typeof value === "string" ? value.trim() : "";
}
