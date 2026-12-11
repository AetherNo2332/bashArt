/**
 * 通用事件对齐契约（前端侧）。
 *
 * 形状镜像 backend/internal/eventsync/contract.go：
 * - Envelope / Cursor 与 event-bus 的同名类型同源，不定义同构新类型；
 * - Watermark / Page / Snapshot 是该后端文件的逐字段镜像；
 * - 门面只认隔离键与不透明水位，不解释任何业务 payload 语义。
 */
import type { EventCursor, EventEnvelope } from "../event-bus/contracts";

/** 与 backend/internal/eventsync/contract.go 的 Envelope 别名同源。 */
export type Envelope<T = unknown> = EventEnvelope<T>;

/** 与 backend/internal/eventsync/contract.go 的 Cursor 别名同源。 */
export type Cursor = EventCursor;

/** domain/subject/schemaVersion 拼成的隔离键；门面只做等值归属，不解析。 */
export type ScopeKey = string;

/** 镜像后端 CatchUpState 四态：contiguous / epochMismatch / missingOrStale / resetRequired。 */
export type CatchUpState = "contiguous" | "epochMismatch" | "missingOrStale" | "resetRequired";

/** 镜像 backend/internal/eventsync/contract.go 的 Watermark。 */
export interface Watermark {
    scopeKey: ScopeKey;
    headSeq: number;
    earliestSeq: number;
    confirmedSeq: number;
    epoch: string;
    gap: boolean;
}

/** 镜像后端 ReadQuery 的可选读参数。 */
export interface ReadOptions {
    epoch?: string;
    limit?: number;
}

/** 镜像 backend/internal/eventsync/contract.go 的 Page；零事件不等于追平。 */
export interface Page<T = unknown> {
    events: Envelope<T>[];
    nextCursor: Cursor;
    watermark: Watermark;
    hasMore: boolean;
    catchUp: CatchUpState;
}

/** 镜像 backend/internal/eventsync/contract.go 的 Snapshot；payload 对门面不透明。 */
export interface Snapshot {
    key: ScopeKey;
    epoch: string;
    headSeq: number;
    payload: unknown;
}

/**
 * 只读事件链门面：刻意没有 append/ack，写入仍留在业务域原有写核，
 * 确认水位由本模块持有并由业务域读取后自行持久化。
 */
export interface EventLog<T> {
    readAfter(cursor: Cursor, options?: ReadOptions): Promise<Page<T>>;
    head(): Promise<Watermark>;
    snapshot(): Promise<Snapshot>;
}

/**
 * 一批事件应用成功后的通用结果。state 对门面不透明；
 * cursor 是该批最大事件位点，只有整批 apply + persist 成功后才用于推进 confirmed。
 */
export interface ReduceResult<T> {
    state: T;
    cursor: Cursor;
    applied: number;
    epoch: string;
    events: Envelope<T>[];
}

/** checkFreshness 返回的三层水位快照。observed 仅进度提示，target 取各来源 max。 */
export interface Freshness {
    observed: Cursor;
    target: Cursor;
    confirmed: Cursor;
    caughtUp: boolean;
    gap: boolean;
    resetRequired: boolean;
    epoch: string;
}

/**
 * createEventSync 注入项。事件名 / payload 结构 / diff / shrink / covers /
 * 草稿保护 / 审批等全部由业务域在 reduce 与 snapshotProvider 内实现，
 * 通用层不感知事件含义。
 */
export interface EventSyncOptions<T> {
    domain: string;
    subject: string;
    schemaVersion: string;
    log: EventLog<T>;
    /** 纯函数：返回新 state 表示已应用；返回原 baseline 引用表示该事件幂等忽略。 */
    reduce: (baseline: T, event: Envelope<T>) => T;
    /** 冷启动 / reset 基线；可读取门面取回的不透明 snapshot。 */
    snapshotProvider: (snapshot?: Snapshot) => T | Promise<T>;
    onReset?: (reason: string) => void;
    /** 批量窗口毫秒数，0 表示由调度器尽快执行。默认 0。 */
    batchMs?: number;
    /** 单次 catch-up 最多读取页数，防止异常游标空转。默认 32。 */
    maxPages?: number;
    /** 可选持久化钩子：成功后才推进 confirmed；失败时本批丢弃，等待从 confirmed 重放。 */
    persist?: (result: ReduceResult<T>) => void | Promise<void>;
    /** 可选调度器，便于测试确定性地驱动批量窗口。 */
    schedule?: (callback: () => Promise<void>, delayMs: number) => unknown;
    clear?: (handle: unknown) => void;
}

/** createEventSync 对外 API。 */
export interface EventSync<T> {
    /** 冷启动：取回基线后从历史 high-water 起续传。 */
    start(): Promise<void>;
    /** 热启动：以给定 cursor 为 confirmed 起点续传（不回退已有水位）。 */
    resume(cursor: Cursor): Promise<void>;
    /** 只读水位快照：目标 / 确认 / 追平 / 缺口 / 是否需 reset。 */
    checkFreshness(): Freshness;
    /** 回退到 snapshot：重置 state、confirmed、target，并回调 onReset。 */
    fallbackToSnapshot(reason: string): Promise<void>;
    /** 订阅每批成功应用的事件；返回退订函数。 */
    onEvent(fn: (event: Envelope<T>, result: ReduceResult<T>) => void): () => void;
    getState(): T;
    getConfirmed(): Cursor;
    getTarget(): Cursor;
    getObserved(): Cursor;
    getEpoch(): string;
}
