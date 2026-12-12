import { expect, test } from "bun:test";
import {
    addRow,
    createScriptRow,
    createScriptTable,
    emptySlots,
    isColumnVisible,
    moveRow,
    nextScriptRowId,
    normalizeScriptCaps,
    patchRow,
    removeRow,
    resizeCaps,
    rowInputChanged,
    rowInputSignature,
    scriptColumnField,
    scriptColumnLabel,
    scriptRowFirstFrame,
    scriptRowReferenceBindings,
    setMode,
    setSlot,
    visibleColumns,
    type ScriptRow,
    type ScriptTable,
} from "@/lib/canvas/script-table";

const caps = { image: 3, audio: 1, video: 2 };

function row(overrides: Partial<ScriptRow> = {}): ScriptRow {
    return { ...createScriptRow("row-1", caps), ...overrides };
}

test("三种模式的列集差异：台词与备注只在 video/shot 出现", () => {
    expect(visibleColumns("image")).toEqual(["index", "slots", "imagePrompt", "imageOutput", "status"]);
    expect(visibleColumns("video")).toEqual(["index", "slots", "videoPrompt", "dialogue", "note", "durationSeconds", "videoOutput", "status"]);
    expect(visibleColumns("shot")).toEqual(["index", "slots", "imagePrompt", "videoPrompt", "dialogue", "note", "durationSeconds", "imageOutput", "videoOutput", "status"]);

    // image 模式没有视频列；video 模式没有图片提示词与图片产出列。
    expect(isColumnVisible("videoPrompt", "image")).toBe(false);
    expect(isColumnVisible("imagePrompt", "video")).toBe(false);
    expect(isColumnVisible("dialogue", "image")).toBe(false);
    expect(isColumnVisible("note", "video")).toBe(true);
    expect(isColumnVisible("durationSeconds", "shot")).toBe(true);
});

test("列定义给出中文标签与行字段路径，派生列没有字段", () => {
    expect(scriptColumnLabel("imagePrompt")).toBe("图片提示词");
    expect(scriptColumnLabel("dialogue")).toBe("台词/旁白");
    expect(scriptColumnField("videoOutput")).toBe("videoOutputNodeId");
    expect(scriptColumnField("slots")).toBe("slots");
    expect(scriptColumnField("index")).toBeUndefined();
    expect(scriptColumnField("status")).toBeUndefined();
});

test("createScriptTable 建空表并按模式初始化可见列与行序号", () => {
    const table = createScriptTable("shot", caps);
    expect(table.rows).toEqual([]);
    expect(table.concurrency).toBe(1);
    expect(table.caps).toEqual(caps);
    expect(table.visibleColumns).toEqual(visibleColumns("shot"));
    expect(table.nextRowSeq).toBe(1);
});

test("normalizeScriptCaps 把非法槽位数收敛到 0", () => {
    expect(normalizeScriptCaps({ image: 3.7, audio: -2, video: Number.NaN })).toEqual({ image: 3, audio: 0, video: 0 });
    expect(normalizeScriptCaps(undefined)).toEqual({ image: 0, audio: 0, video: 0 });
});

test("槽位数组长度严格等于 caps", () => {
    const slots = emptySlots(caps);
    expect(slots.image).toEqual([null, null, null]);
    expect(slots.audio).toEqual([null]);
    expect(slots.video).toEqual([null, null]);
});

test("setSlot 写槽位返回新行且不改入参", () => {
    const original = row();
    const result = setSlot(original, "image", 1, "image-7");
    expect(result.ok).toBe(true);
    if (!result.ok) return;
    expect(result.row).not.toBe(original);
    expect(result.row.slots.image).toEqual([null, "image-7", null]);
    // 未改动的 kind 保持引用共享，只重建被写的那个数组。
    expect(result.row.slots.audio).toBe(original.slots.audio);
    expect(original.slots.image).toEqual([null, null, null]);
});

test("setSlot 越界与未知 kind 返回失败结果而不是抛错", () => {
    const original = row();
    const outOfRange = setSlot(original, "image", 3, "image-9");
    expect(outOfRange.ok).toBe(false);
    if (outOfRange.ok) return;
    expect(outOfRange.reason).toBe("out-of-range");
    expect(outOfRange.limit).toBe(3);

    expect(setSlot(original, "image", -1, "image-9").ok).toBe(false);
    expect(setSlot(original, "image", 0.5, "image-9").ok).toBe(false);
    expect(setSlot(original, "audio", 1, "audio-1").ok).toBe(false);
    expect(setSlot(original, "text" as never, 0, "t1").ok).toBe(false);
});

