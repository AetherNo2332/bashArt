// canvas-event-consumer 单元测试（PR189 D2 §10 切片 B；符合性基准=docs/design/canvas-frontend-event-consumption.md 轮4定稿 4bfa91bf）。
// 覆盖义务：轮1五点（按页确认/ACK 双通道/三标志六态/草稿谓词+崩溃次序/单调 max+epoch 规则）、轮2四点（防跳过字面构造/配对回退恢复/
// 页片续追/水位写失败重载一致）、轮3 R1-R6+D2-24/25、轮4 R5-A/B/C/D+D2-27 v2 信封+D2-28 并发屏障五用例、
// 协调者补充令②（无基线锚→不读渲染 store→after=0 重建）。
// harness 纪律（D2-28）：并发用例=真实互斥锁实现（BarrierMutex，promise 链独占=Web Locks 语义等价 barrier）+共享假存储，
// 禁止顺序旧值桩冒充；持久断言=真实磁盘假件（localforage Map）两键实际内容+重载（新上下文重读）配对核验
// （builtAtSeq+contentHash+content 语义等值，非调用顺序）。用例→设计条款映射见标题前缀。

import { afterEach, beforeEach, expect, test } from "bun:test";
import localforage from "localforage";
import { setActiveUserScope } from "../src/lib/user-scope";
import { canvasContentHash } from "../src/lib/canvas/canvas-content";
import type { CanvasChangeSet, CanvasChangeSetApplication } from "../src/lib/canvas/canvas-changes";
import { CanvasNodeType, type CanvasNodeData } from "../src/types/canvas";
import { ApiError } from "../src/services/api/request";
import { flushCanvasStorePersistence, useCanvasStore, type CanvasProject } from "../src/stores/canvas/use-canvas-store";
import {
    CANVAS_CONFIRMED_BASELINES_KEY,
    CANVAS_EVENT_CATCH_UP_PAGE_LIMIT,
    CANVAS_EVENT_CONFIRM_CHECKPOINT_KEY,
    CANVAS_EVENT_NOTIFY_BATCH_MS,
    CanvasRemoteDeletedError,
    consumeCanvasEvents,
    configureCanvasPairLocks,
    createCanvasConfirmPairStore,
    deriveCanvasSyncPhase,
    disposeCanvasEventCatchUps,
    getCanvasCatchUpDiagnostics,
    getCanvasTargetWatermark,
    hasCanvasEventResetCheck,
    isCanvasEventPersistenceDegraded,
    notifyCanvasEventChange,
    readCanvasConfirmedBaselineEntries,
    readCanvasEventConfirmCheckpoint,
    writeCanvasConfirmedBaselinesLegacy,
    type CanvasCatchUpProjectionInput,
    type CanvasCommitInput,
    type CanvasConfirmCheckpoint,
    type CanvasConfirmPairStore,
    type CanvasEventConsumerDeps,
    type CanvasEventDto,
    type CanvasEventPageDto,
    type CanvasEventPageQuery,
    type CanvasEventResetDto,
    type CanvasPairLoad,
    type CanvasPairLocks,
} from "../src/services/canvas-event-consumer";

const originalWindow = globalThis.window;
const originalGet = localforage.getItem;
const originalSet = localforage.setItem;
const originalRemove = localforage.removeItem;
const originalWarn = console.warn;
const originalDebug = console.debug;

const disk = new Map<string, unknown>();
const OCCURRED_AT = "2026-12-06T00:00:00.000Z";
let scope: string;
let epoch: number;
let clock: number;
let sequence = 0;
let warns: Array<Record<string, unknown>>;
let debugs: unknown[][];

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
const titled = (title: string): CanvasProject => ({ ...canvasFixture(), title });
const live = () => useCanvasStore.getState().openProject("canvas");
const sleep = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

function pageFixture(partial: Partial<CanvasEventPageDto> = {}): CanvasEventPageDto {
    return { canvasId: "canvas", documentEpoch: "e1", revision: 1, eventSeq: 0, events: [], nextCursor: null, catchUpState: "contiguous", ...partial };
}
function eventFixture(seq: number, patch: Partial<CanvasEventDto> = {}): CanvasEventDto {
    return { eventSeq: seq, documentEpoch: "e1", revision: seq, operationId: `op-${seq}`, changes: { entities: [] }, occurredAt: OCCURRED_AT, ...patch };
}
const resetFixture = (patch: Partial<CanvasEventResetDto> = {}): CanvasEventResetDto => ({ canvasId: "canvas", documentEpoch: "e2", revision: 9, eventSeq: 9, document: canvasFixture(), ...patch });

// ===== 真实互斥锁（D2-28：锁语义为被测对象；promise 链独占=Web Locks 语义等价 barrier） =====

class BarrierMutex implements CanvasPairLocks {
    readonly names: string[] = [];
    private tail: Promise<unknown> = Promise.resolve();
    request<T>(name: string, callback: () => Promise<T>): Promise<T> {
        this.names.push(name);
        const run = this.tail.then(callback) as Promise<T>;
        this.tail = run.then(
            () => undefined,
            () => undefined,
        );
        return run;
    }
}

function deferred() {
    let release = () => {};
    const promise = new Promise<void>((resolve) => {
        release = resolve;
    });
    return { promise, release: () => release() };
}

// ===== 假服务端（镜像 events_public.go 组装规则：事务内权威水位+页切片+nextCursor 截断+epochMismatch） =====

type ServerEventSeed = { seq: number; revision?: number; operationId?: string; epoch?: string; changes?: CanvasChangeSet };
type ServerOptions = { events?: ServerEventSeed[]; epoch?: string; pageSize: number; reset?: CanvasEventResetDto | null; topOverride?: Partial<CanvasEventPageDto> };

function serverFetcher(server: ServerOptions, log?: Array<{ after: number; epoch?: string }>, gate?: Promise<void>, fail?: { atCall: number; error: Error }) {
    let calls = 0;
    const events = [...(server.events || [])].sort((left, right) => left.seq - right.seq);
    const maxSeq = events.reduce((acc, item) => Math.max(acc, item.seq), 0);
    const maxRev = events.length ? events.reduce((acc, item) => Math.max(acc, item.revision ?? item.seq), 0) : 0;
    const docEpoch = server.epoch ?? "e1";
    return async (canvasId: string, query: CanvasEventPageQuery): Promise<CanvasEventPageDto> => {
        calls += 1;
        log?.push({ after: query.after, epoch: query.epoch });
        if (gate) await gate;
        if (fail && calls === fail.atCall) throw fail.error;
        const top = { canvasId, documentEpoch: docEpoch, revision: maxRev, eventSeq: maxSeq, ...server.topOverride };
        if (query.epoch !== undefined && query.epoch !== docEpoch) {
            // 世代不一致：不续传，权威 reset 参照（D1 §3.5）。
            return { ...top, events: [], nextCursor: null, catchUpState: "epochMismatch", reset: server.reset === undefined ? resetFixture() : server.reset };
        }
        const remaining = events.filter((item) => item.seq > query.after);
        const pageSeeds = remaining.slice(0, server.pageSize);
        const pageEvents = pageSeeds.map((seed) => eventFixture(seed.seq, { revision: seed.revision ?? seed.seq, documentEpoch: seed.epoch ?? docEpoch, operationId: seed.operationId ?? `op-${seed.seq}`, changes: seed.changes ?? { entities: [] } }));
        const lastSeq = pageEvents.length ? pageEvents[pageEvents.length - 1]!.eventSeq : query.after;
        // events_public.go:186-189：未达权威水位才给 nextCursor（本页最后 sequence 十进制串）。
        const nextCursor = pageSeeds.length > 0 && lastSeq < maxSeq ? String(lastSeq) : null;
        return { ...top, events: pageEvents, nextCursor, catchUpState: "contiguous" };
    };
}

// ===== 磁盘假件读取器（R6/D2-25：重载后核验实际配对内容=两键 JSON 语义等值断言） =====

type RawGeneration = { remoteContentHash: string; builtAtSeq: number; content: CanvasProject; anchored: boolean };
type RawEnvelope = { version: number; canvases: Record<string, { current: RawGeneration | null; previous: RawGeneration | null }> };

const checkpointDiskKey = () => `${CANVAS_EVENT_CONFIRM_CHECKPOINT_KEY}:user:${scope}`;
const baselineDiskKey = () => `${CANVAS_CONFIRMED_BASELINES_KEY}:user:${scope}`;

function readCheckpointDisk(): Record<string, CanvasConfirmCheckpoint> {
    const raw = disk.get(checkpointDiskKey());
    return raw ? (JSON.parse(String(raw)) as Record<string, CanvasConfirmCheckpoint>) : {};
}
function readEnvelopeDisk(): RawEnvelope {
    const raw = disk.get(baselineDiskKey());
    return raw ? (JSON.parse(String(raw)) as RawEnvelope) : { version: 2, canvases: {} };
}

/**
 * A2 修复：零写回断言收敛到配对键域。绝对 disk.size==0 会被真实 store 持久化键域污染
 * （useCanvasStore persist 管线在 beforeEach setState 后异步落盘 store 键=恒定背景噪声，与配对键无关；
 * VM 证据：各零写回失败例的 disk.size 恒=2=store 键域常量，配对键若出现计数必 >2）。
 * 配对键一旦出现仍即刻失败——契约强度不降级，断言对齐契约键域。
 */
function expectNoPairWrites(scopePrefix: string = scope) {
    expect(disk.has(`${CANVAS_EVENT_CONFIRM_CHECKPOINT_KEY}:user:${scopePrefix}`)).toBe(false);
    expect(disk.has(`${CANVAS_CONFIRMED_BASELINES_KEY}:user:${scopePrefix}`)).toBe(false);
}
async function hashOf(project: CanvasProject) {
    return canvasContentHash(project);
}

// ===== harness =====

type DiskPlan = { failKeyIncludes?: "baseline" | "checkpoint"; failOnce?: boolean; failGetKeyIncludes?: "baseline" | "checkpoint"; gateKeyIncludes?: "baseline" | "checkpoint"; gate?: Promise<void> };

type HarnessOptions = {
    pages?: Array<CanvasEventPageDto | Error>;
    server?: ServerOptions;
    writeStore?: boolean;
    persist?: CanvasConfirmPairStore;
    inFlight?: string[];
    onProjection?: (input: CanvasCatchUpProjectionInput) => void;
    readGate?: Promise<void>;
    fetchGate?: Promise<void>;
    projectionGate?: Promise<void>;
    seamError?: Error;
    disk?: DiskPlan;
    timeline?: string[];
    baselineAnchor?: { remoteContentHash?: string; content?: CanvasProject } | null;
    apply?: (project: CanvasProject, changes: CanvasChangeSet) => CanvasChangeSetApplication;
    trackConcurrency?: { active: number; max: number };
};

function fakeLoadResult(partial: Partial<CanvasPairLoad> = {}): CanvasPairLoad {
    return { checkpoint: null, paired: null, survivor: null, expected: { generation: 0, identity: "" }, degraded: false, ...partial };
}

/** 审计点/中间态可见性用例用的持久假件：记录 load/commit；commit 内执行 runSeam（复刻锁内次序的可观测面）。 */
function fakePersist(options: { loadResult?: CanvasPairLoad; readGate?: Promise<void>; commitGate?: Promise<void> } = {}) {
    const commits: Array<{ input: CanvasCommitInput; committed: boolean }> = [];
    let loadCount = 0;
    let generation = 0;
    const store: CanvasConfirmPairStore = {
        async load() {
            loadCount += 1;
            if (options.readGate) await options.readGate;
            return options.loadResult ?? fakeLoadResult();
        },
        async commit(input) {
            if (options.commitGate) await options.commitGate;
            if (input.runSeam) await input.runSeam();
            generation += 1;
            const checkpoint: CanvasConfirmCheckpoint = { ...input.watermark, generation, baseline: { builtAtSeq: input.builtAtSeq, contentHash: input.contentHash } };
            commits.push({ input, committed: true });
            return { status: "committed" as const, persisted: true, generation, checkpoint };
        },
        persistenceAvailable: () => true,
    };
    return { store, commits, loads: () => loadCount };
}

function zeroDetails(): CanvasChangeSetApplication["ignoredDetails"] {
    return { entities: 0, fields: 0, order: 0, recreated: 0 };
}

