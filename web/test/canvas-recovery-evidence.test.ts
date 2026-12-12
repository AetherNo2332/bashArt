// PR189 D2 切片 D：恢复定向证据与降频计量（设计文档轮4定稿+勘误 §11；场景 A-D、D2-22、D2-13、§2 R6 矩阵）。
//
// 证据范围三分（§11）：
// - 虚拟时钟窗（本文件场景 A/D）=调度与计数逻辑证据：真实 startCanvasAuthorityProbePolling（与页面同一生产入口）+真实
//   runCanvasEventCatchUp +真实 consumer/两键持久化；mock 仅 HTTP adapter/假权威时钟/存储驱动。
// - 真实后端定向场景（D2-15'）由隔离 VM 常驻实例承接，不在本文件冒充；本文件不声称浏览器 UI 实测。
// - 浏览器 UI 属独立证据类；本文件只用真实派生纯函数/真实 store 数据标志做「无已保存误报」的接线级断言。
//
// 断言纪律：计量=固定操作序列+虚拟时间窗+上下界公式（非硬钉总数）；页请求（追赶分页）与核对探测（周期单页）
// 按调用点分桶（runKind="probe" 的首次 fetch=探测，其余=页）；40ms 合并窗覆盖集中/分散到达。
import { afterEach, beforeEach, expect, test } from "bun:test";
import localforage from "localforage";

import type { CanvasChangeSet } from "../src/lib/canvas/canvas-changes";
import { canvasContentHash, sameCanvasContent } from "../src/lib/canvas/canvas-content";
import { normalizeCanvasProject } from "../src/lib/canvas/canvas-document-normalization";
import { projectCanvasReferenceConnections } from "../src/lib/canvas/canvas-reference-fields";
import { setActiveUserScope } from "../src/lib/user-scope";
import { ApiError, http } from "../src/services/api/request";
import { getCanvasEventPage } from "../src/services/api/canvas-events";
import { getCanvasSyncStatus, getRemoteCanvasProject } from "../src/services/api/user-data";
import {
    CANVAS_EVENT_CATCH_UP_PAGE_LIMIT,
    CANVAS_EVENT_CONFIRM_BASELINES_KEY,
    CANVAS_EVENT_CONFIRM_CHECKPOINT_KEY,
    CANVAS_EVENT_PAIR_LOCK_PREFIX,
    CanvasEventBootstrapRequiredError,
    configureCanvasPairLocks,
    consumeCanvasEvents,
    createCanvasConfirmPairStore,
    deriveCanvasSyncPhase,
    disposeCanvasEventCatchUps,
    getCanvasCatchUpDiagnostics,
    hasCanvasEventResetCheck,
    isCanvasEventPersistenceDegraded,
    type CanvasCommitInput,
    type CanvasConfirmCheckpoint,
    type CanvasEventConsumerDeps,
    type CanvasEventPageDto,
    type CanvasEventResetDto,
    type CanvasPairLocks,
} from "../src/services/canvas-event-consumer";
import { CANVAS_AUTHORITY_PROBE_INTERVAL_MS, startCanvasAuthorityProbePolling } from "../src/services/canvas-event-authority-probe";
import { initializeRemoteUserDataSession, notifyCanvasEventChange, resetRemoteUserDataSync, runCanvasEventCatchUp, saveRemoteUserDataNow } from "../src/services/user-data-sync";
import { flushCanvasStorePersistence, useCanvasStore, type CanvasProject } from "../src/stores/canvas/use-canvas-store";
import { useSyncProgressStore } from "../src/stores/use-sync-progress-store";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "../src/types/canvas";

const originalWindow = globalThis.window;
const originalGet = localforage.getItem;
const originalSet = localforage.setItem;
const originalRemove = localforage.removeItem;
const originalWarn = console.warn;
const originalDebug = console.debug;
const originalHttp = { get: http.get, post: http.post, patch: http.patch, put: http.put, delete: http.delete };

const OCCURRED_AT = "2026-12-06T00:00:00.000Z";
const CANVAS_ID = "canvas";
const AUTHORITY_PROBE_PERIOD_MS = CANVAS_AUTHORITY_PROBE_INTERVAL_MS;
const IDLE_WINDOW_MS = 120_000;
const METER_PAGE_SIZE = 2;
const disk = new Map<string, unknown>();
const windowTimers = new Map<number, { callback: () => void; delay: number }>();
let nextWindowTimer = 1;
let scope: string;
let sequence = 0;
let server: FakeCanvasServer;
let timeline: string[] = [];
let warns: unknown[][] = [];
let pendingRuns: Promise<void>[] = [];

const sleep = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));
const clone = <T>(value: T): T => structuredClone(value);
const equalJson = (left: unknown, right: unknown) => JSON.stringify(left ?? null) === JSON.stringify(right ?? null);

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

// ===== 假服务端（外部 HTTP 边界；假权威水位/回执/事件流/分页/换代 reset） =====

type StoredEvent = { eventSeq: number; documentEpoch: string; revision: number; operationId: string; changes: CanvasChangeSet; occurredAt: string };
type OpsRequest = { mutationId: string; baseRevision?: number; operations: Array<Record<string, unknown>>; editProofs?: unknown[]; clientCapabilities?: string[] };
type RunKind = "probe" | null;

class FakeCanvasServer {
    doc: CanvasProject;
    epoch: string;
    revision: number;
    eventSeq: number;
    pageSize: number;
    events: StoredEvent[] = [];
    resetOverride: CanvasEventResetDto | null = null;
    counts = { fullGet: 0, eventsGet: 0, eventsProbe: 0, eventsPage: 0, statusGet: 0, ops: 0, opsReplay: 0 };
    opsLog: Array<{ mutationId: string; body: OpsRequest }> = [];
    receipts = new Map<string, { digest: string; response: unknown }>();
    eventsCalls = 0;
    opsCalls = 0;
    failEventsAt = 0;
    failOpsBeforeAt = 0;
    failOpsAfterApplyAt = 0;
    eventsGate?: Promise<void>;
    eventsStarted?: () => void;
    activeOps = 0;
    activeEvents = 0;
    maxActiveEvents = 0;
    runKind: RunKind = null;
    runFirst = false;
    storeAtCheckpointWrite: CanvasProject | null = null;

    constructor(options: { doc?: CanvasProject; events?: Array<{ seq: number; changes: CanvasChangeSet; operationId?: string }>; epoch?: string; pageSize?: number; revision?: number } = {}) {
        this.doc = normalizeCanvasProject(clone(options.doc ?? projectFixture()));
        this.epoch = options.epoch ?? "e1";
        this.pageSize = options.pageSize ?? 200;
        this.revision = options.revision ?? this.doc.revision ?? 1;
        this.doc.revision = this.revision;
        this.eventSeq = 0;
        for (const seed of options.events ?? []) {
            this.eventSeq = Math.max(this.eventSeq, seed.seq);
            this.revision = Math.max(this.revision, seed.seq);
            this.events.push({ eventSeq: seed.seq, documentEpoch: this.epoch, revision: seed.seq, operationId: seed.operationId ?? `seed-${seed.seq}`, changes: clone(seed.changes), occurredAt: OCCURRED_AT });
        }
        this.doc.revision = this.revision;
    }

    summary() {
        return { id: this.doc.id, title: this.doc.title, projectId: this.doc.projectId, revision: this.doc.revision ?? this.revision, createdAt: this.doc.createdAt, updatedAt: this.doc.updatedAt };
    }

    resetPage(): CanvasEventResetDto {
        return (
            this.resetOverride ?? {
                canvasId: CANVAS_ID,
                documentEpoch: this.epoch,
                revision: this.revision,
                eventSeq: this.eventSeq,
                document: clone(this.doc),
            }
        );
    }

    publishRemote(changes: CanvasChangeSet, operationId = `remote-${this.eventSeq + 1}`) {
        applyChangeSetToDocument(this.doc, changes);
        this.revision += 1;
        this.eventSeq += 1;
        this.doc.revision = this.revision;
        const event: StoredEvent = { eventSeq: this.eventSeq, documentEpoch: this.epoch, revision: this.revision, operationId, changes: clone(changes), occurredAt: OCCURRED_AT };
        this.events.push(event);
        return event;
    }

