import { decodeChannelModel, encodeChannelModel, type AiConfig } from "@/stores/use-config-store";
import type { CanvasNodeData, CanvasNodeMetadata } from "@/types/canvas";
import { GENERATION_CONTRACT_VERSION, GENERATION_LIMITS, GENERATION_OPTION_FIELDS, GENERATION_OPTION_MIRROR_KEYS, type GenerationSpec, type ModelSelection, type Options, type ReferenceBinding } from "./generation-contract.generated";

export type { GenerationSpec, ModelSelection, ReferenceBinding } from "./generation-contract.generated";

export function canvasGenerationMode(mode: string): GenerationSpec["mode"] | undefined {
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

/**
 * 把合同值投影成画布平铺键上的值，类型由产物的 mirror type 决定。
 *
 * 画布自有键（count）保留 number；历史平铺镜像沿用旧 wire format 的字符串（"true" / "6"），
 * 因为下游读取方仍按字符串比较。字段名不参与判断。
 */
function mirrorValue(name: string, value: unknown) {
    if (value === undefined) return undefined;
    return OPTION_MIRROR_KEYS[name]?.type === "string" ? String(value) : value;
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

export function validateGenerationSpec(value: unknown): GenerationSpec {
    const raw = object(value, "generationSpec");
    allowKeys(raw, ["version", "mode", "prompt", "modelSelection", "options", "referenceBindings", "textInputMode"], "generationSpec");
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
    return { version: GENERATION_CONTRACT_VERSION, mode, prompt: raw.prompt, options, modelSelection, referenceBindings, textInputMode: raw.textInputMode } as GenerationSpec;
}

/**
 * 已存合同：只读 node.metadata.generationSpec，不按节点类型筛选、不读平铺镜像、不派生。
 *
 * 与 readNodeGenerationSpec 的分工：需要「这份节点到底有没有存过合同」时用它，
 * 需要「按节点类型推导一份可用于生成的合同」时用 readNodeGenerationSpec。
 * 类型无关是刻意的——config 与 node 作用域目标也会存 generationSpec，按 mode 筛选会把它们误判成没有合同。
 */
export function storedNodeGenerationSpec(node: Pick<CanvasNodeData, "metadata">): GenerationSpec | undefined {
    const stored = node.metadata?.generationSpec;
    if (!stored || typeof stored !== "object") return undefined;
    return validateGenerationSpec(stored);
}

/**
 * node 作用域目标的已存声明输入；与 generationSpec 互斥存在。
 *
 * 只读 node.metadata.inputBindings，不做类型派生、不回退到 referenceNodeIds：
 * 回退是调用方的语义，不是门面的。
 */
export function nodeInputBindings(node: Pick<CanvasNodeData, "metadata">): ReferenceBinding[] | undefined {
    const bindings = node.metadata?.inputBindings;
    return Array.isArray(bindings) ? bindings : undefined;
}

/** The single compatibility boundary for the existing flat canvas wire format. */
export function readNodeGenerationSpec(node: Pick<CanvasNodeData, "type" | "metadata">): GenerationSpec | undefined {
    const mode = canvasGenerationMode(node.type);
    if (!mode) return undefined;
    const metadata = (node.metadata || {}) as Record<string, unknown>;
    const stored = metadata.generationSpec ? validateGenerationSpec(metadata.generationSpec) : undefined;
    const options: Record<string, unknown> = { ...stored?.options };
    // generationSpec is the canonical contract once present. Legacy node fields are only
    // read for migration, otherwise a stale compatibility mirror can silently overwrite
    // an explicitly stored false/zero value.
    if (!stored) {
        for (const field of GENERATION_OPTION_FIELDS) {
            if (!(field.modes as readonly string[]).includes(mode)) continue;
            const key = canvasOptionKey(field.name);
            if (!key || !(key in metadata)) continue;
            const value = metadata[key];
            if (value === undefined || value === null || (value === "" && !constraintOf(field).allowEmpty)) delete options[field.name];
            else options[field.name] = optionValue(value, field.kind, key);
        }
    }
    const modelSelection =
        stored?.modelSelection ||
        (typeof metadata.logicalModelId === "string" && metadata.logicalModelId ? ({ kind: "logical", logicalModelId: metadata.logicalModelId } as const) : undefined) ||
        (typeof metadata.channelId === "string" && typeof metadata.channelModelKey === "string" ? ({ kind: "channel", channelId: metadata.channelId, modelKey: metadata.channelModelKey } as const) : undefined) ||
        (typeof metadata.model === "string"
            ? (() => {
                  const model = decodeChannelModel(metadata.model);
                  return model ? ({ kind: "channel", channelId: model.channelId, modelKey: model.model } as const) : undefined;
              })()
            : undefined);
    const prompt = stored?.prompt ?? (typeof metadata.composerContent === "string" ? metadata.composerContent : typeof metadata.prompt === "string" ? metadata.prompt : "");
    return validateGenerationSpec({
        version: GENERATION_CONTRACT_VERSION,
        mode,
        prompt,
        options,
        ...(modelSelection ? { modelSelection } : {}),
        referenceBindings: stored?.referenceBindings || [],
        textInputMode: stored?.textInputMode || (mode === "video" ? "prompt-only" : "append-sources"),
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
 * 这些访问器要顶替现存 `node.metadata?.seconds` 这类直接读，必须对渲染路径可用：损坏的合同
 * 不能让读取方抛错。降级成「没有合同」而不是「未设置」，是因为今天这些读点只读平铺镜像、
 * 完全不看合同——迁移期行为不变要求损坏合同仍走 legacy 兜底，而不是突然读空。
 */
function storedOptions(node: Pick<CanvasNodeData, "metadata">): Options | undefined {
    try {
        return storedNodeGenerationSpec(node)?.options;
    } catch {
        return undefined;
    }
}

/**
 * 选项级读取门面：按画布平铺键（seconds / vquality / generateAudio …）取到合同 kind 的值。
 *
 * 为什么需要它：生成参数的唯一真源是 metadata.generationSpec.options，但现存读点全按平铺键
 * 命名，且键名与合同名不一致（durationSeconds ↔ seconds、resolution ↔ vquality）。这里把
 * 「平铺键 → 合同名 → 已存合同 → 迁移期平铺镜像」整条链路收成一处，读点可以逐批迁移而不改行为。
 *
 * 优先级：已存合同该选项 → 平铺镜像（迁移期兜底）→ undefined。
 * 三态语义：false / 0 / ""（allowEmpty 字段）都算「已设置」，只有缺失才回落——因此
 * 显式关闭不会被陈旧的 "true" 镜像顶掉，`||` 链在 "false" 上的隐患在这里不存在。
 *
 * 按平铺键解析而不是按合同名：现存读点写的是平铺键，两者在产物里是双射（见反向表）。
 * 不是合同字段的平铺键（如 count 拆单数）在这里查不到，直接返回 undefined，仍由调用点读 metadata.count。
 *
 * 只回答「节点上取到了什么」，不做模式过滤，也不回落到全局配置：默认值属于调用点。
 */
export function generationOption(node: Pick<CanvasNodeData, "metadata">, flatKey: string): string | number | boolean | undefined {
    // 两种写法都接受：现存读点用平铺键（seconds / vquality），合同名（durationSeconds /
    // resolution）在迁移过渡期也会出现。解析成合同名后，legacy 兜底一律回到产物声明的平铺键。
    const name = OPTION_BY_FLAT_KEY[flatKey] ?? (OPTION_FIELD_BY_NAME[flatKey] ? flatKey : undefined);
    const field = name ? OPTION_FIELD_BY_NAME[name] : undefined;
    if (!field) return undefined;
    const stored = storedOptions(node);
    const storedValue = stored?.[name as keyof Options];
    // 只认 undefined 为缺失：0 / false / "" 是显式设置，不能被镜像覆盖。
    if (storedValue !== undefined) return storedValue;
    const legacyKey = OPTION_MIRROR_KEYS[name].key;
    const metadata = (node.metadata || {}) as Record<string, unknown>;
    if (!Object.prototype.hasOwnProperty.call(metadata, legacyKey)) return undefined;
    const raw = metadata[legacyKey];
    if (raw === undefined || raw === null || (raw === "" && !constraintOf(field).allowEmpty)) return undefined;
    try {
        return optionValue(raw, field.kind, legacyKey);
    } catch {
        // 非法历史值按未设置处理：读取方回落到自己的默认值，比在渲染路径抛错更可预期。
        return undefined;
    }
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

export function nodeGenerationPrompt(node: Pick<CanvasNodeData, "type" | "metadata">): string {
    const mode = canvasGenerationMode(node.type);
    if (mode) {
        try {
            const spec = readNodeGenerationSpec(node);
            if (spec?.mode === mode) return spec.prompt;
        } catch {
            // A malformed legacy contract should not make canvas discovery fail.
        }
    }
    const metadata = node.metadata || {};
    return typeof metadata.composerContent === "string" ? metadata.composerContent : typeof metadata.prompt === "string" ? metadata.prompt : "";
}

export function canonicalGenerationMetadata(node: CanvasNodeData, mode: string): CanvasNodeMetadata {
    if (!canvasGenerationMode(mode)) return { ...node.metadata };
    const spec = readNodeGenerationSpec(node);
    return spec?.mode === mode ? { ...node.metadata, ...generationSpecMetadata(spec) } : { ...node.metadata };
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

export function specFromConfig(mode: GenerationSpec["mode"], prompt: string, config: AiConfig, referenceBindings: ReferenceBinding[] = [], textInputMode: GenerationSpec["textInputMode"] = "prompt-only"): GenerationSpec {
    const options: Record<string, unknown> = {};
    for (const field of GENERATION_OPTION_FIELDS) {
        if (!(field.modes as readonly string[]).includes(mode)) continue;
        const value = config[field.task as keyof AiConfig];
        if (value !== undefined && value !== null && (value !== "" || constraintOf(field).allowEmpty)) options[field.name] = optionValue(value, field.kind, field.task);
    }
    return validateGenerationSpec({ version: GENERATION_CONTRACT_VERSION, mode, prompt, modelSelection: selectionForConfig(config), options, referenceBindings, textInputMode });
}

/**
 * 合同的节点 metadata 投影：合同本体、可见提示词、模型身份，以及一份平铺镜像。
 *
 * 平铺镜像存在的原因是一处已被验证的闭环：buildGenerationConfig 与面板配置会把它合并进
 * 节点副本，再用 metadata.size / seconds / vquality 等覆盖节点上的陈旧值；若这里不投影，
 * 陈旧平铺值会反过来盖住 generationSpec.options（见 canvas-model-policy 的「显式 false 和 0
 * 覆盖陈旧镜像」用例）。这些读取方不在本文件写域内，所以镜像暂时保留。
 *
 * 它不是第二份真源：选项的唯一真源始终是 generationSpec.options，节点上的历史平铺键只是
 * 迁移读取源（readNodeGenerationSpec / 后端 contract.LegacyNodeOptionKeys）。真正的收敛点是
 * 让上述读取方直接读 generationSpec.options，届时本投影可缩到三项并删掉镜像。
 */
export function generationSpecMetadata(spec: GenerationSpec): CanvasNodeMetadata {
    // model is always projected, including undefined. This clears a stale
    // physical-channel mirror when the canonical contract selects a logical model.
    const result: Record<string, unknown> = { generationSpec: spec, composerContent: spec.prompt, model: undefined };
    for (const field of GENERATION_OPTION_FIELDS) {
        if (!(field.modes as readonly string[]).includes(spec.mode)) continue;
        const key = canvasOptionKey(field.name);
        if (!key) continue;
        result[key] = mirrorValue(field.name, spec.options[field.name as keyof Options]);
    }
    if (spec.modelSelection?.kind === "channel") result.model = encodeChannelModel(spec.modelSelection.channelId, spec.modelSelection.modelKey);
    return result as CanvasNodeMetadata;
}

export function synchronizeGenerationSpec(node: CanvasNodeData, patch: Partial<CanvasNodeMetadata> = {}): CanvasNodeData {
    const metadata = { ...node.metadata, ...patch };
    if (!canvasGenerationMode(node.type)) return { ...node, metadata };
    const current = readNodeGenerationSpec(node);
    if (!current) return { ...node, metadata };
    const next: GenerationSpec = { ...current, options: { ...current.options } };
    for (const field of GENERATION_OPTION_FIELDS) {
        const key = canvasOptionKey(field.name);
        if (!key || !(field.modes as readonly string[]).includes(current.mode) || !Object.prototype.hasOwnProperty.call(patch, key)) continue;
        const value = patch[key];
        if (value === undefined || value === null || (value === "" && !constraintOf(field).allowEmpty)) delete next.options[field.name as keyof Options];
        else next.options[field.name as keyof Options] = optionValue(value, field.kind, key) as never;
    }
    if (Object.prototype.hasOwnProperty.call(patch, "composerContent") && typeof patch.composerContent === "string") next.prompt = patch.composerContent;
    else if (Object.prototype.hasOwnProperty.call(patch, "prompt") && typeof patch.prompt === "string") next.prompt = patch.prompt;
    if (Object.prototype.hasOwnProperty.call(patch, "model")) {
        if (patch.model !== node.metadata?.model && !Object.prototype.hasOwnProperty.call(patch, "imageParameters")) delete next.options.imageParameters;
        const model = patch.model ? decodeChannelModel(patch.model) : null;
        next.modelSelection = model ? { kind: "channel", channelId: model.channelId, modelKey: model.model } : undefined;
        delete (metadata as Record<string, unknown>).logicalModelId;
        delete (metadata as Record<string, unknown>).channelId;
        delete (metadata as Record<string, unknown>).channelModelKey;
    }
    return { ...node, metadata: { ...metadata, ...generationSpecMetadata(validateGenerationSpec(next)) } };
}

/**
 * 整体替换节点绑定，并按数组下标重排 order。
 *
 * 写入哪个字段是协议决定的，不是调用方的选择：已存 generationSpec 就替换它的 referenceBindings，
 * 否则替换 inputBindings。两者互斥（后端 references 的 generation / node 作用域），
 * 让每个调用方各写一份判断正是重复判断的来源。
 *
 * spec 由调用方显式传入，用于「需要按节点类型派生合同」的场景（短剧投影等）：
 * 派生是调用方的语义，门面不替它决定。传了 spec 就写入 generationSpec，不再看节点当前有没有合同。
 *
 * 只替换绑定，不改 mode/options/prompt/modelSelection。既无 spec、又无已存合同时原样返回。
 */
export function replaceGenerationBindings(node: CanvasNodeData, bindings: ReferenceBinding[], spec?: GenerationSpec): CanvasNodeData {
    const ordered = bindings.map((binding, order) => ({ ...binding, order }));
    const target = spec ?? storedNodeGenerationSpec(node);
    if (target) return { ...node, metadata: { ...node.metadata, generationSpec: validateGenerationSpec({ ...target, referenceBindings: ordered }) } };
    if (!nodeInputBindings(node)) return node;
    return { ...node, metadata: { ...node.metadata, inputBindings: ordered } };
}

export function bindingForNode(node: CanvasNodeData, order: number, previous?: ReferenceBinding): ReferenceBinding | undefined {
    const mediaType = node.type === "text" || node.type === "markdown" ? "text" : canvasGenerationMode(node.type);
    if (!mediaType) return undefined;
    return { id: previous?.id || `node:${node.id}`, nodeId: node.id, mediaType, role: previous?.role || (mediaType === "text" ? "source-text" : "reference"), order, resolution: "latest" };
}