test("setSlot 用 caps 上限而非数组长度之外的口径校验", () => {
    // 同一行在 caps 缩小后，原第 3 槽写入必须被拒绝。
    const shrunk = resizeCaps({ ...createScriptTable("image", caps), rows: [row()] }, { image: 2 });
    const result = setSlot(shrunk.rows[0], "image", 2, "image-9");
    expect(result.ok).toBe(false);
});

test("setSlot 写入空串等价于清空，且重复写入同一值返回同一行", () => {
    const filled = setSlot(row(), "image", 0, "image-1");
    if (!filled.ok) throw new Error("unreachable");
    expect(setSlot(filled.row, "image", 0, "image-1").ok && (setSlot(filled.row, "image", 0, "image-1") as { row: ScriptRow }).row).toBe(filled.row);
    const cleared = setSlot(filled.row, "image", 0, null);
    expect(cleared.ok && cleared.row.slots.image).toEqual([null, null, null]);
});

test("resizeCaps 截断多余槽位并补 null，同时保留已有引用", () => {
    const filled = { ...row(), slots: { image: ["a", "b", "c"], audio: ["x"], video: [null, "v"] } };
    const table = resizeCaps({ ...createScriptTable("shot", caps), rows: [filled] }, { image: 2, audio: 2, video: 1 });
    expect(table.caps).toEqual({ image: 2, audio: 2, video: 1 });
    expect(table.rows[0].slots.image).toEqual(["a", "b"]);
    expect(table.rows[0].slots.audio).toEqual(["x", null]);
    expect(table.rows[0].slots.video).toEqual([null]);
});

test("resizeCaps 截断掉 startFrameSlot 指向的槽位时清空首帧选择", () => {
    const table = { ...createScriptTable("video", caps), rows: [{ ...row(), slots: { image: ["a", "b", "c"], audio: [null], video: [null, null] }, startFrameSlot: 2 }] };
    const resized = resizeCaps(table, { image: 2 });
    expect(resized.rows[0].startFrameSlot).toBeUndefined();
    // 仍落在范围内的首帧选择保留。
    const kept = resizeCaps(table, { image: 3, audio: 1, video: 2 });
    expect(kept.rows[0].startFrameSlot).toBe(2);
});

test("resizeCaps 无变化时返回同一张表", () => {
    const table = { ...createScriptTable("image", caps), rows: [row()] };
    expect(resizeCaps(table, caps)).toBe(table);
});

test("addRow / removeRow / moveRow 保持行身份稳定", () => {
    const created = addRow(createScriptTable("image", caps));
    expect(created.row.id).toBe("row-1");
    const second = addRow(created.table);
    expect(second.row.id).toBe("row-2");
    const third = addRow(second.table, { at: 0 });
    expect(third.table.rows.map((item) => item.id)).toEqual(["row-3", "row-1", "row-2"]);

    const moved = moveRow(third.table, "row-2", 0);
    expect(moved.rows.map((item) => item.id)).toEqual(["row-2", "row-3", "row-1"]);
    expect(moveRow(third.table, "missing", 0)).toBe(third.table);

    const removed = removeRow(moved, "row-3");
    expect(removed.removed?.id).toBe("row-3");
    expect(removed.table.rows.map((item) => item.id)).toEqual(["row-2", "row-1"]);
    // 行序号单调递增、删行不回退：删掉末行 row-3 后再加行得到 row-4，不复用已用过的 id。
    expect(removed.table.nextRowSeq).toBe(4);
    const appended = addRow(removed.table);
    expect(appended.row.id).toBe("row-4");
    expect(appended.table.nextRowSeq).toBe(5);
    // 显式传 id（导入/恢复）由调用方保证唯一性，不消耗计数器。
    const imported = addRow(appended.table, { id: "row-99" });
    expect(imported.row.id).toBe("row-99");
    expect(imported.table.nextRowSeq).toBe(5);
    expect(addRow(imported.table).row.id).toBe("row-5");
});

