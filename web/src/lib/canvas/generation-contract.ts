import { decodeChannelModel, encodeChannelModel, type AiConfig } from "@/stores/use-config-store";
import type { CanvasNodeData, CanvasNodeMetadata } from "@/types/canvas";
import { GENERATION_CONTRACT_VERSION, GENERATION_LIMITS, GENERATION_OPTION_FIELDS, GENERATION_OPTION_MIRROR_KEYS, type GenerationSettings, type ModelSelection, type Options, type ReferenceBinding } from "./generation-contract.generated";

export type { GenerationSettings, ModelSelection, ReferenceBinding } from "./generation-contract.generated";

/**
 * 设定域写入补丁：平铺键只作为编辑地址存在（设计 §5.1 的编辑键翻译真相），
 * 由 synchronizeGenerationSettings 翻译成 options 后不落画布。平铺字段已从
 * CanvasNodeMetadata 退役，故单独声明补丁类型承载这些地址键。
 */
export type GenerationOptionPatch = Partial<CanvasNodeMetadata> & {
    size?: string;
    quality?: string;
    imageResolution?: string;
    imageParameters?: string;
    transparentBackground?: string;
    seconds?: string;
    vquality?: string;
    generateAudio?: string | boolean;
    watermark?: string | boolean;
    audioVoice?: string;
    audioFormat?: string;
    audioSpeed?: string;
    audioInstructions?: string;
};

export function canvasGenerationMode(mode: string): GenerationSettings["mode"] | undefined {
    return mode === "image" || mode === "video" || mode === "audio" ? mode : undefined;
}

type OptionField = (typeof GENERATION_OPTION_FIELDS)[number];

/**
 * 选项字段名 → 旧画布节点 metadata 上的平铺键。
 *
 * 表本身不再由前端手写：产物由后端 contract.GenerationOptionMirrorKeys 从
 * LegacyNodeOptionKeys 与画布自有键（count）派生，字段知识留在合同一侧。历史画布文档
 * 只从这些键迁移一次，节点写入不再回写它们。
 */
const OPTION_MIRROR_KEYS: Record<string, { key: string; type: string }> = GENERATION_OPTION_MIRROR_KEYS;

/** 选项名 → 画布平铺键；表来自产物，前端不再持有字段清单。 */
function canvasOptionKey(name: string): keyof CanvasNodeMetadata | undefined {
    return OPTION_MIRROR_KEYS[name]?.key as keyof CanvasNodeMetadata | undefined;
}

function fieldError(path: string, message: string): never {
    throw new Error(`生成参数 ${path}：${message}`);
}

/** 选项字段的校验约束；产物里 constraint 恒存在，缺省字段按目录默认值处理。 */
function constraintOf(field: OptionField) {
    return field.constraint as { min?: number; max?: number; step?: number; allowEmpty?: boolean };
}

function object(value: unknown, path: string): Record<string, unknown> {
    if (!value || typeof value !== "object" || Array.isArray(value)) return fieldError(path, "必须是对象");
    return value as Record<string, unknown>;
}

function allowKeys(value: Record<string, unknown>, keys: string[], path: string) {
    const unexpected = Object.keys(value).find((key) => !keys.includes(key));
    if (unexpected) fieldError(path, "包含不支持的字段，请更新生成配置");
}

/** 合同 kind → 期望值的类型描述，只用于错误消息。 */
const KIND_LABELS: Record<string, string> = { boolean: "布尔值", number: "整数", string: "文本" };

/**
 * 把来自合同或旧平铺键的原始值转换成合同声明的 kind。
 *
 * 类型转换只看产物里的 kind，不按字段名分派；kind 由目录声明，新增字段不需要改这里。
 */
function optionValue(value: unknown, kind: string, path: string) {
    if (kind === "boolean") {
        if (value === true || value === "true") return true;
        if (value === false || value === "false") return false;
    } else if (kind === "number") {
        const number = typeof value === "number" ? value : typeof value === "string" && /^-?\d+$/.test(value) ? Number(value) : NaN;
        if (Number.isSafeInteger(number)) return number;
    } else if (typeof value === "string") return value;
    return fieldError(path, `必须是${KIND_LABELS[kind] ?? "有效值"}`);
}