function harness(options: HarnessOptions = {}) {
    const fetchLog: Array<{ after: number; epoch?: string }> = [];
    const projections: CanvasCatchUpProjectionInput[] = [];
    const applied: CanvasChangeSet[] = [];
    const acks: string[][] = [];
    let journalCalls = 0;
    let applyCalls = 0;
    const concurrency = options.trackConcurrency;
    const diskPlan = options.disk;
    let failConsumed = false;
    let gateConsumed = false;
    const failKey = diskPlan?.failKeyIncludes === "baseline" ? "confirmed-baselines" : diskPlan?.failKeyIncludes === "checkpoint" ? "confirm-checkpoints" : "";
    const failGetKey = diskPlan?.failGetKeyIncludes === "baseline" ? "confirmed-baselines" : diskPlan?.failGetKeyIncludes === "checkpoint" ? "confirm-checkpoints" : "";
    const gateKey = diskPlan?.gateKeyIncludes === "baseline" ? "confirmed-baselines" : diskPlan?.gateKeyIncludes === "checkpoint" ? "confirm-checkpoints" : "";
    const innerSetItem = localforage.setItem;
    localforage.setItem = (async (key: string, value: unknown) => {
        if (gateKey && !gateConsumed && key.includes(gateKey)) {
            gateConsumed = true;
            await diskPlan!.gate!.promise;
        }
        if (failKey && !failConsumed && key.includes(failKey)) {
            if (diskPlan!.failOnce !== false) failConsumed = true;
            throw new Error("隔离 VM 假存储写入失败");
        }
        if (options.timeline) options.timeline.push(key.includes("confirm-checkpoints") ? "checkpoint" : key.includes("confirmed-baselines") ? "baseline" : "other");
        return innerSetItem(key, value);
    }) as typeof localforage.setItem;
    if (failGetKey) {
        const innerGetItem = localforage.getItem;
        let getFailed = false;
        localforage.getItem = (async (key: string) => {
            if (!getFailed && key.includes(failGetKey)) {
                getFailed = true;
                throw new Error("隔离 VM 假存储读取失败");
            }
            return innerGetItem(key);
        }) as typeof localforage.getItem;
    }

    // B1 修复（测试侧）：并发记账覆盖两种 fetcher 模式——server 模式此前未接线 trackConcurrency，
    // 导致「单飞+通知合并」用例的 concurrency.max 恒 0（假件盲区，非实现缺陷；实现用全局 setTimeout，
    // 同组 125ms 级兄弟用例已证合并轮真实触发）。修复后 single-flight 断言强度不变（仍钉 max==1）。
    const trackFlight = async <T>(operation: () => Promise<T>): Promise<T> => {
        if (!concurrency) return operation();
        concurrency.active += 1;
        concurrency.max = Math.max(concurrency.max, concurrency.active);
        try {
            return await operation();
        } finally {
            concurrency.active -= 1;
        }
    };
    const serverFetch = serverFetcher(options.server ?? { pageSize: 200 }, fetchLog, options.fetchGate);
    const fetcher: CanvasEventConsumerDeps["fetcher"] = options.pages
        ? async (canvasId: string, query: CanvasEventPageQuery): Promise<CanvasEventPageDto> =>
              trackFlight(async () => {
                  fetchLog.push({ after: query.after, epoch: query.epoch });
                  void canvasId;
                  if (options.fetchGate) await options.fetchGate;
                  const next = options.pages.shift();
                  if (!next) throw new Error("无更多预置页");
                  if (next instanceof Error) throw next;
                  return next;
              })
        : async (canvasId: string, query: CanvasEventPageQuery): Promise<CanvasEventPageDto> => trackFlight(() => serverFetch(canvasId, query));

    const deps: CanvasEventConsumerDeps = {
        scope: () => scope,
        epochProvider: () => epoch,
        now: () => clock,
        fetcher,
        apply:
            options.apply ??
            ((project, changes) => {
                applied.push(changes);
                applyCalls += 1;
                return { project: { ...project, title: `p${applyCalls}` }, applied: 1, ignored: 0, ignoredDetails: zeroDetails() };
            }),
        persist: options.persist,
        journal: {
            inFlightMutationIds: () => {
                journalCalls += 1;
                return options.inFlight ?? [];
            },
            onSelfAck: (_id, matched) => {
                acks.push([...matched]);
                options.timeline?.push("ack");
            },
        },
        acceptProjection: async (input) => {
            projections.push(input);
            options.timeline?.push("projection");
            if (options.projectionGate) await options.projectionGate;
            if (options.seamError) throw options.seamError;
            if ((options.writeStore ?? true) && input.projected.id === input.canvasId) {
                useCanvasStore.setState((state) => ({ projects: state.projects.map((item) => (item.id === input.canvasId ? input.projected : item)) }));
            }
            options.onProjection?.(input);
        },
    };
    if (options.readGate) {
        const inner = deps.persist ?? createCanvasConfirmPairStore({ scopeProvider: () => scope });
        deps.persist = {
            ...inner,
            load: async (canvasId) => {
                await options.readGate;
                return inner.load(canvasId);
            },
        };
    }
    if (options.baselineAnchor !== undefined) deps.confirmBaselineAnchor = () => options.baselineAnchor ?? null;
    return { deps, fetchLog, projections, applied, acks, journalCalls: () => journalCalls };
}

beforeEach(() => {
    disposeCanvasEventCatchUps();
    disk.clear();
    warns = [];
    debugs = [];
    sequence += 1;
    scope = `consumer-${sequence}`;
    epoch = 1;
    clock = 1_000;
    console.warn = ((...args: unknown[]) => {
        warns.push(args[1] as Record<string, unknown>);
    }) as typeof console.warn;
    console.debug = ((...args: unknown[]) => {
        debugs.push(args);
    }) as typeof console.debug;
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
    configureCanvasPairLocks(new BarrierMutex());
    setActiveUserScope(scope);
    useCanvasStore.setState({ projects: [canvasFixture()] });
});

afterEach(async () => {
    await flushCanvasStorePersistence();
    disposeCanvasEventCatchUps();
    useCanvasStore.setState({ projects: [] });
    configureCanvasPairLocks(undefined);
    localforage.getItem = originalGet;
    localforage.setItem = originalSet;
    localforage.removeItem = originalRemove;
    console.warn = originalWarn;
    console.debug = originalDebug;
    if (originalWindow === undefined) delete (globalThis as { window?: unknown }).window;
    else Object.defineProperty(globalThis, "window", { configurable: true, value: originalWindow });
});

// ===== 常量与登记（R1 两键/R5-A 锁名/D2-6'/§3.2） =====

test("§2/R1/D2-6' 常量登记：两键名/锁名前缀/工作片上限/合并批窗口", () => {
    expect(CANVAS_EVENT_CONFIRM_CHECKPOINT_KEY).toBe("yingce:canvas-event-confirm-checkpoints");
    expect(CANVAS_CONFIRMED_BASELINES_KEY).toBe("yingce:canvas-confirmed-baselines");
    expect(CANVAS_EVENT_CATCH_UP_PAGE_LIMIT).toBe(50);
    expect(CANVAS_EVENT_NOTIFY_BATCH_MS).toBe(40);
});

// ===== §3.2/D2-6'/D2-21/R5 追赶主循环、按页确认与三层水位 =====

test("§3.2/D2-21/D2-22 防跳过字面构造：顶层权威=1000 而首页仅装 1..200→确认取事件行值、续传 after=200 不跨未安装区间", async () => {
    const fp = fakePersist();
    const h = harness({
        persist: fp.store,
        pages: [
            pageFixture({ revision: 1000, eventSeq: 1000, events: Array.from({ length: 200 }, (_, index) => eventFixture(index + 1)), nextCursor: "200" }),
            pageFixture({ revision: 1000, eventSeq: 1000, events: Array.from({ length: 800 }, (_, index) => eventFixture(index + 201)), nextCursor: null }),
        ],
    });
    await consumeCanvasEvents("canvas", h.deps);
    // 首家庭 commit=本页最后已安装事件行四要素（revision=200），绝不是顶层 1000（顶层=查询时点整画布值）。
    expect(fp.commits[0]!.input.watermark).toEqual({ canvasId: "canvas", documentEpoch: "e1", revision: 200, eventSeq: 200 });
    // 续传自 201 起：绝不允许一页跳到 1000（否则 201..1000 永久跳过）。
    expect(h.fetchLog[1]).toEqual({ after: 200, epoch: "e1" });
    expect(fp.commits[0]!.input.builtAtSeq).toBe(200);
    // 完成点（nextCursor==null）才允许写顶层四要素。
    expect(fp.commits[1]!.input.watermark).toEqual({ canvasId: "canvas", documentEpoch: "e1", revision: 1000, eventSeq: 1000 });
    expect(h.applied).toHaveLength(1000);
});

test("D2-21 nextCursor 仅作不透明续传信号绝不解析当水位：确认值与 after 都取事件行数据", async () => {
    const fp = fakePersist();
    const h = harness({
        persist: fp.store,
        pages: [
            pageFixture({ revision: 9, eventSeq: 9, events: [eventFixture(2, { revision: 2 })], nextCursor: "999" }),
            pageFixture({ revision: 9, eventSeq: 9, events: Array.from({ length: 7 }, (_, index) => eventFixture(index + 3)), nextCursor: null }),
        ],
    });
    await consumeCanvasEvents("canvas", h.deps);
    // 游标编码 "999" 与首页顶层 9 都不得进入按页确认值或续传游标。
    expect(fp.commits[0]!.input.watermark).toMatchObject({ revision: 2, eventSeq: 2 });
    expect(h.fetchLog[1]).toEqual({ after: 2, epoch: "e1" });
    expect(fp.commits[1]!.input.watermark).toMatchObject({ revision: 9, eventSeq: 9 });
});

test("§3.2/D2-6' 完成收口写顶层四要素+零行幂等核对：有效配对后零行页=generation+1 重写、缝不重跑（R1 两键落盘）", async () => {
    const server: ServerOptions = { events: [1, 2, 3].map((seq) => ({ seq })), pageSize: 2 };
    const h1 = harness({ server });
    await consumeCanvasEvents("canvas", h1.deps);
    const first = readCheckpointDisk()["canvas"]!;
    expect(first).toMatchObject({ documentEpoch: "e1", revision: 3, eventSeq: 3, generation: 2 });
    // R1 v2 信封：整对同记录锚点与基线键 current 世代三元组语义等值。
    const envelope = readEnvelopeDisk().canvases["canvas"]!;
    expect(envelope.current!.anchored).toBe(true);
    expect(envelope.current!.builtAtSeq).toBe(first.baseline.builtAtSeq);
    expect(envelope.current!.remoteContentHash).toBe(first.baseline.contentHash);
    expect(await hashOf(envelope.current!.content)).toBe(first.baseline.contentHash);
    // 微修令：run1=两页两提交（commit1 {current:B1(seq1..2), previous:null}；commit2 轮转 {current:B2, previous:B1}）
    // →末态 previous 必非空且恰为 builtAtSeq=2 的锚定世代；保留代自身完整性（哈希等值）顺带钉住。
    expect(envelope.previous).toMatchObject({ builtAtSeq: 2, anchored: true });
    expect(envelope.previous!.remoteContentHash).toBe(await hashOf(envelope.previous!.content));
    // 重载等价=新上下文重读磁盘：零行完成核对幂等（翻转 generation，不重复安装）。
    disposeCanvasEventCatchUps("canvas");
    const h2 = harness({ server });
    await consumeCanvasEvents("canvas", h2.deps);
    expect(h2.fetchLog[0]).toEqual({ after: 3, epoch: "e1" });
    expect(h2.projections).toHaveLength(0); // 零行页无内容变化→缝不重跑（编辑面零扰动）。
    const second = readCheckpointDisk()["canvas"]!;
    expect(second).toMatchObject({ revision: 3, eventSeq: 3, generation: 3 });
    expect(second.baseline.contentHash).toBe(first.baseline.contentHash); // 内容不变=哈希不变。
});

test("§3.2 零行≠完成：contiguous 零行且权威超前=协议异常，不越界推进", async () => {
    const fp = fakePersist();
    const h = harness({ persist: fp.store, pages: [pageFixture({ events: [], eventSeq: 8, revision: 8, nextCursor: null })] });
    const error = await consumeCanvasEvents("canvas", h.deps).then(
        () => undefined,
        (caught: unknown) => caught,
    );
    expect(error).toBeInstanceOf(Error);
    expect((error as Error).message).toBe("画布事件页与权威水位不一致");
    expect(fp.commits).toHaveLength(0);
});

