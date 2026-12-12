import { getStoryboardColumnMetadata, getStoryboardVisibleColumnEnum } from "@/lib/canvas/capability-manifest";
import { DEFAULT_STORYBOARD_COLUMNS } from "@/lib/canvas/canvas-storyboard-column-defaults";
import type { StoryboardColumn } from "@/types/canvas";

/**
 * 分镜脚本节点的默认展示列。
 *
 * 新建节点、历史默认迁移、生成结果回写和 Agent 读取的缺省值都以这里为准；
 * 默认值只在这一处维护，其他调用方从这里 import。
 *
 * manifest 提供 script.summaryFields/detailFields、visibleColumns 容量与列值集合（见
 * capability-manifest.ts 的 getStoryboardColumnMetadata / getStoryboardVisibleColumnEnum）；
 * 列值来自 script.patchFields.visibleColumns.items.enum（fields.visibleColumns 暂无 enum）。
 * manifest 暂缺 enum storyboardColumnLabels/DefaultColumnNames/LegacyDefaultColumnSets，
 * 待后端声明；中文标签、默认六列与 legacy 集按 M1 注释口径保留为 UI 协议，避免收敛时改变显示。
 */
// 默认列定义在纯常量文件里（无 manifest 依赖），此处 re-export 保持既有导出面不变。
export { DEFAULT_STORYBOARD_COLUMNS };

/**
 * 旧版本写入节点 metadata 的默认集合：读取时归一到当前默认，避免旧默认锁死新默认。
 *
 * 最后一套是自动生成的“电影感”十五列：它由生成流程补出来，不是用户手选，
 * 因此同样视为历史默认，迁移到当前默认。
 * manifest 暂缺 enum storyboardLegacyDefaultColumnSets，待后端声明；原样保留 UI 协议集合。
 */
const LEGACY_DEFAULT_STORYBOARD_COLUMN_SETS: ReadonlyArray<readonly StoryboardColumn[]> = [
    ["shotNumber", "durationSeconds", "videoMotionPrompt", "dialogue", "assets"],
    ["shotNumber", "durationSeconds", "plotDescription", "dialogue"],
    ["shotNumber", "plotDescription", "videoMotionPrompt", "dialogue"],
    ["shotNumber", "durationSeconds", "videoMotionPrompt", "dialogue", "assets", "shotSize", "narrativeIntent", "viewerPOV", "performanceBlocking", "camera", "motion", "timeBeats", "lightingAndAtmosphere", "continuityOut", "negativePrompt"],
];

/** UI 专有中文列标签（manifest 暂缺 enum storyboardColumnLabels，待后端声明；列值顺序由 manifest 决定）。 */
const STORYBOARD_COLUMN_LABELS: Record<StoryboardColumn, string> = {
    shotNumber: "序号",
    durationSeconds: "时长",
    plotDescription: "画面描述",
    dialogue: "台词/旁白",
    narrativeIntent: "镜头意图",
    viewerPOV: "观众视点",
    performanceBlocking: "表演调度",
    shotSize: "景别",
    emotion: "情绪",
    lightingAndAtmosphere: "光影氛围",
    audioEffects: "音效",
    camera: "镜头设计",
    motion: "运镜",
    timeBeats: "时间节拍",
    imageGenerationPrompt: "图片提示词",
    videoMotionPrompt: "视频提示词",
    assets: "关联资产",
    continuityOut: "连续性出口",
    negativePrompt: "负面要求",
};

function isStoryboardColumn(value: string): value is StoryboardColumn {
    return Object.prototype.hasOwnProperty.call(STORYBOARD_COLUMN_LABELS, value);
}

/**
 * 全屏编辑器的列顺序与中文标签；画布节点卡片按同一套顺序渲染。
 * 列值集合与顺序来自 manifest（patchFields.visibleColumns.items.enum），标签来自 UI 表；
 * manifest 暂缺 enum 时保留 UI 列值，不删该控件，待后端声明后自动转回 manifest 驱动。
 */
const MANIFEST_COLUMN_VALUES = getStoryboardVisibleColumnEnum();
const COLUMN_VALUES: readonly string[] = MANIFEST_COLUMN_VALUES?.length ? MANIFEST_COLUMN_VALUES : Object.keys(STORYBOARD_COLUMN_LABELS);
export const STORYBOARD_COLUMN_OPTIONS: ReadonlyArray<{ label: string; value: StoryboardColumn }> = COLUMN_VALUES.filter(isStoryboardColumn).map((value) => ({ label: STORYBOARD_COLUMN_LABELS[value], value }));

export function storyboardColumnLabel(column: StoryboardColumn) {
    return STORYBOARD_COLUMN_OPTIONS.find((option) => option.value === column)?.label ?? column;
}

/**
 * 解析节点里持久化的可见列：
 * - 缺失或为空时用当前默认；
 * - 与任一历史默认集合完全一致时迁移到当前默认；
 * - 其他情况视为用户手选，原样保留（返回新数组，避免调用方改到节点数据）。
 */
export function resolveStoryboardVisibleColumns(columns?: readonly StoryboardColumn[] | null): StoryboardColumn[] {
    if (!columns?.length) return [...DEFAULT_STORYBOARD_COLUMNS];
    const isLegacyDefault = LEGACY_DEFAULT_STORYBOARD_COLUMN_SETS.some((legacy) => legacy.length === columns.length && legacy.every((column) => columns.includes(column)));
    if (isLegacyDefault) return [...DEFAULT_STORYBOARD_COLUMNS];
    // 列数上限来自 manifest 的 visibleColumns.maxItems：手选超限会被后端拒绝写回，
    // 前端先截断，避免用户勾选后保存整份失败。
    const maxColumns = getStoryboardColumnMetadata().visibleColumnsField?.maxItems;
    return maxColumns && columns.length > maxColumns ? [...columns].slice(0, maxColumns) : [...columns];
}
