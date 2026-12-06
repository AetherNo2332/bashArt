// canvas-event-consumer 单元测试（PR189 D2 §10 切片 B；规格=docs/design/canvas-frontend-event-consumption.md）。
// deps 全注入驱动：fetcher/persist/apply/journal/acceptProjection 皆为记录型假件；
// store 写入由验收缝假件模拟（生产= user-data-sync 接线缝），因此「零写回」断言=验收缝与持久注入零调用+store 不变。
// 用例→设计条款映射见各用例标题前缀（§=设计章节；#12/#9 等=交错矩阵例号；审计点①-⑥=§7）。

import { afterEach, beforeEach, expect, test } from "bun:test";
import localforage from "localforage";
import { setActiveUserScope } from "../src/lib/user-scope";
import type { CanvasChangeSet } from "../src/lib/canvas/canvas-changes";
import { CanvasNodeType, type CanvasNodeData } from "../src/types/canvas";
import { ApiError } from "../src/services/api/request";
import { useCanvasStore, type CanvasProject } from "../src/stores/canvas/use-canvas-store";
import {
    CANVAS_EVENT_CATCH_UP_PAGE_LIMIT,
    CANVAS_EVENT_CONFIRM_WATERMARK_KEY,
    CANVAS_EVENT_NOTIFY_BATCH_MS,
    CanvasRemoteDeletedError,
    consumeCanvasEvents,
    disposeCanvasEventCatchUps,
    getCanvasTargetWatermark,
    notifyCanvasEventChange,
    readCanvasEventConfirmWatermark,
    writeCanvasEventConfirmWatermark,
    type CanvasCatchUpProjectionInput,
    type CanvasConfirmWatermark,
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
    confirm?: CanvasConfirmWatermark | null;
    inFlight?: string[];
    hasPending?: boolean;
    pendingBaseline?: CanvasProject;
    onProjection?: (input: CanvasCatchUpProjectionInput) => void;
    readGate?: Promise<void>;
    fetchGate?: Promise<void>;
    projectionGate?: Promise<void>;
    /** 缺省=true：验收缝假件按生产语义把投影写回 store（模拟 user-data-sync 接线缝的 store 写入+刷新）。 */
    writeStore?: boolean;
    trackConcurrency?: { active: number; max: number };
};

function harness(pages: Array<CanvasEventPage | Error>, options: HarnessOptions = {}) {
    const fetches: Array<{ canvasId: string; query: CanvasEventPageQuery }> = [];
    const writes: CanvasConfirmWatermark[] = [];
    const projections: CanvasCatchUpProjectionInput[] = [];
    const applied: CanvasChangeSet[] = [];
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
            hasPending: () => options.hasPending ?? false,
            pendingBaseline: () => options.pendingBaseline,
        },
        acceptProjection: async (input) => {
            projections.push(input);
            if (options.projectionGate) await options.projectionGate;
            if ((options.writeStore ?? true) && input.projected.id === input.canvasId) useCanvasStore.setState((state) => ({ projects: state.projects.map((item) => (item.id === input.canvasId ? input.projected : item)) }));
            options.onProjection?.(input);
        },
    };
    return { deps, fetches, writes, projections, applied, journalCalls: () => journalCalls };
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

afterEach(() => {
    disposeCanvasEventCatchUps();
    useCanvasStore.setState({ projects: [] });
    localforage.getItem = originalGet;
    localforage.setItem = originalSet;
    localforage.removeItem = originalRemove;
    if (originalWindow === undefined) delete (globalThis as { window?: unknown }).window;
    else Object.defineProperty(globalThis, "window", { configurable: true, value: originalWindow });
});

// ===== 追赶主循环与三层水位（§2/§3.2/§4） =====

