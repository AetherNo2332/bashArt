import { SCRIPT_SLOT_KINDS, type ScriptMode, type ScriptRow, type ScriptSlotKind } from "./types";

/**
 * 槽位 → 生成合同 referenceBindings 的类型化直通（§6）。
 *
 * 生成链路已按类型分档（ReferenceImages / ReferenceVideos / ReferenceAudios 三个数组），
 * 因此媒体类型必须来自槽位类别本身，不能把三类素材压成一个不分类型的 nodeId 集合再猜。
 */
export type ScriptSlotBinding = { mediaType: ScriptSlotKind; nodeId: string; order: number };

/**
 * 按 kind 分组、组内保序：order 是该 kind 内的槽位序号，不是数组下标。
 * 空槽位不产出 binding，但也不压缩后续 order —— 第 2 槽为空时第 3 槽仍是 order 2，
 * 这样"槽位序号即角色"在生成请求里保持稳定。
 */
export function scriptRowReferenceBindings(row: ScriptRow): ScriptSlotBinding[] {
    const bindings: ScriptSlotBinding[] = [];
    for (const kind of SCRIPT_SLOT_KINDS) {
        row.slots[kind].forEach((nodeId, order) => {
            if (nodeId) bindings.push({ mediaType: kind, nodeId, order });
        });
    }
    return bindings;
}

export type ScriptFirstFrame = { source: "image-output"; nodeId: string } | { source: "slot"; nodeId: string; slot: number } | { source: "none" };

/**
 * 首帧来源（§4.1）：
 * - shot 模式：首帧自动 = 本行图片产出，不需要用户选槽位；
 * - video 模式：startFrameSlot 指定的图片槽位；
 * - image 模式：没有视频，也就没有首帧。
 * 槽位为空或越界时返回 none，由调用方提示补齐，不在这里兜底成别的图。
 */
export function scriptRowFirstFrame(row: ScriptRow, mode: ScriptMode): ScriptFirstFrame {
    if (mode === "shot") return row.imageOutputNodeId ? { source: "image-output", nodeId: row.imageOutputNodeId } : { source: "none" };
    if (mode !== "video") return { source: "none" };
    const slot = row.startFrameSlot;
    if (slot === undefined || slot < 0 || slot >= row.slots.image.length) return { source: "none" };
    const nodeId = row.slots.image[slot];
    return nodeId ? { source: "slot", nodeId, slot } : { source: "none" };
}