/**
 * 按产物的 constraint 校验数值与空串，不写死任何字段名。
 *
 * min/max/step 只约束数值；allowEmpty=false 时拒绝空串（audioVoice 的 allowEmpty 表示
 * 空串合法：走渠道默认音色）。整数字段同时要求整除 step，避免 1.5 这类非法档位通过。
 */
function validateOptionConstraint(field: OptionField, value: unknown, path: string) {
    const constraint = constraintOf(field);
    if (typeof value === "string" && value === "" && !constraint.allowEmpty) fieldError(path, "不能为空");
    if (typeof value !== "number") return;
    if (constraint.min !== undefined && value < constraint.min) fieldError(path, `不能小于 ${constraint.min}`);
    if (constraint.max !== undefined && value > constraint.max) fieldError(path, `不能大于 ${constraint.max}`);
    if (constraint.step !== undefined && constraint.step > 0) {
        const offset = constraint.min ?? 0;
        const steps = (value - offset) / constraint.step;
        if (Math.abs(steps - Math.round(steps)) > 1e-9) fieldError(path, `必须是 ${constraint.step} 的整数倍`);
    }
}

export function validateGenerationSettings(value: unknown): GenerationSettings {
    const raw = object(value, "generationSettings");
    allowKeys(raw, ["version", "mode", "prompt", "modelSelection", "options", "referenceBindings", "textInputMode"], "generationSettings");
    if (raw.version !== GENERATION_CONTRACT_VERSION) fieldError("version", "合同版本不受支持");
    const mode = typeof raw.mode === "string" ? canvasGenerationMode(raw.mode) : undefined;
    if (!mode) fieldError("mode", "不支持的生成模式");
    if (typeof raw.prompt !== "string" || Array.from(raw.prompt).length > GENERATION_LIMITS.prompt) fieldError("prompt", "提示词无效或超出长度限制");
    if (raw.textInputMode !== "prompt-only" && raw.textInputMode !== "append-sources") fieldError("textInputMode", "未知文本输入模式");
    let modelSelection: ModelSelection | undefined;
    if (raw.modelSelection !== undefined) {
        const selection = object(raw.modelSelection, "modelSelection");
        if (selection.kind === "logical") {
            allowKeys(selection, ["kind", "logicalModelId"], "modelSelection");
            if (typeof selection.logicalModelId !== "string" || !selection.logicalModelId.trim()) fieldError("modelSelection.logicalModelId", "不能为空");
            modelSelection = { kind: "logical", logicalModelId: selection.logicalModelId };
        } else if (selection.kind === "channel") {
            allowKeys(selection, ["kind", "channelId", "modelKey"], "modelSelection");
            if (typeof selection.channelId !== "string" || !selection.channelId.trim() || typeof selection.modelKey !== "string" || !selection.modelKey.trim()) fieldError("modelSelection", "渠道与模型标识不能为空");
            modelSelection = { kind: "channel", channelId: selection.channelId, modelKey: selection.modelKey };
        } else fieldError("modelSelection.kind", "未知模型选择类型");
    }
    const rawOptions = object(raw.options, "options");
    allowKeys(
        rawOptions,
        GENERATION_OPTION_FIELDS.map((field) => field.name),
        "options",
    );
    const options: Record<string, unknown> = {};
    for (const field of GENERATION_OPTION_FIELDS) {
        const current = rawOptions[field.name];
        if (current === undefined) continue;
        if (!(field.modes as readonly string[]).includes(mode)) fieldError(`options.${field.name}`, "不适用于当前模式");
        if (typeof current !== field.kind) fieldError(`options.${field.name}`, "合同类型不正确");
        const parsed = optionValue(current, field.kind, `options.${field.name}`);
        validateOptionConstraint(field, parsed, `options.${field.name}`);
        options[field.name] = parsed;
    }
    if (!Array.isArray(raw.referenceBindings)) fieldError("referenceBindings", "必须是数组");
    const ids = new Set<string>();
    const orders = new Set<number>();
    const referenceBindings = raw.referenceBindings.map((value, index): ReferenceBinding => {
        const ref = object(value, `referenceBindings[${index}]`);
        allowKeys(ref, ["id", "nodeId", "resourceId", "transientId", "mediaType", "role", "order", "resolution"], "referenceBindings");
        if (typeof ref.id !== "string" || !ref.id || ids.has(ref.id)) fieldError("referenceBindings.id", "必须有效且唯一");
        if (typeof ref.order !== "number" || !Number.isSafeInteger(ref.order) || ref.order < 0 || orders.has(ref.order)) fieldError("referenceBindings.order", "必须有效且唯一");
        for (const key of ["nodeId", "resourceId", "transientId"]) if (ref[key] !== undefined && (typeof ref[key] !== "string" || !ref[key])) fieldError(`referenceBindings.${key}`, "必须是有效标识");
        if (!ref.nodeId && !ref.resourceId && !ref.transientId) fieldError("referenceBindings", "缺少引用来源");
        if (ref.transientId && (ref.nodeId || ref.resourceId)) fieldError("referenceBindings", "临时引用不能混用其他来源");
        if (!["image", "video", "audio", "text"].includes(String(ref.mediaType))) fieldError("referenceBindings.mediaType", "未知参考类型");
        if (!["reference", "source-text", "first-frame", "last-frame", "mask"].includes(String(ref.role))) fieldError("referenceBindings.role", "未知参考角色");
        if (ref.role === "source-text" && ref.mediaType !== "text") fieldError("referenceBindings.role", "文本来源必须引用文本");
        if (["first-frame", "last-frame", "mask"].includes(String(ref.role)) && ref.mediaType !== "image") fieldError("referenceBindings.role", "帧和遮罩必须引用图片");
        if (ref.resolution !== "latest" && ref.resolution !== "snapshot") fieldError("referenceBindings.resolution", "未知解析策略");
        ids.add(ref.id);
        orders.add(ref.order);
        return ref as unknown as ReferenceBinding;
    });
    return { version: GENERATION_CONTRACT_VERSION, mode, prompt: raw.prompt, options, modelSelection, referenceBindings, textInputMode: raw.textInputMode } as GenerationSettings;
}