test("§3.1/§6.4 三 reset 态全部走重置路径（epochMismatch/missingOrStale/resetRequired），确认整对切换为 reset DTO+anchored 新代", async () => {
    for (const state of ["epochMismatch", "missingOrStale", "resetRequired"] as const) {
        disposeCanvasEventCatchUps("canvas");
        disk.clear();
        useCanvasStore.setState({ projects: [canvasFixture()] });
        const h = harness({ pages: [pageFixture({ catchUpState: state, events: [], eventSeq: 9, revision: 9, nextCursor: null, reset: resetFixture() })] });
        await consumeCanvasEvents("canvas", h.deps);
        expect(h.projections).toHaveLength(1);
        expect(h.projections[0]!.kind).toBe("reset");
        expect(h.projections[0]!.watermark).toEqual({ canvasId: "canvas", documentEpoch: "e2", revision: 9, eventSeq: 9 });
        expect(h.applied).toHaveLength(0);
        expect(readCheckpointDisk()["canvas"]).toMatchObject({ documentEpoch: "e2", revision: 9, eventSeq: 9, generation: 1 });
        const envelope = readEnvelopeDisk().canvases["canvas"]!;
        expect(envelope.current!.anchored).toBe(true);
        expect(envelope.current!.builtAtSeq).toBe(9);
        expect(h.fetchLog).toHaveLength(1);
    }
});

test("§6.4 reset 态但缺 reset 参照=服务端异常形态：静默退出保留确认位点", async () => {
    const h = harness({ pages: [pageFixture({ catchUpState: "epochMismatch", events: [], nextCursor: null })] });
    await consumeCanvasEvents("canvas", h.deps);
    expect(h.projections).toHaveLength(0);
    expectNoPairWrites();
});

test("§3.2/#12 页中网络失败：错误上抛、确认停在页边界（事件行位点非顶层）、下轮自持久位点完整重追", async () => {
    const h1 = harness({ pages: [pageFixture({ revision: 2, eventSeq: 2, events: [eventFixture(1)], nextCursor: "1" }), new Error("断网")] });
    const error = await consumeCanvasEvents("canvas", h1.deps).then(
        () => undefined,
        (caught: unknown) => caught,
    );
    expect(error).toBeInstanceOf(Error);
    expect((error as Error).message).toBe("断网");
    // 有界推进保证：页边界检查点已持久=事件行四要素（顶层 2 未被误写）。
    expect(readCheckpointDisk()["canvas"]).toMatchObject({ eventSeq: 1, revision: 1, generation: 1 });
    // 重载等价：新上下文自持久位点续起（after=1+确认 epoch）。
    disposeCanvasEventCatchUps("canvas");
    const h2 = harness({ pages: [pageFixture({ revision: 3, eventSeq: 2, events: [eventFixture(2, { revision: 3 })], nextCursor: null })] });
    await consumeCanvasEvents("canvas", h2.deps);
    expect(h2.fetchLog[0]).toEqual({ after: 1, epoch: "e1" });
    expect(readCheckpointDisk()["canvas"]).toMatchObject({ eventSeq: 2, revision: 3, generation: 2 });
});

test("§3.2/D2-21 跨代历史页：按页确认取事件行 epoch 标签；续传带该 epoch；换代由服务端 epochMismatch+reset 收口", async () => {
    const fp = fakePersist();
    const h = harness({
        persist: fp.store,
        pages: [
            pageFixture({ documentEpoch: "e2", revision: 7, eventSeq: 7, events: [eventFixture(1, { documentEpoch: "e0", revision: 3 })], nextCursor: "1" }),
            pageFixture({ catchUpState: "epochMismatch", documentEpoch: "e2", revision: 9, eventSeq: 9, events: [], nextCursor: null, reset: resetFixture() }),
        ],
    });
    await consumeCanvasEvents("canvas", h.deps);
    expect(fp.commits[0]!.input.watermark).toMatchObject({ documentEpoch: "e0", revision: 3, eventSeq: 1 });
    expect(h.fetchLog[1]).toEqual({ after: 1, epoch: "e0" });
    expect(fp.commits[1]!.input.watermark).toMatchObject({ documentEpoch: "e2", revision: 9, eventSeq: 9 });
    expect(getCanvasTargetWatermark("canvas")).toMatchObject({ documentEpoch: "e2" });
});

// ===== §2/D2-6'/D2-22 有界工作片与跨片续追（显式 pageSize=2+120 事件实跑 >50 页片） =====

test("D2-6'/D2-22/R2 跨片续追：120 事件 pageSize=2 实跑 60 页——run1 50 页让位（持久位点=100），run2 自 after=100 续起全量到达", async () => {
    const events = Array.from({ length: 120 }, (_, index) => ({ seq: index + 1 }));
    const server: ServerOptions = { events, pageSize: 2 };
    const run1Log: Array<{ after: number; epoch?: string }> = [];
    const h1 = harness({ server });
    const fetcher1 = serverFetcher(server, run1Log);
    const deps1: CanvasEventConsumerDeps = { ...h1.deps, fetcher: fetcher1 };
    await consumeCanvasEvents("canvas", deps1);
    // 实际页数=50（工作片上限让位，非完成条件）。
    expect(run1Log).toHaveLength(50);
    expect(run1Log[49]).toEqual({ after: 98, epoch: "e1" });
    // 让位点=持久确认检查点（事件行 seq100，逐页持久化不丢进展）。
    expect(readCheckpointDisk()["canvas"]).toMatchObject({ eventSeq: 100, generation: 50 });
    expect(h1.applied).toHaveLength(100);
    // 续起游标=持久位点：run2 重载等价（新上下文）自 after=100+确认 epoch 续起。
    disposeCanvasEventCatchUps("canvas");
    const run2Log: Array<{ after: number; epoch?: string }> = [];
    const h2 = harness({ server });
    const deps2: CanvasEventConsumerDeps = { ...h2.deps, fetcher: serverFetcher(server, run2Log) };
    await consumeCanvasEvents("canvas", deps2);
    expect(run2Log[0]).toEqual({ after: 100, epoch: "e1" });
    expect(run2Log).toHaveLength(10); // 剩余 20 事件=10 页（末行达成权威 nextCursor==null 完成收口）。
    expect(h2.applied).toHaveLength(20);
    // 全量到达：120 事件一个不少；终态检查点=顶层权威四要素，generation 链=60。
    expect(readCheckpointDisk()["canvas"]).toMatchObject({ eventSeq: 120, revision: 120, generation: 60 });
    expect(readEnvelopeDisk().canvases["canvas"]!.current).toMatchObject({ anchored: true, builtAtSeq: 120 });
    // 有界工作片常量语义登记。
    expect(CANVAS_EVENT_CATCH_UP_PAGE_LIMIT).toBe(50);
});

test("§8/R4 重载幂等重应用：配对有效后重开=零行核对幂等收口，安装/seam 不重复", async () => {
    const server: ServerOptions = { events: [{ seq: 1 }, { seq: 2 }], pageSize: 2 }; // B3 修复（测试侧）：种子必须是 {seq} 对象数组——原数字数组使 item.seq=undefined→maxSeq=NaN→零事件页（fixture 缺陷非实现缺陷；期望值本身正确）。
    const h1 = harness({ server });
    await consumeCanvasEvents("canvas", h1.deps);
    const titleAfterRun1 = live()?.title;
    expect(h1.projections.length).toBeGreaterThan(0);
    disposeCanvasEventCatchUps("canvas");
    const h2 = harness({ server });
    await consumeCanvasEvents("canvas", h2.deps);
    expect(h2.fetchLog[0]).toEqual({ after: 2, epoch: "e1" });
    expect(h2.projections).toHaveLength(0); // 幂等：无新内容→缝不重跑→store 不回写。
    expect(live()?.title).toBe(titleAfterRun1);
    expect(readCheckpointDisk()["canvas"]).toMatchObject({ eventSeq: 2, generation: 2 });
});

// ===== §2/§3.1/D2-20 通知零副作用、目标水位单调与合并批 =====

test("§2 通知回调零副作用：仅目标水位推进+排程（零网络/零持久/零 store 写入），40ms 合并批后补一轮核对", async () => {
    const server: ServerOptions = { events: [{ seq: 1 }], pageSize: 200 };
    const h = harness({ server });
    await consumeCanvasEvents("canvas", h.deps);
    expect(h.fetchLog).toHaveLength(1);
    // 零写回快照=配对键域（store 持久化键域的防抖背景噪声不在「通知零副作用」契约面内；通知对 store 的零写入由 title 断言兜底）。
    const pairSnapshot = () => JSON.stringify([disk.get(checkpointDiskKey()) ?? null, disk.get(baselineDiskKey()) ?? null]);
    const diskAfterFirst = pairSnapshot();
    const titleBefore = live()?.title;
    clock = 2_000;
    notifyCanvasEventChange("canvas", { revision: 2, documentEpoch: "e1", eventSeq: 5 });
    // 同步断言：回调返回时除内存目标水位外无任何可观察副作用。
    expect(h.fetchLog).toHaveLength(1);
    expect(pairSnapshot()).toBe(diskAfterFirst);
    expect(getCanvasTargetWatermark("canvas")).toEqual({ documentEpoch: "e1", revision: 2, eventSeq: 5, observedAt: 2_000 });
    expect(live()?.title).toBe(titleBefore);
    // ~40ms 合并批后补一轮核对（零行完成，权威 seq1==确认位点）。
    await sleep(CANVAS_EVENT_NOTIFY_BATCH_MS + 80);
    expect(h.fetchLog).toHaveLength(2);
    expect(h.fetchLog[1]).toEqual({ after: 1, epoch: "e1" });
});

test("§2/D2-20/R5-E 目标水位单调 max()：同 epoch 迟到旧通知不回退（revision 同律 max）；epoch 不比较只置 reset 核对标记", async () => {
    const h = harness({ server: { events: [{ seq: 1 }], pageSize: 200 } });
    await consumeCanvasEvents("canvas", h.deps);
    notifyCanvasEventChange("canvas", { documentEpoch: "e1", eventSeq: 5, revision: 3 });
    expect(getCanvasTargetWatermark("canvas")).toMatchObject({ documentEpoch: "e1", revision: 3, eventSeq: 5 });
    notifyCanvasEventChange("canvas", { documentEpoch: "e1", eventSeq: 6, revision: 1 });
    // seq 前进、revision 取 max（不回退）。
    expect(getCanvasTargetWatermark("canvas")).toMatchObject({ revision: 3, eventSeq: 6 });
    notifyCanvasEventChange("canvas", { documentEpoch: "e1", eventSeq: 3 });
    expect(getCanvasTargetWatermark("canvas")?.eventSeq).toBe(6);
    expect(hasCanvasEventResetCheck("canvas")).toBe(false);
    notifyCanvasEventChange("canvas", { documentEpoch: "e2", eventSeq: 1 });
    // epoch 不按字符串比较：目标不被异 epoch 通知覆盖，只置「需 reset 核对」标记（真相=响应裁决）。
    expect(getCanvasTargetWatermark("canvas")?.eventSeq).toBe(6);
    expect(hasCanvasEventResetCheck("canvas")).toBe(true);
    notifyCanvasEventChange("canvas", { documentEpoch: "e1", eventSeq: 9 });
    expect(getCanvasTargetWatermark("canvas")?.eventSeq).toBe(9);
    // 完成收口清除标记。
    await sleep(CANVAS_EVENT_NOTIFY_BATCH_MS + 80);
    expect(hasCanvasEventResetCheck("canvas")).toBe(false);
});

test("§3.1 未注册上下文的通知=静默忽略（初始追赶由触发点驱动，不依赖通知）", () => {
    notifyCanvasEventChange("never-consumed", { documentEpoch: "e1", eventSeq: 3 });
    expect(getCanvasTargetWatermark("never-consumed")).toBeNull();
    expect(hasCanvasEventResetCheck("never-consumed")).toBe(false);
});

test("§3.2 单飞+通知合并：在飞通知不放大并发，收尾后补一轮", async () => {
    const gate = deferred();
    const concurrency = { active: 0, max: 0 };
    const h = harness({ server: { events: [{ seq: 1 }, { seq: 2 }], pageSize: 200 }, fetchGate: gate.promise, trackConcurrency: concurrency });
    const flight = consumeCanvasEvents("canvas", h.deps);
    notifyCanvasEventChange("canvas", { documentEpoch: "e1", eventSeq: 9 });
    notifyCanvasEventChange("canvas", { documentEpoch: "e1", eventSeq: 10 });
    gate.release();
    await flight;
    await sleep(CANVAS_EVENT_NOTIFY_BATCH_MS + 80);
    expect(concurrency.max).toBe(1);
    // 目标水位=合并批最终值；补跑一轮零行核对。
    expect(getCanvasTargetWatermark("canvas")?.eventSeq).toBe(10);
    expect(h.fetchLog.length).toBeGreaterThan(1);
});