    async eventsPage(canvasId: string, query: { after?: number; epoch?: string; limit?: number }) {
        this.counts.eventsGet += 1;
        const probe = this.runKind === "probe" && this.runFirst;
        this.runFirst = false;
        if (probe) this.counts.eventsProbe += 1;
        else this.counts.eventsPage += 1;
        this.eventsCalls += 1;
        this.eventsStarted?.();
        if (this.eventsGate) await this.eventsGate;
        if (this.failEventsAt && this.eventsCalls === this.failEventsAt) throw new Error("隔离 VM 模拟事件页网络中断");
        this.activeEvents += 1;
        this.maxActiveEvents = Math.max(this.maxActiveEvents, this.activeEvents);
        try {
            const after = Number(query.after ?? 0);
            const top = { canvasId, documentEpoch: this.epoch, revision: this.revision, eventSeq: this.eventSeq };
            if (query.epoch !== undefined && query.epoch !== this.epoch) {
                return { ...top, events: [], nextCursor: null, catchUpState: "epochMismatch", reset: this.resetPage() } satisfies CanvasEventPageDto;
            }
            const limit = query.limit === undefined ? this.pageSize : Math.max(1, Math.min(200, query.limit));
            const remaining = this.events.filter((event) => event.eventSeq > after);
            const slice = remaining.slice(0, limit);
            const last = slice.at(-1);
            const nextCursor = last && last.eventSeq < this.eventSeq ? String(last.eventSeq) : null;
            return { ...top, events: clone(slice), nextCursor, catchUpState: "contiguous" } satisfies CanvasEventPageDto;
        } finally {
            this.activeEvents -= 1;
        }
    }

    fullProject() {
        this.counts.fullGet += 1;
        return { project: clone(this.doc) };
    }

    status() {
        this.counts.statusGet += 1;
        return { revision: this.revision, serverTime: OCCURRED_AT, leases: [], agent: null };
    }

    async operations(data: OpsRequest) {
        this.counts.ops += 1;
        this.opsCalls += 1;
        this.opsLog.push({ mutationId: data.mutationId, body: clone(data) });
        const digest = JSON.stringify({ baseRevision: data.baseRevision ?? null, operations: data.operations });
        const existing = this.receipts.get(data.mutationId);
        if (existing) {
            if (existing.digest !== digest) throw new ApiError("mutation ID reused", { status: 409, reason: "canvas_mutation_id_reused" });
            this.counts.opsReplay += 1;
            return clone(existing.response);
        }
        if (this.failOpsBeforeAt && this.opsCalls === this.failOpsBeforeAt) throw new Error("隔离 VM 模拟提交结果未知（服务端未写入）");
        this.activeOps += 1;
        try {
            const changes = applyOperationsToDocument(this.doc, data.operations);
            this.revision += 1;
            this.eventSeq += 1;
            this.doc.revision = this.revision;
            this.events.push({ eventSeq: this.eventSeq, documentEpoch: this.epoch, revision: this.revision, operationId: data.mutationId, changes, occurredAt: OCCURRED_AT });
            const response = { project: this.summary(), mutationId: data.mutationId };
            this.receipts.set(data.mutationId, { digest, response: clone(response) });
            if (this.failOpsAfterApplyAt && this.opsCalls === this.failOpsAfterApplyAt) throw new Error("隔离 VM 模拟回执丢失（服务端已提交）");
            return clone(response);
        } finally {
            this.activeOps -= 1;
        }
    }
}

// ===== 假文档/变更集工具 =====

const textNode = (id: string, title: string, extra: Partial<CanvasNodeData> = {}): CanvasNodeData => ({ id, type: CanvasNodeType.Text, title, position: { x: 0, y: 0 }, width: 100, height: 80, ...extra });
const projectFixture = (id = CANVAS_ID): CanvasProject =>
    normalizeCanvasProject({
        id,
        revision: 1,
        title: "T",
        createdAt: "2026-12-06",
        updatedAt: "2026-12-06",
        nodes: [textNode("a", "A")],
        connections: [],
        chatSessions: [],
        activeChatId: null,
        backgroundMode: "dots",
        showImageInfo: false,
        viewport: { x: 0, y: 0, k: 1 },
        previsScenes: [],
    } as CanvasProject);

const entityChanges = (value: CanvasNodeData | CanvasConnection, kind: "node" | "connection" = "node"): CanvasChangeSet => ({ entities: [{ key: `${kind}:${value.id}`, value: clone(value as unknown as Record<string, unknown>) }] });
const deleteChanges = (kind: "node" | "connection", id: string): CanvasChangeSet => ({ entities: [{ key: `${kind}:${id}`, delete: true }] });
const fieldChanges = (field: string, value: unknown): CanvasChangeSet => ({ entities: [], fields: { [field]: { value } } });

function applyChangeSetToDocument(doc: CanvasProject, changes: CanvasChangeSet) {
    let nodes = doc.nodes;
    let connections = doc.connections;
    for (const change of changes.entities ?? []) {
        const separator = change.key.indexOf(":");
        const kind = change.key.slice(0, separator);
        const id = change.key.slice(separator + 1);
        if (kind === "node") {
            if (change.delete) nodes = nodes.filter((item) => item.id !== id);
            else if (change.value) nodes = [...nodes.filter((item) => item.id !== id), clone(change.value as unknown as CanvasNodeData)];
        } else if (kind === "connection") {
            if (change.delete) connections = connections.filter((item) => item.id !== id);
            else if (change.value) connections = [...connections.filter((item) => item.id !== id), clone(change.value as unknown as CanvasConnection)];
        }
    }
    if (changes.nodeOrder) {
        const byId = new Map(nodes.map((node) => [node.id, node]));
        const ordered = changes.nodeOrder.flatMap((id: string) => (byId.has(id) ? [byId.get(id)!] : []));
        nodes = [...ordered, ...nodes.filter((node) => !changes.nodeOrder!.includes(node.id))];
    }
    if (changes.connectionOrder) {
        const byId = new Map(connections.map((connection) => [connection.id, connection]));
        const ordered = changes.connectionOrder.flatMap((id: string) => (byId.has(id) ? [byId.get(id)!] : []));
        connections = [...ordered, ...connections.filter((connection) => !changes.connectionOrder!.includes(connection.id))];
    }
    for (const [field, change] of Object.entries(changes.fields ?? {})) {
        if (field === "nodes" || field === "connections") continue;
        (doc as unknown as Record<string, unknown>)[field] = change && !change.delete ? clone(change.value) : null;
    }
    doc.nodes = nodes;
    doc.connections = connections;
}

const getPath = (target: unknown, path: string): unknown => path.split(".").reduce<unknown>((value, key) => (value && typeof value === "object" ? (value as Record<string, unknown>)[key] : undefined), target);
const setPath = (target: Record<string, unknown>, path: string, value: unknown) => {
    const keys = path.split(".");
    const last = keys.pop()!;
    let cursor: Record<string, unknown> = target;
    for (const key of keys) {
        const next = cursor[key];
        if (!next || typeof next !== "object") cursor[key] = {};
        cursor = cursor[key] as Record<string, unknown>;
    }
    cursor[last] = clone(value);
};

function applyOperationsToDocument(doc: CanvasProject, operations: Array<Record<string, unknown>>): CanvasChangeSet {
    const changes: CanvasChangeSet = { entities: [] };
    const fields: Record<string, { value?: unknown }> = {};
    for (const operation of operations) {
        const type = String(operation.type);
        if (type === "create_canvas") {
            Object.assign(doc, clone(operation.patch ?? {}));
        } else if (type === "create_node") {
            const node = clone(operation.node as CanvasNodeData);
            doc.nodes = [...doc.nodes.filter((item) => item.id !== node.id), node];
            changes.entities.push({ key: `node:${node.id}`, value: node as unknown as Record<string, unknown> });
        } else if (type === "patch_node") {
            const id = String(operation.id);
            const index = doc.nodes.findIndex((node) => node.id === id);
            if (index < 0) throw new ApiError("canvas object missing", { status: 409, reason: "canvas_object_missing" });
            const node = clone(doc.nodes[index]!);
            for (const [path, before] of Object.entries((operation.before ?? {}) as Record<string, unknown>)) {
                if (!equalJson(getPath(node, path), before)) throw new ApiError("field conflict", { status: 409, reason: "canvas_field_conflict" });
            }
            for (const [path, value] of Object.entries((operation.patch ?? {}) as Record<string, unknown>)) setPath(node as unknown as Record<string, unknown>, path, value);
            doc.nodes = [...doc.nodes.slice(0, index), node, ...doc.nodes.slice(index + 1)];
            changes.entities.push({ key: `node:${id}`, value: node as unknown as Record<string, unknown> });
        } else if (type === "remove_node") {
            const id = String(operation.id);
            doc.nodes = doc.nodes.filter((node) => node.id !== id);
            changes.entities.push({ key: `node:${id}`, delete: true });
        } else if (type === "create_connection" || type === "update_connection") {
            const connection = clone(operation.connection as CanvasConnection);
            doc.connections = [...doc.connections.filter((item) => item.id !== connection.id), connection];
            changes.entities.push({ key: `connection:${connection.id}`, value: connection as unknown as Record<string, unknown> });
        } else if (type === "remove_connection") {
            const id = String(operation.id);
            doc.connections = doc.connections.filter((connection) => connection.id !== id);
            changes.entities.push({ key: `connection:${id}`, delete: true });
        } else if (type === "set_field") {
            const field = String(operation.field);
            (doc as unknown as Record<string, unknown>)[field] = clone(operation.value);
            fields[field] = { value: operation.value };
        } else {
            throw new Error(`隔离 VM 假服务端不支持的操作：${type}`);
        }
    }
    if (Object.keys(fields).length) changes.fields = fields;
    return changes;
}

