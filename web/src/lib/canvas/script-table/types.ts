/**
 * script 行表的目标数据模型（设计定稿 docs/design/script-row-table-consolidation-2026-12-11.md §4）。
 *
 * 行是输入真源，产出节点是结果真源：行只存提示词、槽位与首帧选择；状态、结果与任务从
 * imageOutputNodeId / videoOutputNodeId 指向的节点派生，行上不存 taskId 或 status（§7、§8）。
 * 槽位是字段而不是连线句柄：slots.image[2] = "image-7" 即一条事实，边由字段投影渲染（§3.2）。
 *
 * 本文件零运行时依赖，节点 UI、生成编排与 Agent 适配器共用同一份类型。
 */

export const SCRIPT_MODES = ["image", "video", "shot"] as const;

/** 表级模式：只生图 / 只生视频 / 一镜同时出图与视频（§4.1）。 */
export type ScriptMode = (typeof SCRIPT_MODES)[number];

/**
 * 槽位类别。按 kind 分组而非一条扁平数组，因为"按类独立水位"会传染到四处：
 * 槽位序号（图片1/2 与 音频1 是两套）、字段写入校验、缩略图渲染形态、输入签名计算（§4）。
 */
export const SCRIPT_SLOT_KINDS = ["image", "audio", "video"] as const;
export type ScriptSlotKind = (typeof SCRIPT_SLOT_KINDS)[number];

/**
 * 用户配置的槽位数（第一层水位）。模型能力 references.max{Images,Videos,Audios} 是第二层，
 * 字段写入校验是第三层；三层各自独立，不产生第二份额度口径（§5）。
 */
export type ScriptCaps = Record<ScriptSlotKind, number>;

/** 每个数组长度必须等于对应 caps；resizeCaps 是唯一改变长度的入口。 */
export type ScriptSlots = Record<ScriptSlotKind, (string | null)[]>;

export type ScriptRow = {
    /** row-N：行身份即幂等键，跨编辑与生成保持稳定。 */
    id: string;
    slots: ScriptSlots;
    /** mode = image | shot */
    imagePrompt?: string;
    /** mode = video | shot */
    videoPrompt?: string;
    /** mode = video | shot，台词/旁白，参与视频提示词组装（对等 submap 模板 text-3）。 */
    dialogue?: string;
    /** mode = video | shot，备注，永不参与生成（对等 submap 模板 text-4）。 */
    note?: string;
    /** mode = video | shot */
    durationSeconds?: number;
    /** 真实 image 节点，结果真源。 */
    imageOutputNodeId?: string;
    /** 真实 video 节点，结果真源。 */
    videoOutputNodeId?: string;
    /** 仅 video 模式：哪个 image 槽位当首帧；shot 模式首帧固定为本行图片产出（§4.1）。 */
    startFrameSlot?: number;
};

export type ScriptTable = {
    mode: ScriptMode;
    caps: ScriptCaps;
    rows: ScriptRow[];
    concurrency: number;
    /** 纯 UI 开关：可见列子集；新建时等于 visibleColumns(mode)，之后只由用户勾选改写。 */
    visibleColumns: ScriptColumnId[];
    /**
     * 下一个自动分配的行序号，单调递增、删行不回退。行 id 是幂等键（产出节点按它索引、
     * 旧任务可能迟到回写），复用序号会让两个不同的行共享同一个键，所以序号独立于 rows 存活。
     */
    nextRowSeq: number;
};

/**
 * 列身份。列集是"语义列"，不是旧 19 列枚举：19 列里的 plotDescription / motion / shotSize /
 * camera / emotion / lightingAndAtmosphere / audioEffects / timeBeats 已并入提示词自由文本，
 * narrativeIntent / viewerPOV / performanceBlocking / continuityOut / negativePrompt 直接删除（§4.3）。
 */
export type ScriptColumnId = "index" | "slots" | "imagePrompt" | "videoPrompt" | "dialogue" | "note" | "durationSeconds" | "imageOutput" | "videoOutput" | "status";

/** 列到行字段的路径。行号与状态是派生列，没有存储字段。 */
export type ScriptColumnField = "slots" | "imagePrompt" | "videoPrompt" | "dialogue" | "note" | "durationSeconds" | "imageOutputNodeId" | "videoOutputNodeId";
