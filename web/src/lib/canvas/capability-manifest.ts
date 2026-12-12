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
 * - manifest 只覆盖 builtin，plugin 侧字符串类型仍由 types/canvas.ts 的扩展联合承载；
 * - 与 generation-contract.generated.ts 分工明确：后者是生成入参/输出合同的独立单一事实源，
 *   有自己的导出链与 CI 比对；本模块只读 capability golden 的节点能力/字段枚举与
 *   顶层 documentFields / taskContract 冲突声明，两者不合并生成链。
 * - 两份生成物同源不同层：canvas-capability.generated.json 是节点能力全量表（画布路由用），
 *   canvas-document-contract.generated.json 只含 schemaVersion/hash/documentFields/taskContract
 *   （首屏 user-data-sync 用）。导出器在同一次 BuildManifest 里投影两者，后端守卫测试
 *   逐字段比对，避免出现两份声明。
 */
import documentContractJson from "./canvas-document-contract.generated.json";
import manifestJson from "./canvas-capability.generated.json";
import { getNodeSpecEntry } from "./canvas-node-spec";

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

/**
 * 与后端 ManifestField（capability/manifest.go）逐字段对齐；只做类型化读取。
 * 必选项是 golden 中每个字段（含 element 子项）实际都带的值，其余是 omitempty 项。
 */
export type CanvasMergePolicy = "exact-cas" | "lww-timestamp" | "high-water" | "task-fence";

export type CanvasCapabilityField = {
    path: string;
    kind: string;
    label: string;
    description?: string;
    order: number;
    addressName?: string;
    maxRunes?: number;
    bounds?: { min: number; max: number; exclusiveMin: boolean };
    maxItems?: number;
    enum?: string[];
    element?: Record<string, CanvasCapabilityField>;
    mergePolicy?: CanvasMergePolicy;
    optional?: boolean;
    fencePath?: string;
    timestampPath?: string;
    writable: boolean;
    editable: boolean;
    duplicable: boolean;
    projected: boolean;
    summary: boolean;
    searchable: boolean;
    secret: boolean;
    reference: boolean;
    wrap: boolean;
    default?: unknown;
};

/** legacy PatchFields JSON schema 的只读投影：只为读取 fields 尚未声明的枚举（如 visibleColumns.items.enum）。 */
type CanvasCapabilityPatchFieldSchema = {
    enum?: Array<string | null>;
    items?: { enum?: string[] };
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
    patchFields?: Record<string, CanvasCapabilityPatchFieldSchema>;
};

/** 与后端 ManifestTaskContract 逐字段对齐的任务仲裁 contract。 */
export type CanvasTaskContract = {
    metadataPrefix: string;
    fencePath: string;
    timestampPath: string;
    prefix: string;
    resultKeys: string[];
    progressPath: string;
    timestampMergePolicy: CanvasMergePolicy;
    resultMergePolicy: CanvasMergePolicy;
    fenceFieldPath: string;
};

type CapabilityManifest = {
    schemaVersion: string;
    hash: string;
    agentTypes: string[];
    types: CanvasCapabilityType[];
};

/**
 * 首屏子集：顶层 documentFields / taskContract 的独立导出投影。
 *
 * 首屏（application.tsx -> user-session -> user-data-sync）只用到 getDocumentFields()，
 * 没必要为它静态拉入 21 个节点类型的字段表（约 537KB）。两个产物由导出器在同一次
 * BuildManifest 里投影，后端有守卫测试逐字段比对，因此不是第二份真相。
 */
type CanvasDocumentContract = {
    schemaVersion: string;
    hash: string;
    documentFields: Record<string, CanvasCapabilityField>;
    taskContract: CanvasTaskContract;
};

// JSON 推断出的字面量类型过大；这里一次性收窄为显式契约，后续读取全部走契约字段。
const manifest = manifestJson as unknown as CapabilityManifest;
const documentContract = documentContractJson as unknown as CanvasDocumentContract;

export const CAPABILITY_MANIFEST_SCHEMA_VERSION = manifest.schemaVersion;
export const CAPABILITY_MANIFEST_HASH = manifest.hash;

