import { visibleColumns } from "./columns";
import { SCRIPT_SLOT_KINDS, type ScriptCaps, type ScriptMode, type ScriptRow, type ScriptSlotKind, type ScriptSlots, type ScriptTable } from "./types";

/**
 * 行表写路径：全部纯函数，输入输出都是值，不修改入参（不可变更新）。
 * 校验一律返回结果对象而不是抛错：槽位写入会被连线拖拽、Agent 工具和导入共同调用，
 * 越界应当是"拒绝这一次写入"，不是中断整次交互。
 */

export type ScriptRowPatch = {
    imagePrompt?: string;
    videoPrompt?: string;
    dialogue?: string;
    note?: string;
    /** null 表示清除。 */
    durationSeconds?: number | null;
    imageOutputNodeId?: string | null;
    videoOutputNodeId?: string | null;
    startFrameSlot?: number | null;
};

export type SetSlotResult = { ok: true; row: ScriptRow } | { ok: false; reason: "unknown-kind" | "out-of-range"; kind: string; index: number; limit: number };

function slotCount(value: unknown): number {
    const count = typeof value === "number" && Number.isFinite(value) ? Math.floor(value) : 0;
    return count > 0 ? count : 0;
}

/** caps 只接受非负整数：NaN / 负数会让数组长度失去意义，统一收敛到 0。 */
export function normalizeScriptCaps(caps: Partial<ScriptCaps> | undefined): ScriptCaps {
    return { image: slotCount(caps?.image), audio: slotCount(caps?.audio), video: slotCount(caps?.video) };
}

export function emptySlots(caps: ScriptCaps): ScriptSlots {
    return {
        image: Array.from({ length: caps.image }, () => null),
        audio: Array.from({ length: caps.audio }, () => null),
        video: Array.from({ length: caps.video }, () => null),
    };
}

export function createScriptRow(id: string, caps: ScriptCaps): ScriptRow {
    return { id, slots: emptySlots(caps) };
}

export function createScriptTable(mode: ScriptMode, caps: Partial<ScriptCaps> = {}): ScriptTable {
    const normalized = normalizeScriptCaps(caps);
    return { mode, caps: normalized, rows: [], concurrency: 1, visibleColumns: visibleColumns(mode), nextRowSeq: 1 };
}

/**
 * 下一个将分配的行 id，直接读 nextRowSeq：可重复调用而不推进计数器，也不再扫描现有行，
 * 因此删掉末行后不会复用已用过的序号。
 */
export function nextScriptRowId(table: ScriptTable): string {
    return "row-" + table.nextRowSeq;
}

/**
 * 切表级模式。模式未变化时返回同一张表，保持引用稳定以免无意义重渲染。
 *
 * 变化时可见列重置为该模式的默认列集，而不是与旧勾选取交集：切 mode 等于换一种表，
 * 用户的勾选属于旧表的列集，取交集只会剩下行号/参考素材/状态这类各模式共有的列，
 * 得到一个半残的表；重置是唯一可预测的结果。行数据、caps、并发与行序号全部保留——
 * 切 mode 不销毁行，行内当前模式不适用的字段原样留着，切回来还在。
 */
export function setMode(table: ScriptTable, mode: ScriptMode): ScriptTable {
    if (table.mode === mode) return table;
    return { ...table, mode, visibleColumns: visibleColumns(mode) };
}

function applyRowPatch(row: ScriptRow, patch: ScriptRowPatch): { row: ScriptRow; ignored: (keyof ScriptRowPatch)[] } {
    const ignored: (keyof ScriptRowPatch)[] = [];
    const next: ScriptRow = { ...row };
    let changed = false;
    const assign = (key: keyof ScriptRowPatch, value: string | number | undefined) => {
        if ((next as Record<string, unknown>)[key] === value) return;
        (next as Record<string, unknown>)[key] = value;
        changed = true;
    };
    for (const key of Object.keys(patch) as (keyof ScriptRowPatch)[]) {
        const value = patch[key];
        // undefined = 不改这个字段；清除用 null（可选数字/节点字段）或空字符串（文本字段）。
        if (value === undefined) continue;
        if (key === "durationSeconds") {
            if (value === null) assign(key, undefined);
            else if (typeof value === "number" && Number.isFinite(value) && value > 0) assign(key, value);
            else ignored.push(key);
            continue;
        }
        if (key === "startFrameSlot") {
            if (value === null) assign(key, undefined);
            else if (typeof value === "number" && Number.isInteger(value) && value >= 0) assign(key, value);
            else ignored.push(key);
            continue;
        }
        if (key === "imageOutputNodeId" || key === "videoOutputNodeId") {
            if (value === null || value === "") assign(key, undefined);
            else if (typeof value === "string") assign(key, value);
            else ignored.push(key);
            continue;
        }
        if (typeof value === "string") assign(key, value);
        else ignored.push(key);
    }
    return { row: changed ? next : row, ignored };
}

/**
 * 追加一行；at 为插入位置（缺省追加到末尾），越界按最近端点处理。
 * 未显式传 id 时从 nextRowSeq 分配并推进计数器；显式传 id（导入/恢复场景）由调用方
 * 负责唯一性，不消耗计数器。
 */