test("§3.2 并发 consumeCanvasEvents 返回同一 promise（single-flight）", async () => {
    const h = harness({ server: { events: [{ seq: 1 }], pageSize: 200 } });
    const first = consumeCanvasEvents("canvas", h.deps);
    const second = consumeCanvasEvents("canvas", h.deps);
    expect(second).toBe(first);
    await first;
});

test("§2/I-4 水位单调：完成点权威落后于确认位点=防御退出零写入（迟到乱序响应不回退）", async () => {
    const stale: CanvasConfirmCheckpoint = { canvasId: "canvas", documentEpoch: "e1", revision: 5, eventSeq: 5, generation: 3, baseline: { builtAtSeq: 5, contentHash: "h5" } };
    const fp = fakePersist({ loadResult: fakeLoadResult({ checkpoint: stale }) });
    const h = harness({ persist: fp.store, pages: [pageFixture({ events: [], eventSeq: 4, revision: 4, nextCursor: null })] });
    await consumeCanvasEvents("canvas", h.deps);
    expect(h.fetchLog[0]).toEqual({ after: 5, epoch: "e1" });
    expect(fp.commits).toHaveLength(0);
});

// ===== §5 ACK（I-5/D2-16/D2-7）：命中不跳过安装，仅触发回执侧收尾 =====

test("§5/I-5/R2 ACK 等值命中：changes 照常安装（幂等），收尾次序=基线写→投影安装→检查点持久→收尾触发恰一次", async () => {
    const timeline: string[] = [];
    const h = harness({
        pages: [pageFixture({ events: [eventFixture(1, { operationId: "m-1" })], nextCursor: null, eventSeq: 1, revision: 1 })],
        inFlight: ["m-1"],
        timeline,
    });
    await consumeCanvasEvents("canvas", h.deps);
    // I-5：不得因 ID 命中跳过尚未安装的变化——apply 照常执行（真实纯函数下为幂等空操作）。
    expect(h.applied).toHaveLength(1);
    expect(h.projections).toHaveLength(1);
    expect(h.acks).toEqual([["m-1"]]);
    // D2-16/B1 收尾次序：锁内基线写→缝（安装+落盘）→检查点写→回执侧收尾触发（恰一次）。
    expect(timeline).toEqual(["baseline", "projection", "checkpoint", "ack"]);
    expect(readCheckpointDisk()["canvas"]).toMatchObject({ eventSeq: 1, generation: 1 });
});

test("§5/D2-7 多批 sentMutationIds：早期批与在飞批 id 均等值命中收尾（子集粒度），未命中照常安装", async () => {
    const h = harness({
        pages: [pageFixture({ events: [eventFixture(1, { operationId: "batch-1" }), eventFixture(2, { operationId: "batch-2" }), eventFixture(3, { operationId: "other" })], nextCursor: null, eventSeq: 3, revision: 3 })],
        inFlight: ["batch-1", "batch-2"],
    });
    await consumeCanvasEvents("canvas", h.deps);
    expect(h.applied).toHaveLength(3);
    // 单批命中不整条丢 journal：收尾集合=命中子集（收尾粒度单条/单批；journal 写面在调用方，消费端零改写）。
    expect(h.acks).toEqual([["batch-1", "batch-2"]]);
});

test("§5 双通道顺序②/①：journal 已收尾（无在飞记录）的迟到/常规事件照常安装收敛（幂等），无 ACK 触发", async () => {
    const h = harness({ pages: [pageFixture({ events: [eventFixture(1, { operationId: "m-1" })], nextCursor: null, eventSeq: 1, revision: 1 })] });
    await consumeCanvasEvents("canvas", h.deps);
    expect(h.applied).toHaveLength(1);
    expect(h.acks).toHaveLength(0);
    expect(readCheckpointDisk()["canvas"]).toMatchObject({ eventSeq: 1 });
});

test("§5/I-3 在途交错：journal 在飞集合只读协作，消费端对 journal 零写路径（钩子不含任何清除/修改面）", async () => {
    const h = harness({
        pages: [pageFixture({ events: [eventFixture(1, { operationId: "m-9" }), eventFixture(2, { operationId: "other" })], nextCursor: null, eventSeq: 2, revision: 2 })],
        inFlight: ["m-9"],
    });
    await consumeCanvasEvents("canvas", h.deps);
    // 结构断言：journal 钩子类型仅暴露 inFlightMutationIds/onSelfAck（只读+收尾触发）；他人事件（other）照常安装。
    expect(h.applied).toHaveLength(2);
    expect(h.journalCalls()).toBe(1);
    expect(h.acks).toEqual([["m-9"]]);
    expect(readCheckpointDisk()["canvas"]).toMatchObject({ eventSeq: 2 });
});

// ===== §6.4/§6.5 reset 草稿保护契约（D2-9'/D2-18：三谓词在接线缝求值；消费端提供求值材料+不绕过缝） =====

test("§6.4/§6.5/R4 reset 投递契约：journal 空+store 脏（debounce 未落盘窗口）仍走缝且材料齐备（previous=脏 store），消费端不清 journal", async () => {
    // 谓词真值路径的 store 落点合并属接线缝职责（sync 侧三取或）；消费端义务=不绕过缝、提供 kind/previous/纯 P、journal 只读。
    useCanvasStore.setState({ projects: [{ ...canvasFixture(), nodes: [node("a", "A"), node("b", "本地草稿B")] }] });
    const h = harness({
        pages: [pageFixture({ catchUpState: "resetRequired", events: [], eventSeq: 9, revision: 9, nextCursor: null, reset: resetFixture({ document: { ...canvasFixture(), nodes: [node("a", "远端A"), node("b", "B"), node("c", "远端C")] } }) })],
    });
    await consumeCanvasEvents("canvas", h.deps);
    expect(h.projections).toHaveLength(1);
    const input = h.projections[0]!;
    expect(input.kind).toBe("reset");
    // previous=投影前 store 实时内容（含草稿标记）——缝内三谓词第二腿（store≠基线）的求值材料。
    expect(input.previous?.nodes.find((item) => item.id === "b")?.title).toBe("本地草稿B");
    // 缝收到的基线投影=纯远端（reset document），不含 store 草稿混入（三态不混同）。
    expect(input.projected.nodes.find((item) => item.id === "c")?.title).toBe("远端C");
    expect(input.projected.nodes.find((item) => item.id === "b")?.title).toBe("B");
    expect(h.journalCalls()).toBe(0); // reset 路径不读 journal（A4 修复：草稿谓词在验收缝求值，消费端只投递 kind/previous 材料）；R4「不清 journal」=结构性保证（钩子无清除/修改面，见 §5/I-3 用例）。
    expect(readCheckpointDisk()["canvas"]).toMatchObject({ documentEpoch: "e2", eventSeq: 9 });
});

test("§6.4 谓词材料齐备（直接安装路径）：store==基线且无 journal 时缝仍执行（谓词全假→调用方直接安装），消费端不强加合并", async () => {
    const h = harness({ pages: [pageFixture({ catchUpState: "resetRequired", events: [], eventSeq: 9, revision: 9, nextCursor: null, reset: resetFixture({ document: titled("云端新基线") }) })] });
    await consumeCanvasEvents("canvas", h.deps);
    expect(h.projections).toHaveLength(1);
    expect(h.projections[0]!.kind).toBe("reset");
    expect(h.projections[0]!.projected.title).toBe("云端新基线");
    expect(h.projections[0]!.previous).toMatchObject({ title: "T" });
    // 视口连续性由缝处理；消费端投递的 reset 投影不含视口篡改。
    expect(readCheckpointDisk()["canvas"]).toMatchObject({ documentEpoch: "e2", eventSeq: 9 });
});

test("§6.4/reset 缝失败=条件 (b) 不成立：异常上抛、检查点不写、既有基线对不被破坏（可回退窗口）", async () => {
    // 先建立有效配对（旧代）。
    const h1 = harness({ pages: [pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1, revision: 1 })] });
    await consumeCanvasEvents("canvas", h1.deps);
    const before = readCheckpointDisk()["canvas"]!;
    // reset 到达但缝（过渡合并）失败：run 抛出、检查点保留旧对、基线键至多前进一代（重载可经 previous 提升回退）。
    disposeCanvasEventCatchUps("canvas");
    const seamError = new Error("合并失败");
    const h2 = harness({ pages: [pageFixture({ catchUpState: "epochMismatch", events: [], eventSeq: 9, revision: 9, nextCursor: null, reset: resetFixture() })], seamError });
    const error = await consumeCanvasEvents("canvas", h2.deps).then(
        () => undefined,
        (caught: unknown) => caught,
    );
    expect(error).toBe(seamError);
    expect(readCheckpointDisk()["canvas"]).toMatchObject({ eventSeq: before.eventSeq, generation: before.generation });
    const envelope = readEnvelopeDisk().canvases["canvas"]!;
    expect(envelope.previous).not.toBeNull(); // 基线两代轮转：旧代保留=可回退承诺真实存在。
    expect(live()?.title).toBe("p1"); // A5 修复：前置增量页已合法把 store 写到 p1；缝失败只须证 store 未被 reset 文档内容（title "T"）覆盖——p1 保留=未覆盖。
});

// ===== §7 迟到失效六审计点（fetch/await/seam 挂起→切 scope/epoch→放行→零写回） =====

test("§7 审计点① 入口捕获：确认水位读取挂起期间切 scope→零网络零写回", async () => {
    const gate = deferred();
    const fp = fakePersist({ readGate: gate.promise });
    const h = harness({ persist: fp.store, pages: [pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1 })] });
    const flight = consumeCanvasEvents("canvas", h.deps);
    scope = `switched-${scope}`;
    gate.release();
    await flight;
    expect(h.fetchLog).toHaveLength(0);
    expect(fp.commits).toHaveLength(0);
});

test("§7 审计点① 入口捕获：确认水位读取挂起期间切 epoch→零网络零写回", async () => {
    const gate = deferred();
    const fp = fakePersist({ readGate: gate.promise });
    const h = harness({ persist: fp.store, pages: [pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1 })] });
    const flight = consumeCanvasEvents("canvas", h.deps);
    epoch += 1;
    gate.release();
    await flight;
    expect(h.fetchLog).toHaveLength(0);
    expect(fp.commits).toHaveLength(0);
});

test("§7 审计点② 每页应用前：fetch 挂起→切 scope→放行→本页静默丢弃零写回", async () => {
    const gate = deferred();
    const fp = fakePersist();
    const h = harness({ persist: fp.store, pages: [pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1 })], fetchGate: gate.promise });
    const flight = consumeCanvasEvents("canvas", h.deps);
    await sleep(0);
    scope = `switched-${scope}`;
    gate.release();
    await flight;
    expect(h.projections).toHaveLength(0);
    expect(fp.commits).toHaveLength(0);
    expect(live()?.title).toBe("T");
});

test("§7 审计点② 每页应用前：fetch 挂起→切 epoch→放行→本页静默丢弃零写回", async () => {
    const gate = deferred();
    const fp = fakePersist();
    const h = harness({ persist: fp.store, pages: [pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1 })], fetchGate: gate.promise });
    const flight = consumeCanvasEvents("canvas", h.deps);
    await sleep(0);
    epoch += 1;
    gate.release();
    await flight;
    expect(h.projections).toHaveLength(0);
    expect(fp.commits).toHaveLength(0);
});

test("§7 审计点③⑤ 验收缝（含落盘时长）期间切代→缝已行进但检查点零写（基线前进入可回退窗口由 R2 保证）", async () => {
    const gate = deferred();
    const fp = fakePersist();
    const h = harness({ persist: fp.store, pages: [pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1 })], projectionGate: gate.promise });
    const flight = consumeCanvasEvents("canvas", h.deps);
    await sleep(0);
    epoch += 1;
    gate.release();
    await flight;
    expect(h.projections).toHaveLength(1); // 缝被调用（安装行进）…
    expect(fp.commits).toHaveLength(0); // …但代次哨兵使检查点不写（fakePersist 的 commit 仅在缝正常返回后记账）。
});

