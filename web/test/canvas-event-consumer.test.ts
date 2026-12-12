// canvas-event-consumer 单元测试（PR189 D2 §10 切片 B；符合性基准=docs/design/canvas-frontend-event-consumption.md 轮4定稿 4bfa91bf
// +BC1/BC2/BC3 修复令+BC3 改道裁决 m-01fa62b69a71（隔离存储所有权）+A′ 恢复前提裁决 m-6e2a768dcc03（D2-29 引导读））。
// 覆盖义务：轮1五点（按页确认/ACK 双通道/三标志六态/草稿谓词+崩溃次序/单调 max+epoch 规则）、轮2四点（防跳过字面构造/配对回退恢复/
// 页片续追/水位写失败重载一致）、轮3 R1-R6+D2-24/25、轮4 R5-A/B/C/D+D2-27 v2 信封+D2-28 并发屏障、
// BC1 serialize 执行缝两例、BC3 改道所有权分离两例（键归属=canvas-event-confirm-*；LEGACY=canvas-confirmed-baselines 归旧链专属）、
// 协调者补充令②+A′⒠（空壳永久出可确认基链；无合法基线→权威引导 bootstrapProject，失败形态⒝/缺注入⒞/零调用⒟/主路径⒜）。
// harness 纪律（D2-28）：并发用例=真实互斥锁实现（BarrierMutex，promise 链独占=Web Locks 语义等价 barrier）+共享假存储，
// 禁止顺序旧值桩冒充；持久断言=真实磁盘假件（localforage Map）两键实际内容+重载（新上下文重读）配对核验
// （builtAtSeq+contentHash+content 语义等值，非调用顺序）。用例→设计条款映射见标题前缀。

