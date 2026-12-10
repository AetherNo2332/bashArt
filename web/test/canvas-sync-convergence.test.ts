// PR189 D2 切片 D：交错矩阵（设计文档 docs/design/canvas-frontend-event-consumption.md 轮4定稿+勘误 §9 全部 15 例）。
//
// 证据纪律（§9 门禁 / §11 接线纪律）：
// - 本文件是「真实消费链」harness：真实 canvas-event-consumer（consumeCanvasEvents/配对持久化/R5-A 锁内 CAS）
//   + 真实 user-data-sync（initializeRemoteUserDataSession/runCanvasEventCatchUp/saveRemoteUserDataNow/journal/ACK 排程）
//   + 真实 useCanvasStore / useSyncProgressStore / 真实 localforage 键路径（磁盘假件仅替换驱动）。
// - mock 仅限外部边界：HTTP adapter（替换 http 方法，假服务端维护假权威水位/回执/事件流）、WS 帧入口
//   （本文件用 notifyCanvasEventChange 作为真实通知入口的替身来源，连接状态由用例控制）、计时器（user-data-sync
//   自动保存使用可手动拨动的 window 定时器队列）。绝不 import 页面组件/生命周期 hook；调度入口直接调用
//   runCanvasEventCatchUp（与 use-canvas-project-lifecycle 同一真实导出）。
// - 锁 = 注入真实互斥实现 BarrierMutex（promise 链独占=Web Locks 语义等价件）；bun 无 navigator.locks，
//   不允许以顺序旧值桩冒充并发证据（D2-28）。
// - 中断注入/写失败均标注「隔离 VM」；断言以磁盘两键实际内容+重载配对有效性为准，不以调用顺序充证。
// - 覆盖 15 例：#1 同节点竞争/#2 字段级/#3 顺序/#4 删除/#5 reset+pending/#6 在途远端/#7 重试恒键/
//   #8 双通道竞态/#9 切账号/#10 WS 断连/#11 通知合并/#12 分页中断/#13 多批 ACK/#14 viewport-only/#15 跨标签页双开。
import { afterEach, beforeEach, expect, test } from "bun:test";
import localforage from "localforage";

import type { CanvasChangeSet } from "../src/lib/canvas/canvas-changes";
import { canvasContentHash } from "../src/lib/canvas/canvas-content";
import { normalizeCanvasProject } from "../src/lib/canvas/canvas-document-normalization";
import { setActiveUserScope } from "../src/lib/user-scope";
import { ApiError, http } from "../src/services/api/request";
import {
    CANVAS_EVENT_CONFIRM_BASELINES_KEY,
    CANVAS_EVENT_CONFIRM_CHECKPOINT_KEY,
    CANVAS_EVENT_PAIR_LOCK_PREFIX,
    configureCanvasPairLocks,
    createCanvasConfirmPairStore,
    deriveCanvasSyncPhase,
    disposeCanvasEventCatchUps,
    getCanvasCatchUpDiagnostics,
    getCanvasTargetWatermark,
    hasCanvasEventResetCheck,
    type CanvasCommitInput,
    type CanvasConfirmCheckpoint,
    type CanvasEventPageDto,
    type CanvasEventResetDto,
    type CanvasPairLocks,
} from "../src/services/canvas-event-consumer";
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
const disk = new Map<string, unknown>();
const windowTimers = new Map<number, { callback: () => void; delay: number }>();
let nextWindowTimer = 1;
let scope: string;
let sequence = 0;
let server: FakeCanvasServer;
let warns: unknown[][] = [];

const sleep = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));
async function waitForCondition(predicate: () => boolean, timeoutMs = 3_000, label = "condition") {
    const deadline = Date.now() + timeoutMs;
    while (Date.now() < deadline) {
        if (predicate()) return;
        await sleep(20);
    }
    throw new Error(`${label} 超时（${timeoutMs}ms）`);
}
const clone = <T>(value: T): T => structuredClone(value);
const equalJson = (left: unknown, right: unknown) => JSON.stringify(left ?? null) === JSON.stringify(right ?? null);

// ===== 真实互斥锁（D2-28：锁语义为被测对象；promise 链独占=Web Locks barrier 等价件） =====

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

// ===== 假服务端（外部 HTTP 边界的唯一替身；假权威水位/回执/事件流/分页/换代 reset） =====

type StoredEvent = { eventSeq: number; documentEpoch: string; revision: number; operationId: string; changes: CanvasChangeSet; occurredAt: string };
type OpsRequest = { mutationId: string; baseRevision?: number; operations: Array<Record<string, unknown>>; editProofs?: unknown[]; clientCapabilities?: string[] };
type RunKind = "probe" | "notify" | null;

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
    beforeOps?: () => void;
    opsGate?: Promise<void>;
    opsStarted?: () => void;
    eventsGate?: Promise<void>;
    eventsStarted?: () => void;
    activeOps = 0;
    activeEvents = 0;
    maxActiveEvents = 0;
    runKind: RunKind = null;
    runFirst = false;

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

    /** 远端权威写入：更新假文档+权威 revision/eventSeq+事件行（operationId=远端面标识）。 */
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
        this.beforeOps?.();
        this.opsStarted?.();
        if (this.opsGate) await this.opsGate;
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
const nodeOrderChanges = (order: string[]): CanvasChangeSet => ({ entities: [], nodeOrder: order });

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
            changes.fields = { ...(changes.fields ?? {}), ...Object.fromEntries(Object.entries((operation.patch ?? {}) as Record<string, unknown>).map(([key, value]) => [key, { value }])) };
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