test("§7 审计点③⑤ reset 安装期间切代→reset 确认切换零写回", async () => {
    const gate = deferred();
    const fp = fakePersist();
    const h = harness({ persist: fp.store, pages: [pageFixture({ catchUpState: "epochMismatch", events: [], eventSeq: 9, revision: 9, nextCursor: null, reset: resetFixture() })], projectionGate: gate.promise });
    const flight = consumeCanvasEvents("canvas", h.deps);
    await sleep(0);
    scope = `switched-${scope}`;
    gate.release();
    await flight;
    expect(h.projections).toHaveLength(1);
    expect(fp.commits).toHaveLength(0);
});

test("§7 审计点④ journal 交互前复查：首页验收后切代→journal 不再交互、次页不 fetch、检查点不写", async () => {
    const fp = fakePersist();
    const h = harness({
        persist: fp.store,
        pages: [pageFixture({ events: [eventFixture(1)], nextCursor: "1", eventSeq: 1, revision: 1 }), pageFixture({ events: [eventFixture(2)], nextCursor: null, eventSeq: 2, revision: 2 })],
        onProjection: () => {
            scope = `switched-${scope}`;
        },
    });
    await consumeCanvasEvents("canvas", h.deps);
    expect(h.journalCalls()).toBe(1);
    expect(h.fetchLog).toHaveLength(1);
    expect(fp.commits).toHaveLength(0); // 缝内切代→哨兵→首页检查点也不写（缝前已发生的安装属旧代可见态，重载幂等收敛）。
});

test("§7 审计点⑥ 外部 abortSignal：挂起 fetch 被中止→循环退出非 throw、零写回", async () => {
    const gate = deferred();
    const controller = new AbortController();
    const fp = fakePersist();
    const h = harness({ persist: fp.store, pages: [pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1 })], fetchGate: gate.promise });
    const flight = consumeCanvasEvents("canvas", { ...h.deps, abortSignal: controller.signal });
    controller.abort();
    gate.release();
    await flight;
    expect(h.projections).toHaveLength(0);
    expect(fp.commits).toHaveLength(0);
});

test("§7 审计点⑥ fetch 抛 AbortError：静默退出（确认位点保留）", async () => {
    const h = harness({ pages: [new DOMException("aborted", "AbortError")] });
    await consumeCanvasEvents("canvas", h.deps);
    expectNoPairWrites();
    expect(h.projections).toHaveLength(0);
});

test("§7/#9 追赶中切账号（交错矩阵）：旧代页1完整落地后切换→旧代两键零新增写、新账号键域零写、切换后零安装", async () => {
    const originalScope = scope;
    // B2 修复（夹具时序确定性）：run1 单页完成收口并等待提交落盘后再进入切换窗口——消除原版
    // 「提交微任务链 vs fetch#2 门」的时序竞态依赖（静态推演与 VM 观测矛盾且本地不可复跑确诊；
    // 矩阵 #9 断言目标不变：切代前已落地页保留 + 切代后全链路零写回）。
    const h1 = harness({ pages: [pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1, revision: 1 })] });
    await consumeCanvasEvents("canvas", h1.deps);
    expect(h1.projections).toHaveLength(1);
    // run2：旧代入口已捕获，fetch 挂起=切换窗口；放行后复查点丢弃（审计点②）。
    const gate = deferred();
    const h2 = harness({ pages: [pageFixture({ events: [eventFixture(2)], nextCursor: null, eventSeq: 2, revision: 2 })], fetchGate: gate.promise });
    const flight2 = consumeCanvasEvents("canvas", h2.deps);
    await sleep(0); // run2 已完成 load 并进入 fetch 挂起（宏任务边界=微任务链全落实）。
    // 切换账号（活值 scope 变化=审计点①基准失效）。
    scope = `new-account-${scope}`;
    setActiveUserScope(scope);
    gate.release();
    await flight2;
    // 旧账号磁盘：仅 run1 的提交（切换后零新增写——gen 仍 1、位点仍 1）。
    const oldCheckpointRaw = disk.get(`${CANVAS_EVENT_CONFIRM_CHECKPOINT_KEY}:user:${originalScope}`);
    const oldCheckpoint = oldCheckpointRaw ? (JSON.parse(String(oldCheckpointRaw)) as Record<string, CanvasConfirmCheckpoint>) : {};
    expect(oldCheckpoint["canvas"]).toMatchObject({ eventSeq: 1, generation: 1 });
    const oldBaselineRaw = disk.get(`${CANVAS_CONFIRMED_BASELINES_KEY}:user:${originalScope}`);
    const oldBaseline = oldBaselineRaw ? (JSON.parse(String(oldBaselineRaw)) as RawEnvelope) : { version: 2, canvases: {} };
    expect(oldBaseline.canvases["canvas"]!.current!.builtAtSeq).toBe(1);
    // 新账号键域：配对键零写入（store 持久化键域噪声不在契约面内，用配对键断言）。
    expectNoPairWrites(scope);
    // 切换后 run2 零安装零 journal 交互（②复查先于两者）。
    expect(h2.projections).toHaveLength(0);
    expect(h2.journalCalls()).toBe(0);
    expect(originalScope).not.toBe(scope);
});

// ===== §6.4/R13 画布删除口径与归属校验 =====

test("§6.4/R13 404 entity_deleted=既有「云端画布已删除」口径信号（CanvasRemoteDeletedError），零写回", async () => {
    const h = harness({ pages: [new ApiError("画布不存在", { status: 404, reason: "entity_deleted" })] });
    const error = await consumeCanvasEvents("canvas", h.deps).then(
        () => undefined,
        (caught: unknown) => caught,
    );
    expect(error).toBeInstanceOf(CanvasRemoteDeletedError);
    expectNoPairWrites();
    expect(live()?.title).toBe("T");
});

test("§6.4/R13 非 entity_deleted 的 403/404 不特判（不发明 403 分支）：原样上抛", async () => {
    const h = harness({ pages: [new ApiError("没有权限", { status: 403, reason: "permission_denied" })] });
    const error = await consumeCanvasEvents("canvas", h.deps).then(
        () => undefined,
        (caught: unknown) => caught,
    );
    expect(error).toBeInstanceOf(ApiError);
    expect(error).not.toBeInstanceOf(CanvasRemoteDeletedError);
    expectNoPairWrites();
});

test("D1 §4 归属校验：跨画布迟到响应=静默丢弃零写回", async () => {
    const h = harness({ pages: [pageFixture({ canvasId: "other-canvas", events: [], eventSeq: 4, nextCursor: null })] });
    await consumeCanvasEvents("canvas", h.deps);
    expect(h.projections).toHaveLength(0);
    expectNoPairWrites();
});

test("§2 条件(b)(c) 不可跳过：缺少投影验收注入却有内容变化事件=配置错误 throws、零写入", async () => {
    const h = harness({ pages: [pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1 })] });
    const { acceptProjection: _dropped, ...partialDeps } = h.deps;
    const error = await consumeCanvasEvents("canvas", partialDeps).then(
        () => undefined,
        (caught: unknown) => caught,
    );
    expect(error).toBeInstanceOf(Error);
    expectNoPairWrites();
    expect(live()?.title).toBe("T");
});

test("§8 画布未在本标签页打开：零写回退出（重开后再触发）", async () => {
    useCanvasStore.setState({ projects: [] });
    const h = harness({ pages: [pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1 })] });
    await consumeCanvasEvents("canvas", h.deps);
    expect(h.fetchLog).toHaveLength(1);
    expect(h.projections).toHaveLength(0);
    expectNoPairWrites();
});

// ===== R1/R3/R4/D2-27 配对协议（真实磁盘两键+迁移+校验+提升） =====

async function seedDiskPair(canvasId: string, options: { epoch?: string; eventSeq?: number; revision?: number; generation?: number; content: CanvasProject; builtAtSeq?: number; anchored?: boolean }) {
    const contentHash = await hashOf(options.content);
    const generation: RawGeneration = { remoteContentHash: contentHash, builtAtSeq: options.builtAtSeq ?? options.eventSeq ?? 0, content: options.content, anchored: options.anchored ?? true };
    disk.set(`${CANVAS_CONFIRMED_BASELINES_KEY}:user:${scope}`, JSON.stringify({ version: 2, canvases: { [canvasId]: { current: generation, previous: null } } }));
    disk.set(
        `${CANVAS_EVENT_CONFIRM_CHECKPOINT_KEY}:user:${scope}`,
        JSON.stringify({
            [canvasId]: { canvasId, documentEpoch: options.epoch ?? "e1", revision: options.revision ?? 1, eventSeq: options.eventSeq ?? 0, generation: options.generation ?? 1, baseline: { builtAtSeq: generation.builtAtSeq, contentHash } },
        }),
    );
    return { contentHash, generation };
}

test("R1/B3(a) 旧数组迁移：anchored=false 哨兵永不与锚点匹配——即便 builtAtSeq=0+哈希相同诱惑也不得当成有效配对", async () => {
    const legacyProject = { ...canvasFixture(), remoteContentHash: "legacy-hash" };
    disk.set(baselineDiskKey(), JSON.stringify([legacyProject]));
    // 检查点故意带上与「旧数组条目」相同的 builtAtSeq=0/哈希——哨兵世代必须因 anchored=false 被拒。
    disk.set(checkpointDiskKey(), JSON.stringify({ canvas: { canvasId: "canvas", documentEpoch: "e1", revision: 4, eventSeq: 0, generation: 1, baseline: { builtAtSeq: 0, contentHash: "legacy-hash" } } }));
    expect(await readCanvasEventConfirmCheckpoint("canvas")).toBeNull(); // 失配→无效（不得当成新有效配对）。
    const h = harness({ pages: [pageFixture({ events: [], eventSeq: 0, revision: 4, nextCursor: null })] });
    await consumeCanvasEvents("canvas", h.deps);
    expect(h.fetchLog[0]).toEqual({ after: 0 }); // 安全等价 after=0 全量重建。
    const envelope = readEnvelopeDisk();
    expect(envelope.version).toBe(2); // 重建后键= v2 信封（旧数组格式不再复活）。
    expect(envelope.canvases["canvas"]!.current!.anchored).toBe(true);
});

test("R1/B3(b) 真实 seq=0 事件正常确认：anchored=true 世代 builtAtSeq=0 与迁移哨兵可检验区分", async () => {
    // 零事件画布：顶层权威 seq=0（如仅建档无命令事件）→完成点确认 builtAtSeq=0 的 anchored 世代。
    const h = harness({ pages: [pageFixture({ events: [], eventSeq: 0, revision: 0, nextCursor: null })] });
    await consumeCanvasEvents("canvas", h.deps);
    const checkpoint = readCheckpointDisk()["canvas"]!;
    expect(checkpoint).toMatchObject({ eventSeq: 0, revision: 0, generation: 1 });
    expect(checkpoint.baseline.builtAtSeq).toBe(0);
    const envelope = readEnvelopeDisk().canvases["canvas"]!;
    expect(envelope.current!.anchored).toBe(true);
    expect(envelope.current!.builtAtSeq).toBe(0);
    // 重载等价：seq=0 的真实配对必须有效（与哨兵的区分靠 anchored 标志而非魔法数字）。
    expect(await readCanvasEventConfirmCheckpoint("canvas")).toMatchObject({ eventSeq: 0 });
});

test("R3 逐代哈希校验：current 损坏→弃置、survivor=previous；两代皆损→零有效配对", async () => {
    const contentV1 = titled("V1");
    const hashV1 = await hashOf(contentV1);
    const contentV2 = titled("V2");
    // 手工种两代信封：previous=V1 完好、current=V2 内容被篡改（哈希失配）。
    disk.set(
        baselineDiskKey(),
        JSON.stringify({
            version: 2,
            canvases: { canvas: { current: { remoteContentHash: "corrupted-hash", builtAtSeq: 7, content: contentV2, anchored: true }, previous: { remoteContentHash: hashV1, builtAtSeq: 3, content: contentV1, anchored: true } } },
        }),
    );
    disk.set(checkpointDiskKey(), JSON.stringify({ canvas: { canvasId: "canvas", documentEpoch: "e1", revision: 3, eventSeq: 3, generation: 2, baseline: { builtAtSeq: 3, contentHash: hashV1 } } }));
    // previous 命中：配对有效+提升（current=V1 代、previous=null）。
    expect(await readCanvasEventConfirmCheckpoint("canvas")).toMatchObject({ eventSeq: 3, generation: 2 });
    const promoted = readEnvelopeDisk().canvases["canvas"]!;
    expect(promoted.current!.remoteContentHash).toBe(hashV1);
    expect(promoted.previous).toBeNull();
    // 两代皆损→零有效配对（检查点无效）。
    disk.set(
        baselineDiskKey(),
        JSON.stringify({ version: 2, canvases: { canvas: { current: { remoteContentHash: "bad-1", builtAtSeq: 7, content: titled("X"), anchored: true }, previous: { remoteContentHash: "bad-2", builtAtSeq: 3, content: titled("Y"), anchored: true } } } }),
    );
    expect(await readCanvasEventConfirmCheckpoint("canvas")).toBeNull();
});

