/**
 * 只读消费后端导出的 canvas-capability.generated.json（B2 golden，CI artifact 比对）。
 *
 * 生成物是节点能力数据的单一事实源；这里只做类型化读取，以及把 manifest 数据投影为
 * 前端参考字段 / 节点注册表的协议口径。模块零副作用，不写 store、不发请求、不改生成物。
 *
 * 口径纪律：
 * - `character` 在 manifest 里是 variant 条目（type = "character", variant = "character"，
 *   baseType = "text"），不能把它当成 base type 直接并入可选类型；
 * - `script` / `batch-table` / `frame` 是 visualOnly，进全量 types 但不进 agentTypes；
 * - manifest 只覆盖 builtin，plugin 侧字符串类型仍由 types/canvas.ts 的扩展联合承载。
 */
import manifestJson from "./canvas-capability.generated.json";

export type CanvasCapabilityConnection = {
    canGraphSource: boolean;
    canGraphTarget: boolean;
    canSource: boolean;
    canTarget: boolean;
    canReference: boolean;
    acceptedInputKinds: string[];
    rejectedInputKinds: string[];
    maxInputCount: number;
};

export type CanvasCapabilityField = {
    path?: string;
    kind?: string;
    label?: string;
    order?: number;
    maxItems?: number;
    enum?: string[];
};

export type CanvasCapabilityType = {
    type: string;
    variant: string;
    baseType?: string;
    version: string;
    label: string;
    visualOnly: boolean;
    inputKind: string;
    generationMode: string;
    connection: CanvasCapabilityConnection;
    defaultSize: { width: number; height: number };
    summaryFields: string[];
    detailFields: string[];
    fields?: Record<string, CanvasCapabilityField>;
};

type CapabilityManifest = {
    schemaVersion: string;
    hash: string;
    agentTypes: string[];
    types: CanvasCapabilityType[];
};

// JSON 推断出的字面量类型过大；这里一次性收窄为显式契约，后续读取全部走契约字段。
const manifest = manifestJson as unknown as CapabilityManifest;

export const CAPABILITY_MANIFEST_SCHEMA_VERSION = manifest.schemaVersion;
export const CAPABILITY_MANIFEST_HASH = manifest.hash;

/** 按 type + 可选 variant 读取；variant 省略时允许直接读 variant 条目（如 "character"）。 */
export function getManifestType(type: string, variant?: string): CanvasCapabilityType | undefined {
    return manifest.types.find((entry) => entry.type === type && (variant === undefined || entry.variant === variant));
}

/** Agent 可添加的节点类型：严格取 manifest.agentTypes 口径（不含 visualOnly、不含 character variant）。 */
export function listSelectableTypes(): string[] {
    return [...manifest.agentTypes];
}

/** UI 可选节点类型：非 visualOnly 的 base type + character variant，全部按 manifest 条目判定。 */
export function listUiSelectableTypes(): string[] {
    return manifest.types.filter((entry) => !entry.visualOnly).map((entry) => entry.type);
}

export function getConnectionPolicy(type: string, variant?: string): CanvasCapabilityConnection | undefined {
    return getManifestType(type, variant)?.connection;
}

export function getDefaultSize(type: string, variant?: string): { width: number; height: number } | undefined {
    const size = getManifestType(type, variant)?.defaultSize;
    return size ? { width: size.width, height: size.height } : undefined;
}

/**
 * script 的字段面与 visibleColumns 容量来自 manifest；列名、中文标签、列顺序与 legacy 集
 * manifest 暂缺字段（storyboard column list / labels / order / legacy sets），待 B1 扩展，
 * 仍由前端 UI 协议维护（canvas-storyboard-columns.ts）。
 */
export function getStoryboardColumnMetadata() {
    const script = getManifestType("script");
    return {
        summaryFields: [...(script?.summaryFields ?? [])],
        detailFields: [...(script?.detailFields ?? [])],
        visibleColumnsField: script?.fields?.visibleColumns,
    };
}

/** 参考字段边的输入类别——与生成输入的 InputKind 同口径，来自 manifest.inputKind。 */
export type CanvasReferenceInputKind = "text" | "image" | "video" | "audio" | "character";
export type ReferenceSourcePolicy = { kind: CanvasReferenceInputKind; canSource: boolean; canReference: boolean };
export type ReferenceTargetPolicy = { field: "generation" | "node"; accepts: CanvasReferenceInputKind[]; max?: number };

/** 参考字段协议覆盖范围：哪些类型可作为源 / 注册输入类别 / 作为连线目标，属于前端协议，不随 manifest 扩张。 */
const REFERENCE_SOURCE_TYPES = ["text", "markdown", "skill", "svg", "html", "image", "video", "audio", "character"] as const;
const REFERENCE_INPUT_TYPES = [...REFERENCE_SOURCE_TYPES, "chart", "script", "batch-table", "drawing", "panorama", "compare", "colorgrade", "media-conversion"] as const;
const REFERENCE_TARGET_TYPES = ["image", "video", "audio", "config", "svg", "html", "chart", "panorama", "compare", "colorgrade", "media-conversion"] as const;
const GENERATION_TARGET_TYPES = new Set<string>(["image", "video", "audio", "config"]);
const REFERENCE_INPUT_KIND_SET = new Set<string>(["text", "image", "video", "audio", "character"]);

function requireManifestType(type: string): CanvasCapabilityType {
    const entry = getManifestType(type);
    if (!entry) throw new Error(`canvas capability manifest 缺少类型：${type}`);
    return entry;
}

function requireReferenceKind(type: string, value: string): CanvasReferenceInputKind {
    if (!REFERENCE_INPUT_KIND_SET.has(value)) throw new Error(`canvas capability manifest 类型 ${type} 的 inputKind 超出参考字段口径：${value}`);
    return value as CanvasReferenceInputKind;
}

/** SOURCE_KINDS 的值来自 manifest；9 个键由参考字段协议固定。 */
export const REFERENCE_SOURCE_POLICIES: Readonly<Record<string, ReferenceSourcePolicy>> = Object.freeze(
    Object.fromEntries(
        REFERENCE_SOURCE_TYPES.map((type) => {
            const entry = requireManifestType(type);
            return [
                type,
                {
                    kind: requireReferenceKind(type, entry.inputKind),
                    canSource: entry.connection.canSource,
                    canReference: entry.connection.canReference,
                },
            ];
        }),
    ),
);

/** INPUT_KINDS 的值来自 manifest；覆盖范围固定为 storyboard scopes 可绑定的 17 类。 */
export const REFERENCE_INPUT_KINDS_BY_TYPE: Readonly<Record<string, CanvasReferenceInputKind>> = Object.freeze(
    Object.fromEntries(REFERENCE_INPUT_TYPES.map((type) => [type, requireReferenceKind(type, requireManifestType(type).inputKind)])),
);

/** TARGETS 的 accepts/max 来自 manifest.connection；field（generation/node）是前端连线归属，manifest 暂缺字段，待 B1 扩展。 */
export const REFERENCE_TARGET_POLICIES: Readonly<Record<string, ReferenceTargetPolicy>> = Object.freeze(
    Object.fromEntries(
        REFERENCE_TARGET_TYPES.map((type) => {
            const entry = requireManifestType(type);
            const max = entry.connection.maxInputCount || undefined;
            return [
                type,
                {
                    field: (GENERATION_TARGET_TYPES.has(type) ? "generation" : "node") as "generation" | "node",
                    accepts: entry.connection.acceptedInputKinds.map((kind) => requireReferenceKind(type, kind)),
                    ...(max === undefined ? {} : { max }),
                },
            ];
        }),
    ),
);