/**
 * 已存合同：只读 node.metadata.generationSettings，不按节点类型筛选、不读平铺镜像、不派生。
 *
 * 与 readNodeGenerationSettings 的分工：需要「这份节点到底有没有存过合同」时用它（类型无关），
 * 需要「按节点类型读取已存合同」时用 readNodeGenerationSettings。
 * 类型无关是刻意的——config 与 node 作用域目标也会存 generationSettings，按 mode 筛选会把它们误判成没有合同。
 */
export function nodeGenerationSettings(node: Pick<CanvasNodeData, "metadata">): GenerationSettings | undefined {
    const stored = node.metadata?.generationSettings;
    if (!stored || typeof stored !== "object") return undefined;
    return validateGenerationSettings(stored);
}

/** 兼容既有调用点的旧门面名；读取真源仍是唯一一份 nodeGenerationSettings。 */
export const storedNodeGenerationSettings = nodeGenerationSettings;

/**
 * node 作用域目标的已存声明输入；与 generationSettings 互斥存在。
 *
 * 只读 node.metadata.inputBindings，不做类型派生、不回退到 referenceNodeIds：
 * 回退是调用方的语义，不是门面的。
 */
export function nodeInputBindings(node: Pick<CanvasNodeData, "metadata">): ReferenceBinding[] | undefined {
    const bindings = node.metadata?.inputBindings;
    return Array.isArray(bindings) ? bindings : undefined;
}

/**
 * 按节点类型读取已存合同。
 *
 * cutover 后不存在历史画布：没有 generationSettings 就是没有合同，不再从平铺字段派生
 * options / prompt / modelSelection。这里保留 node.type 的 mode 门（写入与投影调用点需要
 * 「节点类型对应的合同」），纯读选项请用 generationOption* 或 nodeGenerationSettings。
 */