test("nextScriptRowId 读计数器，可重复调用不推进", () => {
    const table = addRow(createScriptTable("image", caps));
    expect(nextScriptRowId(table.table)).toBe("row-2");
    expect(nextScriptRowId(table.table)).toBe("row-2");
    expect(table.table.nextRowSeq).toBe(2);
});

test("removeRow / moveRow / patchRow / resizeCaps 原样保留 nextRowSeq", () => {
    const base = addRow(createScriptTable("video", caps));
    const second = addRow(base.table);
    expect(second.table.nextRowSeq).toBe(3);

    const removed = removeRow(second.table, "row-1");
    expect(removed.table.nextRowSeq).toBe(3);

    const moved = moveRow(second.table, "row-2", 0);
    expect(moved.nextRowSeq).toBe(3);

    const patched = patchRow(second.table, "row-1", { videoPrompt: "推镜" });
    expect(patched.table.nextRowSeq).toBe(3);

    const resized = resizeCaps(second.table, { image: 1 });
    expect(resized.nextRowSeq).toBe(3);
});

test("setMode 切换模式时可见列重置为该模式默认列集", () => {
    const image = createScriptTable("image", caps);
    // 用户在 image 模式额外勾选/取消列后残留的列集。
    const customised = { ...image, visibleColumns: ["index", "slots", "imagePrompt", "imageOutput", "status"] as ScriptTable["visibleColumns"] };
    const video = setMode(customised, "video");
    expect(video.mode).toBe("video");
    // 重置而不是取交集：取交集会只剩行号/参考素材/状态这类三模式共有的列。
    expect(video.visibleColumns).toEqual(visibleColumns("video"));
    expect(video.visibleColumns).not.toEqual(visibleColumns("image"));
});

test("setMode 不动行数据、caps、并发与行序号，切回原模式行内字段仍在", () => {
    const base = addRow(createScriptTable("shot", caps), { patch: { imagePrompt: "画面", videoPrompt: "运镜", dialogue: "你好", durationSeconds: 5 } });
    const video = setMode(base.table, "video");
    expect(video.rows).toBe(base.table.rows);
    expect(video.caps).toEqual(caps);
    expect(video.concurrency).toBe(base.table.concurrency);
    expect(video.nextRowSeq).toBe(base.table.nextRowSeq);

    // 切回 shot：行内 video 模式不适用的图片提示词没有被销毁。
    const back = setMode(video, "shot");
    expect(back.rows[0].imagePrompt).toBe("画面");
    expect(back.rows[0].videoPrompt).toBe("运镜");
    expect(back.rows[0].dialogue).toBe("你好");
    expect(back.rows[0].durationSeconds).toBe(5);
    expect(back.visibleColumns).toEqual(visibleColumns("shot"));
});

test("setMode 模式未变化时返回同一张表", () => {
    const table = createScriptTable("video", caps);
    expect(setMode(table, "video")).toBe(table);
});

test("patchRow 只写合法值，非法值回传 ignored 且不改行", () => {
    const table = { ...createScriptTable("video", caps), rows: [row()] };
    const patched = patchRow(table, "row-1", { videoPrompt: "推镜", dialogue: "你好", durationSeconds: 5, startFrameSlot: 1 });
    expect(patched.row?.videoPrompt).toBe("推镜");
    expect(patched.row?.dialogue).toBe("你好");
    expect(patched.row?.durationSeconds).toBe(5);
    expect(patched.row?.startFrameSlot).toBe(1);
    expect(patched.ignored).toEqual([]);

    const rejected = patchRow(table, "row-1", { durationSeconds: -1, startFrameSlot: 1.5 });
    expect(rejected.row).toBe(table.rows[0]);
    expect(rejected.ignored).toEqual(["durationSeconds", "startFrameSlot"]);

    const cleared = patchRow(patched.table, "row-1", { durationSeconds: null, note: "备注" });
    expect(cleared.row?.durationSeconds).toBeUndefined();
    expect(cleared.row?.note).toBe("备注");
    expect(patchRow(table, "missing", { note: "x" }).row).toBeNull();
});