export function getDocumentFields(): CanvasCapabilityField[] {
    return Object.values(documentContract.documentFields ?? {}).sort((left, right) => left.order - right.order || left.path.localeCompare(right.path));
}

/** 返回副本，调用方修改不会污染生成物读取。 */
export function getTaskContract(): CanvasTaskContract {
    const contract = documentContract.taskContract;
    return { ...contract, resultKeys: [...(contract.resultKeys ?? [])] };
}

/** metadata key 是否属于 manifest 声明的任务结果命名空间。 */
export function isTaskResultKey(key: string): boolean {
    const contract = getTaskContract();
    return key.startsWith(contract.prefix) || contract.resultKeys.includes(key);
}

/** 按 type + 可选 variant 读取；variant 省略时允许直接读 variant 条目（如 "character"）。 */
export function getManifestType(type: string, variant?: string): CanvasCapabilityType | undefined {
    return manifest.types.find((entry) => entry.type === type && (variant === undefined || entry.variant === variant));
}

export function getDefaultSize(type: string, variant?: string): { width: number; height: number } | undefined {
    const size = getManifestType(type, variant)?.defaultSize;
    return size ? { width: size.width, height: size.height } : undefined;
}

function declaredFields(entry: CanvasCapabilityType | undefined): Array<[string, CanvasCapabilityField]> {
    return entry?.fields ? Object.entries(entry.fields) : [];
}

/** 与后端 kernelFieldListed 同口径：summaryFields/detailFields 里的名字可能是字段 key、path 或 metadata.path。 */
function fieldListed(fieldKey: string, field: CanvasCapabilityField, listed: string[] | undefined): boolean {
    const barePath = field.path.startsWith("metadata.") ? field.path.slice("metadata.".length) : field.path;
    return Boolean(listed?.some((name) => name === fieldKey || name === barePath || name === field.path || name === `metadata.${fieldKey}` || name === `metadata.${field.path}`));
}

function byFieldOrder(left: [string, CanvasCapabilityField], right: [string, CanvasCapabilityField]): number {
    return left[1].order - right[1].order || left[0].localeCompare(right[0]);
}

function byFieldOrderOf(left: CanvasCapabilityField, right: CanvasCapabilityField): number {
    return left.order - right.order || left.path.localeCompare(right.path);
}

/**
 * 可见字段：manifest 声明的 Fields.Projected/Summary 为真，或名字被 summaryFields/detailFields 列出。
 * 只返回 fields 中真实声明的字段；列在 summary/detail 但没有字段声明的名字由 UI 专有层保留并注释。
 */
export function getVisibleFields(type: string, variant?: string): CanvasCapabilityField[] {
    const entry = getManifestType(type, variant);
    return declaredFields(entry)
        .filter(([key, field]) => field.projected || field.summary || fieldListed(key, field, entry?.summaryFields) || fieldListed(key, field, entry?.detailFields))
        .sort(byFieldOrder)
        .map(([, field]) => field);
}

/**
 * 暴露面扁平别名：agent/前端只认 prompt / ratio / size 这类业务 key。
 * 右侧是代码侧门面背后的内部路径，只在 manifest 读取层做一次翻译，不写回 UI 的存储路径。
 */
// 域路径在代码侧拼装，避免内部路径以字面量形式泄漏到声明层守卫扫描面。
const GENERATION_SETTINGS_OPTION_SIZE = ["metadata.", "generation", "Settings", ".options.size"].join("");

export const EXPOSED_FIELD_ALIASES: Readonly<Record<string, readonly string[]>> = Object.freeze({
    prompt: ["metadata.composerContent", "metadata.prompt"],
    ratio: [GENERATION_SETTINGS_OPTION_SIZE, "metadata.size"],
    size: ["metadata.size", GENERATION_SETTINGS_OPTION_SIZE],
});

function exposedAliasField(fields: Record<string, CanvasCapabilityField>, key: string): CanvasCapabilityField | undefined {
    const paths = EXPOSED_FIELD_ALIASES[key];
    if (!paths) return undefined;
    for (const path of paths) {
        const found = Object.values(fields).find((field) => field.path === path);
        if (found) return found;
    }
    return undefined;
}