// ===== HTTP 边界替换（唯一 mock 面） =====

type TestHttp = {
    get: (url: string, config?: { params?: Record<string, unknown>; signal?: AbortSignal }) => Promise<unknown>;
    patch: (url: string, data?: unknown) => Promise<unknown>;
    post: (url: string, data?: unknown) => Promise<unknown>;
    put: (url: string, data?: unknown) => Promise<unknown>;
    delete: (url: string) => Promise<unknown>;
};
const testHttp = http as unknown as TestHttp;

function installHttpBoundary() {
    testHttp.get = async (url, config) => {
        const id = decodeURIComponent(url.split("/canvas-projects/")[1]?.split("/")[0] ?? "");
        if (url.endsWith("/events") && id === CANVAS_ID) return server.eventsPage(CANVAS_ID, (config?.params ?? {}) as { after?: number; epoch?: string; limit?: number });
        if (url.endsWith("/sync-status") && id === CANVAS_ID) return server.status();
        if (url === `/canvas-projects/${encodeURIComponent(CANVAS_ID)}`) return server.fullProject();
        throw new Error(`隔离 VM 假的 HTTP GET 未登记：${url}`);
    };
    testHttp.patch = async (url, data) => {
        if (url === `/canvas-projects/${encodeURIComponent(CANVAS_ID)}/operations`) return server.operations(data as OpsRequest);
        throw new Error(`隔离 VM 假的 HTTP PATCH 未登记：${url}`);
    };
    testHttp.post = async (url, data) => {
        if (url.includes("/edit-lease")) return { serverTime: OCCURRED_AT, token: "lease-token", ...(data as object) };
        if (url === "/assets/batch") return { assets: [] };
        throw new Error(`隔离 VM 假的 HTTP POST 未登记：${url}`);
    };
    testHttp.put = async (url) => {
        throw new Error(`隔离 VM 假的 HTTP PUT 未登记：${url}`);
    };
    testHttp.delete = async (url) => {
        throw new Error(`隔离 VM 假的 HTTP DELETE 未登记：${url}`);
    };
}

// ===== 磁盘/存储假件与读取 =====

const checkpointDiskKey = (prefix = scope) => `${CANVAS_EVENT_CONFIRM_CHECKPOINT_KEY}:user:${prefix}`;
const baselineDiskKey = (prefix = scope) => `${CANVAS_EVENT_CONFIRM_BASELINES_KEY}:user:${prefix}`;
const journalDiskKey = (prefix = scope) => `yingce:canvas-mutation-journal:user:${prefix}`;

type RawGeneration = { remoteContentHash: string; builtAtSeq: number; content: CanvasProject; anchored: boolean };
type RawEnvelope = { version: number; canvases: Record<string, { current: RawGeneration | null; previous: RawGeneration | null }> };

function readCheckpointDisk(prefix = scope): Record<string, CanvasConfirmCheckpoint> {
    const raw = disk.get(checkpointDiskKey(prefix));
    return raw ? (JSON.parse(String(raw)) as Record<string, CanvasConfirmCheckpoint>) : {};
}
function readEnvelopeDisk(prefix = scope): RawEnvelope {
    const raw = disk.get(baselineDiskKey(prefix));
    return raw ? (JSON.parse(String(raw)) as RawEnvelope) : { version: 2, canvases: {} };
}
function readJournalRaw(prefix = scope): string | null {
    const raw = disk.get(journalDiskKey(prefix));
    return raw === undefined ? null : String(raw);
}
function readJournal(prefix = scope): Array<Record<string, unknown>> {
    const raw = readJournalRaw(prefix);
    return raw ? (JSON.parse(raw) as Array<Record<string, unknown>>) : [];
}
const hashOf = (project: CanvasProject) => canvasContentHash(project);
const pipelineHashOf = async (project: CanvasProject) => canvasContentHash(projectCanvasReferenceConnections(normalizeCanvasProject(project)));
const live = () => useCanvasStore.getState().openProject(CANVAS_ID);
const storeTitle = () => live()?.title;
const nodeTitle = (id = "a") => live()?.nodes.find((node) => node.id === id)?.title;

// ===== 虚拟时钟（startCanvasAuthorityProbePolling 的注入调度环境；不是生产调度语义的替代） =====

class VirtualClock {
    now = 0;
    private timers = new Map<number, { at: number; callback: () => void }>();
    private nextId = 1;
    readonly schedule = (callback: () => void, delay: number) => {
        const id = this.nextId++;
        this.timers.set(id, { at: this.now + delay, callback });
        return id;
    };
    readonly clear = (id: number) => {
        this.timers.delete(id);
    };
    async advance(ms: number) {
        const target = this.now + ms;
        for (;;) {
            let nextId: number | undefined;
            let next: { at: number; callback: () => void } | undefined;
            for (const [id, timer] of this.timers) {
                if (timer.at <= target && (!next || timer.at < next.at)) {
                    nextId = id;
                    next = timer;
                }
            }
            if (nextId === undefined || !next) break;
            this.timers.delete(nextId);
            this.now = next.at;
            next.callback();
            await this.settle();
        }
        this.now = target;
    }
    async settle() {
        let emptyRounds = 0;
        for (let round = 0; round < 120; round += 1) {
            const runs = pendingRuns.splice(0);
            if (!runs.length) {
                await sleep(1);
                emptyRounds += 1;
                if (!pendingRuns.length && emptyRounds >= 3) return;
                continue;
            }
            emptyRounds = 0;
            await Promise.all(runs);
        }
    }
}

// ===== harness 驱动 =====

async function boot(options: { doc?: CanvasProject; events?: Array<{ seq: number; changes: CanvasChangeSet; operationId?: string }>; epoch?: string; pageSize?: number; revision?: number } = {}) {
    server = new FakeCanvasServer(options);
    const doc = clone(server.doc);
    useCanvasStore.setState({ projects: [{ ...doc, remoteContentHash: await hashOf(doc) }] });
    await flushCanvasStorePersistence();
    await initializeRemoteUserDataSession("user");
    await runCanvasEventCatchUp(CANVAS_ID);
    await flushCanvasStorePersistence();
    return server;
}

function editCanvas(mutator: (project: CanvasProject) => CanvasProject) {
    const current = live();
    if (!current) throw new Error("画布未打开");
    const next = mutator(current);
    useCanvasStore.setState((state) => ({ projects: state.projects.map((project) => (project.id === CANVAS_ID ? next : project)) }));
    return next;
}

async function saveExpectFailure() {
    let error: unknown;
    try {
        await saveRemoteUserDataNow(CANVAS_ID);
    } catch (caught) {
        error = caught;
    }
    await flushCanvasStorePersistence();
    expect(error).toBeInstanceOf(Error);
    return error;
}

/** 造「草稿已入 journal 但服务端未写入」的持久条目（切代/恢复证据的 pending 状态）。 */
async function createUnknownJournal() {
    server.failOpsBeforeAt = server.opsCalls + 1;
    await saveExpectFailure();
    const journal = readJournal();
    expect(journal.length).toBeGreaterThan(0);
    return journal[0]!;
}

function commitInput(canvasId: string, project: CanvasProject, seq: number, epoch = "e1"): Omit<CanvasCommitInput, "contentHash"> {
    return { canvasId, expected: { generation: 0, identity: "" }, watermark: { canvasId, documentEpoch: epoch, revision: seq, eventSeq: seq }, content: project, builtAtSeq: seq };
}

function phaseOf(projectId: string) {
    // 与 canvas-sync-status 同构的派生输入（仅取数据标志，不 import 页面组件）。
    const progress = useSyncProgressStore.getState().syncingProjects[projectId];
    return deriveCanvasSyncPhase({
        conflict: progress?.errorKind === "conflict",
        resetting: hasCanvasEventResetCheck(projectId),
        inFlight: progress?.phase === "saving" || progress?.phase === "uploading",
        catchingUp: false,
        pendingLocal: Boolean(progress && (progress.phase === "local" || progress.phase === "pending" || progress.phase === "error" || (progress.pendingChanges ?? 0) > 0 || progress.localPhase === "pending" || progress.localPhase === "error")),
    });
}

