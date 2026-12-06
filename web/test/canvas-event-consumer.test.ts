// canvas-event-consumer 单元测试（PR189 D2 §10 切片 B；规格=docs/design/canvas-frontend-event-consumption.md，
// 含设计核对轮与复审轮2修订：D2-6'/D2-16/D2-17'/D2-18/D2-20/D2-21）。deps 全注入驱动：
// fetcher/persist/apply/journal/acceptProjection/confirmBaselineAnchor 皆为记录型假件；
// store 写入由验收缝假件模拟（生产= user-data-sync 接线缝），因此「零写回」断言=验收缝与持久注入零调用+store 不变。
// 用例→设计条款映射见各用例标题前缀（§=设计章节；#12/#9 等=交错矩阵例号；审计点①-⑥=§7）。

import { afterEach, beforeEach, expect, test } from "bun:test";
import localforage from "localforage";
import { setActiveUserScope } from "../src/lib/user-scope";
import type { CanvasChangeSet } from "../src/lib/canvas/canvas-changes";
import { CanvasNodeType, type CanvasNodeData } from "../src/types/canvas";
import { ApiError } from "../src/services/api/request";
import { flushCanvasStorePersistence, useCanvasStore, type CanvasProject } from "../src/stores/canvas/use-canvas-store";
import {
    CANVAS_EVENT_CATCH_UP_PAGE_LIMIT,
    CANVAS_EVENT_CONFIRM_WATERMARK_KEY,
    CANVAS_EVENT_NOTIFY_BATCH_MS,
    CanvasRemoteDeletedError,
    consumeCanvasEvents,
    disposeCanvasEventCatchUps,
    getCanvasTargetWatermark,
    hasCanvasEventResetCheck,
    notifyCanvasEventChange,
    readCanvasEventConfirmWatermark,
    writeCanvasEventConfirmWatermark,
    type CanvasCatchUpProjectionInput,
    type CanvasConfirmWatermarkRecord,
    type CanvasEventConsumerDeps,
    type CanvasEventDTO,
    type CanvasEventPage,
    type CanvasEventPageQuery,
    type CanvasEventResetDTO,
} from "../src/services/canvas-event-consumer";

const originalWindow = globalThis.window;
const originalGet = localforage.getItem;
const originalSet = localforage.setItem;
const originalRemove = localforage.removeItem;
const disk = new Map<string, unknown>();
let scope: string;
let epoch: number;
let clock: number;
let sequence = 0;

const node = (id: string, title: string): CanvasNodeData => ({ id, type: CanvasNodeType.Text, title, position: { x: 0, y: 0 }, width: 100, height: 80 });
const canvasFixture = (): CanvasProject => ({
    id: "canvas",
    revision: 1,
    title: "T",
    createdAt: "2026-12-06",
    updatedAt: "2026-12-06",
    nodes: [node("a", "A"), node("b", "B")],
    connections: [],
    chatSessions: [],
    activeChatId: null,
    backgroundMode: "dots",
    showImageInfo: false,
    viewport: { x: 3, y: 4, k: 2 },
    previsScenes: [],
});
const live = () => useCanvasStore.getState().openProject("canvas");
const sleep = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

function pageFixture(partial: Partial<CanvasEventPage> = {}): CanvasEventPage {
    return { canvasId: "canvas", documentEpoch: "e1", revision: 1, eventSeq: 0, events: [], nextCursor: null, catchUpState: "contiguous", ...partial };
}
function eventFixture(seq: number, patch: Partial<CanvasEventDTO> = {}): CanvasEventDTO {
    return { eventSeq: seq, documentEpoch: "e1", revision: 1, operationId: `op-${seq}`, changes: { entities: [] }, ...patch };
}
const resetFixture = (patch: Partial<CanvasEventResetDTO> = {}): CanvasEventResetDTO => ({ canvasId: "canvas", documentEpoch: "e2", revision: 9, eventSeq: 9, document: canvasFixture(), ...patch });

type HarnessOptions = {
    confirm?: CanvasConfirmWatermarkRecord | null;
    inFlight?: string[];
    hasProtectedDraft?: boolean;
    pendingBaseline?: CanvasProject;
    onProjection?: (input: CanvasCatchUpProjectionInput) => void;
    readGate?: Promise<void>;
    fetchGate?: Promise<void>;
    projectionGate?: Promise<void>;
    /** 缺省=true：验收缝假件按生产语义把投影写回 store（模拟 user-data-sync 接线缝的 store 写入+确认基线持久）。 */
    writeStore?: boolean;
    trackConcurrency?: { active: number; max: number };
    /** undefined=不注入配对锚钩子；null=注入但无已持久基线；对象=校验比对源。 */
    baselineAnchor?: { remoteContentHash?: string } | null;
    /** 时序断言共享轨道：projection（验收缝）→ write（确认检查点）→ ack（回执侧收尾触发）。 */
    timeline?: string[];
};