test("输入签名对槽位顺序敏感，且对跨 kind 的同下标不混淆", () => {
    const a = { ...row(), slots: { image: ["i1", "i2"], audio: ["a1"], video: [] } };
    const swapped = { ...row(), slots: { image: ["i2", "i1"], audio: ["a1"], video: [] } };
    expect(rowInputSignature(a)).not.toBe(rowInputSignature(swapped));

    // 图片第 1 槽与音频第 1 槽同为"第 1 个槽位"，但不是同一条输入。
    const imageOnly = { ...row(), slots: { image: ["i1"], audio: [], video: [] } };
    const audioOnly = { ...row(), slots: { image: [], audio: ["i1"], video: [] } };
    expect(rowInputSignature(imageOnly)).not.toBe(rowInputSignature(audioOnly));
});

test("输入签名覆盖提示词、台词、备注、时长与首帧，并忽略纯格式空白", () => {
    const base = row();
    const signature = rowInputSignature(base);
    expect(rowInputSignature({ ...base, imagePrompt: "画面" })).not.toBe(signature);
    expect(rowInputSignature({ ...base, videoPrompt: "运镜" })).not.toBe(signature);
    expect(rowInputSignature({ ...base, dialogue: "台词" })).not.toBe(signature);
    expect(rowInputSignature({ ...base, note: "备注" })).not.toBe(signature);
    expect(rowInputSignature({ ...base, durationSeconds: 5 })).not.toBe(signature);
    expect(rowInputSignature({ ...base, startFrameSlot: 0 })).not.toBe(signature);

    // 尾随空白不改变生成输入。
    expect(rowInputSignature({ ...base, imagePrompt: "  画面  " })).toBe(rowInputSignature({ ...base, imagePrompt: "画面" }));
});

test("rowInputChanged 只在有历史签名且不一致时报变更", () => {
    const current = row();
    expect(rowInputChanged(current, null)).toBe(false);
    expect(rowInputChanged(current, undefined)).toBe(false);
    expect(rowInputChanged(current, rowInputSignature(current))).toBe(false);
    expect(rowInputChanged({ ...current, imagePrompt: "新提示词" }, rowInputSignature(current))).toBe(true);
});

test("bindings 按 kind 分组保序，不把不同类型拍平混淆", () => {
    const bindings = scriptRowReferenceBindings({
        ...row(),
        slots: { image: ["i1", null, "i3"], audio: ["a1"], video: ["v1", "v2"] },
    });
    expect(bindings).toEqual([
        { mediaType: "image", nodeId: "i1", order: 0 },
        { mediaType: "image", nodeId: "i3", order: 2 },
        { mediaType: "audio", nodeId: "a1", order: 0 },
        { mediaType: "video", nodeId: "v1", order: 0 },
        { mediaType: "video", nodeId: "v2", order: 1 },
    ]);
    // 每个 mediaType 的 order 是该 kind 内的槽位序号，空槽不压缩后续序号。
    const byKind = new Map<string, number[]>();
    for (const binding of bindings) byKind.set(binding.mediaType, [...(byKind.get(binding.mediaType) ?? []), binding.order]);
    expect(byKind.get("image")).toEqual([0, 2]);
    expect(byKind.get("video")).toEqual([0, 1]);
});

test("shot 模式首帧自动指向本行图片产出，不读槽位", () => {
    const shot = { ...row(), imageOutputNodeId: "image-out-1", startFrameSlot: 0, slots: { image: ["i1"], audio: [], video: [] } };
    expect(scriptRowFirstFrame(shot, "shot")).toEqual({ source: "image-output", nodeId: "image-out-1" });
    // 图片产出还没生成时首帧为空，而不是回退到槽位。
    expect(scriptRowFirstFrame({ ...shot, imageOutputNodeId: undefined }, "shot")).toEqual({ source: "none" });
});

test("video 模式首帧来自 startFrameSlot，image 模式没有首帧", () => {
    const video = { ...row(), startFrameSlot: 1, slots: { image: ["i1", "i2"], audio: [], video: [] } };
    expect(scriptRowFirstFrame(video, "video")).toEqual({ source: "slot", nodeId: "i2", slot: 1 });
    expect(scriptRowFirstFrame({ ...video, startFrameSlot: undefined }, "video")).toEqual({ source: "none" });
    expect(scriptRowFirstFrame({ ...video, startFrameSlot: 5 }, "video")).toEqual({ source: "none" });
    expect(scriptRowFirstFrame(video, "image")).toEqual({ source: "none" });
});