// ===== HTTP 边界替换（唯一 mock 面；原方法在 afterEach 恢复） =====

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
        if (url.includes("/edit-lease")) return { serverTime: OCCURRED_AT, token: "lease-token", lease: undefined, ...(data as object) };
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

// ===== 磁盘/存储假件（真实键路径，值语义与 localforage 一致） =====

const checkpointDiskKey = (prefix = scope) => `${CANVAS_EVENT_CONFIRM_CHECKPOINT_KEY}:user:${prefix}`;
const baselineDiskKey = (prefix = scope) => `${CANVAS_EVENT_CONFIRM_BASELINES_KEY}:user:${prefix}`;
const legacyBaselineDiskKey = (prefix = scope) => `yingce:canvas-confirmed-baselines:user:${prefix}`;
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
/** LEGACY 域（旧链专有）：pre-D2 原数组格式；与 PAIRING v2 键严格分离。 */
function readLegacyBaselines(prefix = scope): CanvasProject[] {
    const raw = disk.get(legacyBaselineDiskKey(prefix));
    return raw ? (JSON.parse(String(raw)) as CanvasProject[]) : [];
}
function expectNoPairWrites(prefix = scope) {
    expect(disk.has(checkpointDiskKey(prefix))).toBe(false);
    expect(disk.has(baselineDiskKey(prefix))).toBe(false);
}
const hashOf = (project: CanvasProject) => canvasContentHash(project);
const live = () => useCanvasStore.getState().openProject(CANVAS_ID);
const storeTitle = () => live()?.title;
const nodeTitle = (id = "a") => live()?.nodes.find((node) => node.id === id)?.title;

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

async function settleNetwork(ms = 500) {
    const startedAt = Date.now();
    let quiet = 0;
    while (Date.now() - startedAt < ms) {
        await sleep(10);
        if (server?.activeOps) quiet = 0;
        else quiet += 1;
        if (quiet >= 4) return;
    }
}

async function drainWindowTimers(rounds = 6) {
    for (let round = 0; round < rounds; round++) {
        if (!windowTimers.size) break;
        const batch = [...windowTimers.values()];
        windowTimers.clear();
        for (const timer of batch) timer.callback();
        await sleep(5);
        await settleNetwork();
    }
    await settleNetwork(120);
}