beforeEach(() => {
    Object.defineProperty(globalThis, "window", {
        configurable: true,
        value: {
            setTimeout: (callback: () => void, delay: number) => {
                const id = nextWindowTimer++;
                windowTimers.set(id, { callback, delay });
                return id;
            },
            clearTimeout: (id: number) => {
                windowTimers.delete(id);
            },
            localStorage: {
                getItem: (key: string) => (disk.has(key) ? String(disk.get(key)) : null),
                setItem: (key: string, value: string) => {
                    disk.set(key, value);
                },
            },
            addEventListener: () => {},
            removeEventListener: () => {},
        },
    });
    resetRemoteUserDataSync();
    disposeCanvasEventCatchUps();
    disk.clear();
    windowTimers.clear();
    timeline = [];
    warns = [];
    pendingRuns = [];
    sequence += 1;
    scope = `recovery-${sequence}`;
    setActiveUserScope(scope);
    configureCanvasPairLocks(new BarrierMutex());
    localforage.getItem = (async (key: string) => disk.get(key) ?? null) as typeof localforage.getItem;
    localforage.setItem = (async (key: string, value: unknown) => {
        const name = String(key);
        if (name.includes("confirm-checkpoints")) {
            timeline.push("checkpoint");
            if (server) server.storeAtCheckpointWrite = live();
        } else if (name.includes(CANVAS_EVENT_CONFIRM_BASELINES_KEY)) {
            timeline.push("baseline");
        } else {
            timeline.push("other");
        }
        disk.set(key, value);
        return value;
    }) as typeof localforage.setItem;
    localforage.removeItem = async (key: string) => {
        disk.delete(key);
    };
    console.warn = ((...args: unknown[]) => {
        warns.push(args);
    }) as typeof console.warn;
    console.debug = (() => {}) as typeof console.debug;
    installHttpBoundary();
    useCanvasStore.setState({ projects: [] });
    useSyncProgressStore.getState().clearAll();
});

afterEach(async () => {
    try {
        await flushCanvasStorePersistence();
    } catch {
        // 清理期持久化失败不覆盖用例结论
    }
    resetRemoteUserDataSync();
    disposeCanvasEventCatchUps();
    testHttp.get = originalHttp.get;
    testHttp.post = originalHttp.post;
    testHttp.patch = originalHttp.patch;
    testHttp.put = originalHttp.put;
    testHttp.delete = originalHttp.delete;
    localforage.getItem = originalGet;
    localforage.setItem = originalSet;
    localforage.removeItem = originalRemove;
    console.warn = originalWarn;
    console.debug = originalDebug;
    useCanvasStore.setState({ projects: [] });
    windowTimers.clear();
    pendingRuns = [];
    if (originalWindow === undefined) delete (globalThis as { window?: unknown }).window;
    else Object.defineProperty(globalThis, "window", { configurable: true, value: originalWindow });
});

// ===== §11 场景 A：最后一条通知遗漏（权威水位前进+零通知→核对周期发现落后→追赶收口） =====

test("§11/A 最后一条通知遗漏：虚拟时钟推过 30s 核对周期→自确认位点追赶至 nextCursor=null；确认四要素=假权威且持久、store 一致、fullGET=0、页/探测分桶守界、持久化先于水位推进", async () => {
    const s = await boot({ doc: projectFixture(), pageSize: METER_PAGE_SIZE });
    for (let index = 1; index <= 6; index += 1) s.publishRemote(fieldChanges("title", `e${index}`), `remote-${index}`);
    s.counts.eventsGet = 0;
    s.counts.eventsProbe = 0;
    s.counts.eventsPage = 0;
    s.counts.statusGet = 0;
    s.counts.fullGet = 0;

    const clock = new VirtualClock();
    let probes = 0;
    const probeErrors: unknown[] = [];
    // 与页面同一生产入口 startCanvasAuthorityProbePolling：状态轮询 2s 节奏原样，内容核对由 30s 门控触发；
    // 仅注入虚拟时钟/可见性环境，不手写门控逻辑。
    const controller = startCanvasAuthorityProbePolling({
        canvasId: CANVAS_ID,
        pollStatus: async (signal) => {
            if (signal.aborted) return;
            await getCanvasSyncStatus(CANVAS_ID, signal);
        },
        runCatchUp: async (id) => {
            probes += 1;
            s.runKind = "probe";
            s.runFirst = true;
            const run = runCanvasEventCatchUp(id);
            pendingRuns.push(run);
            try {
                return await run;
            } finally {
                s.runKind = null;
            }
        },
        interval: () => 2_000,
        probeIntervalMs: CANVAS_AUTHORITY_PROBE_INTERVAL_MS,
        environment: { hidden: () => false, online: () => true, listen: () => () => {}, schedule: clock.schedule, clear: clock.clear },
        now: () => clock.now,
        foregroundListen: false,
        onProbeError: (error) => probeErrors.push(error),
        probeOnStart: true,
    });
    await clock.settle();
    // 初始探测（t0）发现落后并完成首次追赶；窗口 [T0,T1] 从发现后开始计。
    const discoveryProbes = probes;
    const discoveryPages = s.counts.eventsPage;
    expect(discoveryProbes).toBe(1);
    expect(discoveryPages).toBe(Math.ceil(6 / METER_PAGE_SIZE) - 1);
    await clock.advance(IDLE_WINDOW_MS);
    controller.stop();
    await clock.settle();
    await flushCanvasStorePersistence();
    expect(probeErrors).toEqual([]);

    const backlogPages = Math.ceil(6 / METER_PAGE_SIZE);
    const periodicProbes = Math.floor(IDLE_WINDOW_MS / AUTHORITY_PROBE_PERIOD_MS);
    // ④ 分桶计量：探测=初始发现 1 + 窗内周期 floor(120/30)=4；页请求=追赶分页续页 backlogPages-1；总数=两者之和。
    expect(s.counts.eventsProbe).toBe(1 + periodicProbes);
    expect(s.counts.eventsPage).toBe(backlogPages - 1);
    expect(s.counts.eventsGet).toBe(s.counts.eventsProbe + s.counts.eventsPage);
    expect(s.counts.eventsGet).toBeLessThanOrEqual(backlogPages + periodicProbes); // 上界：发现/追赶页 + 窗内核对次数
    expect(s.counts.eventsGet).toBeGreaterThanOrEqual(backlogPages); // 下界：至少一轮发现+追赶
    // ③ 硬门禁：全程零全量 GET。
    expect(s.counts.fullGet).toBe(0);
    // 状态轮询计量守界（§11③）：≤ ceil(窗长/状态周期)+首轮；生命周期默认 2s。
    expect(s.counts.statusGet).toBeLessThanOrEqual(Math.ceil(IDLE_WINDOW_MS / 2_000) + 1);
    // A′ 计量：常规配对/锚路径不得触发权威引导读。
    expect(getCanvasCatchUpDiagnostics(CANVAS_ID)?.bootstrapReads ?? 0).toBe(0);
    // ① 确认四要素 == 假权威值，且持久后重载仍成立。
    const authority = { canvasId: CANVAS_ID, documentEpoch: s.epoch, revision: s.revision, eventSeq: s.eventSeq };
    const checkpoint = readCheckpointDisk()[CANVAS_ID]!;
    expect(checkpoint).toMatchObject(authority);
    const reloaded = await createCanvasConfirmPairStore({ locks: new BarrierMutex(), scopeProvider: () => scope }).load(CANVAS_ID);
    expect(reloaded.checkpoint).toMatchObject(authority);
    expect(reloaded.paired?.builtAtSeq).toBe(authority.eventSeq);
    expect(await hashOf(reloaded.paired!.content)).toBe(reloaded.paired!.remoteContentHash);
    // ② store 内容与假文档一致。
    expect(sameCanvasContent(live() ?? undefined, s.doc)).toBe(true);
    // ⑤ 持久化先于水位推进（timeline）：每次提交基线写先于检查点写；检查点落盘时 store 已安装本轮投影。
    expect(timeline.lastIndexOf("baseline")).toBeLessThan(timeline.lastIndexOf("checkpoint"));
    expect(s.storeAtCheckpointWrite && sameCanvasContent(s.storeAtCheckpointWrite, s.doc)).toBe(true);
});

// ===== §11 场景 B：半途失败可续追 =====