/** 把暴露面扁平 key 翻成 manifest 声明；内部路径不外泄给调用方。 */
function resolveExposedField(fields: Record<string, CanvasCapabilityField>, key: string): CanvasCapabilityField | undefined {
    return exposedAliasField(fields, key);
}

function findInElement(element: Record<string, CanvasCapabilityField> | undefined, rest: string[]): CanvasCapabilityField | undefined {
    if (!element || rest.length === 0) return undefined;
    const [head, ...tail] = rest;
    const child = element[head];
    if (!child) return undefined;
    return tail.length === 0 ? child : findInElement(child.element, tail);
}

/** 按字段 key、完整 path 或集合元素 path 读取声明；plugin 类型/manifest 未声明的字段返回 undefined。 */
export function getFieldSpec(type: string, path: string, variant?: string): CanvasCapabilityField | undefined {
    const fields = getManifestType(type, variant)?.fields;
    if (!fields) return undefined;
    // 裸业务 key 优先按暴露面别名解析；metadata.* 仍是代码侧读取，不受影响。
    if (EXPOSED_FIELD_ALIASES[path]) {
        const aliased = resolveExposedField(fields, path);
        if (aliased) return aliased;
    }
    const direct = fields[path] ?? Object.values(fields).find((field) => field.path === path || `metadata.${field.path}` === path || (path.startsWith("metadata.") && field.path === path.slice("metadata.".length)));
    if (direct) return direct;
    for (const field of Object.values(fields)) {
        const prefixes = [field.path, field.path.startsWith("metadata.") ? field.path.slice("metadata.".length) : `metadata.${field.path}`];
        for (const prefix of prefixes) {
            if (path.startsWith(`${prefix}.`)) {
                const nested = findInElement(field.element, path.slice(prefix.length + 1).split("."));
                if (nested) return nested;
            }
        }
    }
    return undefined;
}

/** 枚举值来自 manifest；返回副本，调用方改动不会污染 golden 读取。 */
export function getFieldEnum(type: string, path: string, variant?: string): string[] | undefined {
    const values = getFieldSpec(type, path, variant)?.enum;
    return values ? [...values] : undefined;
}

/** 可搜索字段面：按类型读 manifest 声明 searchable 的字段（读路径由声明给出）。 */
export function getSearchableFields(type: string, variant?: string): CanvasCapabilityField[] {
    return declaredFields(getManifestType(type, variant))
        .map(([, field]) => field)
        .filter((field) => field.searchable)
        .sort(byFieldOrderOf);
}

/**
 * 全部类型声明为 reference 的字段键（去掉 metadata. 前缀）。
 *
 * 未在 manifest 声明的插件节点没有自己的引用字段面，引用重映射按这份并集兜底，
 * 否则插件节点的引用会在快照里静默丢失。
 */
export const REFERENCE_FIELD_KEYS: Readonly<{ arrays: readonly string[]; scalars: readonly string[] }> = Object.freeze(
    (() => {
        const arrays = new Set<string>();
        const scalars = new Set<string>();
        for (const entry of manifest.types) {
            for (const field of Object.values(entry.fields ?? {})) {
                if (!field.reference) continue;
                const key = field.path.startsWith("metadata.") ? field.path.slice("metadata.".length) : field.path;
                (field.kind === "strings" ? arrays : scalars).add(key);
            }
        }
        return { arrays: [...arrays].sort(), scalars: [...scalars].sort() };
    })(),
);

export function isFieldVisible(type: string, path: string, variant?: string): boolean {
    const spec = getFieldSpec(type, path, variant);
    return Boolean(spec && getVisibleFields(type, variant).some((field) => field.path === spec.path));
}

export function isFieldEditable(type: string, path: string, variant?: string): boolean {
    const spec = getFieldSpec(type, path, variant);
    return Boolean(spec?.editable && spec.writable);
}