async function waitForNotifications() {
    await sleep(120);
    await settleNetwork();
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

/** 造「草稿已入 journal 但服务端未写入」的持久条目（结果未知=原 mutationId 保留）。 */
async function createUnknownJournal() {
    server.failOpsBeforeAt = server.opsCalls + 1;
    await saveExpectFailure();
    const journal = readJournal();
    expect(journal.length).toBeGreaterThan(0);
    return journal[0]!;
}

/** 造「服务端已提交但回执丢失」的持久条目（重试必须原键命中回执）。 */
async function createLostReceiptJournal() {
    server.failOpsAfterApplyAt = server.opsCalls + 1;
    await saveExpectFailure();
    const journal = readJournal();
    expect(journal.length).toBeGreaterThan(0);
    return journal[0]!;
}

function commitInput(canvasId: string, project: CanvasProject, seq: number, epoch = "e1"): Omit<CanvasCommitInput, "contentHash"> {
    return { canvasId, expected: { generation: 0, identity: "" }, watermark: { canvasId, documentEpoch: epoch, revision: seq, eventSeq: seq }, content: project, builtAtSeq: seq };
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
    warns = [];
    sequence += 1;
    scope = `convergence-${sequence}`;
    setActiveUserScope(scope);
    configureCanvasPairLocks(new BarrierMutex());
    localforage.getItem = (async (key: string) => disk.get(key) ?? null) as typeof localforage.getItem;
    localforage.setItem = (async (key: string, value: unknown) => {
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
    if (originalWindow === undefined) delete (globalThis as { window?: unknown }).window;
    else Object.defineProperty(globalThis, "window", { configurable: true, value: originalWindow });
});

// ===== ★#1 同节点竞争（草稿不丢+服务端裁决+分层不混同） =====

test("§9★#1 同节点竞争：服务端同节点写入冲突→服务端拒绝裁决，草稿留 store；PAIRING 事件基线与旧链 LEGACY 保存域隔离，检查点不越位", async () => {
    const s = await boot({ doc: projectFixture() });
    editCanvas((project) => ({ ...project, nodes: project.nodes.map((node) => (node.id === "a" ? { ...node, title: "LOCAL" } : node)) }));
    await flushCanvasStorePersistence();
    // 服务端在本次提交前写入同节点远端标题（他人事件），随后本次 patch 的 before 校验失败=服务端裁决。
    s.beforeOps = () => {
        s.beforeOps = undefined;
        s.publishRemote(entityChanges({ ...s.doc.nodes[0]!, title: "REMOTE" } as CanvasNodeData), "remote-1");
    };
    // 冲突后的 reconcile 重建 journal；替换提交再次失败（写入前网络中断）→草稿仍留待重放。
    s.failOpsBeforeAt = s.opsCalls + 2;
    const error = await saveExpectFailure();
    expect(error).toBeInstanceOf(Error);
    expect(s.counts.fullGet).toBeGreaterThanOrEqual(1); // reconcile 走服务端事实（全量只在此既有恢复路径）
    expect(s.counts.ops).toBe(2);
    // 草稿不丢：本地合并结果仍包含 LOCAL；服务端文档保持其裁决值 REMOTE（客户端未覆盖）。
    expect(nodeTitle()).toContain("LOCAL");
    expect(s.doc.nodes[0]!.title).toBe("REMOTE");
    // 分层不混同（BC3 存储所有权）：PAIRING 域=事件确认 v2 信封（仍为引导/事件基线，不因旧链保存改写）；
    // LEGACY 域=旧链 sync 原数组（reconcile 写入远端），store 草稿层独立；确认水位不前移。
    const pairingBaseline = readEnvelopeDisk().canvases[CANVAS_ID]!.current!;
    expect(pairingBaseline.content.nodes[0]!.title).toBe("A");
    expect(pairingBaseline.anchored).toBe(true);
    expect(await hashOf(pairingBaseline.content)).toBe(pairingBaseline.remoteContentHash);
    const legacyBaseline = readLegacyBaselines().find((item) => item.id === CANVAS_ID)!;
    expect(legacyBaseline.nodes[0]!.title).toBe("REMOTE");
    expect(await hashOf(legacyBaseline)).toBe(legacyBaseline.remoteContentHash);
    expect(readCheckpointDisk()[CANVAS_ID]!.eventSeq).toBe(0);
    expect(readJournal()[0]).toMatchObject({ projectId: CANVAS_ID });
});

// ===== ★#2 字段级交错 =====

test("§9★#2 字段级交错：同节点本地 prompt 草稿 × 远端 title 事件→store 逐字段保留，确认基线=纯远端，journal 零触碰", async () => {
    const doc = projectFixture();
    doc.nodes[0] = textNode("a", "A", { metadata: { prompt: "P0" } as CanvasNodeData["metadata"] });
    const s = await boot({ doc });
    editCanvas((project) => ({ ...project, nodes: project.nodes.map((node) => (node.id === "a" ? { ...node, metadata: { ...node.metadata, prompt: "LOCAL" } } : node)) }));
    await flushCanvasStorePersistence();
    await createUnknownJournal();
    const journalBefore = readJournalRaw();
    s.publishRemote(entityChanges({ ...s.doc.nodes[0]!, title: "REMOTE" } as CanvasNodeData), "remote-1");
    await runCanvasEventCatchUp(CANVAS_ID);
    await flushCanvasStorePersistence();
    const node = live()!.nodes.find((item) => item.id === "a")!;
    // 字段级：远端 title 安装、本地 prompt 草稿保留；两者不互相覆盖。
    expect(node.title).toBe("REMOTE");
    expect(node.metadata?.prompt).toBe("LOCAL");
    // journal 的 mutationId/baseline 原样；ACK/消费不重写 journal。
    expect(readJournalRaw()).toBe(journalBefore);
    // 确认基线=纯远端 P（prompt 仍是 P0），与渲染 store 的草稿层分离。
    const baseline = readEnvelopeDisk().canvases[CANVAS_ID]!.current!;
    expect(baseline.content.nodes[0]!.title).toBe("REMOTE");
    expect(baseline.content.nodes[0]!.metadata?.prompt).toBe("P0");
    expect(readCheckpointDisk()[CANVAS_ID]!.eventSeq).toBe(1);
});

// ===== ★#3 顺序交错 =====

test("§9★#3 顺序交错：本地新增节点 c 与远端重排 [b,a] 交错→远端口径进入确认基线，store 保留本地新增且远端相对序生效", async () => {
    const doc = projectFixture();
    doc.nodes = [textNode("a", "A"), textNode("b", "B")];
    const s = await boot({ doc });
    editCanvas((project) => ({ ...project, nodes: [...project.nodes, textNode("c", "C")] }));
    await flushCanvasStorePersistence();
    await createUnknownJournal();
    const journalBefore = readJournalRaw();
    s.publishRemote(nodeOrderChanges(["b", "a"]), "remote-1");
    await runCanvasEventCatchUp(CANVAS_ID);
    await flushCanvasStorePersistence();
    const ids = live()!.nodes.map((node) => node.id);
    expect(ids).toEqual(["b", "a", "c"]);
    expect(readEnvelopeDisk().canvases[CANVAS_ID]!.current!.content.nodes.map((node) => node.id)).toEqual(["b", "a"]);
    expect(readJournalRaw()).toBe(journalBefore);
    expect(readCheckpointDisk()[CANVAS_ID]!.eventSeq).toBe(1);
});

// ===== ★#4 删除交错（幂等不复活） =====

test("§9★#4 删除交错：本地删 b 与远端删 a 交错→两侧删除都生效；强制 after=0 幂等重放不复活已删节点", async () => {
    const doc = projectFixture();
    doc.nodes = [textNode("a", "A"), textNode("b", "B")];
    doc.revision = 2;
    const s = await boot({
        doc,
        events: [
            { seq: 1, changes: entityChanges(doc.nodes[0]!, "node") },
            { seq: 2, changes: entityChanges(doc.nodes[1]!, "node") },
        ],
    });
    editCanvas((project) => ({ ...project, nodes: project.nodes.filter((node) => node.id !== "b") }));
    await flushCanvasStorePersistence();
    await createUnknownJournal();
    const journalBefore = readJournalRaw();
    s.publishRemote(deleteChanges("node", "a"), "remote-1");
    await runCanvasEventCatchUp(CANVAS_ID);
    await flushCanvasStorePersistence();
    expect(live()!.nodes.map((node) => node.id)).toEqual([]);
    expect(readEnvelopeDisk().canvases[CANVAS_ID]!.current!.content.nodes.map((node) => node.id)).toEqual(["b"]);
    expect(readJournalRaw()).toBe(journalBefore);
    expect(readCheckpointDisk()[CANVAS_ID]!.eventSeq).toBe(3);
    // 幂等兜底：检查点丢失=真实重载后的 after=0 全量重放；删除事件重复应用不得复活 a，本地删 b 草稿也不得复活 b。
    disk.delete(checkpointDiskKey());
    await runCanvasEventCatchUp(CANVAS_ID);
    await flushCanvasStorePersistence();
    expect(live()!.nodes.map((node) => node.id)).toEqual([]);
    expect(readCheckpointDisk()[CANVAS_ID]!.eventSeq).toBe(3);
});

// ===== ★#5 reset 期间有 pending =====

test("§9★#5 reset 期间有 pending：换代 reset 重装保留草稿+确认水位切换为新代四要素，且展示派生不得报「已保存」", async () => {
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
    // ① 水位切换：检查点整体切换为 reset DTO 四要素。
    expect(readCheckpointDisk()[CANVAS_ID]).toMatchObject({ canvasId: CANVAS_ID, documentEpoch: "e2", revision: 10, eventSeq: 7 });
    // ② 草稿保留：store 仍是合并后的本地草稿，journal 原样（reset≠清空创作，journal 恒为草稿源）。
    expect(nodeTitle()).toContain("LOCAL");
    expect(readJournalRaw()).toBe(journalBefore);
    // ③ 确认基线=新代 reset 文档（纯远端），与 store 草稿层分离。
    const baseline = readEnvelopeDisk().canvases[CANVAS_ID]!.current!;
    expect(baseline.content.nodes[0]!.title).toBe("REMOTE");
    expect(hasCanvasEventResetCheck(CANVAS_ID)).toBe(false);
    // ④ 无「已保存」误报：按 canvas-sync-status 同构的派生输入（真实派生纯函数）必须落到 pending/submitting，而非 synced。
    const progress = useSyncProgressStore.getState().syncingProjects[CANVAS_ID];
    const phase = deriveCanvasSyncPhase({
        conflict: progress?.errorKind === "conflict",
        resetting: hasCanvasEventResetCheck(CANVAS_ID),
        inFlight: progress?.phase === "saving" || progress?.phase === "uploading",
        catchingUp: false,
        pendingLocal: Boolean(progress && (progress.phase === "local" || progress.phase === "pending" || progress.phase === "error" || (progress.pendingChanges ?? 0) > 0 || progress.localPhase === "pending" || progress.localPhase === "error")),
    });
    expect(phase).not.toBe("synced");
    expect(progress?.message ?? "").not.toContain("已保存到云端");
});

// ===== ★#6 在途时远端交错更新 =====

test("§9★#6 在途远端交错：journal 在飞时消费不被跳过（ACK 自锁死消除），他人事件照常安装且 journal 键/基线零触碰", async () => {
    const doc = projectFixture();
    doc.nodes = [textNode("a", "A"), textNode("b", "B")];
    const s = await boot({ doc });
    editCanvas((project) => ({ ...project, nodes: project.nodes.map((node) => (node.id === "a" ? { ...node, title: "LOCAL" } : node)) }));
    await flushCanvasStorePersistence();
    await createUnknownJournal();
    const journalBefore = readJournalRaw();
    const entryBefore = readJournal()[0]!;
    s.publishRemote(entityChanges({ ...s.doc.nodes[1]!, title: "REMOTE-B" } as CanvasNodeData), "remote-1");
    const callsBefore = s.counts.eventsGet;
    await runCanvasEventCatchUp(CANVAS_ID);
    await flushCanvasStorePersistence();
    // B 已移除「journal 在飞跳过」：消费真实发生（有 fetch、检查点推进），否则自身 ACK 永远等不到事件=自锁死。
    expect(s.counts.eventsGet).toBe(callsBefore + 1);
    expect(readCheckpointDisk()[CANVAS_ID]!.eventSeq).toBe(1);
    expect(getCanvasCatchUpDiagnostics(CANVAS_ID)?.lastCommitted?.eventSeq).toBe(1);
    // 他人事件照常安装；journal 条目（mutationId/baseline/request）逐字节不变。
    expect(live()!.nodes.find((node) => node.id === "b")!.title).toBe("REMOTE-B");
    expect(readJournalRaw()).toBe(journalBefore);
    expect(readJournal()[0]!.request).toEqual(entryBefore.request);
});

// ===== ★#7 重试不换 mutationID =====

test("§9★#7 重试恒键：回执丢失后重放原 mutationId+原请求体，服务端回执复核命中→恰一次写入", async () => {
    const s = await boot({ doc: projectFixture() });
    editCanvas((project) => ({ ...project, nodes: project.nodes.map((node) => (node.id === "a" ? { ...node, title: "LOCAL" } : node)) }));
    await flushCanvasStorePersistence();
    const revisionBefore = s.revision;
    await createLostReceiptJournal();
    const first = s.opsLog[0]!;
    await saveRemoteUserDataNow(CANVAS_ID);
    await flushCanvasStorePersistence();
    expect(s.opsLog).toHaveLength(2);
    expect(s.opsLog[1]!.mutationId).toBe(first.mutationId);
    expect(s.opsLog[1]!.body).toEqual(first.body);
    expect(s.counts.opsReplay).toBe(1);
    expect(s.revision).toBe(revisionBefore + 1); // 恰一次写入：重试未再推进假权威 revision
    expect(s.events).toHaveLength(1);
    expect(readJournal()).toEqual([]);
    expect(nodeTitle()).toBe("LOCAL");
});

// ===== ★#8 journal 重放与 ACK 匹配竞态（双通道先后一致+恰一次生效） =====

test("§9★#8 双通道竞态：事件先到（ACK 收尾）与回执先到两序最终一致；重放幂等恰一次生效", async () => {
    // 序 A：事件先到。回执丢失→journal 在飞；事件携带同 operationId→安装+ACK 命中→回执复核收尾。
    const s = await boot({ doc: projectFixture() });
    editCanvas((project) => ({ ...project, nodes: project.nodes.map((node) => (node.id === "a" ? { ...node, title: "LOCAL" } : node)) }));
    await flushCanvasStorePersistence();
    const journal = await createLostReceiptJournal();
    const mutationId = String((journal.request as { mutationId: string }).mutationId);
    expect(s.events.at(-1)!.operationId).toBe(mutationId);
    await runCanvasEventCatchUp(CANVAS_ID);
    await flushCanvasStorePersistence();
    expect(readCheckpointDisk()[CANVAS_ID]!.eventSeq).toBe(1);
    expect(live()!.nodes[0]!.title).toBe("LOCAL");
    // ACK 后自动排程重放：回执复核命中，journal 收尾；恰一次生效（事件仍 1 条）。
    await drainWindowTimers();
    expect(readJournal()).toEqual([]);
    expect(s.counts.opsReplay).toBeGreaterThanOrEqual(1);
    expect(s.events).toHaveLength(1);
    // 幂等兜底：检查点丢失→after=0 重放同事件，不得重复实体/重复收尾。
    disk.delete(checkpointDiskKey());
    await runCanvasEventCatchUp(CANVAS_ID);
    await flushCanvasStorePersistence();
    expect(live()!.nodes.filter((node) => node.id === "a")).toHaveLength(1);
    expect(readCheckpointDisk()[CANVAS_ID]!.eventSeq).toBe(1);

    // 序 B：回执先到。保存成功先清 journal，随后事件消费照常安装（无 ACK 可命中→不得跳过安装）。
    resetRemoteUserDataSync();
    disposeCanvasEventCatchUps();
    disk.clear();
    windowTimers.clear();
    scope = `${scope}-receipt-first`;
    setActiveUserScope(scope);
    const s2 = await boot({ doc: { ...projectFixture(), title: "T2" } as CanvasProject });
    editCanvas((project) => ({ ...project, nodes: project.nodes.map((node) => (node.id === "a" ? { ...node, title: "LOCAL2" } : node)) }));
    await flushCanvasStorePersistence();
    await saveRemoteUserDataNow(CANVAS_ID);
    expect(readJournal()).toEqual([]);
    await runCanvasEventCatchUp(CANVAS_ID);
    await flushCanvasStorePersistence();
    expect(live()!.nodes[0]!.title).toBe("LOCAL2");
    expect(readCheckpointDisk()[CANVAS_ID]!.eventSeq).toBe(1);
    expect(s2.events).toHaveLength(1);
});

// ===== ★#9 追赶中切账号（旧代零写回，磁盘级四联断言） =====

test("§9★#9 追赶中切账号：fetch 挂起→切 scope+重置代次→放行→旧代零写回，两 scope 两键四联零变化", async () => {
    const s = await boot({ doc: projectFixture() });
    s.publishRemote(entityChanges({ ...s.doc.nodes[0]!, title: "REMOTE" } as CanvasNodeData), "remote-1");
    const gate = deferred();
    const started = deferred();
    s.eventsGate = gate.promise;
    s.eventsStarted = started.release;
    const run = runCanvasEventCatchUp(CANVAS_ID);
    await started.promise;
    const checkpointBefore = disk.get(checkpointDiskKey());
    const baselineBefore = disk.get(baselineDiskKey());
    const storeBefore = live();
    const nextScope = `${scope}-switched`;
    setActiveUserScope(nextScope);
    resetRemoteUserDataSync(); // sessionEpoch+1 + dispose：迟到结果必须静默退出（§7⑥）
    gate.release();
    await run;
    await flushCanvasStorePersistence();
    // 磁盘级四联：旧 scope 两键逐字节不变；新 scope 两键不存在（旧代零写回）。
    expect(disk.get(checkpointDiskKey(scope))).toBe(checkpointBefore);
    expect(disk.get(baselineDiskKey(scope))).toBe(baselineBefore);
    expectNoPairWrites(nextScope);
    // store 亦零安装。
    expect(live()).toEqual(storeBefore);
    expect(storeTitle()).toBe("T");
});

// ===== ★#10 WS 断连退避中提交（解耦+重连补齐断连窗口） =====

test("§9★#10 WS 断连退避中提交：保存不依赖通知通道；断连期远端变化不触发消费，重连一次核对补齐断连窗口", async () => {
    const s = await boot({ doc: projectFixture() });
    // WS 客户端内部重连退避是外部边界（本 harness 不 import 页面/realtime 客户端）；用例只控制通知可达性，
    // 验证「保存通道独立」与「重连 invalidate 一次核对补齐断连窗口」两个消费链事实。
    let connected = false;
    const emitIfConnected = (eventSeq: number, revision: number) => {
        if (connected) notifyCanvasEventChange(CANVAS_ID, { documentEpoch: s.epoch, revision, eventSeq });
    };
    s.counts.eventsGet = 0;
    s.counts.eventsProbe = 0;
    s.counts.eventsPage = 0;
    editCanvas((project) => ({ ...project, nodes: project.nodes.map((node) => (node.id === "a" ? { ...node, title: "LOCAL" } : node)) }));
    await flushCanvasStorePersistence();
    await saveRemoteUserDataNow(CANVAS_ID); // 断连中提交：HTTP 通道独立于 WS
    await flushCanvasStorePersistence();
    expect(s.counts.ops).toBe(1);
    emitIfConnected(s.eventSeq, s.revision);
    await waitForNotifications();
    expect(s.counts.eventsGet).toBe(0); // 断连：通知不可达，不产生消费
    // 断连窗口内又发生他人远端写入（同样无通知）。
    s.publishRemote(entityChanges({ ...s.doc.nodes[0]!, title: "REMOTE-WINDOW" } as CanvasNodeData), "remote-window");
    emitIfConnected(s.eventSeq, s.revision);
    await waitForNotifications();
    expect(s.counts.eventsGet).toBe(0);
    // 重连=一次保守核对（生命周期 invalidate 同一真实入口 runCanvasEventCatchUp）。
    connected = true;
    await runCanvasEventCatchUp(CANVAS_ID);
    await flushCanvasStorePersistence();
    expect(readCheckpointDisk()[CANVAS_ID]!.eventSeq).toBe(s.eventSeq);
    expect(live()!.nodes[0]!.title).toBe("REMOTE-WINDOW");
    expect(s.counts.eventsGet).toBeGreaterThan(0);
});

// ===== #11 通知突发合并乱序 =====

test("§9#11 通知突发合并乱序：乱序旧通知不回退目标水位/不放大请求；突发合并为有界跑动并追平权威", async () => {
    const s = await boot({ doc: projectFixture() });
    for (let index = 1; index <= 5; index += 1) {
        s.publishRemote({ entities: [], fields: { title: { value: `p${index}` } } }, `remote-${index}`);
    }
    s.counts.eventsGet = 0;
    s.counts.eventsPage = 0;
    s.counts.eventsProbe = 0;
    for (const seq of [5, 2, 4, 1, 3]) notifyCanvasEventChange(CANVAS_ID, { documentEpoch: s.epoch, revision: seq, eventSeq: seq });
    expect(getCanvasTargetWatermark(CANVAS_ID)?.eventSeq).toBe(5); // 单调 max，迟到旧通知不回退
    await waitForNotifications();
    expect(s.counts.eventsPage).toBeLessThanOrEqual(2); // 5 次通知不得放大成 5 次跑动
    expect(readCheckpointDisk()[CANVAS_ID]!.eventSeq).toBe(5);
    expect(storeTitle()).toBe("p5");
    expect(getCanvasTargetWatermark(CANVAS_ID)?.eventSeq).toBe(5);
    // 分散到达：间隔 >40ms 的通知可各自成轮（不把分散到达硬钉为固定跑动次数），但每轮都有界且最终追平。
    const distributedBefore = s.counts.eventsPage;
    s.publishRemote({ entities: [], fields: { title: { value: "p6" } } }, "remote-6");
    notifyCanvasEventChange(CANVAS_ID, { documentEpoch: s.epoch, revision: 6, eventSeq: 6 });
    await sleep(70);
    s.publishRemote({ entities: [], fields: { title: { value: "p7" } } }, "remote-7");
    notifyCanvasEventChange(CANVAS_ID, { documentEpoch: s.epoch, revision: 7, eventSeq: 7 });
    await waitForNotifications();
    expect(s.counts.eventsPage - distributedBefore).toBeGreaterThanOrEqual(1);
    expect(s.counts.eventsPage - distributedBefore).toBeLessThanOrEqual(3);
    expect(readCheckpointDisk()[CANVAS_ID]!.eventSeq).toBe(7);
    expect(storeTitle()).toBe("p7");
});

// ===== #12 分页中途失败（确认不越界+完整重追） =====

test("§9#12 分页中途失败：确认停在上页边界不越界，持久位点续追完整收口且零行核对不倒退", async () => {
    const s = await boot({ doc: projectFixture(), pageSize: 2 });
    for (let index = 1; index <= 6; index += 1) {
        s.publishRemote({ entities: [], fields: { title: { value: `t${index}` } } }, `remote-${index}`);
    }
    s.counts.eventsGet = 0;
    s.failEventsAt = s.eventsCalls + 2; // 第 1 页（seq 1..2）成功；第 2 个页请求网络失败
    await runCanvasEventCatchUp(CANVAS_ID);
    await flushCanvasStorePersistence();
    const stopped = readCheckpointDisk()[CANVAS_ID]!;
    expect(stopped.eventSeq).toBe(2);
    expect(stopped.eventSeq).toBeLessThanOrEqual(s.eventSeq); // 确认不越过实际安装/权威
    expect(storeTitle()).toBe("t2");
    // 完整重追：自持久位点 after=2 续起，不重读已确认页。
    s.failEventsAt = 0;
    const before = s.counts.eventsPage;
    await runCanvasEventCatchUp(CANVAS_ID);
    await flushCanvasStorePersistence();
    expect(readCheckpointDisk()[CANVAS_ID]!.eventSeq).toBe(6);
    expect(storeTitle()).toBe("t6");
    expect(s.counts.eventsPage - before).toBe(2); // 2 页 = 3..4、5..6
    // 零行核对：权威相等时仍完成且水位不倒退。
    await runCanvasEventCatchUp(CANVAS_ID);
    expect(readCheckpointDisk()[CANVAS_ID]!.eventSeq).toBe(6);
});

// ===== #13 多批 journal 早期批 ACK（sentMutationIds） =====

test("§9#13 多批早期 ACK：501 op 分两批，早批 operationId 经 sentMutationIds 命中→不跳过晚批安装，重放原键收尾", async () => {
    const doc = projectFixture();
    doc.nodes = [];
    const s = await boot({ doc, pageSize: 1 });
    const nodes = Array.from({ length: 501 }, (_, index) => textNode(`n${index + 1}`, `N${index + 1}`));
    editCanvas((project) => ({ ...project, nodes }));
    await flushCanvasStorePersistence();
    s.failOpsAfterApplyAt = s.opsCalls + 2; // 第 1 批成功；第 2 批服务端已写入但回执丢失
    await saveExpectFailure();
    const journalEntry = readJournal()[0]!;
    const sent = journalEntry.sentMutationIds as string[];
    const secondBatchId = String((journalEntry.request as { mutationId: string }).mutationId);
    // persist-before-send：磁盘快照含已完成的早批 id；当前批 id 由 request.mutationId 承载（同会话内存台账另含本批）。
    expect(sent.length).toBeGreaterThanOrEqual(1);
    const firstBatchId = sent[0]!;
    expect(firstBatchId).not.toBe(secondBatchId);
    // 早批 ACK：事件流里第 1 批 operationId 命中 journal.sentMutationIds（不是当前 request.mutationId）。
    expect(s.events[0]!.operationId).toBe(firstBatchId);
    await runCanvasEventCatchUp(CANVAS_ID);
    await flushCanvasStorePersistence();
    expect(readCheckpointDisk()[CANVAS_ID]!.eventSeq).toBe(2);
    expect(live()!.nodes).toHaveLength(501); // 早批 ACK 未跳过任何批次的安装
    expect(readJournal().length).toBe(1); // 单批 ACK 不清整条 journal
    await drainWindowTimers();
    expect(readJournal()).toEqual([]);
    expect(s.opsLog.map((entry) => entry.mutationId)).toEqual([firstBatchId, secondBatchId, secondBatchId]);
    expect(s.opsLog[2]!.body).toEqual(s.opsLog[1]!.body); // 重试原键原体
    expect(s.counts.opsReplay).toBe(1);
    expect(new Set(live()!.nodes.map((node) => node.id)).size).toBe(501);
});

// ===== #14 viewport-only 不入同步 =====

test("§9#14 viewport-only 不入同步：仅视口变化不产生 journal/提交；远端内容安装保留本地视口", async () => {
    const s = await boot({ doc: projectFixture() });
    editCanvas((project) => ({ ...project, viewport: { x: 9, y: 9, k: 1.5 } }));
    await flushCanvasStorePersistence();
    await saveRemoteUserDataNow(CANVAS_ID);
    await flushCanvasStorePersistence();
    expect(s.counts.ops).toBe(0);
    expect(readJournal()).toEqual([]);
    s.publishRemote({ entities: [], fields: { title: { value: "REMOTE" } } }, "remote-1");
    await runCanvasEventCatchUp(CANVAS_ID);
    await flushCanvasStorePersistence();
    expect(live()!.title).toBe("REMOTE");
    expect(live()!.viewport).toEqual({ x: 9, y: 9, k: 1.5 });
    expect(readCheckpointDisk()[CANVAS_ID]!.eventSeq).toBe(1);
});

// ===== #15 跨标签页双开回归 =====

test("§9#15 跨标签页双开：两实例共享假存储+真实锁，不同 canvas 条目不互抹；同 canvas 旧写 CAS 拒绝即零触碰", async () => {
    // 两实例=两个真实配对存储/写者实例（同一 scope、共享磁盘假件与同一 BarrierMutex）；覆盖跨标签页会互抹的
    // 两键整 map 读改写面。整页 UI 双开属 D2-15' 浏览器证据类，不在本文件冒充。
    const mutex = new BarrierMutex();
    const tabA = createCanvasConfirmPairStore({ locks: mutex, scopeProvider: () => scope });
    const tabB = createCanvasConfirmPairStore({ locks: mutex, scopeProvider: () => scope });
    const docX = { ...projectFixture("canvas-x"), title: "DOC-X" } as CanvasProject;
    const docY = { ...projectFixture("canvas-y"), title: "DOC-Y" } as CanvasProject;
    const loadX = await tabA.load("canvas-x");
    const loadY = await tabB.load("canvas-y");
    expect((await tabA.commit({ ...commitInput("canvas-x", docX, 5), contentHash: await hashOf(docX), expected: loadX.expected })).status).toBe("committed");
    expect((await tabB.commit({ ...commitInput("canvas-y", docY, 7), contentHash: await hashOf(docY), expected: loadY.expected })).status).toBe("committed");
    const envelope = readEnvelopeDisk().canvases;
    expect(Object.keys(envelope).sort()).toEqual(["canvas-x", "canvas-y"]);
    expect(envelope["canvas-x"]!.current!.content.title).toBe("DOC-X");
    expect(envelope["canvas-y"]!.current!.content.title).toBe("DOC-Y");
    expect(readCheckpointDisk()["canvas-x"]).toMatchObject({ eventSeq: 5 });
    expect(readCheckpointDisk()["canvas-y"]).toMatchObject({ eventSeq: 7 });

    // 同 canvas 双写竞争：两实例都读到旧 generation；W30 先提交，W20 锁内 CAS 拒→两键无倒退。
    const loadA = await tabA.load(CANVAS_ID);
    const loadB = await tabB.load(CANVAS_ID);
    const w30 = { ...projectFixture(), title: "W30" } as CanvasProject;
    const w20 = { ...projectFixture(), title: "W20" } as CanvasProject;
    expect((await tabA.commit({ ...commitInput(CANVAS_ID, w30, 30), contentHash: await hashOf(w30), expected: loadA.expected })).status).toBe("committed");
    const beforeStale = JSON.stringify({ checkpoint: disk.get(checkpointDiskKey()), baseline: disk.get(baselineDiskKey()) });
    const stale = await tabB.commit({ ...commitInput(CANVAS_ID, w20, 20), contentHash: await hashOf(w20), expected: loadB.expected });
    expect(stale.status).toBe("rejected-stale");
    expect(JSON.stringify({ checkpoint: disk.get(checkpointDiskKey()), baseline: disk.get(baselineDiskKey()) })).toBe(beforeStale);
    expect(readCheckpointDisk()[CANVAS_ID]).toMatchObject({ eventSeq: 30 });
    expect(readEnvelopeDisk().canvases[CANVAS_ID]!.current!.content.title).toBe("W30");
    // 重载配对仍有效。
    const reloaded = await tabB.load(CANVAS_ID);
    expect(reloaded.checkpoint).toMatchObject({ eventSeq: 30 });
    expect(reloaded.paired?.content.title).toBe("W30");
    expect(mutex.names.every((name) => name.startsWith(`${CANVAS_EVENT_PAIR_LOCK_PREFIX}${scope}`))).toBe(true);
});

// ===== BC1 真实通知计时轮 × 真实保存 tail 交错（生产 serialize 执行缝） =====

test("BC1 真实保存 tail 卡住期间：notify 40ms 计时轮经 serialize 排队不并发消费；保存期间两键/store/journal 零覆盖，tail 释放后收敛", async () => {
    const s = await boot({ doc: projectFixture() });
    const checkpointBefore = clone(readCheckpointDisk()[CANVAS_ID]!);
    const pairingBefore = disk.get(baselineDiskKey());
    editCanvas((project) => ({ ...project, nodes: project.nodes.map((node) => (node.id === "a" ? { ...node, title: "LOCAL" } : node)) }));
    await flushCanvasStorePersistence();

    const gate = deferred();
    const opsStarted = deferred();
    let saveHeld = true;
    let eventsWhileSaveHeld = 0;
    s.opsGate = gate.promise;
    s.opsStarted = opsStarted.release;
    s.eventsStarted = () => {
        if (saveHeld) eventsWhileSaveHeld += 1;
    };
    const saveFlight = saveRemoteUserDataNow(CANVAS_ID);
    await opsStarted.promise; // 保存已进入 adapter 且持有 withRemoteUserDataSyncExclusive tail。
    const journalDuringSave = readJournalRaw();
    expect(journalDuringSave).not.toBeNull();
    const eventsBefore = s.counts.eventsGet;

    // 真实保存 tail 卡住期间注入远端事件+真实 notify（40ms 计时器）；计时轮回调必须经 serialize 排到 tail 之后。
    s.publishRemote(entityChanges(textNode("b", "REMOTE-B"), "node"), "remote-during-save");
    notifyCanvasEventChange(CANVAS_ID, { documentEpoch: s.epoch, revision: s.revision, eventSeq: s.eventSeq });
    await sleep(120); // > 40ms 合并窗
    expect(s.counts.eventsGet).toBe(eventsBefore); // 计时轮已触发但未能进入消费（tail 占用）
    expect(readCheckpointDisk()[CANVAS_ID]).toEqual(checkpointBefore);
    expect(disk.get(baselineDiskKey())).toBe(pairingBefore);
    expect(nodeTitle()).toBe("LOCAL");
    expect(live()!.nodes.some((node) => node.id === "b")).toBe(false); // 他人事件未安装
    expect(readJournalRaw()).toBe(journalDuringSave); // 保存 tail 持有 journal，消费者零触碰

    gate.release();
    saveHeld = false; // 门禁解除后计时轮才可能入队执行；此前 eventsStarted 必须恒 0。
    await saveFlight;
    expect(eventsWhileSaveHeld).toBe(0); // 保存 tail 持有期间零进入（计时轮已被 serialize 排队）
    await flushCanvasStorePersistence();
    // 保存释放 tail 后，排队的通知计时轮执行：追赶两条事件并收口。
    await waitForCondition(() => readCheckpointDisk()[CANVAS_ID]?.eventSeq === s.eventSeq, 3_000, "BC1 通知计时轮追赶");
    await flushCanvasStorePersistence();
    expect(readCheckpointDisk()[CANVAS_ID]).toMatchObject({ eventSeq: 2, revision: 3 });
    expect(readJournal()).toEqual([]);
    const pairingAfter = readEnvelopeDisk().canvases[CANVAS_ID]!.current!;
    expect(pairingAfter.content.nodes.find((node) => node.id === "a")!.title).toBe("LOCAL");
    expect(pairingAfter.content.nodes.some((node) => node.id === "b")).toBe(true);
    expect(await hashOf(pairingAfter.content)).toBe(pairingAfter.remoteContentHash);
    expect(readCheckpointDisk()[CANVAS_ID]!.baseline.contentHash).toBe(pairingAfter.remoteContentHash);
    expect(nodeTitle()).toBe("LOCAL");
    expect(live()!.nodes.some((node) => node.id === "b")).toBe(true);
    const legacy = readLegacyBaselines().find((item) => item.id === CANVAS_ID)!;
    expect(legacy.nodes.some((node) => node.id === "b")).toBe(true);
    expect(legacy.nodes.find((node) => node.id === "a")!.title).toBe("LOCAL");
});

// 诊断数组在失败时由 afterEach 前保留于内存，便于本地排查；显式引用避免配置差异下的误报。
void warns;