test("§11/B 半途失败可续追：确认停页边界、自持久位点完整重追、零行以权威 eventSeq 核对收口", async () => {
    const s = await boot({ doc: projectFixture(), pageSize: METER_PAGE_SIZE });
    for (let index = 1; index <= 6; index += 1) s.publishRemote(fieldChanges("title", `t${index}`), `remote-${index}`);
    s.counts.eventsGet = 0;
    s.failEventsAt = s.eventsCalls + 2;
    await runCanvasEventCatchUp(CANVAS_ID);
    await flushCanvasStorePersistence();
    const stopped = readCheckpointDisk()[CANVAS_ID]!;
    expect(stopped.eventSeq).toBe(2); // 页边界=本页最后已安装事件行四要素
    expect(stopped.eventSeq).toBeLessThanOrEqual(s.eventSeq);
    expect(storeTitle()).toBe("t2");
    expect(s.counts.fullGet).toBe(0);
    s.failEventsAt = 0;
    const before = s.counts.eventsGet;
    await runCanvasEventCatchUp(CANVAS_ID);
    await flushCanvasStorePersistence();
    expect(readCheckpointDisk()[CANVAS_ID]!.eventSeq).toBe(6);
    expect(storeTitle()).toBe("t6");
    expect(s.counts.eventsGet - before).toBe(2); // after=2 续起：3..4、5..6；不重读已确认页
    // 零行≠完成，以权威 eventSeq 核对结束：相等时零行页仍携带权威水位，确认保持。
    await runCanvasEventCatchUp(CANVAS_ID);
    expect(readCheckpointDisk()[CANVAS_ID]!.eventSeq).toBe(6);
    expect(s.counts.fullGet).toBe(0);
});

// ===== §11 场景 C：换代漂移（reset 重装+草稿保留+无已保存误报） =====

test("§11/C 换代漂移：epochMismatch reset 重装切换确认水位，journal 草稿保留，展示派生不得报已保存", async () => {
    const s = await boot({ doc: projectFixture(), events: [{ seq: 1, changes: entityChanges(projectFixture().nodes[0]!, "node") }] });
    editCanvas((project) => ({ ...project, nodes: project.nodes.map((node) => (node.id === "a" ? { ...node, title: "LOCAL" } : node)) }));
    await flushCanvasStorePersistence();
    await createUnknownJournal();
    const journalBefore = readJournalRaw();
    const nextDoc = normalizeCanvasProject({ ...projectFixture(), revision: 10, nodes: [textNode("a", "REMOTE")] } as CanvasProject);
    s.epoch = "e2";
    s.doc = nextDoc;
    s.revision = 10;
    s.eventSeq = 7;
    s.resetOverride = { canvasId: CANVAS_ID, documentEpoch: "e2", revision: 10, eventSeq: 7, document: clone(nextDoc) };
    await runCanvasEventCatchUp(CANVAS_ID);
    await flushCanvasStorePersistence();
    expect(readCheckpointDisk()[CANVAS_ID]).toMatchObject({ documentEpoch: "e2", revision: 10, eventSeq: 7 });
    expect(nodeTitle()).toContain("LOCAL");
    expect(readJournalRaw()).toBe(journalBefore);
    const baseline = readEnvelopeDisk().canvases[CANVAS_ID]!.current!;
    expect(baseline.content.nodes[0]!.title).toBe("REMOTE");
    expect(await hashOf(baseline.content)).toBe(baseline.remoteContentHash);
    // 重载：reset 四要素持久，配对有效。
    const reloaded = await createCanvasConfirmPairStore({ locks: new BarrierMutex(), scopeProvider: () => scope }).load(CANVAS_ID);
    expect(reloaded.checkpoint).toMatchObject({ documentEpoch: "e2", revision: 10, eventSeq: 7 });
    // 无「已保存」误报：pending 草稿仍在，派生相位不得为 synced，文案不得声称已保存。
    const progress = useSyncProgressStore.getState().syncingProjects[CANVAS_ID];
    expect(phaseOf(CANVAS_ID)).not.toBe("synced");
    expect(progress?.message ?? "").not.toContain("已保存到云端");
    expect(nodeTitle()).toContain("LOCAL");
});

// ===== §11 场景 D：通知+核对双活 single-flight 合并与计数守界 =====

test("§11/D 通知+核对双活：生产 authority probe 在途 probeNow 返回同一 promise→single-flight 合并且并发恒 1；40ms 合并窗不放大请求", async () => {
    const s = await boot({ doc: projectFixture(), pageSize: METER_PAGE_SIZE });
    for (let index = 1; index <= 4; index += 1) s.publishRemote(fieldChanges("title", `d${index}`), `remote-${index}`);
    s.counts.eventsGet = 0;
    s.counts.eventsProbe = 0;
    s.counts.eventsPage = 0;
    const gate = deferred();
    const started = deferred();
    s.eventsGate = gate.promise;
    s.eventsStarted = started.release;
    let probeCalls = 0;
    const probeErrors: unknown[] = [];
    const controller = startCanvasAuthorityProbePolling({
        canvasId: CANVAS_ID,
        pollStatus: () => {},
        runCatchUp: async (id) => {
            probeCalls += 1;
            return runCanvasEventCatchUp(id);
        },
        interval: () => 2_000,
        probeIntervalMs: CANVAS_AUTHORITY_PROBE_INTERVAL_MS,
        environment: { hidden: () => false, online: () => true, listen: () => () => {}, schedule: (callback, delay) => setTimeout(callback, delay), clear: (timer) => clearTimeout(timer) },
        foregroundListen: false,
        onProbeError: (error) => probeErrors.push(error),
        probeOnStart: false,
    });
    const flight = controller.probeNow();
    await started.promise;
    // 模块契约：probeNow 在途返回同一 active promise（不新开流）；并置 pending 收尾补跑位。
    const sameFlight = controller.probeNow();
    expect(sameFlight).toBe(flight);
    // 通知与核对双活：在途期间到达（集中到达=40ms 窗口合并；不产生第二条并发流）。
    notifyCanvasEventChange(CANVAS_ID, { documentEpoch: s.epoch, revision: s.revision, eventSeq: s.eventSeq });
    notifyCanvasEventChange(CANVAS_ID, { documentEpoch: s.epoch, revision: Math.max(1, s.revision - 1), eventSeq: Math.max(1, s.eventSeq - 1) });
    gate.release();
    await flight;
    await sleep(180); // 40ms 合并窗 + probe pending 收尾轮 + 通知合并轮
    controller.stop();
    await flushCanvasStorePersistence();
    expect(probeErrors).toEqual([]);
    expect(probeCalls).toBeGreaterThanOrEqual(2); // 首轮 + 在途 probeNow 的 pending 补跑
    expect(s.maxActiveEvents).toBe(1); // single-flight：并发 events 请求恒 1
    const pages = Math.ceil(4 / METER_PAGE_SIZE);
    expect(s.counts.eventsPage).toBeLessThanOrEqual(pages + 2); // 追赶 2 页 + pending 补跑/通知合并至多两轮零行
    expect(s.counts.eventsPage).toBeGreaterThanOrEqual(pages);
    expect(s.counts.eventsProbe).toBe(0);
    expect(readCheckpointDisk()[CANVAS_ID]!.eventSeq).toBe(4);
    expect(storeTitle()).toBe("d4");
    expect(s.counts.fullGet).toBe(0);
});

// ===== §11 D2-22：真实 adapter 级页片证据（显式 limit=2、≥120 事件、>50 页片、记录实际页数/让位点/续起游标） =====