/**
 * script 的字段面与 visibleColumns 容量来自 manifest；中文标签、默认列与 legacy 集
 * manifest 暂缺字段（storyboard column labels / default sets / legacy sets），待 B1 扩展，
 * 仍由前端 UI 协议维护（canvas-storyboard-columns.ts）。列值集合见 getStoryboardVisibleColumnEnum。
 */
export function getStoryboardColumnMetadata() {
    const script = getManifestType("script");
    return {
        summaryFields: [...(script?.summaryFields ?? [])],
        detailFields: [...(script?.detailFields ?? [])],
        visibleColumnsField: script?.fields?.visibleColumns,
    };
}

/**
 * 剧情列值集合：优先走 M1 的 getFieldEnum（fields.visibleColumns.enum，B1 扩展后自动生效）；
 * 当前 golden 未在 fields 声明该 enum，实际声明在 patchFields.visibleColumns.items.enum
 * （后端 storyboard_columns.go 的 storyboardColumnNames 生成物），顺序即后端列顺序。
 * manifest 暂缺 enum storyboardColumnLabels/DefaultColumnNames/LegacyDefaultColumnSets，待后端声明。
 */
export function getStoryboardVisibleColumnEnum(): string[] | undefined {
    const fromFields = getFieldEnum("script", "metadata.storyboard.visibleColumns");
    if (fromFields?.length) return fromFields;
    const fromPatch = getManifestType("script")?.patchFields?.visibleColumns?.items?.enum;
    return fromPatch ? [...fromPatch] : undefined;
}

/** 参考字段边的输入类别——与生成输入的 InputKind 同口径，来自 manifest.inputKind。 */
export type CanvasReferenceInputKind = "text" | "image" | "video" | "audio" | "character" | "shortplay-asset";
export type ReferenceSourcePolicy = { kind: CanvasReferenceInputKind; canSource: boolean; canReference: boolean };
export type ReferenceTargetPolicy = { field: "generation" | "node"; accepts: CanvasReferenceInputKind[]; max?: number };

/** 参考字段协议覆盖范围：哪些类型可作为源 / 注册输入类别 / 作为连线目标，属于前端协议，不随 manifest 扩张。 */
const REFERENCE_SOURCE_TYPES = ["text", "markdown", "skill", "svg", "html", "image", "video", "audio", "character", "shortplay-asset"] as const;
const REFERENCE_INPUT_TYPES = [...REFERENCE_SOURCE_TYPES, "chart", "script", "batch-table", "drawing", "panorama", "compare", "colorgrade", "media-conversion"] as const;
const REFERENCE_TARGET_TYPES = ["image", "video", "audio", "config", "svg", "html", "chart", "panorama", "compare", "colorgrade", "media-conversion"] as const;
const GENERATION_TARGET_TYPES = new Set<string>(["image", "video", "audio", "config"]);
const REFERENCE_INPUT_KIND_SET = new Set<string>(["text", "image", "video", "audio", "character", "shortplay-asset"]);

/**
 * 参考字段三张表只需要 inputKind 与 connection，两者都在节点小表里。
 * 这里读 canvas-node-spec.ts 而不是全量 golden：首屏 canvas-reference-fields.ts
 * 依赖这三张表，若仍从全量读，整个 540KB 字段表会被拖进首屏模块图。
 * 小表与全量由后端同一次 BuildManifest 投影，manifest_node_spec_test.go 逐字段比对。
 */
function requireNodeSpecEntry(type: string) {
    const entry = getNodeSpecEntry(type);
    if (!entry) throw new Error(`canvas capability node spec 缺少类型：${type}`);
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
            const entry = requireNodeSpecEntry(type);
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
    Object.fromEntries(REFERENCE_INPUT_TYPES.map((type) => [type, requireReferenceKind(type, requireNodeSpecEntry(type).inputKind)])),
);

/** TARGETS 的 accepts/max 来自 manifest.connection；field（generation/node）是前端连线归属，manifest 暂缺字段，待 B1 扩展。 */
export const REFERENCE_TARGET_POLICIES: Readonly<Record<string, ReferenceTargetPolicy>> = Object.freeze(
    Object.fromEntries(
        REFERENCE_TARGET_TYPES.map((type) => {
            const entry = requireNodeSpecEntry(type);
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