export function readNodeGenerationSettings(node: Pick<CanvasNodeData, "type" | "metadata">): GenerationSettings | undefined {
    const mode = canvasGenerationMode(node.type);
    if (!mode) return undefined;
    const stored = nodeGenerationSettings(node);
    if (!stored) return undefined;
    // 保留原有投影：mode 取节点类型（与存储合同一致），避免写入器语义变化。
    return validateGenerationSettings({
        version: GENERATION_CONTRACT_VERSION,
        mode,
        prompt: stored.prompt,
        options: { ...stored.options },
        ...(stored.modelSelection ? { modelSelection: stored.modelSelection } : {}),
        referenceBindings: stored.referenceBindings,
        textInputMode: stored.textInputMode,
    });
}

/**
 * 平铺键 → 合同选项名反查表。
 *
 * 由产物 GENERATION_OPTION_MIRROR_KEYS 反向派生，前端不另持一份「seconds 是 durationSeconds」的映射：
 * 合同字段知识只在产物里，字段改名或新增都不需要改这里。
 */
const OPTION_BY_FLAT_KEY: Record<string, string> = Object.fromEntries(Object.entries(OPTION_MIRROR_KEYS).map(([name, mirror]) => [mirror.key, name]));

/** 合同字段按名索引；kind / constraint / modes 全部来自产物。 */
const OPTION_FIELD_BY_NAME: Record<string, OptionField> = Object.fromEntries(GENERATION_OPTION_FIELDS.map((field) => [field.name, field]));

/**
 * 已存合同的选项；坏掉的合同按「没有合同」处理，而不是让读取方抛错。
 *
 * 这些访问器用在渲染路径上，损坏的合同不能让读取方抛错。cutover 后没有历史画布，
 * 读不到合同就是未设置，不再回落到任何平铺键。
 */
function storedOptions(node: Pick<CanvasNodeData, "metadata">): Options | undefined {
    try {
        return nodeGenerationSettings(node)?.options;
    } catch {
        return undefined;
    }
}

/**
 * 选项级读取门面：按画布平铺键（seconds / vquality / generateAudio …）取到合同 kind 的值。
 *
 * 生成参数的唯一真源是 metadata.generationSettings.options。读点沿用平铺键命名，且键名与合同名
 * 不一致（durationSeconds ↔ seconds、resolution ↔ vquality），这里只做「平铺键 → 合同名 →
 * 已存合同」的解析；平铺镜像上的陈旧值一律不读。
 *
 * 合同里没有该选项就返回 undefined，由调用点回落到自己的配置默认值。
 * 三态语义：false / 0 / ""（allowEmpty 字段）都算「已设置」，不会被任何回落覆盖。
 *
 * 按平铺键解析而不是按合同名：现存读点写的是平铺键，两者在产物里是双射（见反向表）。
 * 不是合同字段的平铺键（如 count 拆单数）在这里查不到，直接返回 undefined，仍由调用点读 metadata.count。
 *
 * 只回答「节点上取到了什么」，不做模式过滤，也不回落到全局配置：默认值属于调用点。
 */
export function generationOption(node: Pick<CanvasNodeData, "metadata">, flatKey: string): string | number | boolean | undefined {
    // 两种写法都接受：读点用平铺键（seconds / vquality），合同名（durationSeconds /
    // resolution）也接受。解析成合同名后只读 generationSettings.options。
    const name = OPTION_BY_FLAT_KEY[flatKey] ?? (OPTION_FIELD_BY_NAME[flatKey] ? flatKey : undefined);
    if (!name) return undefined;
    const stored = storedOptions(node);
    return stored?.[name as keyof Options];
}

/** 文本读法，兼容现存 `String(...)` 用法；boolean / number 按 wire format 转字符串。 */
export function generationOptionString(node: Pick<CanvasNodeData, "metadata">, flatKey: string): string | undefined {
    const value = generationOption(node, flatKey);
    if (value === undefined) return undefined;
    return typeof value === "string" ? value : String(value);
}