function harness(pages: Array<CanvasEventPage | Error>, options: HarnessOptions = {}) {
    const fetches: Array<{ canvasId: string; query: CanvasEventPageQuery }> = [];
    const writes: CanvasConfirmWatermarkRecord[] = [];
    const projections: CanvasCatchUpProjectionInput[] = [];
    const applied: CanvasChangeSet[] = [];
    const acks: string[][] = [];
    let journalCalls = 0;
    const concurrency = options.trackConcurrency;
    const deps: CanvasEventConsumerDeps = {
        scope: () => scope,
        epochProvider: () => epoch,
        now: () => clock,
        fetcher: async (canvasId, query) => {
            if (concurrency) {
                concurrency.active += 1;
                concurrency.max = Math.max(concurrency.max, concurrency.active);
            }
            try {
                fetches.push({ canvasId, query });
                if (options.fetchGate) await options.fetchGate;
                const next = pages.shift();
                if (!next) throw new Error("无更多预置页");
                if (next instanceof Error) throw next;
                return next;
            } finally {
                if (concurrency) concurrency.active -= 1;
            }
        },
        persist: {
            read: async () => {
                if (options.readGate) await options.readGate;
                return options.confirm ?? null;
            },
            write: async (_id, watermark) => {
                writes.push(watermark);
                options.timeline?.push("write");
            },
        },
        // 编排测试用记录型 apply（真实五类映射=切片 A 单测义务 D2-13）；title 变化保证内容可比对。
        apply: (project, changes) => {
            applied.push(changes);
            return { ...project, title: `p${applied.length}` };
        },
        journal: {
            inFlightMutationIds: () => {
                journalCalls += 1;
                return options.inFlight ?? [];
            },
            hasProtectedDraft: () => options.hasProtectedDraft ?? false,
            pendingBaseline: () => options.pendingBaseline,
            onSelfAck: (_id, matched) => {
                acks.push([...matched]);
                options.timeline?.push("ack");
            },
        },
        acceptProjection: async (input) => {
            projections.push(input);
            options.timeline?.push("projection");
            if (options.projectionGate) await options.projectionGate;
            if ((options.writeStore ?? true) && input.projected.id === input.canvasId) useCanvasStore.setState((state) => ({ projects: state.projects.map((item) => (item.id === input.canvasId ? input.projected : item)) }));
            options.onProjection?.(input);
        },
    };
    if (options.baselineAnchor !== undefined) deps.confirmBaselineAnchor = () => options.baselineAnchor ?? null;
    return { deps, fetches, writes, projections, applied, acks, journalCalls: () => journalCalls };
}

function deferred() {
    let release = () => {};
    const promise = new Promise<void>((resolve) => {
        release = resolve;
    });
    return { promise, release: () => release() };
}

beforeEach(() => {
    disposeCanvasEventCatchUps();
    disk.clear();
    scope = `consumer-${++sequence}`;
    epoch = 1;
    clock = 1_000;
    Object.defineProperty(globalThis, "window", {
        configurable: true,
        value: {
            setTimeout: () => 1,
            clearTimeout: () => {},
            localStorage: { getItem: (key: string) => (disk.has(key) ? String(disk.get(key)) : null), setItem: (key: string, value: string) => disk.set(key, value) },
            addEventListener: () => {},
            removeEventListener: () => {},
        },
    });
    localforage.getItem = (async (key: string) => disk.get(key) ?? null) as typeof localforage.getItem;
    localforage.setItem = (async (key: string, value: unknown) => {
        disk.set(key, value);
        return value;
    }) as typeof localforage.setItem;
    localforage.removeItem = async (key: string) => {
        disk.delete(key);
    };
    setActiveUserScope(scope);
    useCanvasStore.setState({ projects: [canvasFixture()] });
});

afterEach(async () => {
    await flushCanvasStorePersistence();
    disposeCanvasEventCatchUps();
    useCanvasStore.setState({ projects: [] });
    localforage.getItem = originalGet;
    localforage.setItem = originalSet;
    localforage.removeItem = originalRemove;
    if (originalWindow === undefined) delete (globalThis as { window?: unknown }).window;
    else Object.defineProperty(globalThis, "window", { configurable: true, value: originalWindow });
});

// ===== 追赶主循环、按页确认与三层水位（§2/§3.2/§4/D2-6'/D2-21） =====