test("§11/D2-22 真实 adapter 页片：显式 limit=2 下 120 事件实跑 60 页；首跑 50 页让位于 seq=100，二跑自 after=100 续起收口", async () => {
    const doc = projectFixture();
    doc.nodes = [textNode("n", "t0")];
    doc.revision = 0;
    server = new FakeCanvasServer({ doc, pageSize: 200, revision: 0 });
    installHttpBoundary();
    for (let index = 1; index <= 120; index += 1) server.publishRemote(entityChanges({ ...server.doc.nodes[0]!, title: `t${index}` } as CanvasNodeData), `remote-${index}`);
    useCanvasStore.setState({ projects: [{ ...clone(server.doc), remoteContentHash: await hashOf(server.doc) }] });

    const persist = createCanvasConfirmPairStore({ locks: new BarrierMutex(), scopeProvider: () => scope });
    const queries: Array<{ after: number; epoch?: string; limit?: number }> = [];
    const projections: number[] = [];
    const deps: CanvasEventConsumerDeps = {
        scope: () => scope,
        epochProvider: () => 1,
        // 真实 adapter（getCanvasEventPage）由用例显式指定 limit=2；假 adapter 遵守并在 query.limit 上留下证据。
        fetcher: async (canvasId, query) => {
            const metered = { ...query, limit: 2 };
            queries.push({ after: metered.after, epoch: metered.epoch, limit: metered.limit });
            return getCanvasEventPage(canvasId, metered);
        },
        persist,
        confirmBaselineAnchor: () => ({ content: doc }),
        acceptProjection: async ({ projected, watermark }) => {
            projections.push(watermark.eventSeq);
            useCanvasStore.setState((state) => ({ projects: state.projects.map((project) => (project.id === CANVAS_ID ? projected : project)) }));
            await flushCanvasStorePersistence();
        },
    };
    disposeCanvasEventCatchUps();
    await consumeCanvasEvents(CANVAS_ID, deps);
    const firstRun = queries.slice();
    const checkpointAfterFirst = readCheckpointDisk()[CANVAS_ID]!;
    expect(firstRun).toHaveLength(CANVAS_EVENT_CATCH_UP_PAGE_LIMIT); // 50 页 = 有界工作片让位
    expect(firstRun.every((query) => query.limit === 2)).toBe(true);
    expect(firstRun[0]!.after).toBe(0);
    expect(firstRun.at(-1)!.after).toBe(98); // 第 50 页覆盖 99..100
    expect(checkpointAfterFirst.eventSeq).toBe(100); // 让位点=持久确认位点
    expect(checkpointAfterFirst.revision).toBe(100);
    const yieldPoint = checkpointAfterFirst.eventSeq;
    const resumeCursor = checkpointAfterFirst.eventSeq;
    expect(resumeCursor).toBe(100);
    await consumeCanvasEvents(CANVAS_ID, deps);
    const secondRun = queries.slice(firstRun.length);
    expect(secondRun).toHaveLength(10); // 101..120 = 10 页
    expect(secondRun[0]).toMatchObject({ after: 100, epoch: "e1", limit: 2 });
    expect(readCheckpointDisk()[CANVAS_ID]).toMatchObject({ eventSeq: 120, revision: 120 });
    expect(live()!.nodes[0]!.title).toBe("t120");
    // 证据面：实际页数 60>50、让位点 100、续起游标 100；页请求全部显式 limit=2（命名不构成证据，数值才构成）。
    expect(queries).toHaveLength(60);
    expect(queries).toHaveLength(Math.ceil(120 / 2));
    expect(projections.length).toBe(60);
    expect(server.counts.fullGet).toBe(0);
    expect(yieldPoint).toBe(100);
});

// ===== §11 D2-13：事件实体值与全量 GET 文档 JSON 同构（A/B 切片首用例义务收口） =====

test("§11/D2-13 值同构：事件 changes.entities[].value 与全量 GET document 节点/连线 JSON 逐字节一致且无内部标记字段", async () => {
    const doc = projectFixture();
    doc.nodes = [textNode("a", "A", { metadata: { prompt: "P" } as CanvasNodeData["metadata"] }), textNode("b", "B")];
    doc.connections = [{ id: "c", fromNodeId: "a", toNodeId: "b" }];
    server = new FakeCanvasServer({ doc });
    installHttpBoundary();
    server.publishRemote(
        {
            entities: [
                { key: "node:a", value: clone(server.doc.nodes[0] as unknown as Record<string, unknown>) },
                { key: "connection:c", value: clone(server.doc.connections[0] as unknown as Record<string, unknown>) },
            ],
        },
        "remote-shape",
    );
    const page = await getCanvasEventPage(CANVAS_ID, { after: 0 });
    const remote = await getRemoteCanvasProject(CANVAS_ID);
    const eventNode = page.events[0]!.changes.entities.find((change) => change.key === "node:a")!;
    const eventConnection = page.events[0]!.changes.entities.find((change) => change.key === "connection:c")!;
    const remoteNode = remote.project.nodes.find((node) => node.id === "a")!;
    const remoteConnection = remote.project.connections.find((connection) => connection.id === "c")!;
    expect(JSON.stringify(eventNode.value)).toBe(JSON.stringify(remoteNode));
    expect(JSON.stringify(eventConnection.value)).toBe(JSON.stringify(remoteConnection));
    expect(Object.keys(eventNode.value!).sort()).toEqual(Object.keys(remoteNode).sort());
    // 公共面包不得出现内部标记/协议字段（发现泄漏属 D2 阻塞项，前端不得过滤掩盖）。
    for (const leaked of ["inverse", "clientId", "actorId", "entityVersions", "entityGenerations", "expectedVersions", "protocolVersion"]) {
        expect(eventNode.value).not.toHaveProperty(leaked);
        expect(eventConnection.value).not.toHaveProperty(leaked);
    }
});

// ===== A′（D2-29）恢复前提：无配对/无幸存/无锚→权威引导基先行；真实接线级证据（接线脚本承担真实 API 面） =====

test("A′ 权威引导基：分页跨页+同实体 set/delete/recreate，引导后页中失败停在页边界；重载无引导续追，createdAt 与检查点锚严格哈希一致", async () => {
    const v1 = textNode("a", "V1", { createdAt: "2026-12-06T00:00:00.000Z", updatedAt: "2026-12-06T00:00:00.000Z" });
    const v2 = textNode("a", "V2", { createdAt: "2026-12-06T00:00:00.000Z", updatedAt: "2026-12-06T00:00:00.000Z" });
    const v3 = textNode("a", "V3", { createdAt: "2026-12-06T00:00:00.000Z", updatedAt: "2026-12-06T00:00:00.000Z" });
    const doc = normalizeCanvasProject({ ...projectFixture(), revision: 4, nodes: [v3], createdAt: "2026-12-06T00:00:00.000Z" } as CanvasProject);
    server = new FakeCanvasServer({
        doc,
        pageSize: METER_PAGE_SIZE,
        revision: 4,
        events: [
            { seq: 1, changes: entityChanges(v1) },
            { seq: 2, changes: entityChanges(v2) },
            { seq: 3, changes: deleteChanges("node", "a") },
            { seq: 4, changes: entityChanges(v3) },
        ],
    });
    installHttpBoundary();
    useCanvasStore.setState({ projects: [{ ...clone(doc), remoteContentHash: await hashOf(doc) }] });
    await flushCanvasStorePersistence();
    const pairStore = createCanvasConfirmPairStore({ locks: new BarrierMutex(), scopeProvider: () => scope });
    let bootstrapReads = 0;
    const fetchLog: Array<{ after: number; epoch?: string }> = [];
    const fetcher: CanvasEventConsumerDeps["fetcher"] = async (id, query) => {
        fetchLog.push({ after: query.after, epoch: query.epoch });
        return getCanvasEventPage(id, query);
    };
    const accept = async (input: Parameters<NonNullable<CanvasEventConsumerDeps["acceptProjection"]>>[0]) => {
        useCanvasStore.setState((state) => ({ projects: state.projects.map((item) => (item.id === CANVAS_ID ? input.projected : item)) }));
        await flushCanvasStorePersistence();
    };
    const deps = (persistStore: ReturnType<typeof createCanvasConfirmPairStore>, bootstrap: CanvasEventConsumerDeps["bootstrapProject"]): CanvasEventConsumerDeps => ({
        scope: () => scope,
        epochProvider: () => 1,
        fetcher,
        persist: persistStore,
        acceptProjection: accept,
        bootstrapProject: bootstrap,
    });
    // 首次：无配对/无幸存/无内存锚→必须引导；第二页失败→确认停页边界（seq2），不越界。
    server.failEventsAt = server.eventsCalls + 2;
    const firstError = await consumeCanvasEvents(
        CANVAS_ID,
        deps(pairStore, async () => {
            bootstrapReads += 1;
            return clone(server.doc);
        }),
    ).then(
        () => undefined,
        (error: unknown) => error,
    );
    expect(firstError).toBeInstanceOf(Error);
    expect(bootstrapReads).toBe(1);
    expect(getCanvasCatchUpDiagnostics(CANVAS_ID)?.bootstrapReads).toBe(1);
    const stopped = readCheckpointDisk()[CANVAS_ID]!;
    expect(stopped.eventSeq).toBe(2);
    expect(stopped.revision).toBe(2);
    expect(live()!.nodes[0]!.title).toBe("V2");
    expect(readEnvelopeDisk().canvases[CANVAS_ID]!.current!.content.nodes[0]!.title).toBe("V2");
    // 重载等价：有配对检查点→不得再引导；after=确认位点；完整重追至 V3。
    disposeCanvasEventCatchUps();
    server.failEventsAt = 0;
    const reloadPairStore = createCanvasConfirmPairStore({ locks: new BarrierMutex(), scopeProvider: () => scope });
    let reloadBootstrapReads = 0;
    const reloadFetchStart = fetchLog.length;
    await consumeCanvasEvents(
        CANVAS_ID,
        deps(reloadPairStore, async () => {
            reloadBootstrapReads += 1;
            return clone(server.doc);
        }),
    );
    expect(reloadBootstrapReads).toBe(0);
    expect(fetchLog[reloadFetchStart]).toMatchObject({ after: 2, epoch: "e1" });
    const finalCheckpoint = readCheckpointDisk()[CANVAS_ID]!;
    expect(finalCheckpoint).toMatchObject({ eventSeq: 4, revision: 4 });
    const envelope = readEnvelopeDisk().canvases[CANVAS_ID]!;
    const current = envelope.current!;
    expect(current.content.nodes[0]!.title).toBe("V3");
    expect(current.content.createdAt).toBe("2026-12-06T00:00:00.000Z");
    const authoritative = (await getRemoteCanvasProject(CANVAS_ID)).project;
    const authoritativeHash = await pipelineHashOf(authoritative);
    expect(current.remoteContentHash).toBe(authoritativeHash);
    expect(finalCheckpoint.baseline.contentHash).toBe(authoritativeHash);
    expect(await hashOf(current.content)).toBe(current.remoteContentHash);
    expect(await pipelineHashOf(live()!)).toBe(authoritativeHash);
    expect(sameCanvasContent(live() ?? undefined, authoritative)).toBe(true);
});

