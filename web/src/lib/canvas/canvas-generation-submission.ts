import { canonicalize } from "json-canonicalize";

import type { CanvasNodeData, CanvasNodeGenerationMode, NodeGenerationContext } from "@/types/canvas";
import { generationPromptFingerprint } from "@/lib/generation-error";
import { GENERATION_OPTION_MIRROR_KEYS, type GenerationSettings, type Options } from "@/lib/canvas/generation-contract.generated";
import { nodeGenerationPrompt, nodeGenerationSettings, nodeInputBindings } from "@/lib/canvas/generation-contract";

type GenerationReference = NodeGenerationContext["referenceImages"][number] | NodeGenerationContext["referenceVideos"][number] | NodeGenerationContext["referenceAudios"][number];

export type CanvasGenerationRequestFingerprintInput = {
    nodeId: string;
    mode: CanvasNodeGenerationMode;
    prompt: string;
    model: string;
    options: Record<string, unknown>;
    workflow?: {
        provider?: string;
        workflowId?: string;
        workflowKind?: string;
        parameters?: Record<string, unknown>;
    };
    operation?: string;
    audioInstructions?: string;
    promptTemplateOperation?: string;
    promptTemplateVariables?: Record<string, string>;
    context: Pick<NodeGenerationContext, "referenceImages" | "referenceVideos" | "referenceAudios" | "characterReferences" | "resolvedCharacterVersions" | "resolvedCharacterVoices">;
};

/**
 * 画布只保存带 @ 槽位的草稿 prompt；技能/风格处理后的模型提示词只进入生成请求与任务快照。
 * 两者刻意不相等，提交时不得用模型提示词覆盖草稿，避免富引用退化为普通文本。
 */
export function canvasGenerationPromptMetadata(draftPrompt: string) {
    return { prompt: draftPrompt };
}

/** skill/style 处理入口；由执行器注入真实实现，保持冻结函数本身只读画布门面。 */
export type ApplySkillStyle = (draftPrompt: string) => string;

export type GenerationSubmission = {
    frozenPrompt: string;
    settings: GenerationSettings;
    count: number;
    references: NodeGenerationContext["referenceImages"];
    fingerprint: string;
    wire: Record<string, unknown>;
};

/**
 * 唯一的生成冻结函数：只读画布门面（内容域草稿 + 设定域合同 + node 作用域声明），
 * 产出 freeze 后的提交组合。prompt 的 skill/style 由 applySkillStyle 注入执行器真实实现；
 * 冻结函数本身不写画布、不读后端。references 由调用方把 inputBindings 解析为实际媒体后传入。
 */
export function buildGenerationSubmission(node: Pick<CanvasNodeData, "type" | "metadata">, input: { applySkillStyle: ApplySkillStyle; references?: NodeGenerationContext["referenceImages"]; count?: number }): GenerationSubmission {
    const draft = nodeGenerationPrompt(node);
    const frozenPrompt = input.applySkillStyle(draft);
    // 设定域快照：深拷贝 options / referenceBindings，冻结后与画布再无引用共享。
    const stored = nodeGenerationSettings(node);
    const settings: GenerationSettings = stored
        ? { ...stored, options: { ...stored.options }, referenceBindings: stored.referenceBindings.map((binding) => ({ ...binding })), modelSelection: stored.modelSelection ? { ...stored.modelSelection } : undefined }
        : { version: 1, mode: "image", prompt: draft, options: {}, referenceBindings: [], textInputMode: "append-sources" };
    const references = input.references ?? [];
    // node 作用域声明随冻结一起进指纹：声明变化即视为同一节点设定变化。
    const declarations = nodeInputBindings(node) ?? [];
    const count = input.count ?? node.metadata?.count ?? 1;
    const fingerprint = `canvas-submission:v1:${generationPromptFingerprint(
        canonicalize({ frozenPrompt, settings, count, references: references.map(referenceIdentity), declarations }),
    )}`;
    return { frozenPrompt, settings, count, references, fingerprint, wire: renderWirePayload({ settings, count }) };
}

/**
 * wire 层渲染平铺键：后端尚未迁移的消费者、双字段 payload 测试需要 metadata 上的
 * size/quality/seconds… 。这里从设定域 options 渲染，只产出提交用对象，绝不写回画布 metadata。
 * 平铺键名映射来自后端 codegen 产物，前端不另持一份。
 */
export function renderWirePayload(input: { settings: GenerationSettings; count?: number }): Record<string, unknown> {
    const options: Options = input.settings.options ?? {};
    const wire: Record<string, unknown> = {};
    for (const [name, mirror] of Object.entries(GENERATION_OPTION_MIRROR_KEYS)) {
        const value = options[name as keyof Options];
        if (value !== undefined) wire[mirror.key] = value;
    }
    if (input.count !== undefined) wire.count = input.count;
    return wire;
}

export function canvasGenerationRequestFingerprint(input: CanvasGenerationRequestFingerprintInput) {
    const serialized = canonicalize({
        version: 1,
        nodeId: input.nodeId,
        mode: input.mode,
        prompt: input.prompt.trim(),
        model: input.model,
        options: input.options,
        workflow: input.workflow,
        operation: input.operation,
        audioInstructions: input.audioInstructions,
        promptTemplateOperation: input.promptTemplateOperation,
        promptTemplateVariables: input.promptTemplateVariables,
        references: {
            images: input.context.referenceImages.map(referenceIdentity),
            videos: input.context.referenceVideos.map(referenceIdentity),
            audios: input.context.referenceAudios.map(referenceIdentity),
            characters: input.context.characterReferences,
            resolvedCharacterVersions: input.context.resolvedCharacterVersions,
            resolvedCharacterVoices: input.context.resolvedCharacterVoices,
        },
    });
    return `canvas-generation:v1:${generationPromptFingerprint(serialized)}`;
}

function referenceIdentity(reference: GenerationReference) {
    const source = "storageKey" in reference && reference.storageKey ? reference.storageKey : "url" in reference && reference.url ? reference.url : "dataUrl" in reference ? reference.dataUrl : "";
    return {
        id: reference.id,
        name: reference.name,
        type: reference.type,
        source: source.startsWith("data:") ? `data:${generationPromptFingerprint(source)}` : source,
        derivedSource: "source" in reference ? reference.source : undefined,
        durationMs: "durationMs" in reference ? reference.durationMs : undefined,
    };
}

export function runCanvasGenerationSubmissionOnce<T>(locks: Map<string, Promise<unknown>>, nodeId: string, operation: () => Promise<T>, onDuplicate?: () => void): Promise<T> {
    const existing = locks.get(nodeId) as Promise<T> | undefined;
    if (existing) {
        onDuplicate?.();
        return existing;
    }
    const running = Promise.resolve()
        .then(operation)
        .finally(() => {
            if (locks.get(nodeId) === running) locks.delete(nodeId);
        });
    locks.set(nodeId, running);
    return running;
}