/** 布尔读法，替代 `metadata.generateAudio === "true"`；非布尔字段返回 undefined。 */
export function generationOptionBoolean(node: Pick<CanvasNodeData, "metadata">, flatKey: string): boolean | undefined {
    const value = generationOption(node, flatKey);
    if (typeof value === "boolean") return value;
    if (value === "true") return true;
    if (value === "false") return false;
    return undefined;
}

/** 数值读法，替代 `Number(metadata.seconds)`；非数值返回 undefined（不是 NaN）。 */
export function generationOptionNumber(node: Pick<CanvasNodeData, "metadata">, flatKey: string): number | undefined {
    const value = generationOption(node, flatKey);
    if (typeof value === "number") return value;
    if (typeof value === "string" && value.trim() !== "") {
        const parsed = Number(value);
        if (Number.isFinite(parsed)) return parsed;
    }
    return undefined;
}

/**
 * 节点提示词草稿（内容域唯一正本）。
 *
 * metadata.prompt 带 @ 槽位；generationSettings.prompt 只是无草稿时的合同回落，
 * 已提交词不以影子字段留在画布。损坏合同按未设置处理，不让发现/渲染路径抛错。
 */
export function nodeGenerationPrompt(node: Pick<CanvasNodeData, "type" | "metadata">): string {
    const metadata = node.metadata || {};
    if (typeof metadata.prompt === "string") return metadata.prompt;
    if (canvasGenerationMode(node.type)) {
        try {
            return nodeGenerationSettings(node)?.prompt ?? "";
        } catch {
            // 损坏合同按未设置处理，不让画布发现/渲染路径抛错。
        }
    }
    return "";
}

/**
 * 合同的节点 identity 投影：只写合同本体与模型标识，不覆盖内容域草稿。
 * 没有草稿时保留合同 prompt 作为合同回落；平铺选项键不从合同派生。
 */
function specIdentityMetadata(spec: GenerationSettings, metadata?: CanvasNodeMetadata): CanvasNodeMetadata {
    const model = spec.modelSelection?.kind === "channel" ? encodeChannelModel(spec.modelSelection.channelId, spec.modelSelection.modelKey) : undefined;
    const next = { generationSettings: spec, model } as CanvasNodeMetadata;
    return next;
}

export function canonicalGenerationMetadata(node: CanvasNodeData, mode: string): CanvasNodeMetadata {
    if (!canvasGenerationMode(mode)) return { ...node.metadata };
    const spec = readNodeGenerationSettings(node);
    return spec?.mode === mode ? { ...node.metadata, ...specIdentityMetadata(spec, node.metadata) } : { ...node.metadata };
}

/** 画布当前模型选择：只经设定域门面读 generationSettings.modelSelection，不读平铺镜像。 */
export function nodeGenerationModel(config: AiConfig, node: Pick<CanvasNodeData, "metadata">): string {
    try {
        return resolveGenerationSelection(config, nodeGenerationSettings(node)?.modelSelection);
    } catch {
        return "";
    }
}

export function resolveGenerationSelection(config: AiConfig, selection: ModelSelection | undefined): string {
    if (!selection) return "";
    if (selection.kind === "channel") {
        const channel = config.channels.find((item) => item.id === selection.channelId && item.enabled !== false);
        return channel?.models.includes(selection.modelKey) ? encodeChannelModel(channel.id, selection.modelKey) : "";
    }
    for (const channel of config.channels) {
        if (channel.enabled === false) continue;
        const model = channel.modelCosts?.find((item) => item.logicalModelId === selection.logicalModelId && channel.models.includes(item.model));
        if (model) return encodeChannelModel(channel.id, model.model);
    }
    return "";
}

export function selectionForConfig(config: AiConfig): ModelSelection | undefined {
    const selected = decodeChannelModel(config.model);
    if (!selected) return undefined;
    const logicalModelId = config.channels.find((channel) => channel.id === selected.channelId)?.modelCosts?.find((item) => item.model === selected.model)?.logicalModelId;
    return logicalModelId ? { kind: "logical", logicalModelId } : { kind: "channel", channelId: selected.channelId, modelKey: selected.model };
}