export function addRow(table: ScriptTable, options: { id?: string; at?: number; patch?: ScriptRowPatch } = {}): { table: ScriptTable; row: ScriptRow } {
    const explicitId = options.id;
    const created = createScriptRow(explicitId ?? nextScriptRowId(table), table.caps);
    const { row } = options.patch ? applyRowPatch(created, options.patch) : { row: created };
    const index = options.at === undefined ? table.rows.length : Math.max(0, Math.min(table.rows.length, Math.floor(options.at)));
    const rows = [...table.rows.slice(0, index), row, ...table.rows.slice(index)];
    const nextRowSeq = explicitId === undefined ? table.nextRowSeq + 1 : table.nextRowSeq;
    return { table: { ...table, rows, nextRowSeq }, row };
}

/** 按行 id 删除；找不到时原样返回（removed 为 null），不抛错。 */
export function removeRow(table: ScriptTable, rowId: string): { table: ScriptTable; removed: ScriptRow | null } {
    const index = table.rows.findIndex((row) => row.id === rowId);
    if (index < 0) return { table, removed: null };
    const rows = [...table.rows.slice(0, index), ...table.rows.slice(index + 1)];
    return { table: { ...table, rows }, removed: table.rows[index] };
}

/** 移动行到目标位置；越界夹紧到合法区间，未变化时返回同一张表（保持引用稳定）。 */
export function moveRow(table: ScriptTable, rowId: string, toIndex: number): ScriptTable {
    const from = table.rows.findIndex((row) => row.id === rowId);
    if (from < 0) return table;
    const to = Math.max(0, Math.min(table.rows.length - 1, Math.floor(toIndex)));
    if (to === from) return table;
    const rows = [...table.rows];
    const [moved] = rows.splice(from, 1);
    rows.splice(to, 0, moved);
    return { ...table, rows };
}

/**
 * 改行字段（槽位走 setSlot）。非法值不写入，回传 ignored 供 UI 提示；
 * 行不存在时返回原表与 row=null。
 */
export function patchRow(table: ScriptTable, rowId: string, patch: ScriptRowPatch): { table: ScriptTable; row: ScriptRow | null; ignored: (keyof ScriptRowPatch)[] } {
    const index = table.rows.findIndex((row) => row.id === rowId);
    if (index < 0) return { table, row: null, ignored: [] };
    const current = table.rows[index];
    const { row, ignored } = applyRowPatch(current, patch);
    if (row === current) return { table, row: current, ignored };
    const rows = [...table.rows];
    rows[index] = row;
    return { table: { ...table, rows }, row, ignored };
}

/**
 * 写一个槽位。上限校验直接读槽位数组长度：resizeCaps 是唯一改长度的入口，
 * 所以"数组长度"就是该 kind 的 caps 水位，不需要再传一份 caps（§5 三层水位的第三层）。
 * 返回新行，入参行不变；值未变化时返回同一行，避免无意义重渲染。
 */
export function setSlot(row: ScriptRow, kind: ScriptSlotKind, index: number, nodeId: string | null): SetSlotResult {
    if (!SCRIPT_SLOT_KINDS.includes(kind)) return { ok: false, reason: "unknown-kind", kind, index, limit: 0 };
    const slots = row.slots[kind];
    const limit = slots.length;
    if (!Number.isInteger(index) || index < 0 || index >= limit) return { ok: false, reason: "out-of-range", kind, index, limit };
    const value = nodeId && nodeId.trim() ? nodeId : null;
    if (slots[index] === value) return { ok: true, row };
    const next: ScriptSlots = { image: row.slots.image, audio: row.slots.audio, video: row.slots.video };
    next[kind] = [...slots];
    next[kind][index] = value;
    return { ok: true, row: { ...row, slots: next } };
}

function resizeKind(slots: (string | null)[], size: number): (string | null)[] {
    if (slots.length === size) return slots;
    if (slots.length > size) return slots.slice(0, size);
    return [...slots, ...Array.from({ length: size - slots.length }, () => null)];
}

/**
 * 改槽位数：多余槽位截断（被截掉的素材引用随之丢失，这是用户缩小水位时的明示结果），
 * 缺位补 null。startFrameSlot 指向被截掉的图片槽位时清空，而不是悄悄改指另一张图。
 */
export function resizeCaps(table: ScriptTable, caps: Partial<ScriptCaps>): ScriptTable {
    const normalized = normalizeScriptCaps({ ...table.caps, ...caps });
    let rowsChanged = false;
    const rows = table.rows.map((row) => {
        const slots: ScriptSlots = {
            image: resizeKind(row.slots.image, normalized.image),
            audio: resizeKind(row.slots.audio, normalized.audio),
            video: resizeKind(row.slots.video, normalized.video),
        };
        const startFrameSlot = row.startFrameSlot !== undefined && row.startFrameSlot >= normalized.image ? undefined : row.startFrameSlot;
        const slotsChanged = slots.image !== row.slots.image || slots.audio !== row.slots.audio || slots.video !== row.slots.video;
        if (!slotsChanged && startFrameSlot === row.startFrameSlot) return row;
        rowsChanged = true;
        const next: ScriptRow = { ...row, slots };
        if (startFrameSlot === undefined) delete next.startFrameSlot;
        else next.startFrameSlot = startFrameSlot;
        return next;
    });
    const capsUnchanged = normalized.image === table.caps.image && normalized.audio === table.caps.audio && normalized.video === table.caps.video;
    if (!rowsChanged && capsUnchanged) return table;
    return { ...table, caps: normalized, rows };
}