test("§3.2 after=0 初始全量投影不带 epoch；after>0 必带确认 epoch；追平才推进确认水位", async () => {
    const h = harness([pageFixture({ events: [eventFixture(1)], nextCursor: "1", eventSeq: 1, revision: 2 }), pageFixture({ events: [eventFixture(2)], nextCursor: null, eventSeq: 2, revision: 3 })]);
    await consumeCanvasEvents("canvas", h.deps);
    expect(h.fetches[0]!.query).toEqual({ after: 0 });
    expect(h.fetches[1]!.query).toEqual({ after: 1, epoch: "e1" });
    expect(h.applied).toHaveLength(2);
    expect(h.projections).toHaveLength(2);
    expect(h.writes).toEqual([{ canvasId: "canvas", documentEpoch: "e1", revision: 3, eventSeq: 2 }]);
    // 不变式（§2）：确认==目标==权威（同 epoch）；store=验收缝写入的最后一页投影。
    expect(getCanvasTargetWatermark("canvas")).toEqual({ documentEpoch: "e1", revision: 3, eventSeq: 2, observedAt: clock });
    expect(live()?.title).toBe("p2");
});

test("§3.2 三 reset 态全部走 §6 路径（epochMismatch/missingOrStale/resetRequired），确认切换为 reset DTO", async () => {
    for (const state of ["epochMismatch", "missingOrStale", "resetRequired"] as const) {
        disposeCanvasEventCatchUps("canvas");
        useCanvasStore.setState({ projects: [canvasFixture()] });
        const h = harness([pageFixture({ catchUpState: state, events: [], eventSeq: 9, revision: 9, nextCursor: null, reset: resetFixture() })]);
        await consumeCanvasEvents("canvas", h.deps);
        expect(h.projections).toHaveLength(1);
        expect(h.projections[0]!.kind).toBe("reset");
        expect(h.applied).toHaveLength(0);
        expect(h.writes).toEqual([{ canvasId: "canvas", documentEpoch: "e2", revision: 9, eventSeq: 9 }]);
        expect(h.fetches).toHaveLength(1);
    }
});

test("§6 reset 态但缺 reset 参照=服务端异常：静默退出保留确认水位", async () => {
    const h = harness([pageFixture({ catchUpState: "epochMismatch", events: [], nextCursor: null })]);
    await consumeCanvasEvents("canvas", h.deps);
    expect(h.projections).toHaveLength(0);
    expect(h.writes).toHaveLength(0);
});

test("§3.2/#12 分页中途网络失败：错误上抛、确认水位不越界；下轮自确认边界完整重追", async () => {
    const h = harness([pageFixture({ events: [eventFixture(1)], nextCursor: "1", eventSeq: 1, revision: 2 }), new Error("断网")]);
    const error = await consumeCanvasEvents("canvas", h.deps).then(
        () => undefined,
        (caught: unknown) => caught,
    );
    expect(error).toBeInstanceOf(Error);
    expect((error as Error).message).toBe("断网");
    expect(h.projections).toHaveLength(1);
    expect(h.writes).toHaveLength(0);
    // 重追：确认水位仍在旧边界（after 回退到确认值），首页重放幂等（apply 为记录型假件，编排只断言游标纪律）。
    const retry = harness([pageFixture({ events: [eventFixture(2)], nextCursor: null, eventSeq: 2, revision: 3 })], { confirm: { canvasId: "canvas", documentEpoch: "e1", revision: 2, eventSeq: 1 } });
    disposeCanvasEventCatchUps("canvas");
    await consumeCanvasEvents("canvas", retry.deps);
    expect(retry.fetches[0]!.query).toEqual({ after: 1, epoch: "e1" });
    expect(retry.writes).toEqual([{ canvasId: "canvas", documentEpoch: "e1", revision: 3, eventSeq: 2 }]);
});

test("D2-6 页数上限 50：超限让位下一触发点，确认水位不推进", async () => {
    const pages = Array.from({ length: 60 }, (_, index) => pageFixture({ events: [eventFixture(index + 1)], nextCursor: String(index + 1), eventSeq: index + 1, revision: index + 1 }));
    const h = harness(pages);
    expect(CANVAS_EVENT_CATCH_UP_PAGE_LIMIT).toBe(50);
    await consumeCanvasEvents("canvas", h.deps);
    expect(h.fetches).toHaveLength(50);
    expect(h.writes).toHaveLength(0);
});