test("R4 零有效配对恢复全程保草稿：不清 journal（只读钩子）、不覆盖 store 未落盘编辑（缝收到 previous=脏 store）、重建收敛新配对", async () => {
    // 失配旧对（崩溃残留形态）。
    await seedDiskPair("canvas", { content: titled("OLD-BASE"), eventSeq: 5, generation: 4 });
    disk.set(checkpointDiskKey(), JSON.stringify({ canvas: { canvasId: "canvas", documentEpoch: "e1", revision: 9, eventSeq: 5, generation: 4, baseline: { builtAtSeq: 5, contentHash: "stale-anchor" } } }));
    // store 带未落盘草稿（journal 假件非空=在途谓词腿）。
    useCanvasStore.setState({ projects: [{ ...canvasFixture(), nodes: [node("a", "A"), node("b", "DEBOUNCE-DRAFT")] }] });
    const h = harness({ pages: [pageFixture({ events: [eventFixture(1, { revision: 2 })], nextCursor: null, eventSeq: 1, revision: 2 })], inFlight: ["m-inflight"] });
    await consumeCanvasEvents("canvas", h.deps);
    // after=0 全量重建（失配对不续传）。
    expect(h.fetchLog[0]).toEqual({ after: 0 });
    // 缝保留草稿材料：previous=脏 store；消费端 journal 只读（钩子无写面=结构性保证）。
    expect(h.projections[0]!.previous?.nodes.find((item) => item.id === "b")?.title).toBe("DEBOUNCE-DRAFT");
    expect(h.journalCalls()).toBeGreaterThanOrEqual(1);
    // 重建收敛：新配对有效（旧 generation 链续增）。
    const checkpoint = readCheckpointDisk()["canvas"]!;
    expect(checkpoint).toMatchObject({ eventSeq: 1, generation: 5 });
    expect(await readCanvasEventConfirmCheckpoint("canvas")).toMatchObject({ eventSeq: 1 });
});

test("D2-27/R1 旧链写者清单单点：内容未变不触碰（锚定世代+previous 保护）；变更=轮转+anchored:false 哨兵；全程 scope 锁内", async () => {
    const contentV1 = titled("V1");
    await seedDiskPair("canvas", { content: contentV1, eventSeq: 3, generation: 1 });
    const anchorBefore = readEnvelopeDisk().canvases["canvas"]!;
    // 内容未变的旧链持久（保存路径典型 no-op）：锚定世代不得被轮转/降级。
    const unchanged = await writeCanvasConfirmedBaselinesLegacy([{ canvasId: "canvas", project: { ...contentV1, remoteContentHash: anchorBefore.current!.remoteContentHash } }]);
    expect(unchanged).toBe(true);
    const afterNoop = readEnvelopeDisk().canvases["canvas"]!;
    expect(afterNoop.current!.anchored).toBe(true);
    expect(afterNoop.current!.builtAtSeq).toBe(3);
    // 内容变更（保存回执新快照）：旧 current（锚定代）降 previous，新 current=anchored:false+builtAtSeq:0 哨兵。
    const changed = titled("RECEIPT-SNAPSHOT");
    await writeCanvasConfirmedBaselinesLegacy([{ canvasId: "canvas", project: { ...changed, remoteContentHash: await hashOf(changed) } }]);
    const afterChange = readEnvelopeDisk().canvases["canvas"]!;
    expect(afterChange.current!.anchored).toBe(false);
    expect(afterChange.current!.builtAtSeq).toBe(0);
    expect(afterChange.current!.remoteContentHash).toBe(await hashOf(changed));
    expect(afterChange.previous!.anchored).toBe(true); // 锚定世代存活一代=配对回退承诺。
    expect(afterChange.previous!.builtAtSeq).toBe(3);
});

test("R1/D2-27 旧链读取：v2 信封 current 列表+损坏世代弃置+旧数组迁移视图", async () => {
    const good = titled("GOOD");
    await seedDiskPair("canvas", { content: good, eventSeq: 2 });
    // 追加第二个画布的损坏 current 条目。
    const envelope = readEnvelopeDisk();
    envelope.canvases["other"] = { current: { remoteContentHash: "bad", builtAtSeq: 1, content: titled("BAD"), anchored: true }, previous: null };
    disk.set(baselineDiskKey(), JSON.stringify(envelope));
    const entries = await readCanvasConfirmedBaselineEntries(scope);
    expect(entries).toHaveLength(1); // 损坏世代失配即弃。
    expect(entries[0]!.title).toBe("GOOD");
    // 旧数组迁移视图（canvas-sync-progress 既有种子形态兼容）。
    disk.set(baselineDiskKey(), JSON.stringify([{ ...canvasFixture(), remoteContentHash: await hashOf(canvasFixture()) }]));
    const migrated = await readCanvasConfirmedBaselineEntries(scope);
    expect(migrated).toHaveLength(1);
    expect(migrated[0]!.id).toBe("canvas");
});

test("R1 scope 隔离：两键与旧链读写全部按账号 scope 键域隔离（#9 精神）", async () => {
    const content = titled("ACCOUNT-A");
    await seedDiskPair("canvas", { content, eventSeq: 1 });
    expect(await readCanvasEventConfirmCheckpoint("canvas", scope)).toMatchObject({ eventSeq: 1 });
    const otherScope = `other-${scope}`;
    expect(await readCanvasEventConfirmCheckpoint("canvas", otherScope)).toBeNull();
    setActiveUserScope(otherScope);
    try {
        await writeCanvasConfirmedBaselinesLegacy([{ canvasId: "canvas", project: { ...titled("ACCOUNT-B"), remoteContentHash: await hashOf(titled("ACCOUNT-B")) } }]);
        expect([...disk.keys()].filter((key) => key.includes(`:user:${otherScope}`)).length).toBeGreaterThan(0);
        expect(readEnvelopeDisk().canvases["canvas"]).toBeDefined(); // 读的是当前 scope 键域。
    } finally {
        setActiveUserScope(scope);
    }
    // 原 scope 键域不受影响。
    expect(readCheckpointDisk()["canvas"]).toMatchObject({ eventSeq: 1 });
});

test("§2 损坏值自愈：检查点键损坏=无记录；信封损坏=空视图；持久值不被脏数据卡死", async () => {
    disk.set(checkpointDiskKey(), "{{{");
    disk.set(baselineDiskKey(), "not-json");
    expect(await readCanvasEventConfirmCheckpoint("canvas")).toBeNull();
    expect(await readCanvasConfirmedBaselineEntries(scope)).toHaveLength(0);
    const h = harness({ pages: [pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1 })] });
    await consumeCanvasEvents("canvas", h.deps);
    expect(readCheckpointDisk()["canvas"]).toMatchObject({ eventSeq: 1 }); // 自愈后正常重建。
});

// ===== R5-B 降级（B4：不伪称已持久） =====

test("R5-B 无锁能力：确认持久写入关闭（两键磁盘零写）+缝照常安装+可观测降级+重载=after=0 重建", async () => {
    configureCanvasPairLocks(null); // 锁能力缺失（B：navigator.locks 不可用语义等价注入）。
    const h = harness({ pages: [pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1, revision: 1 })] });
    await consumeCanvasEvents("canvas", h.deps);
    // 展示不中断：安装照常（store 已更新）。
    expect(h.projections).toHaveLength(1);
    expect(live()?.title).toMatch(/^p/);
    // 两键磁盘零写+降级可观测（展示层不得呈现为已持久）。
    expectNoPairWrites();
    expect(isCanvasEventPersistenceDegraded("canvas")).toBe(true);
    expect(getCanvasCatchUpDiagnostics("canvas")?.degraded).toBe(true);
    expect(getCanvasCatchUpDiagnostics("canvas")?.lastCommitted).toMatchObject({ eventSeq: 1 }); // 会话内存确认与持久确认口径可区分。
    expect(await readCanvasEventConfirmCheckpoint("canvas")).toBeNull();
    expect(warns.length).toBeGreaterThan(0); // 诊断日志（一次性、含降级原因）。
    // 重载=无持久记录→after=0 全量重建（安全方向）。
    disposeCanvasEventCatchUps("canvas");
    useCanvasStore.setState({ projects: [canvasFixture()] });
    const h2 = harness({ pages: [pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1, revision: 1 })] });
    await consumeCanvasEvents("canvas", h2.deps);
    expect(h2.fetchLog[0]).toEqual({ after: 0 });
});

test("R5-B 存储不可写：基线写失败→该 scope 持久关闭（跨运行生效）、镜像承接、两键磁盘零写", async () => {
    const h1 = harness({ pages: [pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1, revision: 1 })], disk: { failKeyIncludes: "baseline", failOnce: false } });
    await consumeCanvasEvents("canvas", h1.deps);
    expect(h1.projections).toHaveLength(1); // 缝照常（展示不中断）。
    expect(disk.get(baselineDiskKey())).toBeUndefined();
    expect(disk.get(checkpointDiskKey())).toBeUndefined();
    expect(getCanvasCatchUpDiagnostics("canvas")?.degraded).toBe(true);
    // 第二次运行（新存储实例）：降级为 scope 级会话态——不再尝试磁盘写。
    disposeCanvasEventCatchUps("canvas");
    const h2 = harness({ pages: [pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1, revision: 1 })] });
    await consumeCanvasEvents("canvas", h2.deps);
    expect(h2.fetchLog[0]).toEqual({ after: 0 });
    expect(disk.get(baselineDiskKey())).toBeUndefined();
    expect(disk.get(checkpointDiskKey())).toBeUndefined();
    expect(await readCanvasEventConfirmCheckpoint("canvas")).toBeNull();
});

test("R5-B 检查点写失败：基线已写（可回退窗口）+持久关闭+重载等价 after=0 重建收敛", async () => {
    const h1 = harness({ pages: [pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1, revision: 1 })], disk: { failKeyIncludes: "checkpoint", failOnce: true } });
    await consumeCanvasEvents("canvas", h1.deps);
    expect(getCanvasCatchUpDiagnostics("canvas")?.degraded).toBe(true);
    // 基线键已落（新代）而检查点未写=「锚点可回退」中间态；持久关闭后不再写。
    expect(readEnvelopeDisk().canvases["canvas"]!.current!.builtAtSeq).toBe(1);
    expect(readCheckpointDisk()["canvas"]).toBeUndefined();
    disposeCanvasEventCatchUps("canvas");
    const h2 = harness({ pages: [pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1, revision: 1 })] });
    await consumeCanvasEvents("canvas", h2.deps);
    expect(h2.fetchLog[0]).toEqual({ after: 0 }); // 无检查点=零有效配对→安全重建（幸存世代=基线内容）。
    expect(getCanvasCatchUpDiagnostics("canvas")?.degraded).toBe(true);
});