test("§3.2 after=0 初始全量投影不带 epoch；按页确认取事件行四要素（非顶层拼接）；完成点写顶层四要素", async () => {
    const h = harness([
        // 首页：本页只装到 seq1，顶层权威已至 seq7（分页边界形态）——按页确认绝不能用顶层拼接（否则永久跳过 seq2..7）。
        pageFixture({ revision: 7, eventSeq: 7, events: [eventFixture(1, { revision: 3 })], nextCursor: "1" }),
        // 完成页：最后一行 seq7==顶层权威（nextCursor==null），完成收口才允许写顶层四要素。
        pageFixture({ revision: 7, eventSeq: 7, events: Array.from({ length: 6 }, (_, index) => eventFixture(index + 2, { revision: index + 2 })), nextCursor: null }),
    ]);
    await consumeCanvasEvents("canvas", h.deps);
    // §3.2 游标纪律：after=0 无 epoch；after>0 必带确认 epoch；续传 after=上一页事件行 eventSeq。
    expect(h.fetches[0]!.query).toEqual({ after: 0 });
    expect(h.fetches[1]!.query).toEqual({ after: 1, epoch: "e1" });
    expect(h.applied).toHaveLength(7);
    expect(h.projections).toHaveLength(2);
    // D2-21 复审轮 P1：首页确认=本页最后已安装事件行四要素（revision=3 事件行值，非顶层 7）。
    expect(h.writes[0]).toMatchObject({ canvasId: "canvas", documentEpoch: "e1", revision: 3, eventSeq: 1 });
    expect(typeof h.writes[0]!.baselineHash).toBe("string");
    // D2-6'：完成收口写顶层四要素。
    expect(h.writes[1]).toMatchObject({ canvasId: "canvas", documentEpoch: "e1", revision: 7, eventSeq: 7 });
    // §2 观察时点：目标水位=响应顶层（单一 max()）；store=验收缝写入的最后一页投影；事件行 revision 已盖章。
    expect(getCanvasTargetWatermark("canvas")).toEqual({ documentEpoch: "e1", revision: 7, eventSeq: 7, observedAt: clock });
    expect(live()?.title).toBe("p7");
    expect(h.projections[0]!.projected.revision).toBe(3);
});

test("D2-21/D2-6' nextCursor 仅作续传信号绝不解析当水位：确认值与续传 after 都取事件行数据", async () => {
    const h = harness([
        pageFixture({ revision: 9, eventSeq: 9, events: [eventFixture(2, { revision: 2 })], nextCursor: "999" }),
        pageFixture({ revision: 9, eventSeq: 9, events: Array.from({ length: 7 }, (_, index) => eventFixture(index + 3, { revision: index + 3 })), nextCursor: null }),
    ]);
    await consumeCanvasEvents("canvas", h.deps);
    // 游标编码 "999" 与首页顶层 9 都不得进入按页确认值或续传游标。
    expect(h.writes[0]).toMatchObject({ revision: 2, eventSeq: 2 });
    expect(h.fetches[1]!.query).toEqual({ after: 2, epoch: "e1" });
    expect(h.writes[1]).toMatchObject({ revision: 9, eventSeq: 9 });
});

test("§3.2 三 reset 态全部走 §6.4 路径（epochMismatch/missingOrStale/resetRequired），确认切换为 reset DTO+配对锚", async () => {
    for (const state of ["epochMismatch", "missingOrStale", "resetRequired"] as const) {
        disposeCanvasEventCatchUps("canvas");
        useCanvasStore.setState({ projects: [canvasFixture()] });
        const h = harness([pageFixture({ catchUpState: state, events: [], eventSeq: 9, revision: 9, nextCursor: null, reset: resetFixture() })]);
        await consumeCanvasEvents("canvas", h.deps);
        expect(h.projections).toHaveLength(1);
        expect(h.projections[0]!.kind).toBe("reset");
        expect(h.applied).toHaveLength(0);
        expect(h.writes).toHaveLength(1);
        expect(h.writes[0]).toMatchObject({ canvasId: "canvas", documentEpoch: "e2", revision: 9, eventSeq: 9 });
        expect(typeof h.writes[0]!.baselineHash).toBe("string");
        expect(h.fetches).toHaveLength(1);
    }
});

test("§6.4 reset 态但缺 reset 参照=服务端异常：静默退出保留确认位点", async () => {
    const h = harness([pageFixture({ catchUpState: "epochMismatch", events: [], nextCursor: null })]);
    await consumeCanvasEvents("canvas", h.deps);
    expect(h.projections).toHaveLength(0);
    expect(h.writes).toHaveLength(0);
});

test("§3.2/#12 页中网络失败：错误上抛、已持久确认位点=页边界；下轮自该位点完整重追", async () => {
    // 首页顶层权威已至 seq2 而本页只装到 seq1：检查点必须停在事件行位点（seq1），不得越界到顶层。
    const h = harness([pageFixture({ revision: 2, eventSeq: 2, events: [eventFixture(1)], nextCursor: "1" }), new Error("断网")]);
    const error = await consumeCanvasEvents("canvas", h.deps).then(
        () => undefined,
        (caught: unknown) => caught,
    );
    expect(error).toBeInstanceOf(Error);
    expect((error as Error).message).toBe("断网");
    expect(h.projections).toHaveLength(1);
    // 有界推进保证（D2-6'）：页边界检查点已持久（事件行四要素），失败不丢进展也不越界。
    expect(h.writes).toHaveLength(1);
    expect(h.writes[0]).toMatchObject({ eventSeq: 1 });
    const retry = harness([pageFixture({ events: [eventFixture(2, { revision: 3 })], nextCursor: null, eventSeq: 2, revision: 3 })], { confirm: h.writes[0] ?? null });
    disposeCanvasEventCatchUps("canvas");
    await consumeCanvasEvents("canvas", retry.deps);
    expect(retry.fetches[0]!.query).toEqual({ after: 1, epoch: "e1" });
    expect(retry.writes).toHaveLength(1);
    expect(retry.writes[0]).toMatchObject({ eventSeq: 2, revision: 3 });
});