test("§3.3 游标非单调/不可解码：保留确认水位退出（不解析防御）", async () => {
    const h = harness([pageFixture({ events: [eventFixture(6)], nextCursor: "3", eventSeq: 6, revision: 6 })], { confirm: { canvasId: "canvas", documentEpoch: "e1", revision: 5, eventSeq: 5 } });
    await consumeCanvasEvents("canvas", h.deps);
    expect(h.fetches).toHaveLength(1);
    expect(h.writes).toHaveLength(0);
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

test("§3.2 零行核对：权威 eventSeq==确认水位时等价推进（幂等核对收口）", async () => {
    const confirm: CanvasConfirmWatermark = { canvasId: "canvas", documentEpoch: "e1", revision: 5, eventSeq: 5 };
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

// ===== §2/§3.1 通知零副作用与合并批（single-flight ~40ms） =====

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

test("§2 目标水位单调：同 epoch 仅前进；epoch 变化→作废置空", async () => {
    const h = harness([pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1, revision: 1 })]);
    await consumeCanvasEvents("canvas", h.deps);
    notifyCanvasEventChange("canvas", { documentEpoch: "e1", eventSeq: 5 });
    expect(getCanvasTargetWatermark("canvas")?.eventSeq).toBe(5);
    notifyCanvasEventChange("canvas", { documentEpoch: "e1", eventSeq: 3 });
    expect(getCanvasTargetWatermark("canvas")?.eventSeq).toBe(5);
    notifyCanvasEventChange("canvas", { documentEpoch: "e2", eventSeq: 1 });
    expect(getCanvasTargetWatermark("canvas")).toBeNull();
    expect(h.fetches).toHaveLength(1);
    disposeCanvasEventCatchUps("canvas");
});

test("§3.1 未注册上下文的通知=静默忽略（初始追赶由触发点驱动）", () => {
    notifyCanvasEventChange("never-consumed", { documentEpoch: "e1", eventSeq: 3 });
    expect(getCanvasTargetWatermark("never-consumed")).toBeNull();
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

// ===== §5 ACK 匹配与重试纪律 =====

test("§5 在飞 mutationId 等值匹配=自身 ACK：不重复投影计算，事件路径只推进水位", async () => {
    const h = harness([pageFixture({ events: [eventFixture(1, { operationId: "m-1" })], nextCursor: null, eventSeq: 1, revision: 1 })], { inFlight: ["m-1"] });
    await consumeCanvasEvents("canvas", h.deps);
    expect(h.applied).toHaveLength(0);
    expect(h.projections).toHaveLength(0);
    expect(h.writes).toEqual([{ canvasId: "canvas", documentEpoch: "e1", revision: 1, eventSeq: 1 }]);
});

test("§5/D2-7 多批 sentMutationIds：早期批与在飞批 id 均等值命中不投影，未命中照常", async () => {
    const h = harness([pageFixture({ events: [eventFixture(1, { operationId: "batch-1" }), eventFixture(2, { operationId: "batch-2" }), eventFixture(3, { operationId: "other" })], nextCursor: null, eventSeq: 3, revision: 3 })], {
        inFlight: ["batch-1", "batch-2"],
    });
    await consumeCanvasEvents("canvas", h.deps);
    expect(h.applied).toHaveLength(1);
    expect(h.projections).toHaveLength(1);
    expect(h.writes).toHaveLength(1);
});

test("§5 双通道幂等：journal 已收尾（不在飞集合）的迟到事件照常收敛且水位单调", async () => {
    const h = harness([pageFixture({ events: [eventFixture(1, { operationId: "m-1" })], nextCursor: null, eventSeq: 1, revision: 1 })]);
    await consumeCanvasEvents("canvas", h.deps);
    expect(h.applied).toHaveLength(1);
    expect(h.writes).toHaveLength(1);
});

test("§2 水位单调：迟到/乱序的过期权威响应不回写确认水位", async () => {
    const h = harness([pageFixture({ events: [], eventSeq: 4, revision: 4, nextCursor: null })], { confirm: { canvasId: "canvas", documentEpoch: "e1", revision: 5, eventSeq: 5 } });
    await consumeCanvasEvents("canvas", h.deps);
    expect(h.writes).toHaveLength(0);
});

test("§5 ACK 事件与后续页组合：命中事件不投影、未命中事件照常被投影，末页统一推进确认", async () => {
    const h = harness([pageFixture({ events: [eventFixture(1, { operationId: "m-1" })], nextCursor: "1", eventSeq: 1, revision: 1 }), pageFixture({ events: [eventFixture(2)], nextCursor: null, eventSeq: 2, revision: 2 })], { inFlight: ["m-1"] });
    await consumeCanvasEvents("canvas", h.deps);
    expect(h.applied).toHaveLength(1);
    expect(h.projections).toHaveLength(1);
    expect(h.writes).toEqual([{ canvasId: "canvas", documentEpoch: "e1", revision: 2, eventSeq: 2 }]);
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

test("§7 审计点③⑤ 验收缝（含落盘时长）期间切代→确认水位零写回", async () => {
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

test("§7 审计点④ journal 交互前复查：首页验收后切代→journal 不再交互、次页不 fetch", async () => {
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

test("§7 审计点⑥ fetch 抛 AbortError：静默退出（确认水位保留）", async () => {
    const h = harness([new DOMException("aborted", "AbortError")]);
    await consumeCanvasEvents("canvas", h.deps);
    expect(h.writes).toHaveLength(0);
    expect(h.projections).toHaveLength(0);
});

// ===== §6/R13 画布删除口径 =====

test("§6/R13 404 entity_deleted=既有「云端画布已删除」口径信号（CanvasRemoteDeletedError），零写回", async () => {
    const h = harness([new ApiError("画布不存在", { status: 404, reason: "entity_deleted" })]);
    const error = await consumeCanvasEvents("canvas", h.deps).then(
        () => undefined,
        (caught: unknown) => caught,
    );
    expect(error).toBeInstanceOf(CanvasRemoteDeletedError);
    expect(h.writes).toHaveLength(0);
    expect(live()?.title).toBe("T");
});

test("§6/R13 非 entity_deleted 的 403/404 不特判（不发明 403 分支）：原样上抛", async () => {
    const h = harness([new ApiError("没有权限", { status: 403, reason: "permission_denied" })]);
    const error = await consumeCanvasEvents("canvas", h.deps).then(
        () => undefined,
        (caught: unknown) => caught,
    );
    expect(error).toBeInstanceOf(ApiError);
    expect(error).not.toBeInstanceOf(CanvasRemoteDeletedError);
    expect(h.writes).toHaveLength(0);
});

// ===== §6 reset 草稿保留（D2-9：journal 恒为草稿源） =====

test("§6/D2-9 reset 有 journal：过渡单点合并保留本地草稿+采纳远端改动，journal 不被消费清空", async () => {
    useCanvasStore.setState({ projects: [{ ...canvasFixture(), nodes: [node("a", "A"), node("b", "本地草稿B")] }] });
    const reset = resetFixture({ document: { ...canvasFixture(), nodes: [node("a", "远端A"), node("b", "B"), node("c", "远端C")] } });
    const h = harness([pageFixture({ catchUpState: "epochMismatch", events: [], eventSeq: 9, revision: 9, nextCursor: null, reset })], {
        hasPending: true,
        pendingBaseline: canvasFixture(),
    });
    await consumeCanvasEvents("canvas", h.deps);
    const projected = h.projections[0]!.projected;
    const titles = Object.fromEntries(projected.nodes.map((item) => [item.id, item.title]));
    // 未冲突本地编辑保留（mergeCanvasText：remote==base → local）；远端新增/未冲突改动被采纳。
    expect(titles).toEqual({ a: "远端A", b: "本地草稿B", c: "远端C" });
    expect(h.projections[0]!.kind).toBe("reset");
    // journal 恒为草稿源：消费只读协作钩子，无任何清空动作（钩子类型即只读）；确认切换为 reset DTO。
    expect(h.writes).toEqual([{ canvasId: "canvas", documentEpoch: "e2", revision: 9, eventSeq: 9 }]);
});

test("§6/D2-9 reset 无 journal：直接安装新基线（不动本地缓存副本），视口连续性保留", async () => {
    const viewport = { x: 9, y: 9, k: 3 };
    useCanvasStore.setState({ projects: [{ ...canvasFixture(), viewport }] });
    const h = harness([pageFixture({ catchUpState: "resetRequired", events: [], eventSeq: 9, revision: 9, nextCursor: null, reset: resetFixture({ document: { ...canvasFixture(), revision: 9 } }) })]);
    await consumeCanvasEvents("canvas", h.deps);
    const projected = h.projections[0]!.projected;
    expect(projected.nodes).toHaveLength(2);
    expect(projected.viewport).toEqual(viewport);
    expect(h.writes).toEqual([{ canvasId: "canvas", documentEpoch: "e2", revision: 9, eventSeq: 9 }]);
});

// ===== §2 确认水位持久键（scope 化 localforage，yingce: 前缀纪律） =====

test("§2 窄读写：确认水位按 scope 隔离持久；损坏值按无记录自愈", async () => {
    const watermark: CanvasConfirmWatermark = { canvasId: "canvas", documentEpoch: "e1", revision: 7, eventSeq: 7 };
    await writeCanvasEventConfirmWatermark("canvas", watermark, scope);
    expect(await readCanvasEventConfirmWatermark("canvas", scope)).toEqual(watermark);
    setActiveUserScope(`other-${scope}`);
    expect(await readCanvasEventConfirmWatermark("canvas", `other-${scope}`)).toBeNull();
    const key = `${CANVAS_EVENT_CONFIRM_WATERMARK_KEY}:user:${scope}`;
    disk.set(key, "{{{");
    expect(await readCanvasEventConfirmWatermark("canvas", scope)).toBeNull();
    expect(disk.get(key)).toBe("{{{");
});

test("§2 默认 persist=scope 化 localforage：键名登记值落盘且 scope 隔离（重载等价）", async () => {
    const h = harness([pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1, revision: 1 })]);
    const { persist: _injected, ...depsWithoutPersist } = h.deps;
    await consumeCanvasEvents("canvas", depsWithoutPersist);
    const key = `${CANVAS_EVENT_CONFIRM_WATERMARK_KEY}:user:${scope}`;
    const raw = disk.get(key);
    expect(typeof raw).toBe("string");
    expect(JSON.parse(String(raw))).toEqual({ canvas: { canvasId: "canvas", documentEpoch: "e1", revision: 1, eventSeq: 1 } });
    expect(await readCanvasEventConfirmWatermark("canvas")).toEqual({ canvasId: "canvas", documentEpoch: "e1", revision: 1, eventSeq: 1 });
    // 切 scope（#9 精神）：新账号读不到旧账号确认水位。
    setActiveUserScope(`other-${scope}`);
    expect(await readCanvasEventConfirmWatermark("canvas")).toBeNull();
});

test("§2 常量登记：确认水位键名/页数上限/通知合并批窗口", () => {
    expect(CANVAS_EVENT_CONFIRM_WATERMARK_KEY).toBe("yingce:canvas-event-confirm-watermarks");
    expect(CANVAS_EVENT_CATCH_UP_PAGE_LIMIT).toBe(50);
    expect(CANVAS_EVENT_NOTIFY_BATCH_MS).toBe(40);
});