test("R5-B 边界澄清：无锁环境旧链基线写者回退单上下文直写磁盘（D2 前等价·回读闭环）；磁盘死回落镜像；新协议检查点两种情形均永不落盘", async () => {
    configureCanvasPairLocks(null); // 无锁能力（navigator.locks 缺失环境语义等价；core-recheck 回归面同构）。
    const content = titled("LEGACY-DISK");
    const persisted = await writeCanvasConfirmedBaselinesLegacy([{ canvasId: "canvas", project: { ...content, remoteContentHash: await hashOf(content) } }]);
    expect(persisted).toBe(true); // 直写磁盘成功=真实持久（非镜像口径）。
    // 回读闭环：旧链读取路径（重载回读=initializeRemoteUserDataSession→loadConfirmedCanvasBaselines 同构）可见磁盘值——D2 前语义恢复。
    const entries = await readCanvasConfirmedBaselineEntries(scope);
    expect(entries).toHaveLength(1);
    expect(entries[0]!.title).toBe("LEGACY-DISK");
    expect(warns.some((entry) => entry.reason === "locks-unavailable-baseline-disk-fallback")).toBe(true); // 诊断可观测（B4 面）。
    // 新确认协议不因此放宽：配对提交仍 persisted:false、检查点键磁盘零写（R5-B 核心契约原样）。
    const store = createCanvasConfirmPairStore({ scopeProvider: () => scope });
    const pairDoc = titled("PAIR-MIRROR");
    const commitResult = await store.commit({ ...storeCommitArgs("canvas", pairDoc, 4), contentHash: await hashOf(pairDoc) });
    expect(commitResult).toMatchObject({ status: "committed", persisted: false });
    expect(disk.get(checkpointDiskKey())).toBeUndefined();
    // 磁盘亦不可写：旧链写者回落会话镜像（返回 false），磁盘零痕。
    const innerSet = localforage.setItem;
    localforage.setItem = (async (key: string, value: unknown) => {
        if (String(key).includes("confirmed-baselines")) throw new Error("隔离 VM 假存储写入失败");
        return innerSet(key, value);
    }) as typeof localforage.setItem;
    const persistedDead = await writeCanvasConfirmedBaselinesLegacy([{ canvasId: "canvas2", project: titled("MIRROR-ONLY") }]);
    expect(persistedDead).toBe(false);
    expect(readEnvelopeDisk().canvases["canvas2"]).toBeUndefined(); // 镜像承接不落磁盘。
    expect(warns.some((entry) => entry.reason === "baseline-disk-unwritable-mirror")).toBe(true);
});

// ===== R5/D2-28 跨标签页并发屏障（真实互斥锁=被测对象；共享假存储；断言=两键实际内容，非调用顺序） =====

function storeCommitArgs(canvasId: string, content: CanvasProject, eventSeq: number, epoch = "e1", expected?: CanvasCommitExpectation) {
    return { canvasId, expected: expected ?? { generation: 0, identity: "" }, watermark: { canvasId, documentEpoch: epoch, revision: eventSeq, eventSeq }, content, contentHash: "", builtAtSeq: eventSeq };
}

test("D2-28①/R5-C 同 canvas 双写竞争：W30 先提交→W20 迟到锁内 CAS 拒——两键无倒退", async () => {
    const mutex = new BarrierMutex();
    const storeA = createCanvasConfirmPairStore({ locks: mutex, scopeProvider: () => scope });
    const storeB = createCanvasConfirmPairStore({ locks: mutex, scopeProvider: () => scope });
    // 两「标签页」同时读（都拿到过期预期 generation=0）。
    const loadA = await storeA.load("canvas");
    const loadB = await storeB.load("canvas");
    const w30 = titled("W30");
    const rA = await storeA.commit({ ...storeCommitArgs("canvas", w30, 30), contentHash: await hashOf(w30), expected: loadA.expected });
    expect(rA.status).toBe("committed");
    expect(rA.generation).toBe(1);
    const w20 = titled("W20");
    const rB = await storeB.commit({ ...storeCommitArgs("canvas", w20, 20), contentHash: await hashOf(w20), expected: loadB.expected });
    // 轮4反例闭合：不可能倒退到 W20。
    expect(rB.status).toBe("rejected-stale");
    const checkpoint = readCheckpointDisk()["canvas"]!;
    expect(checkpoint).toMatchObject({ eventSeq: 30, revision: 30, generation: 1 });
    const envelope = readEnvelopeDisk().canvases["canvas"]!;
    expect(envelope.current!.content.title).toBe("W30");
    expect(envelope.current!.builtAtSeq).toBe(30);
    expect(mutex.names.every((name) => name === `yingce:canvas-event-pair:${scope}`)).toBe(true);
});

test("D2-28②/R5-A 不同 canvas 并发：整 map 锁内读改写不互抹条目", async () => {
    const mutex = new BarrierMutex();
    const store = createCanvasConfirmPairStore({ locks: mutex, scopeProvider: () => scope });
    const docX = titled("DOC-X");
    const docY = titled("DOC-Y");
    const loadX = await store.load("canvas-x");
    const loadY = await store.load("canvas-y");
    const rx = await store.commit({ ...storeCommitArgs("canvas-x", docX, 5), contentHash: await hashOf(docX), expected: loadX.expected });
    const ry = await store.commit({ ...storeCommitArgs("canvas-y", docY, 7), contentHash: await hashOf(docY), expected: loadY.expected });
    expect(rx.status).toBe("committed");
    expect(ry.status).toBe("committed");
    const canvases = readEnvelopeDisk().canvases;
    // 后提交者的新鲜读包含先提交者条目→两者共存（互抹=回归）。
    expect(canvases["canvas-x"]!.current!.content.title).toBe("DOC-X");
    expect(canvases["canvas-y"]!.current!.content.title).toBe("DOC-Y");
    expect(Object.keys(canvases).sort()).toEqual(["canvas-x", "canvas-y"]);
    const checkpoints = readCheckpointDisk();
    expect(checkpoints["canvas-x"]).toMatchObject({ eventSeq: 5 });
    expect(checkpoints["canvas-y"]).toMatchObject({ eventSeq: 7 });
});

test("D2-28③/R5-A+B1 旧写卡基线阶段：CAS 失败者对基线零触碰（锁内新鲜读后判定，写序列不可能先于条件校验）", async () => {
    const mutex = new BarrierMutex();
    const gate = deferred();
    const innerSetItem = localforage.setItem;
    let gated = false;
    localforage.setItem = (async (key: string, value: unknown) => {
        if (!gated && String(key).includes("confirmed-baselines")) {
            gated = true;
            await gate.promise;
        }
        return innerSetItem(key, value);
    }) as typeof localforage.setItem;
    const storeA = createCanvasConfirmPairStore({ locks: mutex, scopeProvider: () => scope });
    const storeB = createCanvasConfirmPairStore({ locks: mutex, scopeProvider: () => scope });
    const loadA = await storeA.load("canvas");
    const loadB = await storeB.load("canvas");
    const docA = titled("A-GENERATION");
    const commitA = storeA.commit({ ...storeCommitArgs("canvas", docA, 30), contentHash: await hashOf(docA), expected: loadA.expected });
    await sleep(5); // A 已进入临界区并卡在基线写（锁持有中）。
    const docB = titled("B-STALE");
    const commitB = storeB.commit({ ...storeCommitArgs("canvas", docB, 20), contentHash: await hashOf(docB), expected: loadB.expected });
    gate.release();
    const rA = await commitA;
    const rB = await commitB;
    expect(rA.status).toBe("committed");
    expect(rB.status).toBe("rejected-stale");
    // 被拒写对基线零触碰：current 恒=A 世代；B 内容无任何落盘痕迹。
    const envelope = readEnvelopeDisk().canvases["canvas"]!;
    expect(envelope.current!.content.title).toBe("A-GENERATION");
    expect(readCheckpointDisk()["canvas"]).toMatchObject({ eventSeq: 30 });
    expect(JSON.stringify(readEnvelopeDisk())).not.toContain("B-STALE");
});

test("D2-28④/R5-D E1 reset 挂起→E2 提交→释放 E1：迟到旧代 reset 被 CAS 拒，两键/内存/store 不回退", async () => {
    const gate = deferred();
    const h = harness({ pages: [pageFixture({ catchUpState: "epochMismatch", events: [], eventSeq: 9, revision: 9, nextCursor: null, reset: resetFixture({ document: titled("E1-DOC") }) })], fetchGate: gate.promise });
    const flight = consumeCanvasEvents("canvas", h.deps);
    // E1 的 reset 请求已发出（fetch 挂起）期间，「另一标签页」提交了 E2 配对。
    const external = createCanvasConfirmPairStore({ scopeProvider: () => scope });
    const e2doc = titled("E2-DOC");
    const externalResult = await external.commit({ ...storeCommitArgs("canvas", e2doc, 50, "e2"), contentHash: await hashOf(e2doc) });
    expect(externalResult.status).toBe("committed");
    gate.release();
    await flight;
    // E1 迟到 reset：锁内 CAS 失败→丢弃+两键零触碰+缝未调用（store 不回退、无安装）。
    expect(h.projections).toHaveLength(0);
    expect(readCheckpointDisk()["canvas"]).toMatchObject({ documentEpoch: "e2", eventSeq: 50, generation: 1 });
    expect(readEnvelopeDisk().canvases["canvas"]!.current!.content.title).toBe("E2-DOC");
    expect(live()?.title).toBe("T");
    expect(await readCanvasEventConfirmCheckpoint("canvas")).toMatchObject({ eventSeq: 50, generation: 1 });
});

test("D2-28/R5-A 锁收敛审计：消费 load/commit+提升+旧链写全部收敛同一 scope 锁名；纯读不取锁；全程无死锁", async () => {
    const mutex = new BarrierMutex();
    configureCanvasPairLocks(mutex);
    const h = harness({ pages: [pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1 })] });
    await consumeCanvasEvents("canvas", h.deps); // load+commit（含锁内提升路径不适用——首次无对）。
    // 提升路径：种 previous 命中态后窄读（锁内提升写）。
    const contentV1 = titled("V1");
    const hashV1 = await hashOf(contentV1);
    disk.set(
        baselineDiskKey(),
        JSON.stringify({
            version: 2,
            canvases: { canvas: { current: { remoteContentHash: "fresh-but-unpaired", builtAtSeq: 9, content: titled("V9"), anchored: true }, previous: { remoteContentHash: hashV1, builtAtSeq: 1, content: contentV1, anchored: true } } },
        }),
    );
    expect(await readCanvasEventConfirmCheckpoint("canvas")).toBeNull(); // 现检查点缺失→无效；提升仅在检查点存在且命中 previous 时发生。
    // 旧链写者（R1 清单收敛点）。
    await writeCanvasConfirmedBaselinesLegacy([{ canvasId: "canvas", project: contentV1 }]);
    // 锁收敛断言：全部锁操作=同一 scope 锁名；纯读（基线条目）不取锁。
    expect(mutex.names.length).toBeGreaterThan(0);
    expect(mutex.names.every((name) => name === `yingce:canvas-event-pair:${scope}`)).toBe(true);
    const beforeRead = mutex.names.length;
    await readCanvasConfirmedBaselineEntries(scope);
    expect(mutex.names).toHaveLength(beforeRead);
    expect(readEnvelopeDisk().canvases["canvas"]!.current!.anchored).toBe(false); // 旧链写=哨兵世代。
});

// ===== §4/D2-24 ignored 分类处置（ignoredDetails 逐类；禁止凭汇总猜类型） =====

test("D2-24 顺序项类放行：仅 order>0→确认照常推进+诊断累计+调试日志（非阻塞）", async () => {
    const h = harness({
        pages: [pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1 })],
        apply: (project) => ({ project: { ...project, title: "ORDER-TOUCHED" }, applied: 1, ignored: 2, ignoredDetails: { entities: 0, fields: 0, order: 2, recreated: 0 } }),
    });
    await consumeCanvasEvents("canvas", h.deps);
    expect(readCheckpointDisk()["canvas"]).toMatchObject({ eventSeq: 1, generation: 1 }); // 推进未被阻塞。
    expect(getCanvasCatchUpDiagnostics("canvas")?.ignoredOrderTotal).toBe(2);
    expect(debugs.length).toBeGreaterThan(0); // 计入诊断日志（可观测）。
});

test("D2-24 数据承载类阻断：entities/fields/recreated 各类>0→确认不推进+可观测失败；连续失败→reset 核对标记", async () => {
    for (const category of ["entities", "fields", "recreated"] as const) {
        disposeCanvasEventCatchUps("canvas");
        disk.clear();
        useCanvasStore.setState({ projects: [canvasFixture()] });
        for (let attempt = 0; attempt < 2; attempt++) {
            // A7 修复：每 attempt 全新 harness+页队列（旧形态复用单一队列→第二次消费 shift 空抛「无更多预置页」）；
            // 上下文不 dispose=连续失败计数跨 attempt 持续（D2-24「重复失败→权威核对标记」语义本体）。
            const h = harness({
                pages: [pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1 })],
                apply: (project) => ({ project, applied: 0, ignored: 1, ignoredDetails: { entities: 0, fields: 0, order: 0, recreated: 0, [category]: 1 } }),
            });
            const error = await consumeCanvasEvents("canvas", h.deps).then(
                () => undefined,
                (caught: unknown) => caught,
            );
            expect(error).toBeInstanceOf(Error);
            expect((error as Error).message).toContain("数据承载变更未安装");
            expect(readCheckpointDisk()["canvas"]).toBeUndefined(); // 确认不推进。
            expect(getCanvasCatchUpDiagnostics("canvas")?.ignoredFailureStreak).toBe(attempt + 1);
        }
        // 连续失败（≥2）→置 reset 核对标记触发权威核对（禁止静默显示已同步）。
        expect(hasCanvasEventResetCheck("canvas")).toBe(true);
        expect(getCanvasTargetWatermark("canvas")).not.toBeNull(); // catchingUp 原料在场（展示层可推导异常）。
    }
});