test("D2-6' 页数上限=有界工作片：50 页让位不丢进展，逐页检查点已持久，续跑自持久位点", async () => {
    // 分页边界形态：每页 1 事件+非空游标，顶层权威常数领先（limit 边界页）。
    const pages = Array.from({ length: 60 }, (_, index) => pageFixture({ events: [eventFixture(index + 1, { revision: index + 1 })], nextCursor: String(index + 1), eventSeq: 61, revision: 61 }));
    const h = harness(pages);
    expect(CANVAS_EVENT_CATCH_UP_PAGE_LIMIT).toBe(50);
    await consumeCanvasEvents("canvas", h.deps);
    expect(h.fetches).toHaveLength(50);
    // 按页确认：每页一个检查点（事件行四要素），末页=事件 50（顶层 61 未被误写）。
    expect(h.writes).toHaveLength(50);
    expect(h.writes[49]).toMatchObject({ eventSeq: 50, revision: 50 });
    // 续跑：自持久位点 after=50 续起（跨片长历史不饥饿循环）。
    const retry = harness([pageFixture({ events: [eventFixture(51)], nextCursor: null, eventSeq: 51, revision: 51 })], { confirm: h.writes[49] ?? null });
    disposeCanvasEventCatchUps("canvas");
    await consumeCanvasEvents("canvas", retry.deps);
    expect(retry.fetches[0]!.query).toEqual({ after: 50, epoch: "e1" });
    expect(retry.writes[0]).toMatchObject({ eventSeq: 51 });
});

test("§3.2 零行≠完成：contiguous 零行且权威超前=协议异常，不越界推进", async () => {
    const h = harness([pageFixture({ events: [], eventSeq: 8, revision: 8, nextCursor: null })]);
    const error = await consumeCanvasEvents("canvas", h.deps).then(
        () => undefined,
        (caught: unknown) => caught,
    );
    expect(error).toBeInstanceOf(Error);
    expect(h.writes).toHaveLength(0);
});

test("§3.2 零行核对：权威 eventSeq==确认位点时完成收口写顶层四要素（幂等核对）", async () => {
    const confirm: CanvasConfirmWatermarkRecord = { canvasId: "canvas", documentEpoch: "e1", revision: 5, eventSeq: 5 };
    const h = harness([pageFixture({ events: [], eventSeq: 5, revision: 5, nextCursor: null })], { confirm });
    await consumeCanvasEvents("canvas", h.deps);
    expect(h.fetches[0]!.query).toEqual({ after: 5, epoch: "e1" });
    expect(h.writes).toEqual([confirm]);
});

test("画布未在本标签页打开：零写回退出（重开后再触发）", async () => {
    useCanvasStore.setState({ projects: [] });
    const h = harness([pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1 })]);
    await consumeCanvasEvents("canvas", h.deps);
    expect(h.fetches).toHaveLength(1);
    expect(h.projections).toHaveLength(0);
    expect(h.writes).toHaveLength(0);
});

test("D1 §4 归属校验：跨画布迟到响应=静默丢弃零写回", async () => {
    const h = harness([pageFixture({ canvasId: "other-canvas", events: [], eventSeq: 4, nextCursor: null })]);
    await consumeCanvasEvents("canvas", h.deps);
    expect(h.projections).toHaveLength(0);
    expect(h.writes).toHaveLength(0);
});

test("缺少投影验收注入却有可应用事件=配置错误 throws（§2 条件 (b)(c) 不可跳过）", async () => {
    const h = harness([pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1 })]);
    const { acceptProjection: _dropped, ...partialDeps } = h.deps;
    const error = await consumeCanvasEvents("canvas", partialDeps).then(
        () => undefined,
        (caught: unknown) => caught,
    );
    expect(error).toBeInstanceOf(Error);
    expect(h.writes).toHaveLength(0);
    expect(live()?.title).toBe("T");
});

// ===== §2/§3.1 通知零副作用、D2-20 观察时点与合并批 =====

test("§2 通知回调零副作用：仅目标水位推进+排程（零网络/零持久/零 store 写入）", async () => {
    const h = harness([pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1, revision: 1 }), pageFixture({ events: [eventFixture(2)], nextCursor: null, eventSeq: 2, revision: 2 })]);
    await consumeCanvasEvents("canvas", h.deps);
    expect(h.fetches).toHaveLength(1);
    expect(h.writes).toHaveLength(1);
    clock = 2_000;
    notifyCanvasEventChange("canvas", { revision: 2, documentEpoch: "e1", eventSeq: 5 });
    // 同步断言：回调返回时除内存目标水位外无任何可观察副作用。
    expect(h.fetches).toHaveLength(1);
    expect(h.writes).toHaveLength(1);
    expect(getCanvasTargetWatermark("canvas")).toEqual({ documentEpoch: "e1", revision: 2, eventSeq: 5, observedAt: 2_000 });
    expect(live()?.title).toBe("p1");
    // ~40ms 合并批后补一轮核对（收尾排程）。
    await sleep(CANVAS_EVENT_NOTIFY_BATCH_MS + 60);
    expect(h.fetches).toHaveLength(2);
});

