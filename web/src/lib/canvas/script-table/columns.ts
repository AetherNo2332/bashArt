import { SCRIPT_MODES, type ScriptColumnField, type ScriptColumnId, type ScriptMode } from "./types";

/** 列顺序即表格列顺序，也是 visibleColumns(mode) 的输出顺序（§4.2）。 */
export const SCRIPT_COLUMN_IDS = ["index", "slots", "imagePrompt", "videoPrompt", "dialogue", "note", "durationSeconds", "imageOutput", "videoOutput", "status"] as const;

type ColumnDefinition = {
    label: string;
    /** 列 → 行字段路径；派生列（行号、状态）没有存储字段。 */
    field?: ScriptColumnField;
    /** 该列在哪些表级模式出现。台词与备注只属于 video / shot，备注永不参与生成（§4.2）。 */
    modes: readonly ScriptMode[];
};

const COLUMN_DEFINITIONS: Record<ScriptColumnId, ColumnDefinition> = {
    index: { label: "行号", modes: SCRIPT_MODES },
    slots: { label: "参考素材", field: "slots", modes: SCRIPT_MODES },
    imagePrompt: { label: "图片提示词", field: "imagePrompt", modes: ["image", "shot"] },
    videoPrompt: { label: "视频提示词", field: "videoPrompt", modes: ["video", "shot"] },
    dialogue: { label: "台词/旁白", field: "dialogue", modes: ["video", "shot"] },
    note: { label: "备注", field: "note", modes: ["video", "shot"] },
    durationSeconds: { label: "时长", field: "durationSeconds", modes: ["video", "shot"] },
    imageOutput: { label: "图片产出", field: "imageOutputNodeId", modes: ["image", "shot"] },
    videoOutput: { label: "视频产出", field: "videoOutputNodeId", modes: ["video", "shot"] },
    // 状态不是行字段：它由产出节点派生（§7），所以没有 field。
    status: { label: "状态", modes: SCRIPT_MODES },
};

/** 该模式下的可见列，按 SCRIPT_COLUMN_IDS 顺序返回新数组。 */
export function visibleColumns(mode: ScriptMode): ScriptColumnId[] {
    return SCRIPT_COLUMN_IDS.filter((id) => COLUMN_DEFINITIONS[id].modes.includes(mode));
}

export function scriptColumnLabel(id: ScriptColumnId): string {
    return COLUMN_DEFINITIONS[id].label;
}

/** 列 → 行字段路径；派生列返回 undefined。 */
export function scriptColumnField(id: ScriptColumnId): ScriptColumnField | undefined {
    return COLUMN_DEFINITIONS[id].field;
}

/** 该列是否在这个模式可见；UI 勾选与表级 visibleColumns 归一都用它。 */
export function isColumnVisible(id: ScriptColumnId, mode: ScriptMode): boolean {
    return COLUMN_DEFINITIONS[id].modes.includes(mode);
}