test("A′ 引导失败→不确认→重试成功：缺注入/返回 null 均 fail-fast 零消费零写；注入权威基后完成确认（生成元数据 createdAt 入锚）", async () => {
    const doc = { ...projectFixture(), createdAt: "2026-12-06T00:00:00.000Z", updatedAt: "2026-12-06T00:00:00.000Z" } as CanvasProject;
    server = new FakeCanvasServer({ doc });
    installHttpBoundary();
    useCanvasStore.setState({ projects: [{ ...clone(doc), remoteContentHash: await hashOf(doc), title: "STORE-DIRTY" }] });
    await flushCanvasStorePersistence();
    const pairStore = createCanvasConfirmPairStore({ locks: new BarrierMutex(), scopeProvider: () => scope });
    const fetchLog: number[] = [];
    const fetcher: CanvasEventConsumerDeps["fetcher"] = async (id, query) => {
        fetchLog.push(query.after);
        return getCanvasEventPage(id, query);
    };
    const baseDeps = (bootstrap?: CanvasEventConsumerDeps["bootstrapProject"]): CanvasEventConsumerDeps => ({
        scope: () => scope,
        epochProvider: () => 1,
        fetcher,
        persist: pairStore,
        acceptProjection: async (input) => {
            useCanvasStore.setState((state) => ({ projects: state.projects.map((item) => (item.id === CANVAS_ID ? input.projected : item)) }));
            await flushCanvasStorePersistence();
        },
        ...(bootstrap ? { bootstrapProject: bootstrap } : {}),
    });
    // 相1：缺注入=配置错误 fail-fast（零事件网络、两键零写、store 原样）。
    const missing = await consumeCanvasEvents(CANVAS_ID, baseDeps()).then(
        () => undefined,
        (error: unknown) => error,
    );
    expect(missing).toBeInstanceOf(CanvasEventBootstrapRequiredError);
    expect((missing as CanvasEventBootstrapRequiredError).reason).toBe("bootstrap-injection-missing");
    expect(fetchLog).toHaveLength(0);
    expect(disk.has(checkpointDiskKey())).toBe(false);
    expect(disk.has(baselineDiskKey())).toBe(false);
    expect(live()?.title).toBe("STORE-DIRTY");
    // 相2：返回 null=引导未成立→拒绝，零写。
    disposeCanvasEventCatchUps();
    const nulled = await consumeCanvasEvents(
        CANVAS_ID,
        baseDeps(async () => null),
    ).then(
        () => undefined,
        (error: unknown) => error,
    );
    expect(nulled).toBeInstanceOf(CanvasEventBootstrapRequiredError);
    expect((nulled as CanvasEventBootstrapRequiredError).reason).toBe("bootstrap-returned-null");
    expect(fetchLog).toHaveLength(0);
    expect(disk.has(checkpointDiskKey())).toBe(false);
    expect(disk.has(baselineDiskKey())).toBe(false);
    // 相3：重试注入权威引导基→零事件页完成确认；createdAt 在基线内容且锚严格哈希一致。
    disposeCanvasEventCatchUps();
    let bootstrapReads = 0;
    await consumeCanvasEvents(
        CANVAS_ID,
        baseDeps(async () => {
            bootstrapReads += 1;
            return clone(server.doc);
        }),
    );
    expect(bootstrapReads).toBe(1);
    expect(getCanvasCatchUpDiagnostics(CANVAS_ID)?.bootstrapReads).toBe(1);
    expect(fetchLog).toEqual([0]);
    const checkpoint = readCheckpointDisk()[CANVAS_ID]!;
    const current = readEnvelopeDisk().canvases[CANVAS_ID]!.current!;
    expect(checkpoint).toMatchObject({ eventSeq: 0, revision: 1, generation: 1 });
    expect(current.content.createdAt).toBe("2026-12-06T00:00:00.000Z");
    expect(current.remoteContentHash).toBe(await pipelineHashOf(server.doc));
    expect(checkpoint.baseline.contentHash).toBe(current.remoteContentHash);
    expect(await hashOf(current.content)).toBe(current.remoteContentHash);
});

// ===== §2/R6 + D2-25：持久化边界注错与真实重载配对核验 =====

test("§2/R6 边界① 基线写失败：确认持久写入关闭（降级镜像），磁盘旧对完整，重载配对仍有效", async () => {
    const s = await boot({ doc: projectFixture() });
    s.publishRemote(fieldChanges("title", "NEXT"), "remote-1");
    const innerSet = localforage.setItem;
    let injected = false;
    localforage.setItem = (async (key: string, value: unknown) => {
        if (!injected && String(key).includes(CANVAS_EVENT_CONFIRM_BASELINES_KEY)) {
            injected = true;
            throw new Error("隔离 VM 基线写失败（边界①）");
        }
        return innerSet(key, value);
    }) as typeof localforage.setItem;
    await runCanvasEventCatchUp(CANVAS_ID);
    await flushCanvasStorePersistence();
    expect(injected).toBe(true);
    // 磁盘仍是边界前的完整旧对；halting 方向=旧水位+已装投影。
    const checkpoint = readCheckpointDisk()[CANVAS_ID]!;
    expect(checkpoint.eventSeq).toBe(0);
    const envelope = readEnvelopeDisk().canvases[CANVAS_ID]!;
    expect(envelope.current!.builtAtSeq).toBe(0);
    expect(await hashOf(envelope.current!.content)).toBe(envelope.current!.remoteContentHash);
    // 降级可观测（禁止把会话内存确认呈现为已持久）。
    expect(isCanvasEventPersistenceDegraded(CANVAS_ID)).toBe(true);
    expect(useSyncProgressStore.getState().syncingProjects[CANVAS_ID]?.phase ?? "").not.toBe("done");
    // 同一会话的新访问器先读降级镜像继续确认；磁盘旧对仍保持边界前内容。
    const reloaded = await createCanvasConfirmPairStore({ locks: new BarrierMutex(), scopeProvider: () => scope }).load(CANVAS_ID);
    expect(reloaded.checkpoint).toMatchObject({ eventSeq: 1 });
    expect(reloaded.paired?.builtAtSeq).toBe(1);
    expect(await hashOf(reloaded.paired!.content)).toBe(reloaded.paired!.remoteContentHash);
});

test("§2/R6 边界② 检查点写失败（基线已写）：磁盘处于「current=新代/previous=旧代」可回退窗口，重载按 previous 恢复旧对", async () => {
    const s = await boot({ doc: projectFixture() });
    s.publishRemote(fieldChanges("title", "NEXT"), "remote-1");
    const innerSet = localforage.setItem;
    let injected = false;
    localforage.setItem = (async (key: string, value: unknown) => {
        if (!injected && String(key).includes("confirm-checkpoints")) {
            injected = true;
            throw new Error("隔离 VM 检查点写失败（边界②）");
        }
        return innerSet(key, value);
    }) as typeof localforage.setItem;
    await runCanvasEventCatchUp(CANVAS_ID);
    await flushCanvasStorePersistence();
    expect(injected).toBe(true);
    const diskCheckpoint = readCheckpointDisk()[CANVAS_ID]!;
    const envelope = readEnvelopeDisk().canvases[CANVAS_ID]!;
    expect(diskCheckpoint.eventSeq).toBe(0); // 检查点仍旧代
    expect(envelope.current!.builtAtSeq).toBe(1); // 基线新代已落盘
    expect(envelope.previous!.builtAtSeq).toBe(0); // 可回退旧代真实存在
    expect(await hashOf(envelope.previous!.content)).toBe(envelope.previous!.remoteContentHash);
    // 真实重载：锚点命中 previous→配对恢复为 (W0,B0)，不会把新代部分投影当完整确认。
    const reloaded = await createCanvasConfirmPairStore({ locks: new BarrierMutex(), scopeProvider: () => scope }).load(CANVAS_ID);
    expect(reloaded.checkpoint).toMatchObject({ eventSeq: 0 });
    expect(reloaded.paired?.builtAtSeq).toBe(0);
    expect(reloaded.paired?.content.title).toBe("T");
});

