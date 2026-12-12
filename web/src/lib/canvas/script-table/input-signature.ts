import { SCRIPT_SLOT_KINDS, type ScriptRow, type ScriptSlotKind } from "./types";

/**
 * 输入签名 = 行输入真源的确定性快照（§8）。产出节点是结果真源，所以这里只读行字段，
 * 不读产出节点、状态或任务 id：同一份输入重算必须得到同一串，输入变了必须得到不同串。
 *
 * 版本前缀让"签名口径本身变了"也能被发现，而不是把旧签名误判成新输入。
 */
const SIGNATURE_VERSION = "script-row-input:v1";

function text(value: string | undefined): string {
    // 尾部空白不改变生成输入，先 trim 再入签名，避免纯格式编辑被判成"输入已变"。
    return (value ?? "").trim();
}

function slotTokens(row: ScriptRow, kind: ScriptSlotKind): string[] {
    // 槽位顺序即语义（第 1 张参考图与第 2 张不同），所以不排序、不去重、不压缩空位。
    return row.slots[kind].map((nodeId) => nodeId ?? "");
}

/**
 * kind 分组顺序固定为 SCRIPT_SLOT_KINDS，跨 kind 不拍平：图片槽位与音频槽位的
 * 相同下标是两件事，混进一条序列会造出错误的"顺序相同"。
 */
export function rowInputSignature(row: ScriptRow): string {
    const kinds = SCRIPT_SLOT_KINDS.map((kind) => slotTokens(row, kind));
    return JSON.stringify([SIGNATURE_VERSION, text(row.imagePrompt), text(row.videoPrompt), text(row.dialogue), text(row.note), row.durationSeconds ?? null, row.startFrameSlot ?? null, ...kinds]);
}

/**
 * 输入是否已变。没有历史签名（从未生成）时返回 false：没有产出就无所谓过期，
 * 与"产出存在但签名不符"必须区分开，否则新行会被立刻标成待重生成。
 */
export function rowInputChanged(row: ScriptRow, lastSignature: string | null | undefined): boolean {
    return Boolean(lastSignature) && lastSignature !== rowInputSignature(row);
}