test("§2/D2-20 目标水位单一 max()：同 epoch 迟到旧通知不回退；异 epoch 不覆盖只置 reset 核对标记", async () => {
    const h = harness([pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1, revision: 1 }), pageFixture({ events: [eventFixture(2)], nextCursor: null, eventSeq: 2, revision: 2 })]);
    await consumeCanvasEvents("canvas", h.deps);
    notifyCanvasEventChange("canvas", { documentEpoch: "e1", eventSeq: 5 });
    expect(getCanvasTargetWatermark("canvas")?.eventSeq).toBe(5);
    notifyCanvasEventChange("canvas", { documentEpoch: "e1", eventSeq: 3 });
    expect(getCanvasTargetWatermark("canvas")?.eventSeq).toBe(5);
    expect(hasCanvasEventResetCheck("canvas")).toBe(false);
    notifyCanvasEventChange("canvas", { documentEpoch: "e2", eventSeq: 1 });
    // epoch 不按字符串比较：目标不被异 epoch 通知覆盖，只置「需 reset 核对」标记（真相=响应裁决）。
    expect(getCanvasTargetWatermark("canvas")?.eventSeq).toBe(5);
    expect(hasCanvasEventResetCheck("canvas")).toBe(true);
    notifyCanvasEventChange("canvas", { documentEpoch: "e1", eventSeq: 9 });
    expect(getCanvasTargetWatermark("canvas")?.eventSeq).toBe(9);
    // 完成收口清除标记。
    await sleep(CANVAS_EVENT_NOTIFY_BATCH_MS + 60);
    expect(h.fetches).toHaveLength(2);
    expect(hasCanvasEventResetCheck("canvas")).toBe(false);
});

test("§3.1 未注册上下文的通知=静默忽略（初始追赶由触发点驱动）", () => {
    notifyCanvasEventChange("never-consumed", { documentEpoch: "e1", eventSeq: 3 });
    expect(getCanvasTargetWatermark("never-consumed")).toBeNull();
    expect(hasCanvasEventResetCheck("never-consumed")).toBe(false);
});

test("§3.2 单飞+通知合并：在飞通知不放大并发，收尾后补一轮", async () => {
    const gate = deferred();
    const concurrency = { active: 0, max: 0 };
    const h = harness([pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1, revision: 1 }), pageFixture({ events: [eventFixture(2)], nextCursor: null, eventSeq: 2, revision: 2 })], {
        fetchGate: gate.promise,
        trackConcurrency: concurrency,
    });
    const flight = consumeCanvasEvents("canvas", h.deps);
    notifyCanvasEventChange("canvas", { documentEpoch: "e1", eventSeq: 9 });
    notifyCanvasEventChange("canvas", { documentEpoch: "e1", eventSeq: 10 });
    gate.release();
    await flight;
    await sleep(CANVAS_EVENT_NOTIFY_BATCH_MS + 60);
    expect(concurrency.max).toBe(1);
    expect(h.fetches).toHaveLength(2);
});

test("§3.2 并发 consumeCanvasEvents 返回同一 promise（single-flight）", async () => {
    const h = harness([pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1, revision: 1 }), pageFixture({ events: [eventFixture(2)], nextCursor: null, eventSeq: 2, revision: 2 })]);
    const first = consumeCanvasEvents("canvas", h.deps);
    const second = consumeCanvasEvents("canvas", h.deps);
    expect(second).toBe(first);
    await first;
    await sleep(CANVAS_EVENT_NOTIFY_BATCH_MS + 60);
    expect(h.fetches).toHaveLength(2);
});

// ===== §5 ACK（I-5/D2-16/D2-7）：命中不跳过安装，仅触发回执侧收尾 =====

test("§5/I-5 ACK 等值命中：changes 照常安装（幂等），收尾在「安装+检查点持久」之后触发既有一次", async () => {
    const timeline: string[] = [];
    const h = harness([pageFixture({ events: [eventFixture(1, { operationId: "m-1" })], nextCursor: null, eventSeq: 1, revision: 1 })], { inFlight: ["m-1"], timeline });
    await consumeCanvasEvents("canvas", h.deps);
    // I-5：不得因 ID 命中跳过尚未安装的变化——apply 照常执行（真实纯函数下为幂等空操作）。
    expect(h.applied).toHaveLength(1);
    expect(h.projections).toHaveLength(1);
    expect(h.acks).toEqual([["m-1"]]);
    // D2-16 收尾次序：验收缝（安装）→ 确认检查点 → 回执侧收尾触发。
    expect(timeline).toEqual(["projection", "write", "ack"]);
    expect(h.writes[0]).toMatchObject({ eventSeq: 1 });
});

test("§5/D2-7 多批 sentMutationIds：早期批与在飞批 id 均等值命中收尾，未命中照常安装", async () => {
    const h = harness([pageFixture({ events: [eventFixture(1, { operationId: "batch-1" }), eventFixture(2, { operationId: "batch-2" }), eventFixture(3, { operationId: "other" })], nextCursor: null, eventSeq: 3, revision: 3 })], {
        inFlight: ["batch-1", "batch-2"],
    });
    await consumeCanvasEvents("canvas", h.deps);
    expect(h.applied).toHaveLength(3);
    // 单批命中不整条丢 journal：收尾集合=命中子集，粒度单条/单批。
    expect(h.acks).toEqual([["batch-1", "batch-2"]]);
    expect(h.writes).toHaveLength(1);
});