export function specFromConfig(mode: GenerationSettings["mode"], prompt: string, config: AiConfig, referenceBindings: ReferenceBinding[] = [], textInputMode: GenerationSettings["textInputMode"] = "prompt-only"): GenerationSettings {
    const options: Record<string, unknown> = {};
    for (const field of GENERATION_OPTION_FIELDS) {
        if (!(field.modes as readonly string[]).includes(mode)) continue;
        const value = config[field.task as keyof AiConfig];
        if (value !== undefined && value !== null && (value !== "" || constraintOf(field).allowEmpty)) options[field.name] = optionValue(value, field.kind, field.task);
    }
    return validateGenerationSettings({ version: GENERATION_CONTRACT_VERSION, mode, prompt, modelSelection: selectionForConfig(config), options, referenceBindings, textInputMode });
}

/**
 * 把编辑地址的平铺键折叠进设定域 options，并从画布存储剔除平铺键（设计 §5）。
 * 只在确实存在平铺键时才补建合同，避免给无关节点凭空生成设定域。
 */
export function foldGenerationOptionKeys(patch: GenerationOptionPatch | undefined): CanvasNodeMetadata | undefined {
    if (!patch) return patch;
    const clean: Record<string, unknown> = { ...(patch as Record<string, unknown>) };
    const inherited = clean.generationSettings as GenerationSettings | undefined;
    const options: Record<string, unknown> = { ...(inherited?.options ?? {}) };
    let touched = false;
    for (const field of GENERATION_OPTION_FIELDS) {
        const flat = canvasOptionKey(field.name);
        if (!flat || !Object.prototype.hasOwnProperty.call(clean, flat)) continue;
        const value = clean[flat];
        delete clean[flat];
        touched = true;
        let parsed: unknown;
        try {
            parsed = optionValue(value, field.kind, flat);
            validateOptionConstraint(field, parsed, flat);
        } catch {
            parsed = undefined;
        }
        if (parsed === undefined) delete options[field.name];
        else options[field.name] = parsed;
    }
    if (!touched) return patch as CanvasNodeMetadata;
    const mode = canvasGenerationMode(String(clean.generationMode ?? "")) ?? inherited?.mode ?? "image";
    const spec = validateGenerationSettings({
        version: GENERATION_CONTRACT_VERSION,
        mode,
        prompt: typeof clean.prompt === "string" ? clean.prompt : (inherited?.prompt ?? ""),
        options,
        referenceBindings: inherited?.referenceBindings ?? [],
        textInputMode: inherited?.textInputMode ?? (mode === "video" ? "prompt-only" : "append-sources"),
        ...(inherited?.modelSelection ? { modelSelection: inherited.modelSelection } : {}),
    });
    return { ...clean, generationSettings: spec } as CanvasNodeMetadata;
}