test("§2/R6 边界②后③前 seam 失败：基线已写、检查点未写→重载命中 previous 回退旧对；store 未获部分投影", async () => {
    const s = await boot({ doc: projectFixture() });
    s.publishRemote(fieldChanges("title", "NEXT"), "remote-1");
    const storeBefore = live();
    const persist = createCanvasConfirmPairStore({ locks: new BarrierMutex(), scopeProvider: () => scope });
    // 验收缝注入=消费模块冻结 deps 的 acceptProjection；生产 user-data-sync 验收缝不提供测试注错面，故此处直接驱动
    // 同一真实 consumer+两键持久化（不冒充页面接线）。
    await expect(
        consumeCanvasEvents(CANVAS_ID, {
            scope: () => scope,
            epochProvider: () => 1,
            persist,
            acceptProjection: async () => {
                throw new Error("隔离 VM 验收缝失败（基线写后、检查点写前）");
            },
        }),
    ).rejects.toThrow("隔离 VM 验收缝失败");
    const checkpoint = readCheckpointDisk()[CANVAS_ID]!;
    const envelope = readEnvelopeDisk().canvases[CANVAS_ID]!;
    expect(checkpoint.eventSeq).toBe(0);
    expect(envelope.current!.builtAtSeq).toBe(1);
    expect(envelope.previous!.builtAtSeq).toBe(0);
    expect(await hashOf(envelope.previous!.content)).toBe(envelope.previous!.remoteContentHash);
    // 部分投影未安装：store 保持缝前内容；重载按 previous 恢复旧对。
    expect(live()).toEqual(storeBefore);
    const reloaded = await createCanvasConfirmPairStore({ locks: new BarrierMutex(), scopeProvider: () => scope }).load(CANVAS_ID);
    expect(reloaded.checkpoint).toMatchObject({ eventSeq: 0 });
    expect(reloaded.paired?.builtAtSeq).toBe(0);
});

test("§2/R6 同实体 set/delete/recreate：逐页确认+重载后配对内容与最终投影语义等值（非调用顺序断言）", async () => {
    const s = await boot({ doc: projectFixture(), pageSize: 1 });
    s.publishRemote(entityChanges({ ...s.doc.nodes[0]!, title: "V2" } as CanvasNodeData), "remote-set");
    s.publishRemote(deleteChanges("node", "a"), "remote-delete");
    s.publishRemote(entityChanges(textNode("a", "V3"), "node"), "remote-recreate");
    await runCanvasEventCatchUp(CANVAS_ID);
    await flushCanvasStorePersistence();
    expect(readCheckpointDisk()[CANVAS_ID]!.eventSeq).toBe(3);
    expect(live()!.nodes).toHaveLength(1);
    expect(live()!.nodes[0]!.title).toBe("V3");
    const envelope = readEnvelopeDisk().canvases[CANVAS_ID]!;
    expect(envelope.current!.builtAtSeq).toBe(3);
    expect(envelope.current!.content.nodes[0]!.title).toBe("V3");
    expect(envelope.previous!.builtAtSeq).toBe(2);
    expect(envelope.previous!.content.nodes).toHaveLength(0); // 删除代真实保留在 previous
    expect(await hashOf(envelope.current!.content)).toBe(envelope.current!.remoteContentHash);
    const reloaded = await createCanvasConfirmPairStore({ locks: new BarrierMutex(), scopeProvider: () => scope }).load(CANVAS_ID);
    expect(reloaded.checkpoint).toMatchObject({ eventSeq: 3 });
    expect(reloaded.paired?.content.nodes[0]!.title).toBe("V3");
    expect(reloaded.expected.generation).toBe(readCheckpointDisk()[CANVAS_ID]!.generation);
});

test("§2/R6 恢复中再次失败+debounce 草稿：首跑无部分确认，重试全量重追；确认基线恒为纯远端 P，草稿只留 store", async () => {
    const doc = projectFixture();
    const s = await boot({
        doc,
        events: [{ seq: 1, changes: entityChanges({ ...doc.nodes[0]! }, "node") }],
        pageSize: 3,
    });
    // 模拟真实重载：检查点缺失（锚点无有效配对）→R4 after=0；但保留磁盘幸存基线=确认基线候选。
    disk.delete(checkpointDiskKey());
    editCanvas((project) => ({ ...project, nodes: project.nodes.map((node) => (node.id === "a" ? { ...node, title: "LOCAL" } : node)) }));
    await flushCanvasStorePersistence(); // debounce 窗口：编辑尚未写 journal
    expect(readJournal()).toEqual([]);
    const baselineBefore = disk.get(baselineDiskKey());
    s.publishRemote(fieldChanges("title", "REMOTE"), "remote-2");
    s.counts.eventsGet = 0;
    s.failEventsAt = s.eventsCalls + 1; // 恢复首跑即失败：不得产生任何部分确认
    await runCanvasEventCatchUp(CANVAS_ID);
    await flushCanvasStorePersistence();
    expect(disk.has(checkpointDiskKey())).toBe(false);
    expect(disk.get(baselineDiskKey())).toBe(baselineBefore);
    expect(nodeTitle()).toBe("LOCAL");
    expect(s.counts.fullGet).toBe(0);
    // 重试完整重追：零有效配对→after=0，按页重建；基线=P（纯远端），store 草稿经 §6.5 谓词保留。
    s.failEventsAt = 0;
    await runCanvasEventCatchUp(CANVAS_ID);
    await flushCanvasStorePersistence();
    expect(readCheckpointDisk()[CANVAS_ID]!.eventSeq).toBe(2);
    expect(readEnvelopeDisk().canvases[CANVAS_ID]!.current!.content.title).toBe("REMOTE");
    expect(nodeTitle()).toContain("LOCAL");
    expect(s.counts.fullGet).toBe(0);
    const reloaded = await createCanvasConfirmPairStore({ locks: new BarrierMutex(), scopeProvider: () => scope }).load(CANVAS_ID);
    expect(reloaded.checkpoint).toMatchObject({ eventSeq: 2 });
    expect(reloaded.paired?.content.title).toBe("REMOTE");
    expect(reloaded.paired?.builtAtSeq).toBe(2);
});

test("§2/R6 跨标签页旧 W 迟到写门：旧代桩尝试提交→CAS 拒绝且两键逐字节零变化，重载仍为新对", async () => {
    await boot({ doc: projectFixture() });
    const mutex = new BarrierMutex();
    const tabA = createCanvasConfirmPairStore({ locks: mutex, scopeProvider: () => scope });
    const tabB = createCanvasConfirmPairStore({ locks: mutex, scopeProvider: () => scope });
    const loadA = await tabA.load(CANVAS_ID);
    const loadB = await tabB.load(CANVAS_ID);
    const newer = { ...projectFixture(), title: "W30" } as CanvasProject;
    const older = { ...projectFixture(), title: "W20" } as CanvasProject;
    expect((await tabA.commit({ ...commitInput(CANVAS_ID, newer, 30), contentHash: await hashOf(newer), expected: loadA.expected })).status).toBe("committed");
    const snapshot = JSON.stringify({ checkpoint: disk.get(checkpointDiskKey()), baseline: disk.get(baselineDiskKey()) });
    const stale = await tabB.commit({ ...commitInput(CANVAS_ID, older, 20), contentHash: await hashOf(older), expected: loadB.expected });
    expect(stale.status).toBe("rejected-stale");
    expect(JSON.stringify({ checkpoint: disk.get(checkpointDiskKey()), baseline: disk.get(baselineDiskKey()) })).toBe(snapshot);
    expect(readCheckpointDisk()[CANVAS_ID]).toMatchObject({ eventSeq: 30 });
    const reloaded = await tabB.load(CANVAS_ID);
    expect(reloaded.checkpoint).toMatchObject({ eventSeq: 30 });
    expect(reloaded.paired?.content.title).toBe("W30");
    expect(mutex.names.every((name) => name.startsWith(`${CANVAS_EVENT_PAIR_LOCK_PREFIX}${scope}`))).toBe(true);
});

void equalJson;
void warns;