test("§5 双通道顺序②：journal 未收尾（无在飞记录）的迟到事件照常安装收敛（幂等）", async () => {
    const h = harness([pageFixture({ events: [eventFixture(1, { operationId: "m-1" })], nextCursor: null, eventSeq: 1, revision: 1 })]);
    await consumeCanvasEvents("canvas", h.deps);
    expect(h.applied).toHaveLength(1);
    expect(h.acks).toHaveLength(0);
    expect(h.writes).toHaveLength(1);
});

test("§2 水位单调：迟到/乱序的过期权威响应不回写确认位点", async () => {
    const h = harness([pageFixture({ events: [], eventSeq: 4, revision: 4, nextCursor: null })], { confirm: { canvasId: "canvas", documentEpoch: "e1", revision: 5, eventSeq: 5 } });
    await consumeCanvasEvents("canvas", h.deps);
    expect(h.writes).toHaveLength(0);
});

// ===== §7 迟到失效六审计点（fetch/await 挂起→切 scope/epoch→放行→零写回） =====

test("§7 审计点① 入口捕获：确认水位读取挂起期间切 scope→零网络零写回", async () => {
    const gate = deferred();
    const h = harness([pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1 })], { readGate: gate.promise });
    const flight = consumeCanvasEvents("canvas", h.deps);
    scope = `switched-${scope}`;
    gate.release();
    await flight;
    expect(h.fetches).toHaveLength(0);
    expect(h.writes).toHaveLength(0);
});

test("§7 审计点① 入口捕获：确认水位读取挂起期间切 epoch→零网络零写回", async () => {
    const gate = deferred();
    const h = harness([pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1 })], { readGate: gate.promise });
    const flight = consumeCanvasEvents("canvas", h.deps);
    epoch += 1;
    gate.release();
    await flight;
    expect(h.fetches).toHaveLength(0);
    expect(h.writes).toHaveLength(0);
});

test("§7 审计点② 每页应用前：fetch 挂起→切 scope→放行→本页静默丢弃零写回", async () => {
    const gate = deferred();
    const h = harness([pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1 })], { fetchGate: gate.promise });
    const flight = consumeCanvasEvents("canvas", h.deps);
    scope = `switched-${scope}`;
    gate.release();
    await flight;
    expect(h.projections).toHaveLength(0);
    expect(h.writes).toHaveLength(0);
    expect(live()?.title).toBe("T");
});

test("§7 审计点② 每页应用前：fetch 挂起→切 epoch→放行→本页静默丢弃零写回", async () => {
    const gate = deferred();
    const h = harness([pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1 })], { fetchGate: gate.promise });
    const flight = consumeCanvasEvents("canvas", h.deps);
    epoch += 1;
    gate.release();
    await flight;
    expect(h.projections).toHaveLength(0);
    expect(h.writes).toHaveLength(0);
});

test("§7 审计点③⑤ 验收缝（含落盘时长）期间切代→确认检查点零写回", async () => {
    const gate = deferred();
    const h = harness([pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1 })], { projectionGate: gate.promise });
    const flight = consumeCanvasEvents("canvas", h.deps);
    await sleep(0);
    epoch += 1;
    gate.release();
    await flight;
    expect(h.projections).toHaveLength(1);
    expect(h.writes).toHaveLength(0);
});

test("§7 审计点③⑤ reset 安装期间切代→reset 确认切换零写回", async () => {
    const gate = deferred();
    const h = harness([pageFixture({ catchUpState: "epochMismatch", events: [], eventSeq: 9, revision: 9, nextCursor: null, reset: resetFixture() })], { projectionGate: gate.promise });
    const flight = consumeCanvasEvents("canvas", h.deps);
    await sleep(0);
    scope = `switched-${scope}`;
    gate.release();
    await flight;
    expect(h.projections).toHaveLength(1);
    expect(h.writes).toHaveLength(0);
});

test("§7 审计点④ journal 交互前复查：首页验收后切代→journal 不再交互、次页不 fetch、检查点不写", async () => {
    const h = harness([pageFixture({ events: [eventFixture(1)], nextCursor: "1", eventSeq: 1, revision: 1 }), pageFixture({ events: [eventFixture(2)], nextCursor: null, eventSeq: 2, revision: 2 })], {
        onProjection: () => {
            scope = `switched-${scope}`;
        },
    });
    await consumeCanvasEvents("canvas", h.deps);
    expect(h.journalCalls()).toBe(1);
    expect(h.fetches).toHaveLength(1);
    expect(h.writes).toHaveLength(0);
});

test("§7 审计点⑥ 外部 abortSignal：挂起 fetch 被中止→循环退出非 throw、零写回", async () => {
    const gate = deferred();
    const controller = new AbortController();
    const h = harness([pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1 })], { fetchGate: gate.promise });
    const flight = consumeCanvasEvents("canvas", { ...h.deps, abortSignal: controller.signal });
    controller.abort();
    gate.release();
    await flight;
    expect(h.projections).toHaveLength(0);
    expect(h.writes).toHaveLength(0);
});