export function synchronizeGenerationSettings(node: CanvasNodeData, patch: GenerationOptionPatch = {}): CanvasNodeData {
    // 平铺键只是编辑地址：翻译进 options 后必须从画布存储剔除（设计 §5）。
    const { ...rawPatch } = patch;
    const storedMetadata = { ...node.metadata };
    for (const mirror of Object.values(OPTION_MIRROR_KEYS)) delete (storedMetadata as Record<string, unknown>)[mirror.key];
    const metadata = { ...storedMetadata, ...rawPatch };
    for (const mirror of Object.values(OPTION_MIRROR_KEYS)) delete (metadata as Record<string, unknown>)[mirror.key];
    const mode = canvasGenerationMode(node.type);
    if (!mode) return { ...node, metadata };
    // cutover 后无历史画布：新建节点还没有合同，按 patch 起一份空合同（不读节点平铺键、
    // 不派生 options），且不投影/清理镜像——避免覆盖节点上已有的 model / prompt 等字段。
    const stored = readNodeGenerationSettings(node);
    const current =
        stored ??
        validateGenerationSettings({
            version: GENERATION_CONTRACT_VERSION,
            mode,
            prompt: typeof patch.prompt === "string" ? patch.prompt : "",
            options: {},
            referenceBindings: [],
            textInputMode: mode === "video" ? "prompt-only" : "append-sources",
        });
    const next: GenerationSettings = { ...current, options: { ...current.options } };
    for (const field of GENERATION_OPTION_FIELDS) {
        const key = canvasOptionKey(field.name);
        if (!key || !(field.modes as readonly string[]).includes(current.mode) || !Object.prototype.hasOwnProperty.call(patch, key)) continue;
        const value = patch[key];
        if (value === undefined || value === null || (value === "" && !constraintOf(field).allowEmpty)) delete next.options[field.name as keyof Options];
        else next.options[field.name as keyof Options] = optionValue(value, field.kind, key) as never;
    }
    if (Object.prototype.hasOwnProperty.call(patch, "prompt") && typeof patch.prompt === "string") next.prompt = patch.prompt;
    if (Object.prototype.hasOwnProperty.call(patch, "model")) {
        if (patch.model !== node.metadata?.model && !Object.prototype.hasOwnProperty.call(patch, "imageParameters")) delete next.options.imageParameters;
        const model = patch.model ? decodeChannelModel(patch.model) : null;
        next.modelSelection = model ? { kind: "channel", channelId: model.channelId, modelKey: model.model } : undefined;
        delete (metadata as Record<string, unknown>).logicalModelId;
        delete (metadata as Record<string, unknown>).channelId;
        delete (metadata as Record<string, unknown>).channelModelKey;
    }
    const validated = validateGenerationSettings(next);
    if (!stored) return { ...node, metadata: { ...metadata, generationSettings: validated } };
    // 平铺键不再从合同派生；只清掉合同已删除的选项对应的 legacy 键，避免选项门面从陈旧镜像回落。
    const metadataRecord = metadata as Record<string, unknown>;
    for (const field of GENERATION_OPTION_FIELDS) {
        if (!(field.modes as readonly string[]).includes(validated.mode)) continue;
        if (validated.options[field.name as keyof Options] !== undefined) continue;
        const key = canvasOptionKey(field.name);
        if (key) delete metadataRecord[key];
    }
    return { ...node, metadata: { ...metadata, ...specIdentityMetadata(validated, metadata) } };
}

/**
 * 整体替换节点绑定，并按数组下标重排 order。
 *
 * 写入哪个字段是协议决定的，不是调用方的选择：已存 generationSettings 就替换它的 referenceBindings，
 * 否则替换 inputBindings。两者互斥（后端 references 的 generation / node 作用域），
 * 让每个调用方各写一份判断正是重复判断的来源。
 *
 * spec 由调用方显式传入，用于「需要按节点类型派生合同」的场景（短剧投影等）：
 * 派生是调用方的语义，门面不替它决定。传了 spec 就写入 generationSettings，不再看节点当前有没有合同。
 *
 * 只替换绑定，不改 mode/options/prompt/modelSelection。既无 spec、又无已存合同时原样返回。
 */
export function replaceGenerationBindings(node: CanvasNodeData, bindings: ReferenceBinding[], spec?: GenerationSettings): CanvasNodeData {
    const ordered = bindings.map((binding, order) => ({ ...binding, order }));
    const target = spec ?? nodeGenerationSettings(node);
    if (target) return { ...node, metadata: { ...node.metadata, generationSettings: validateGenerationSettings({ ...target, referenceBindings: ordered }) } };
    if (!nodeInputBindings(node)) return node;
    return { ...node, metadata: { ...node.metadata, inputBindings: ordered } };
}

export function bindingForNode(node: CanvasNodeData, order: number, previous?: ReferenceBinding): ReferenceBinding | undefined {
    const mediaType = node.type === "text" || node.type === "markdown" ? "text" : canvasGenerationMode(node.type);
    if (!mediaType) return undefined;
    return { id: previous?.id || `node:${node.id}`, nodeId: node.id, mediaType, role: previous?.role || (mediaType === "text" ? "source-text" : "reference"), order, resolution: "latest" };
}