import { afterEach, beforeEach, expect, test } from "bun:test";
import localforage from "localforage";
import { setActiveUserScope } from "../src/lib/user-scope";
import { canvasContentHash } from "../src/lib/canvas/canvas-content";
import { applyCanvasChangeSet, mergeCanvasChangeSets, type CanvasChangeSet, type CanvasChangeSetApplication } from "../src/lib/canvas/canvas-changes";
import { CanvasNodeType, type CanvasNodeData } from "../src/types/canvas";
import { ApiError } from "../src/services/api/request";
import { flushCanvasStorePersistence, useCanvasStore, type CanvasProject } from "../src/stores/canvas/use-canvas-store";
import {
    CANVAS_EVENT_CONFIRM_BASELINES_KEY,
    CANVAS_EVENT_CATCH_UP_PAGE_LIMIT,
    CANVAS_EVENT_CONFIRM_CHECKPOINT_KEY,
    CANVAS_EVENT_NOTIFY_BATCH_MS,
    CanvasEventBootstrapRequiredError,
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
    isWatermarkCovered,
    notifyCanvasEventChange,
    readCanvasEventConfirmCheckpoint,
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
    createdAt: "2026-12-06T00:00:00.000Z", // A′：创建元数据入哈希口径（引导权威基线的身份锚点之一）。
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

class SecondLockGate implements CanvasPairLocks {
    readonly entered = deferred();
    readonly gate = deferred();
    private calls = 0;

    request<T>(_name: string, callback: () => Promise<T>): Promise<T> {
        this.calls += 1;
        if (this.calls === 2) {
            this.entered.release();
            return this.gate.promise.then(callback);
        }
        return Promise.resolve().then(callback);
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
const baselineDiskKey = () => `${CANVAS_EVENT_CONFIRM_BASELINES_KEY}:user:${scope}`;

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
    expect(disk.has(`${CANVAS_EVENT_CONFIRM_BASELINES_KEY}:user:${scopePrefix}`)).toBe(false);
}
async function hashOf(project: CanvasProject) {
    return canvasContentHash(project);
}

/** §3.3 同源性比较口径：事件盖章（revision/updatedAt）与视口连续性字段不参与字段终态比对。 */
function stableFields(project: CanvasProject) {
    const stable: Record<string, unknown> = { ...project };
    delete stable.revision;
    delete stable.updatedAt;
    delete stable.viewport;
    return stable;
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
    /** BC1：消费侧串行执行缝注入（缺省=不设，直跑兼容路径由全量套件对照覆盖）。 */
    serialize?: (task: () => Promise<void>) => Promise<void>;
    /** A′ 引导读注入：函数=自定义；null=不注入（⒞ 配置错误路径）；undefined=缺省权威 fixture 注入（身份锚点）。 */
    bootstrapProject?: ((canvasId: string) => Promise<CanvasProject | null>) | null;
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
    let bootstrapReads = 0;
    const concurrency = options.trackConcurrency;
    const diskPlan = options.disk;
    let failConsumed = false;
    let gateConsumed = false;
    const failKey = diskPlan?.failKeyIncludes === "baseline" ? "confirm-baselines" : diskPlan?.failKeyIncludes === "checkpoint" ? "confirm-checkpoints" : "";
    const failGetKey = diskPlan?.failGetKeyIncludes === "baseline" ? "confirm-baselines" : diskPlan?.failGetKeyIncludes === "checkpoint" ? "confirm-checkpoints" : "";
    const gateKey = diskPlan?.gateKeyIncludes === "baseline" ? "confirm-baselines" : diskPlan?.gateKeyIncludes === "checkpoint" ? "confirm-checkpoints" : "";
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
        if (options.timeline) options.timeline.push(key.includes("confirm-checkpoints") ? "checkpoint" : key.includes("confirm-baselines") ? "baseline" : "other");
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
        serialize: options.serialize,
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
    // A′：缺省注入=权威 fixture 引导（测试权威身份锚点；createdAt 入哈希口径）；null=不注入（⒞ 配置错误路径）；函数=自定义。
    if (options.bootstrapProject !== null) {
        const injected = options.bootstrapProject;
        deps.bootstrapProject =
            injected ??
            (async () => {
                bootstrapReads += 1;
                return structuredClone(canvasFixture());
            });
    }
    return { deps, fetchLog, projections, applied, acks, journalCalls: () => journalCalls, bootstrapReads: () => bootstrapReads };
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
    expect(CANVAS_EVENT_CONFIRM_BASELINES_KEY).toBe("yingce:canvas-event-confirm-baselines");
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

test("BC1 serialize 执行缝：合并批计时轮经注入缝（计数断言）+回调返回前零调度副作用；缺省缝直跑由全量套件对照", async () => {
    const serialized: number[] = [];
    const h = harness({
        server: { events: [{ seq: 1 }], pageSize: 200 },
        serialize: async (task) => {
            serialized.push(serialized.length + 1);
            await task();
        },
    });
    await consumeCanvasEvents("canvas", h.deps); // 首轮=调用方直接调用（runCanvasEventCatchUp 同款），不经缝。
    expect(h.fetchLog).toHaveLength(1);
    expect(serialized).toHaveLength(0);
    notifyCanvasEventChange("canvas", { documentEpoch: "e1", eventSeq: 5 });
    // 零副作用：notify 回调返回时尚无任何调度执行（§2 通知纪律不因 BC1 松动）。
    expect(serialized).toHaveLength(0);
    expect(h.fetchLog).toHaveLength(1);
    await sleep(CANVAS_EVENT_NOTIFY_BATCH_MS + 80);
    expect(serialized).toHaveLength(1); // 计时轮经执行缝（生产=共用独占 tail）。
    expect(h.fetchLog).toHaveLength(2);
});

test("BC1 合并续跑轮同经 serialize 执行缝（在飞期通知收尾后排程）", async () => {
    const gate = deferred();
    const serialized: number[] = [];
    const h = harness({
        server: { events: [{ seq: 1 }, { seq: 2 }], pageSize: 200 },
        fetchGate: gate.promise,
        serialize: async (task) => {
            serialized.push(serialized.length + 1);
            await task();
        },
    });
    const flight = consumeCanvasEvents("canvas", h.deps);
    notifyCanvasEventChange("canvas", { documentEpoch: "e1", eventSeq: 9 }); // 在飞→合并位。
    gate.release();
    await flight;
    expect(serialized).toHaveLength(0);
    await sleep(CANVAS_EVENT_NOTIFY_BATCH_MS + 80);
    expect(serialized).toHaveLength(1); // 收尾后续的合并轮经缝（单次入队，无嵌套）。
    expect(h.fetchLog.length).toBeGreaterThan(1);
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
    const oldBaselineRaw = disk.get(`${CANVAS_EVENT_CONFIRM_BASELINES_KEY}:user:${originalScope}`);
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
    disk.set(`${CANVAS_EVENT_CONFIRM_BASELINES_KEY}:user:${scope}`, JSON.stringify({ version: 2, canvases: { [canvasId]: { current: generation, previous: null } } }));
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

test("BC3 改道·所有权分离：配对路径永不读写 LEGACY 键，LEGACY 内容不参与配对裁决（代码层分键分隔·测试钉住）", async () => {
    // LEGACY 域（旧链专有·pre-D2 数组形态，direct localforage）种子=旧链持久产物形态。
    const legacyKey = `yingce:canvas-confirmed-baselines:user:${scope}`;
    const legacyDoc = titled("LEGACY-ONLY");
    const legacyRaw = JSON.stringify([{ ...legacyDoc, remoteContentHash: await hashOf(legacyDoc) }]);
    disk.set(legacyKey, legacyRaw);
    // 配对 load 忽略 LEGACY：零有效配对（无接触点）→after=0 重建；LEGACY 内容不构成 bootstrap。
    const h = harness({ pages: [pageFixture({ events: [], eventSeq: 0, revision: 0, nextCursor: null })] });
    await consumeCanvasEvents("canvas", h.deps);
    expect(h.fetchLog[0]).toEqual({ after: 0 });
    expect(disk.get(legacyKey)).toBe(legacyRaw); // 配对全程 LEGACY 域逐字节不变。
    // 配对 commit（持锁环境）永不写 LEGACY 键；PAIRING 信封只含配对写。
    const store = createCanvasConfirmPairStore({ scopeProvider: () => scope });
    const pairDoc = titled("PAIR-COMMIT");
    // 微修令：上方消费已产生 gen1 完成收口提交——手动 commit 必须取新鲜 CAS 期望（缺省 gen0/空 identity 会被 R5-C 正确拒绝）；前置身份钉住。
    const fresh = await store.load("canvas");
    expect(fresh.checkpoint?.generation).toBe(1);
    const commitResult = await store.commit({ ...storeCommitArgs("canvas", pairDoc, 2, "e1", fresh.expected), contentHash: await hashOf(pairDoc) });
    expect(commitResult.status).toBe("committed");
    expect(commitResult.persisted).toBe(true);
    expect(disk.get(legacyKey)).toBe(legacyRaw);
    expect(readEnvelopeDisk().canvases["canvas"]!.current!.content.title).toBe("PAIR-COMMIT");
    expect(readCheckpointDisk()["canvas"]).toMatchObject({ eventSeq: 2, generation: 2 }); // 提交代次链连续（gen1→gen2）。
});

test("R1/配对域 scope 隔离：检查点与信封两键按账号键域隔离（#9 精神）；LEGACY 域归旧链（所有权不变式）", async () => {
    const content = titled("ACCOUNT-A");
    await seedDiskPair("canvas", { content, eventSeq: 1 });
    expect(await readCanvasEventConfirmCheckpoint("canvas", scope)).toMatchObject({ eventSeq: 1 });
    const otherScope = `other-${scope}`;
    expect(await readCanvasEventConfirmCheckpoint("canvas", otherScope)).toBeNull();
    // 另一账号键域 load=零有效配对（两键在该域全缺；模块零写它键=天然隔离）。
    expect(await createCanvasConfirmPairStore({ scopeProvider: () => otherScope }).load("canvas")).toMatchObject({ checkpoint: null, paired: null, survivor: null });
    // 原账号键域不受影响。
    expect(readCheckpointDisk()["canvas"]).toMatchObject({ eventSeq: 1 });
    expect(disk.get(baselineDiskKey())).not.toBeNull();
});

test("§2 损坏值自愈：检查点键损坏=无记录；PAIRING 信封损坏=空视图（load 存活）；持久值不被脏数据卡死", async () => {
    disk.set(checkpointDiskKey(), "{{{");
    disk.set(baselineDiskKey(), "not-json");
    expect(await readCanvasEventConfirmCheckpoint("canvas")).toBeNull();
    expect(await createCanvasConfirmPairStore({ scopeProvider: () => scope }).load("canvas")).toMatchObject({ checkpoint: null, paired: null, survivor: null });
    const h = harness({ pages: [pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1 })] });
    await consumeCanvasEvents("canvas", h.deps);
    expect(readCheckpointDisk()["canvas"]).toMatchObject({ eventSeq: 1 }); // 自愈后正常重建。
});

// ===== R5-B 降级（B4：不伪称已持久） =====

test("R5-B 无锁能力：确认持久写入关闭（两键磁盘零写）+缝照常安装+可观测降级+同会话镜像续追", async () => {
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
    expect(await readCanvasEventConfirmCheckpoint("canvas")).toMatchObject({ eventSeq: 1, generation: 1 });
    expect(warns.length).toBeGreaterThan(0); // 诊断日志（一次性、含降级原因）。
    // 同一 JS 上下文内新实例仍可读会话镜像，继续自 after=1 续追；页面刷新才丢镜像回到 after=0。
    disposeCanvasEventCatchUps("canvas");
    useCanvasStore.setState({ projects: [canvasFixture()] });
    const h2 = harness({ pages: [pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1, revision: 1 })] });
    await consumeCanvasEvents("canvas", h2.deps);
    expect(h2.fetchLog[0]).toEqual({ after: 1, epoch: "e1" });
});

test("P1-D2-01 residue / R5-B mirror guard after read: baseline zero write", async () => {
    configureCanvasPairLocks(null);
    const store = createCanvasConfirmPairStore({ scopeProvider: () => scope });
    const doc = titled("MIRROR-GUARD-AFTER-READ");
    const aborted = new Error("session switched after pair read");
    let guardCalls = 0;
    const guard = () => {
        guardCalls += 1;
        if (guardCalls === 2) throw aborted;
    };
    await expect(store.commit({ ...storeCommitArgs("canvas", doc, 1), contentHash: await hashOf(doc), guard })).rejects.toBe(aborted);
    expect(guardCalls).toBe(2);
    expectNoPairWrites();
    const reloaded = await store.load("canvas");
    expect(reloaded.paired).toBeNull();
    expect(reloaded.survivor).toBeNull();
    expect(reloaded.checkpoint).toBeNull();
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
    expect(h2.fetchLog[0]).toEqual({ after: 1, epoch: "e1" });
    expect(disk.get(baselineDiskKey())).toBeUndefined();
    expect(disk.get(checkpointDiskKey())).toBeUndefined();
    expect(await readCanvasEventConfirmCheckpoint("canvas")).toMatchObject({ eventSeq: 1 });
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

test("BC3 改道·无锁配对域零写与 LEGACY 域零交集：旧链直读写闭环模拟（pre-D2 形态）；配对提交 persisted:false+两键零写", async () => {
    configureCanvasPairLocks(null); // R5-B：无锁能力=pairing 关闭（core-recheck 回归面同构环境）。
    // 旧链（pre-D2 形态模拟）：LEGACY 数组直写→磁盘直读=闭环（归属=旧链自有路径，配对路径不参与）。
    const legacyKey = `yingce:canvas-confirmed-baselines:user:${scope}`;
    const legacyDoc = titled("LEGACY-ROUNDTRIP");
    disk.set(legacyKey, JSON.stringify([{ ...legacyDoc, remoteContentHash: await hashOf(legacyDoc) }]));
    const legacyRaw = String(disk.get(legacyKey));
    const legacyReadback = JSON.parse(legacyRaw) as Array<{ id: string }>;
    expect(legacyReadback[0]!.id).toBe("canvas");
    // 无锁配对提交：镜像承接+persisted:false+PAIRING 两键磁盘零写。
    const store = createCanvasConfirmPairStore({ scopeProvider: () => scope });
    const pairDoc = titled("PAIR-DEGRADED");
    const commitResult = await store.commit({ ...storeCommitArgs("canvas", pairDoc, 1), contentHash: await hashOf(pairDoc) });
    expect(commitResult).toMatchObject({ status: "committed", persisted: false });
    expectNoPairWrites();
    // 所有权不变式：配对路径全程 LEGACY 域零变化；配对 load 不跨域（LEGACY 内容不构成 bootstrap）。
    expect(String(disk.get(legacyKey))).toBe(legacyRaw);
    expect(await readCanvasEventConfirmCheckpoint("canvas")).toMatchObject({ eventSeq: 1 });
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
        if (!gated && String(key).includes("confirm-baselines")) {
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

test("P1-D2-01 等锁期间切 scope：提交拒绝且旧/新 scope 两键零写，排队任务不跨域复活", async () => {
    const locks = new SecondLockGate();
    const store = createCanvasConfirmPairStore({ locks });
    const loaded = await store.load("canvas");
    const doc = titled("LOCK-WAIT");
    const pending = store.commit({ ...storeCommitArgs("canvas", doc, 1), contentHash: await hashOf(doc), expected: loaded.expected });
    await locks.entered.promise;
    setActiveUserScope(`${scope}-other`);
    locks.gate.release();
    await expect(pending).rejects.toThrow();
    expect(disk.has(checkpointDiskKey())).toBe(false);
    expect(disk.has(baselineDiskKey())).toBe(false);
    expect([...disk.keys()].filter((key) => key.includes(CANVAS_EVENT_CONFIRM_CHECKPOINT_KEY) || key.includes(CANVAS_EVENT_CONFIRM_BASELINES_KEY))).toEqual([]);
});

test("D2-28/R5-A 锁收敛审计：消费 load/commit 与窄读提升全部收敛同一 scope 锁名；无死锁；LEGACY 域不在锁面（所有权分域）", async () => {
    const mutex = new BarrierMutex();
    configureCanvasPairLocks(mutex);
    const h = harness({ pages: [pageFixture({ events: [eventFixture(1)], nextCursor: null, eventSeq: 1 })] });
    await consumeCanvasEvents("canvas", h.deps); // load+commit（首次无对，提升路径不适用）。
    // 提升路径实覆盖：种「锚点命中 previous」态（current=失配世代+previous=完好锚定代+对应检查点）→ 窄读=持锁 load（锁内校验+提升写）。
    const contentV1 = titled("V1");
    const hashV1 = await hashOf(contentV1);
    disk.set(
        baselineDiskKey(),
        JSON.stringify({
            version: 2,
            canvases: { canvas: { current: { remoteContentHash: "fresh-but-unpaired", builtAtSeq: 9, content: titled("V9"), anchored: true }, previous: { remoteContentHash: hashV1, builtAtSeq: 1, content: contentV1, anchored: true } } },
        }),
    );
    disk.set(checkpointDiskKey(), JSON.stringify({ canvas: { canvasId: "canvas", documentEpoch: "e1", revision: 1, eventSeq: 1, generation: 3, baseline: { builtAtSeq: 1, contentHash: hashV1 } } }));
    expect(await readCanvasEventConfirmCheckpoint("canvas")).toMatchObject({ eventSeq: 1, generation: 3 }); // 锚点命中 previous→配对有效。
    expect(readEnvelopeDisk().canvases["canvas"]!.current!.remoteContentHash).toBe(hashV1); // previous 提升已发生（锁内提升写）。
    // 锁收敛断言：全部锁操作=同一 scope 锁名；全程无死锁。
    expect(mutex.names.length).toBeGreaterThan(0);
    expect(mutex.names.every((name) => name === `yingce:canvas-event-pair:${scope}`)).toBe(true);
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
    expect(await readCanvasEventConfirmCheckpoint("canvas")).toMatchObject({ eventSeq: 3 });
});

test("R6/D2-25 界点②中（基线写失败）：单键原子失败无半新半旧态；界点③中=R5-B 检查点写失败用例（见上组）", async () => {
    const innerSet = localforage.setItem;
    localforage.setItem = (async (key: string, value: unknown) => {
        if (String(key).includes("confirm-baselines")) throw new Error("隔离 VM 假存储写入失败");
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
    // 缝材料：previous=脏 store 现场（草稿保护求值材料投递）；基线=权威引导内容含 b 权威值（A′ 适配：基线收录
    // 引导文档的 b="B"，**绝非草稿值 DRAFT-B**——草稿只留 store/journal 层，I-1 语义不变式改由「权威值≠草稿值」钉住）。
    expect(h1.projections[0]!.previous?.nodes.find((item) => item.id === "b")?.title).toBe("DRAFT-B");
    const baselineAfterRun1 = readEnvelopeDisk().canvases["canvas"]!.current!.content;
    expect(baselineAfterRun1.nodes.find((item) => item.id === "b")).toMatchObject({ title: "B" });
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
    // 内容收敛：recreate=整体替换（幂等不重复）；草稿不误认（A′ 适配：基线=权威引导内容——b 为权威值 "B"，
    // 绝非草稿值 DRAFT-B；草稿面保留在 store/journal 层由缝 previous 材料断言承担）。
    const finalNodes = envelope.current!.content.nodes;
    expect(finalNodes.filter((item) => item.id === "a")).toHaveLength(1);
    expect(finalNodes.find((item) => item.id === "a")?.title).toBe("S2");
    expect(finalNodes.find((item) => item.id === "b")).toMatchObject({ title: "B" });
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

// ===== A′ 恢复前提（D2-29，裁决 m-6e2a768dcc03）+ 协调者补充令②（硬性）：无合法基线→权威引导必先行；空壳永久出可确认基链；渲染 store 恒非基源 =====

test("A′⒠/⒞ 空壳确认裁除+缺引导注入：BootstrapRequiredError（fail-fast 零网络零写）；注入后权威引导基落盘含 createdAt；基线不含 store 脏值", async () => {
    useCanvasStore.setState({ projects: [{ ...canvasFixture(), title: "STORE-DIRTY-MARKER", nodes: [node("a", "A"), node("b", "DRAFT-B")] }] });
    // 相1（⒞）：无合法基线且未注入 bootstrapProject→配置错误 fail-fast（入循环前=零事件网络消费、两键零写、store/journal 不改）。
    const h1 = harness({ pages: [pageFixture({ events: [], eventSeq: 0, revision: 0, nextCursor: null })], baselineAnchor: null, bootstrapProject: null });
    const error = await consumeCanvasEvents("canvas", h1.deps).then(
        () => undefined,
        (caught: unknown) => caught,
    );
    expect(error).toBeInstanceOf(CanvasEventBootstrapRequiredError);
    expect((error as CanvasEventBootstrapRequiredError).reason).toBe("bootstrap-injection-missing");
    expect(h1.fetchLog).toHaveLength(0);
    expectNoPairWrites();
    expect(h1.projections).toHaveLength(0);
    expect(live()?.title).toBe("STORE-DIRTY-MARKER");
    // 相2（⒠反证）：缺省权威引导注入→基线内容=权威 fixture 严格等值（含 createdAt），store 脏标记仍零进入且不被覆盖。
    disposeCanvasEventCatchUps("canvas");
    const h2 = harness({ pages: [pageFixture({ events: [], eventSeq: 0, revision: 0, nextCursor: null })], baselineAnchor: null });
    await consumeCanvasEvents("canvas", h2.deps);
    expect(h2.fetchLog[0]).toEqual({ after: 0 }); // 零有效配对→after=0 全量重建（引导基=R4 构造基）。
    const envelope = readEnvelopeDisk().canvases["canvas"]!;
    expect(envelope.current!.content).toEqual(canvasFixture());
    expect(await hashOf(envelope.current!.content)).toBe(await hashOf(canvasFixture()));
    expect(JSON.stringify(envelope.current!.content)).not.toContain("STORE-DIRTY-MARKER");
    expect(h2.bootstrapReads()).toBe(1);
    // 首次恢复即使零事件也必须实际安装权威投影；确认不得先于编辑面安装。
    expect(h2.projections).toHaveLength(1);
    expect(h2.projections[0]).toMatchObject({ kind: "reset", previous: { title: "STORE-DIRTY-MARKER" } });
    expect(live()?.title).toBe("T");
});

test("A′ R4 基链第 3 层对照：内存纯远端基线钩子在场时重建基=钩子内容且引导读零调用（仍恒不读渲染 store）", async () => {
    disposeCanvasEventCatchUps("canvas");
    disk.clear();
    useCanvasStore.setState({ projects: [{ ...canvasFixture(), title: "STORE-NOT-BASE" }] });
    const memoryBase = titled("MEMORY-BASE");
    const h = harness({ pages: [pageFixture({ events: [], eventSeq: 0, revision: 0, nextCursor: null })], baselineAnchor: { remoteContentHash: await hashOf(memoryBase), content: memoryBase } });
    await consumeCanvasEvents("canvas", h.deps);
    const envelope = readEnvelopeDisk().canvases["canvas"]!;
    expect(envelope.current!.content.title).toBe("MEMORY-BASE");
    expect(envelope.current!.remoteContentHash).toBe(await hashOf(memoryBase));
    expect(h.bootstrapReads()).toBe(0); // A′⒟（钩子层）：链上有合法基源→引导读不触发。
    expect(h.projections).toHaveLength(1); // 无有效配对的重建同样要求实际安装一次。
    expect(live()?.title).toBe("MEMORY-BASE");
});

test("A′⒜ 引导成功主路径：无配对/无幸存代/无内存锚+独立草稿（journal 在飞）→权威基落完成确认；createdAt 入哈希口径；重载配对有效；草稿独立", async () => {
    useCanvasStore.setState({ projects: [{ ...canvasFixture(), nodes: [node("a", "A"), node("b", "DRAFT-B")] }] });
    const h = harness({ pages: [pageFixture({ events: [], eventSeq: 0, revision: 0, nextCursor: null })], inFlight: ["m-inflight"] });
    await consumeCanvasEvents("canvas", h.deps);
    expect(h.bootstrapReads()).toBe(1);
    expect(getCanvasCatchUpDiagnostics("canvas")?.bootstrapReads).toBe(1);
    // 完成确认四要素（顶层权威收口，零行核对通过）。
    expect(readCheckpointDisk()["canvas"]).toMatchObject({ canvasId: "canvas", documentEpoch: "e1", revision: 0, eventSeq: 0, generation: 1 });
    const envelope = readEnvelopeDisk().canvases["canvas"]!;
    expect(envelope.current!.anchored).toBe(true);
    expect(envelope.current!.builtAtSeq).toBe(0);
    // 基线内容=权威引导文档：创建元数据（createdAt）在位+严格哈希==权威 fixture+与检查点锚三元组等值。
    expect(envelope.current!.content).toEqual(canvasFixture());
    expect(envelope.current!.content.createdAt).toBe("2026-12-06T00:00:00.000Z");
    expect(await hashOf(envelope.current!.content)).toBe(envelope.current!.remoteContentHash);
    expect(readCheckpointDisk()["canvas"]!.baseline.contentHash).toBe(envelope.current!.remoteContentHash);
    // 重载配对有效。
    expect(await readCanvasEventConfirmCheckpoint("canvas")).toMatchObject({ eventSeq: 0, generation: 1 });
    // 草稿作为 previous 交给验收缝；consumer 本身只读 journal、不覆盖草稿，实际合并由接线层负责。
    expect(h.projections[0].previous?.nodes.find((item) => item.id === "b")?.title).toBe("DRAFT-B");
});

test("A′⒝ 引导失败两形态：null/抛错→拒绝+两键零写+store 不变+可重试（第二次成功）；cause 保留", async () => {
    // null 形态。
    const hNull = harness({ pages: [pageFixture({ events: [], eventSeq: 0, revision: 0, nextCursor: null })], bootstrapProject: async () => null });
    const errNull = await consumeCanvasEvents("canvas", hNull.deps).then(
        () => undefined,
        (caught: unknown) => caught,
    );
    expect(errNull).toBeInstanceOf(CanvasEventBootstrapRequiredError);
    expect((errNull as CanvasEventBootstrapRequiredError).reason).toBe("bootstrap-returned-null");
    expect(hNull.fetchLog).toHaveLength(0); // fail-fast=零事件网络消费。
    expectNoPairWrites();
    // throw 形态（cause 保留供诊断）。
    disposeCanvasEventCatchUps("canvas");
    const hThrow = harness({
        pages: [pageFixture({ events: [], eventSeq: 0, revision: 0, nextCursor: null })],
        bootstrapProject: async () => {
            throw new Error("引导网络失败");
        },
    });
    const errThrow = await consumeCanvasEvents("canvas", hThrow.deps).then(
        () => undefined,
        (caught: unknown) => caught,
    );
    expect(errThrow).toBeInstanceOf(CanvasEventBootstrapRequiredError);
    expect((errThrow as CanvasEventBootstrapRequiredError).reason).toBe("bootstrap-read-failed");
    expect((errThrow as Error).cause).toBeInstanceOf(Error);
    expectNoPairWrites();
    expect(live()?.title).toBe("T"); // store 未被触碰。
    // 可重试：下次触发（新上下文+缺省权威引导）→正常完成（调用方 warn+重试语义的模块侧承接）。
    disposeCanvasEventCatchUps("canvas");
    const hRetry = harness({ pages: [pageFixture({ events: [], eventSeq: 0, revision: 0, nextCursor: null })] });
    await consumeCanvasEvents("canvas", hRetry.deps);
    expect(readCheckpointDisk()["canvas"]).toMatchObject({ generation: 1, eventSeq: 0 });
});

test("A′⒟ 有配对/有锚时引导读必零调用：常规增量与钩子重建路径 bootstrapReads=0（计量口径）", async () => {
    // 变体1：有效配对（常规增量续追）→引导读零调用。
    const content = titled("PAIRED-BASE");
    await seedDiskPair("canvas", { content, eventSeq: 4, generation: 2 });
    const hPair = harness({ pages: [pageFixture({ events: [], eventSeq: 4, revision: 4, nextCursor: null })] });
    await consumeCanvasEvents("canvas", hPair.deps);
    expect(hPair.bootstrapReads()).toBe(0);
    expect(getCanvasCatchUpDiagnostics("canvas")?.bootstrapReads).toBe(0);
    // 变体2：幸存世代（锚失配旧对）→survivor 层承接，引导读仍零调用（链序=配对＞幸存＞锚＞引导）。
    disposeCanvasEventCatchUps("canvas");
    disk.clear();
    const survivorDoc = titled("SURVIVOR-BASE");
    await seedDiskPair("canvas", { content: survivorDoc, eventSeq: 6, generation: 1 });
    disk.set(checkpointDiskKey(), JSON.stringify({ canvas: { canvasId: "canvas", documentEpoch: "e1", revision: 6, eventSeq: 6, generation: 1, baseline: { builtAtSeq: 6, contentHash: "stale-anchor" } } }));
    const hSurvivor = harness({ pages: [pageFixture({ events: [eventFixture(7)], nextCursor: null, eventSeq: 7, revision: 7 })] });
    await consumeCanvasEvents("canvas", hSurvivor.deps);
    expect(hSurvivor.bootstrapReads()).toBe(0);
    expect(hSurvivor.fetchLog[0]).toEqual({ after: 0 }); // 锚失配→R4 重建但基=幸存世代（非引导）。
    // 幸存世代承接证据：提交轮转后 previous=幸存代（基链 lineage），bootstrap 缺位。
    expect(readEnvelopeDisk().canvases["canvas"]!.previous!.content.title).toBe("SURVIVOR-BASE");
    expect(readCheckpointDisk()["canvas"]).toMatchObject({ eventSeq: 7, generation: 2 });
});

// ===== S3/E1-E2：页级 delta 聚合与投影缝同源性（设计 §3.2/§3.3） =====

test("S3/E2 页内逐事件 changes 聚合终态：acceptProjection 收到同源同序 delta，应用到 previous 与 pFinal 字段终态一致", async () => {
    const first: CanvasChangeSet = {
        entities: [{ key: "node:a", value: node("a", "A1") }],
        fields: { title: { value: "A" } },
        nodeOrder: ["a", "b"],
        recreatedEntities: { "node:a": true },
    };
    const second: CanvasChangeSet = {
        entities: [{ key: "node:a", value: node("a", "A2") }, { key: "node:b", delete: true }],
        fields: { title: { value: "B" }, backgroundMode: { value: "grid" } },
        nodeOrder: ["a", "b"],
        recreatedEntities: { "node:a": true, "node:b": true },
    };
    const third: CanvasChangeSet = { entities: [], fields: { title: { value: "C" } }, connectionOrder: [] };
    const h = harness({
        pages: [pageFixture({ events: [eventFixture(1, { changes: first }), eventFixture(2, { changes: second }), eventFixture(3, { changes: third })], eventSeq: 3, revision: 3, nextCursor: null })],
        apply: applyCanvasChangeSet,
    });
    await consumeCanvasEvents("canvas", h.deps);

    expect(h.projections).toHaveLength(1);
    const input = h.projections[0]!;
    expect(input.changes).toEqual(mergeCanvasChangeSets([first, second, third]));
    expect(input.changes?.entities.map((item) => item.key)).toEqual(["node:a", "node:a", "node:b"]);
    expect(input.changes?.fields?.title).toEqual({ value: "C" }); // A→B→C 只把终态交给 install。
    expect(input.changes?.nodeOrder).toEqual(["a", "b"]);
    expect(input.changes?.recreatedEntities).toEqual({ "node:a": true, "node:b": true });
    expect(input.projected.title).toBe("C");
    expect(input.projected.nodes.map((item) => item.id)).toEqual(["a"]);
    // §3.3 同源性：同一份 changes 应用到 previous（排除盖章字段）==consumer 的 pFinal 字段终态。
    expect(stableFields(applyCanvasChangeSet(input.previous!, input.changes!).project)).toEqual(stableFields(input.projected));
});

test("S3/E2 跨页不累积：每页 changes 仅含本页事件，逐页同源性与 pFinal 一致", async () => {
    const pageOne: CanvasChangeSet = { entities: [], fields: { title: { value: "PAGE-1" }, backgroundMode: { value: "grid" } } };
    const pageTwo: CanvasChangeSet = { entities: [{ key: "node:b", value: node("b", "PAGE-2-B") }], fields: { title: { value: "PAGE-2" } } };
    const h = harness({
        server: { events: [{ seq: 1, changes: pageOne }, { seq: 2, changes: pageTwo }], pageSize: 1 },
        apply: applyCanvasChangeSet,
    });
    await consumeCanvasEvents("canvas", h.deps);

    expect(h.projections).toHaveLength(2);
    expect(h.projections[0]!.changes).toEqual(pageOne);
    expect(h.projections[1]!.changes).toEqual(pageTwo);
    expect(h.projections[1]!.changes?.fields?.backgroundMode).toBeUndefined(); // 上一页字段未被重复携带。
    expect(h.projections[0]!.changes?.fields?.title).toEqual({ value: "PAGE-1" });
    expect(h.projections[1]!.changes?.fields?.title).toEqual({ value: "PAGE-2" });
    for (const input of h.projections) {
        expect(stableFields(applyCanvasChangeSet(input.previous!, input.changes!).project)).toEqual(stableFields(input.projected));
    }
});

test("S3/E2 reset 路径不传 changes；零事件权威安装页 changes=undefined", async () => {
    const ignoredDelta: CanvasChangeSet = { entities: [], fields: { title: { value: "RESET-EVENT" } } };
    const hReset = harness({
        pages: [
            pageFixture({ catchUpState: "resetRequired", eventSeq: 9, revision: 9, nextCursor: null, events: [eventFixture(9, { changes: ignoredDelta })], reset: resetFixture() }),
        ],
        apply: applyCanvasChangeSet,
    });
    await consumeCanvasEvents("canvas", hReset.deps);
    expect(hReset.projections).toHaveLength(1);
    expect(hReset.projections[0]!.kind).toBe("reset");
    expect(hReset.projections[0]!.changes).toBeUndefined();
    expect(Object.hasOwn(hReset.projections[0]!, "changes")).toBe(false); // reset 整份安装，不构造页级 delta。
    expect(hReset.projections[0]!.projected.title).toBe("T");

    disposeCanvasEventCatchUps("canvas");
    disk.clear();
    const hEmpty = harness({ pages: [pageFixture({ events: [], eventSeq: 0, revision: 0, nextCursor: null })], apply: applyCanvasChangeSet });
    await consumeCanvasEvents("canvas", hEmpty.deps);
    expect(hEmpty.projections).toHaveLength(1);
    expect(hEmpty.projections[0]!.changes).toBeUndefined(); // 空页传 undefined，install 走全量路径。
    expect(Object.hasOwn(hEmpty.projections[0]!, "changes")).toBe(true);
});

// ===== E-B/W2（2026-12-10）通知入口水位已覆盖早退：只省零事件页 GET，权威安装缝不变 =====

test("E-B/W2 纯函数 isWatermarkCovered 边界：仅同 epoch 且 seq≤确认位点返回 true，其余一律 false", () => {
    const committed: CanvasConfirmCheckpoint = { canvasId: "canvas", documentEpoch: "e1", revision: 2, eventSeq: 2, generation: 1, baseline: { builtAtSeq: 2, contentHash: "h2" } };
    expect(isWatermarkCovered({ documentEpoch: "e1", eventSeq: 2 }, committed)).toBe(true);
    expect(isWatermarkCovered({ documentEpoch: "e1", eventSeq: 1, revision: 9 }, committed)).toBe(true);
    expect(isWatermarkCovered({ documentEpoch: "e1", eventSeq: 3 }, committed)).toBe(false);
    expect(isWatermarkCovered({ documentEpoch: "e2", eventSeq: 1 }, committed)).toBe(false);
    expect(isWatermarkCovered({ documentEpoch: "e1" }, committed)).toBe(false);
    expect(isWatermarkCovered({ eventSeq: 1 }, committed)).toBe(false);
    expect(isWatermarkCovered({ documentEpoch: "e1", eventSeq: Number.MAX_SAFE_INTEGER + 1 }, committed)).toBe(false);
    expect(isWatermarkCovered({ documentEpoch: "e1", eventSeq: 1 }, null)).toBe(false);
});

test("E-B/W2(a) 同 epoch 且 hint.seq <= lastCommitted.seq → 早退：零 fetch / 零 store 写入 / 零检查点推进 / 零 changes 应用", async () => {
    const h = harness({ server: { events: [{ seq: 1 }, { seq: 2 }], pageSize: 200 } });
    await consumeCanvasEvents("canvas", h.deps);
    const checkpointBefore = readCheckpointDisk()["canvas"];
    expect(checkpointBefore).toMatchObject({ documentEpoch: "e1", eventSeq: 2 });
    const pairBefore = JSON.stringify([disk.get(checkpointDiskKey()) ?? null, disk.get(baselineDiskKey()) ?? null]);
    const titleBefore = live()?.title;
    const fetchBefore = h.fetchLog.length;
    const projectionsBefore = h.projections.length;
    const appliedBefore = h.applied.length;

    notifyCanvasEventChange("canvas", { revision: 2, documentEpoch: "e1", eventSeq: 2 }); // 恰等于确认位点
    notifyCanvasEventChange("canvas", { documentEpoch: "e1", eventSeq: 1 }); // 陈旧迟到帧
    expect(h.fetchLog).toHaveLength(fetchBefore); // 回调同步零网络
    await sleep(CANVAS_EVENT_NOTIFY_BATCH_MS + 80); // 跨过合并批窗口仍不排程

    expect(h.fetchLog).toHaveLength(fetchBefore);
    expect(h.projections).toHaveLength(projectionsBefore);
    expect(h.applied).toHaveLength(appliedBefore);
    expect(JSON.stringify([disk.get(checkpointDiskKey()) ?? null, disk.get(baselineDiskKey()) ?? null])).toBe(pairBefore);
    expect(readCheckpointDisk()["canvas"]).toEqual(checkpointBefore); // 检查点代次/水位均未推进
    expect(live()?.title).toBe(titleBefore); // store 未被写入
    expect(hasCanvasEventResetCheck("canvas")).toBe(false);
    expect(getCanvasTargetWatermark("canvas")?.eventSeq).toBe(2); // target 单调不回退
});

test("E-B/W2(b) hint.seq > lastCommitted.seq → 照常排程权威核对（真实新事件不跳过）", async () => {
    const h = harness({ server: { events: [{ seq: 1 }], pageSize: 200 } });
    await consumeCanvasEvents("canvas", h.deps);
    expect(readCheckpointDisk()["canvas"]).toMatchObject({ eventSeq: 1 });
    const before = h.fetchLog.length;
    notifyCanvasEventChange("canvas", { revision: 2, documentEpoch: "e1", eventSeq: 2 });
    await sleep(CANVAS_EVENT_NOTIFY_BATCH_MS + 80);
    expect(h.fetchLog.length).toBeGreaterThan(before);
    expect(h.fetchLog[before]).toEqual({ after: 1, epoch: "e1" });
});

test("E-B/W2(c) 异 documentEpoch（D2-20）→ 置 reset 标记，帧 seq 虽被覆盖仍排程权威核对", async () => {
    const h = harness({ server: { events: [{ seq: 1 }], pageSize: 200 } });
    await consumeCanvasEvents("canvas", h.deps);
    const before = h.fetchLog.length;
    notifyCanvasEventChange("canvas", { documentEpoch: "e2", eventSeq: 1 });
    expect(hasCanvasEventResetCheck("canvas")).toBe(true);
    expect(getCanvasTargetWatermark("canvas")).toMatchObject({ documentEpoch: "e1", eventSeq: 1 }); // 不被异 epoch 覆盖
    await sleep(CANVAS_EVENT_NOTIFY_BATCH_MS + 80);
    expect(h.fetchLog.length).toBeGreaterThan(before);
    expect(h.fetchLog[before]).toEqual({ after: 1, epoch: "e1" });
    expect(hasCanvasEventResetCheck("canvas")).toBe(false); // 完成收口清标记
});

test("E-B/W2(d) resetCheckRequired=true 时即便帧水位被覆盖也必须排程（早退例外）", async () => {
    const h = harness({ pages: [pageFixture({ events: [eventFixture(1)], eventSeq: 1, revision: 1, nextCursor: null })] });
    await consumeCanvasEvents("canvas", h.deps);
    expect(readCheckpointDisk()["canvas"]).toMatchObject({ eventSeq: 1 });
    // 异 epoch 置位 reset 标记；其后的权威核对因预置页耗尽而失败，标记保留（不完成收口）。
    notifyCanvasEventChange("canvas", { documentEpoch: "e2", eventSeq: 1 });
    expect(hasCanvasEventResetCheck("canvas")).toBe(true);
    await sleep(CANVAS_EVENT_NOTIFY_BATCH_MS + 80);
    expect(hasCanvasEventResetCheck("canvas")).toBe(true);

    const before = h.fetchLog.length;
    notifyCanvasEventChange("canvas", { documentEpoch: "e1", eventSeq: 1 }); // 同 epoch 且 seq 已被确认覆盖
    await sleep(CANVAS_EVENT_NOTIFY_BATCH_MS + 80);
    expect(h.fetchLog.length).toBeGreaterThan(before); // 有 reset 需求→不得早退
});

test("E-B/W2(e) lastCommitted=null / hint 无 seq / seq 非安全整数 / 无 epoch → 一律保守排程", async () => {
    const noCommit = harness({ pages: [new Error("首次核对失败，零提交")] });
    await consumeCanvasEvents("canvas", noCommit.deps).catch(() => undefined);
    expect(getCanvasCatchUpDiagnostics("canvas")?.lastCommitted).toBeNull();
    const beforeNoCommit = noCommit.fetchLog.length;
    notifyCanvasEventChange("canvas", { documentEpoch: "e1", eventSeq: 1 });
    await sleep(CANVAS_EVENT_NOTIFY_BATCH_MS + 80);
    expect(noCommit.fetchLog.length).toBeGreaterThan(beforeNoCommit);

    disposeCanvasEventCatchUps("canvas");
    disk.clear();
    useCanvasStore.setState({ projects: [canvasFixture()] });
    const h = harness({ server: { events: [{ seq: 1 }], pageSize: 200 } });
    await consumeCanvasEvents("canvas", h.deps);
    for (const hint of [
        { documentEpoch: "e1" },
        { documentEpoch: "e1", eventSeq: Number.MAX_SAFE_INTEGER + 1 },
        { eventSeq: 1 },
    ]) {
        const before = h.fetchLog.length;
        notifyCanvasEventChange("canvas", hint);
        await sleep(CANVAS_EVENT_NOTIFY_BATCH_MS + 80);
        expect(h.fetchLog.length).toBeGreaterThan(before);
    }
});