test("§7 审计点⑥ fetch 抛 AbortError：静默退出（确认位点保留）", async () => {
    const h = harness([new DOMException("aborted", "AbortError")]);
    await consumeCanvasEvents("canvas", h.deps);
    expect(h.writes).toHaveLength(0);
    expect(h.projections).toHaveLength(0);
});

// ===== §6.4/R13 画布删除口径 =====

test("§6.4/R13 404 entity_deleted=既有「云端画布已删除」口径信号（CanvasRemoteDeletedError），零写回", async () => {
    const h = harness([new ApiError("画布不存在", { status: 404, reason: "entity_deleted" })]);
    const error = await consumeCanvasEvents("canvas", h.deps).then(
        () => undefined,
        (caught: unknown) => caught,
    );
    expect(error).toBeInstanceOf(CanvasRemoteDeletedError);
    expect(h.writes).toHaveLength(0);
    expect(live()?.title).toBe("T");
});

test("§6.4/R13 非 entity_deleted 的 403/404 不特判（不发明 403 分支）：原样上抛", async () => {
    const h = harness([new ApiError("没有权限", { status: 403, reason: "permission_denied" })]);
    const error = await consumeCanvasEvents("canvas", h.deps).then(
        () => undefined,
        (caught: unknown) => caught,
    );
    expect(error).toBeInstanceOf(ApiError);
    expect(error).not.toBeInstanceOf(CanvasRemoteDeletedError);
    expect(h.writes).toHaveLength(0);
});

// ===== §6.4/§6.5 reset 草稿保护（D2-9'/D2-18：journal 恒为草稿源） =====

test("§6.4/§6.5 谓词为真（有 journal）：过渡单点合并保留本地草稿+采纳远端改动，journal 不被消费清空", async () => {
    useCanvasStore.setState({ projects: [{ ...canvasFixture(), nodes: [node("a", "A"), node("b", "本地草稿B")] }] });
    const reset = resetFixture({ document: { ...canvasFixture(), nodes: [node("a", "远端A"), node("b", "B"), node("c", "远端C")] } });
    const h = harness([pageFixture({ catchUpState: "epochMismatch", events: [], eventSeq: 9, revision: 9, nextCursor: null, reset })], {
        hasProtectedDraft: true,
        pendingBaseline: canvasFixture(),
    });
    await consumeCanvasEvents("canvas", h.deps);
    const projected = h.projections[0]!.projected;
    const titles = Object.fromEntries(projected.nodes.map((item) => [item.id, item.title]));
    // 未冲突本地编辑保留（mergeCanvasText：remote==base → local）；远端新增/未冲突改动被采纳。
    expect(titles).toEqual({ a: "远端A", b: "本地草稿B", c: "远端C" });
    expect(h.projections[0]!.kind).toBe("reset");
    // journal 恒为草稿源：消费只读协作钩子（谓词/基线），无任何清空动作；确认切换为 reset DTO 四要素+配对锚。
    expect(h.writes).toHaveLength(1);
    expect(h.writes[0]).toMatchObject({ canvasId: "canvas", documentEpoch: "e2", revision: 9, eventSeq: 9 });
});

test("§6.4/§6.5 谓词全假（无 journal 且 store==基线）：直接安装新基线（不动本地缓存副本），视口连续性保留", async () => {
    const viewport = { x: 9, y: 9, k: 3 };
    useCanvasStore.setState({ projects: [{ ...canvasFixture(), viewport }] });
    const h = harness([pageFixture({ catchUpState: "resetRequired", events: [], eventSeq: 9, revision: 9, nextCursor: null, reset: resetFixture({ document: { ...canvasFixture(), revision: 9 } }) })]);
    await consumeCanvasEvents("canvas", h.deps);
    const projected = h.projections[0]!.projected;
    expect(projected.nodes).toHaveLength(2);
    expect(projected.viewport).toEqual(viewport);
    expect(h.writes[0]).toMatchObject({ documentEpoch: "e2", revision: 9, eventSeq: 9 });
});

// ===== §D2-17' 检查点↔确认基线配对协议 =====

test("§D2-17' 配对锚失配（flush 基线与检查点之间崩溃）：回退初始投影幂等重追", async () => {
    const h = harness([pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1, revision: 1 })], {
        confirm: { canvasId: "canvas", documentEpoch: "e1", revision: 5, eventSeq: 5, baselineHash: "old-anchor" },
        baselineAnchor: { remoteContentHash: "new-anchor" },
    });
    await consumeCanvasEvents("canvas", h.deps);
    // 失配检查点无效→after=0 重投影（不带 epoch），不得沿用旧位点。
    expect(h.fetches[0]!.query).toEqual({ after: 0 });
    expect(h.writes).toHaveLength(1);
    expect(h.writes[0]).toMatchObject({ eventSeq: 1 });
});