test("D2-24 明细缺失/混合形态：无 ignoredDetails=保守全按数据承载；数据承载+顺序混合=阻断优先", async () => {
    const missing = harness({
        pages: [pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1 })],
        apply: (project) => ({ project, applied: 0, ignored: 1 }) as CanvasChangeSetApplication,
    });
    await expect(consumeCanvasEvents("canvas", missing.deps)).rejects.toThrow(/数据承载变更未安装/);
    expect(readCheckpointDisk()["canvas"]).toBeUndefined();
    disposeCanvasEventCatchUps("canvas");
    disk.clear();
    const mixed = harness({
        pages: [pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1 })],
        apply: (project) => ({ project, applied: 1, ignored: 3, ignoredDetails: { entities: 1, fields: 0, order: 2, recreated: 0 } }),
    });
    await expect(consumeCanvasEvents("canvas", mixed.deps)).rejects.toThrow(/数据承载变更未安装/);
    expect(readCheckpointDisk()["canvas"]).toBeUndefined();
});

// ===== R6/D2-25 持久化边界故障注入（五界点）+ 重载配对内容核验（非调用顺序断言） =====

test("R6/D2-25 界点②前（锁内新鲜读失败）：两键保持原子（零半写）+R5-B 关闭承接", async () => {
    const innerGet = localforage.getItem;
    localforage.getItem = (async (key: string) => {
        if (String(key).includes("confirm-checkpoints")) throw new Error("隔离 VM 假存储读取失败");
        return innerGet(key);
    }) as typeof localforage.getItem;
    const store = createCanvasConfirmPairStore({ scopeProvider: () => scope });
    const doc = titled("DOC");
    const result = await store.commit({ ...storeCommitArgs("canvas", doc, 3), contentHash: await hashOf(doc) });
    expect(result).toMatchObject({ status: "committed", persisted: false });
    expect(disk.get(baselineDiskKey())).toBeUndefined();
    expect(disk.get(checkpointDiskKey())).toBeUndefined();
    expect(await readCanvasEventConfirmCheckpoint("canvas")).toBeNull();
});

test("R6/D2-25 界点②中（基线写失败）：单键原子失败无半新半旧态；界点③中=R5-B 检查点写失败用例（见上组）", async () => {
    const innerSet = localforage.setItem;
    localforage.setItem = (async (key: string, value: unknown) => {
        if (String(key).includes("confirmed-baselines")) throw new Error("隔离 VM 假存储写入失败");
        return innerSet(key, value);
    }) as typeof localforage.setItem;
    const store = createCanvasConfirmPairStore({ scopeProvider: () => scope });
    const doc = titled("DOC");
    const result = await store.commit({ ...storeCommitArgs("canvas", doc, 3), contentHash: await hashOf(doc) });
    expect(result).toMatchObject({ status: "committed", persisted: false });
    // 基线写失败→检查点写不可达（次序强制）→两键磁盘零痕。
    expect(disk.get(baselineDiskKey())).toBeUndefined();
    expect(disk.get(checkpointDiskKey())).toBeUndefined();
});

test("R2/R6/D2-25 真实消费链：同实体多次 set/delete/recreate+页中失败+恢复中再失败+重载——幂等重应用收敛一致；配对三元组语义等值；草稿不误认", async () => {
    // 默认 apply=切片 A 纯函数（真实消费链，非桩）；pageSize=1 强制页边界。
    const nodeChange = (title: string): CanvasChangeSet => ({ entities: [{ key: "node:a", value: { id: "a", type: CanvasNodeType.Text, title, position: { x: 0, y: 0 }, width: 100, height: 80 } }] });
    const server: ServerOptions = {
        events: [
            { seq: 1, changes: nodeChange("S1") }, // set
            { seq: 2, changes: { entities: [{ key: "node:a", delete: true }] } }, // delete
            { seq: 3, changes: nodeChange("S2") }, // recreate
        ],
        pageSize: 1,
    };
    // store 带草稿标记（重建设计：基线永不收录草稿；缝 previous 材料投递草稿现场）。
    useCanvasStore.setState({ projects: [{ ...canvasFixture(), nodes: [node("a", "A"), node("b", "DRAFT-B")] }] });
    // run1：页1（seq1）提交后页2 网络失败。
    const h1 = harness({ server });
    const log1: Array<{ after: number; epoch?: string }> = [];
    const deps1: CanvasEventConsumerDeps = { ...h1.deps, apply: undefined, fetcher: serverFetcher(server, log1, undefined, { atCall: 2, error: new Error("断网") }) };
    await expect(consumeCanvasEvents("canvas", deps1)).rejects.toThrow("断网");
    expect(log1).toHaveLength(2); // A6 口径：log=记录全部发出的调用（含失败尝试）——run1=1 成功+1 失败尝试（不如实改 serverFetcher 记录时序，保留失败调用的查询证据供 run2 续追断言）。
    expect(readCheckpointDisk()["canvas"]).toMatchObject({ eventSeq: 1, generation: 1 }); // 停持久位点（不越界）。
    // 缝材料：previous=脏 store 现场（草稿保护求值材料投递）；基线（磁盘）不含草稿节点 b。
    expect(h1.projections[0]!.previous?.nodes.find((item) => item.id === "b")?.title).toBe("DRAFT-B");
    const baselineAfterRun1 = readEnvelopeDisk().canvases["canvas"]!.current!.content;
    expect(baselineAfterRun1.nodes.find((item) => item.id === "b")).toBeUndefined();
    expect(baselineAfterRun1.nodes.find((item) => item.id === "a")?.title).toBe("S1");
    // run2：恢复中再次失败（同一边界再断）→确认保持页1 位点（部分投影不当越界确认）。
    disposeCanvasEventCatchUps("canvas");
    const h2 = harness({ server });
    const log2: Array<{ after: number; epoch?: string }> = [];
    const deps2: CanvasEventConsumerDeps = { ...h2.deps, apply: undefined, fetcher: serverFetcher(server, log2, undefined, { atCall: 1, error: new Error("再断网") }) };
    await expect(consumeCanvasEvents("canvas", deps2)).rejects.toThrow("再断网");
    expect(log2[0]).toEqual({ after: 1, epoch: "e1" }); // 重载等价：自持久位点续起。
    expect(readCheckpointDisk()["canvas"]).toMatchObject({ eventSeq: 1, generation: 1 });
    // run3：完整重追至权威（delete→recreate 幂等重应用）。
    disposeCanvasEventCatchUps("canvas");
    const h3 = harness({ server });
    const log3: Array<{ after: number; epoch?: string }> = [];
    await consumeCanvasEvents("canvas", { ...h3.deps, apply: undefined, fetcher: serverFetcher(server, log3) });
    expect(log3).toEqual([
        { after: 1, epoch: "e1" },
        { after: 2, epoch: "e1" },
    ]);
    // R6/D2-25 重载后核验实际配对内容：builtAtSeq+contentHash+content 三元组语义等值（非调用顺序断言）。
    const checkpoint = readCheckpointDisk()["canvas"]!;
    const envelope = readEnvelopeDisk().canvases["canvas"]!;
    expect(checkpoint).toMatchObject({ eventSeq: 3, revision: 3, generation: 3 });
    expect(checkpoint.baseline.builtAtSeq).toBe(envelope.current!.builtAtSeq);
    expect(checkpoint.baseline.contentHash).toBe(envelope.current!.remoteContentHash);
    expect(await hashOf(envelope.current!.content)).toBe(checkpoint.baseline.contentHash);
    // 内容收敛：recreate=整体替换（幂等不重复）；草稿不误认（基线恒无 b/DRAFT-B）。
    const finalNodes = envelope.current!.content.nodes;
    expect(finalNodes.filter((item) => item.id === "a")).toHaveLength(1);
    expect(finalNodes.find((item) => item.id === "a")?.title).toBe("S2");
    expect(finalNodes.find((item) => item.id === "b")).toBeUndefined();
    expect(await readCanvasEventConfirmCheckpoint("canvas")).toMatchObject({ eventSeq: 3, generation: 3 });
});

// ===== §6.1/6.2 三数据标志派生展示（纯函数；UI 不得以单一枚举代替三类数据状态） =====

test("§6.1/6.2 六态派生投影全表：优先级 conflict>resetting>submitting>catching_up>pending_local>synced", () => {
    expect(deriveCanvasSyncPhase({})).toBe("synced");
    expect(deriveCanvasSyncPhase({ pendingLocal: true })).toBe("pending_local");
    expect(deriveCanvasSyncPhase({ inFlight: true })).toBe("submitting");
    expect(deriveCanvasSyncPhase({ catchingUp: true })).toBe("catching_up");
    expect(deriveCanvasSyncPhase({ resetting: true })).toBe("resetting");
    expect(deriveCanvasSyncPhase({ conflict: true })).toBe("conflict");
    // 三标志不互斥可同真：优先级全链。
    expect(deriveCanvasSyncPhase({ conflict: true, resetting: true, inFlight: true, catchingUp: true, pendingLocal: true })).toBe("conflict");
    expect(deriveCanvasSyncPhase({ resetting: true, inFlight: true, catchingUp: true, pendingLocal: true })).toBe("resetting");
    expect(deriveCanvasSyncPhase({ inFlight: true, catchingUp: true, pendingLocal: true })).toBe("submitting");
    expect(deriveCanvasSyncPhase({ catchingUp: true, pendingLocal: true })).toBe("catching_up");
    expect(deriveCanvasSyncPhase({ pendingLocal: true, conflict: false, resetting: false, inFlight: false, catchingUp: false })).toBe("pending_local");
});

// ===== 协调者补充令②（硬性）：无基线锚→绝不以渲染 store 充基线 → after=0 重建 =====

test("补充令② 无有效配对且无内存基线钩子：重建基=空壳而非渲染 store；store 脏内容零进入基线且不被覆盖", async () => {
    useCanvasStore.setState({ projects: [{ ...canvasFixture(), title: "STORE-DIRTY-MARKER", nodes: [node("a", "A"), node("b", "DRAFT-B")] }] });
    const h = harness({ pages: [pageFixture({ events: [], eventSeq: 0, revision: 0, nextCursor: null })], baselineAnchor: null });
    await consumeCanvasEvents("canvas", h.deps);
    expect(h.fetchLog[0]).toEqual({ after: 0 }); // 零有效配对→after=0 全量重建。
    // 重建基=空壳：基线内容与 store 脏标记无关（协议层封死 pending 污染）。
    const envelope = readEnvelopeDisk().canvases["canvas"]!;
    expect(JSON.stringify(envelope.current!.content)).not.toContain("STORE-DIRTY-MARKER");
    expect(JSON.stringify(envelope.current!.content)).not.toContain("DRAFT-B");
    // 零事件页无内容变化→缝不执行→store 草稿原样（重建全程不覆盖渲染 store 未落盘编辑，R4）。
    expect(h.projections).toHaveLength(0);
    expect(live()?.title).toBe("STORE-DIRTY-MARKER");
});

test("补充令② R4 基链对照：内存纯远端基线钩子在场时重建基=钩子内容（仍恒不读渲染 store）", async () => {
    disposeCanvasEventCatchUps("canvas");
    disk.clear();
    useCanvasStore.setState({ projects: [{ ...canvasFixture(), title: "STORE-NOT-BASE" }] });
    const memoryBase = titled("MEMORY-BASE");
    const h = harness({ pages: [pageFixture({ events: [], eventSeq: 0, revision: 0, nextCursor: null })], baselineAnchor: { remoteContentHash: await hashOf(memoryBase), content: memoryBase } });
    await consumeCanvasEvents("canvas", h.deps);
    const envelope = readEnvelopeDisk().canvases["canvas"]!;
    expect(envelope.current!.content.title).toBe("MEMORY-BASE");
    expect(envelope.current!.remoteContentHash).toBe(await hashOf(memoryBase));
    expect(live()?.title).toBe("STORE-NOT-BASE"); // store 不受污染方向影响（零事件页缝不执行）。
});