test("§D2-17' 配对锚一致：确认位点有效，自持久检查点续追；钩子缺省=信任旧记录（兼容）", async () => {
    const matched = harness([pageFixture({ events: [], eventSeq: 5, revision: 5, nextCursor: null })], {
        confirm: { canvasId: "canvas", documentEpoch: "e1", revision: 5, eventSeq: 5, baselineHash: "same-anchor" },
        baselineAnchor: { remoteContentHash: "same-anchor" },
    });
    await consumeCanvasEvents("canvas", matched.deps);
    expect(matched.fetches[0]!.query).toEqual({ after: 5, epoch: "e1" });
    expect(matched.writes[0]).toMatchObject({ eventSeq: 5, baselineHash: "same-anchor" });
    disposeCanvasEventCatchUps("canvas");
    const legacy = harness([pageFixture({ events: [], eventSeq: 5, revision: 5, nextCursor: null })], {
        confirm: { canvasId: "canvas", documentEpoch: "e1", revision: 5, eventSeq: 5, baselineHash: "legacy-anchor" },
    });
    await consumeCanvasEvents("canvas", legacy.deps);
    expect(legacy.fetches[0]!.query).toEqual({ after: 5, epoch: "e1" });
});

// ===== §3.2 跨代历史页字面语义（事件行 epoch 标签入检查点） =====

test("§3.2/D2-21 跨代历史页：检查点取事件行 epoch 标签；续传带该确认 epoch（换代由服务端裁决收口）", async () => {
    const h = harness([
        pageFixture({ documentEpoch: "e2", revision: 7, eventSeq: 7, events: [eventFixture(1, { documentEpoch: "e0", revision: 3 })], nextCursor: "1" }),
        pageFixture({ catchUpState: "epochMismatch", documentEpoch: "e2", revision: 9, eventSeq: 9, events: [], nextCursor: null, reset: resetFixture() }),
    ]);
    await consumeCanvasEvents("canvas", h.deps);
    expect(h.writes[0]).toMatchObject({ documentEpoch: "e0", revision: 3, eventSeq: 1 });
    expect(h.fetches[1]!.query).toEqual({ after: 1, epoch: "e0" });
    // 服务端以 epochMismatch+reset 收口：确认切换为 reset DTO（当前权威世代）。
    expect(h.writes[1]).toMatchObject({ documentEpoch: "e2", revision: 9, eventSeq: 9 });
    expect(getCanvasTargetWatermark("canvas")).toMatchObject({ documentEpoch: "e2" });
});

// ===== §2 确认水位持久键（scope 化 localforage，yingce: 前缀纪律） =====

test("§2 窄读写：确认水位（四要素+配对锚）按 scope 隔离持久；损坏值按无记录自愈", async () => {
    const record: CanvasConfirmWatermarkRecord = { canvasId: "canvas", documentEpoch: "e1", revision: 7, eventSeq: 7, baselineHash: "anchor-7" };
    await writeCanvasEventConfirmWatermark("canvas", record, scope);
    expect(await readCanvasEventConfirmWatermark("canvas", scope)).toEqual(record);
    setActiveUserScope(`other-${scope}`);
    expect(await readCanvasEventConfirmWatermark("canvas", `other-${scope}`)).toBeNull();
    const key = `${CANVAS_EVENT_CONFIRM_WATERMARK_KEY}:user:${scope}`;
    disk.set(key, "{{{");
    expect(await readCanvasEventConfirmWatermark("canvas", scope)).toBeNull();
    expect(disk.get(key)).toBe("{{{");
});

test("§2 默认 persist=scope 化 localforage：键名登记值落盘（含配对锚）且 scope 隔离（重载等价）", async () => {
    const h = harness([pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1, revision: 1 })]);
    const { persist: _injected, ...depsWithoutPersist } = h.deps;
    await consumeCanvasEvents("canvas", depsWithoutPersist);
    const key = `${CANVAS_EVENT_CONFIRM_WATERMARK_KEY}:user:${scope}`;
    const raw = disk.get(key);
    expect(typeof raw).toBe("string");
    const stored = JSON.parse(String(raw)) as Record<string, CanvasConfirmWatermarkRecord>;
    expect(stored.canvas).toMatchObject({ canvasId: "canvas", documentEpoch: "e1", revision: 1, eventSeq: 1 });
    expect(typeof stored.canvas!.baselineHash).toBe("string");
    expect(await readCanvasEventConfirmWatermark("canvas")).toMatchObject({ canvasId: "canvas", eventSeq: 1 });
    // 切 scope（#9 精神）：新账号读不到旧账号确认水位。
    setActiveUserScope(`other-${scope}`);
    expect(await readCanvasEventConfirmWatermark("canvas")).toBeNull();
});

test("§2 常量登记：确认水位键名/工作片页数上限/通知合并批窗口", () => {
    expect(CANVAS_EVENT_CONFIRM_WATERMARK_KEY).toBe("yingce:canvas-event-confirm-watermarks");
    expect(CANVAS_EVENT_CATCH_UP_PAGE_LIMIT).toBe(50);
    expect(CANVAS_EVENT_NOTIFY_BATCH_MS).toBe(40);
});
