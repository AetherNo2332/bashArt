/**
 * 领域无关的“持久化事件链对齐”编排。
 *
 * 复用 lib/event-bus/cursor 的位点语义（见 ./cursor），把三层水位、cursor 续传、
 * gap 早退、snapshot 回退固化在此；事件名 / payload / diff / 草稿保护等业务语义
 * 一律由 reduce 与 snapshotProvider 注入，本文件不感知事件含义。
 */
import type {
    CatchUpState,
    Cursor,
    Envelope,
    EventSync,
    EventSyncOptions,
    Freshness,
    Page,
    ReduceResult,
    Snapshot,
    Watermark,
} from "./contracts";
import { compareCursor, cursorFromEnvelope, mergeCursorMax, normalizeCursor } from "./cursor";

/**
 * 镜像 backend/internal/eventsync/cursor.go 的 HasGap：
 * cursor < earliestSeq-1 即为缺口；earliestSeq<=0 表示无已知下界，不凭空制造 gap。
 */
function hasGap(cursor: Cursor, watermark: Watermark): boolean {
    if (watermark.gap) return true;
    if (watermark.earliestSeq <= 0) return false;
    return cursor.seq < watermark.earliestSeq - 1;
}

/**
 * 镜像 backend/internal/eventsync/cursor.go 的 ClassifyCatchUp 四态分类：
 * 世代不等值优先，其次缺口，否则连续。epoch 只做等值比较，不解析、不排序。
 */
function classifyCatchUp(epoch: string, cursor: Cursor, watermark: Watermark): CatchUpState {
    if (epoch !== "" && epoch !== watermark.epoch) return "epochMismatch";
    if (hasGap(cursor, watermark)) return "missingOrStale";
    return "contiguous";
}

export function createEventSync<T>(options: EventSyncOptions<T>): EventSync<T> {
    const { domain, subject, schemaVersion, log, reduce, snapshotProvider } = options;
    const onReset = options.onReset;
    const persist = options.persist;
    const batchMs = options.batchMs ?? 0;
    const maxPages = options.maxPages ?? 32;
    const schedule = options.schedule ?? ((callback, delayMs) => setTimeout(() => { void callback(); }, delayMs));
    const clear = options.clear ?? ((handle: unknown) => { clearTimeout(handle as ReturnType<typeof setTimeout>); });
    const scopeKey = `${domain}|${subject}|${schemaVersion}`;

    const listeners = new Set<(event: Envelope<T>, result: ReduceResult<T>) => void>();

    let state: T | undefined;
    let initialized = false;
    let confirmed: Cursor = { seq: 0 };
    let target: Cursor = { seq: 0 };
    let observedCursor: Cursor = { seq: 0 };
    let lastWatermark: Watermark | null = null;
    let epoch = "";
    let gapFlag = false;
    let resetFlag = false;

    let pending: Envelope<T>[] = [];
    let timerActive = false;
    let timerHandle: unknown;

    function dropPending(): void {
        pending = [];
        if (!timerActive) return;
        timerActive = false;
        if (timerHandle !== undefined) clear(timerHandle);
        timerHandle = undefined;
    }

    /** 观察一次权威水位：target 取所有来源 max；observed 仅内存进度提示。 */
    function observe(watermark: Watermark | null | undefined, cursorUsed: Cursor, catchUp?: CatchUpState): void {
        if (!watermark) return;
        lastWatermark = watermark;
        observedCursor = mergeCursorMax(observedCursor, { seq: watermark.headSeq });
        if (watermark.headSeq > 0) target = mergeCursorMax(target, { seq: watermark.headSeq });

        // 缺口判定以“本次读取使用的 cursor”为准，不用尚未提交的 confirmed，
        // 否则多页续传会被自己的未推进位点误判为 gap。
        if (hasGap(cursorUsed, watermark)) {
            gapFlag = true;
            resetFlag = true;
        }
        const classified = classifyCatchUp(epoch, cursorUsed, watermark);
        if (classified !== "contiguous") resetFlag = true;
        if (classified === "missingOrStale") gapFlag = true;
        if (catchUp === "missingOrStale" || catchUp === "resetRequired") {
            gapFlag = true;
            resetFlag = true;
        }
        if (catchUp === "epochMismatch") resetFlag = true;
    }

    function observeEvents(events: Envelope<T>[]): void {
        for (const event of events) target = mergeCursorMax(target, cursorFromEnvelope(event));
    }

    function needsReset(): boolean {
        return gapFlag || resetFlag;
    }

    async function loadBaseline(): Promise<{ baseline: T; watermark: Watermark }> {
        const snapshot: Snapshot = await log.snapshot();
        const baseline = await snapshotProvider(snapshot);
        const watermark: Watermark = {
            scopeKey: snapshot?.key ?? scopeKey,
            headSeq: snapshot?.headSeq ?? 0,
            earliestSeq: 0,
            confirmedSeq: snapshot?.headSeq ?? 0,
            epoch: snapshot?.epoch ?? "",
            gap: false,
        };
        return { baseline, watermark };
    }

    async function ensureBaseline(cursor?: Cursor): Promise<void> {
        if (initialized) {
            if (cursor !== undefined) confirmed = mergeCursorMax(confirmed, normalizeCursor(cursor));
            return;
        }
        const { baseline, watermark } = await loadBaseline();
        state = baseline;
        initialized = true;
        lastWatermark = watermark;
        epoch = watermark.epoch;
        const start = cursor !== undefined ? normalizeCursor(cursor) : { seq: watermark.headSeq };
        confirmed = start;
        target = start;
        observedCursor = { seq: watermark.headSeq };
    }

    async function fallbackToSnapshot(reason: string): Promise<void> {
        dropPending();
        const { baseline, watermark } = await loadBaseline();
        state = baseline;
        confirmed = { seq: watermark.headSeq };
        target = confirmed;
        observedCursor = { seq: watermark.headSeq };
        epoch = watermark.epoch;
        lastWatermark = watermark;
        gapFlag = false;
        resetFlag = false;
        initialized = true;
        onReset?.(reason);
    }

    function enqueue(events: Envelope<T>[]): void {
        if (events.length === 0) return;
        pending.push(...events);
        if (timerActive) return;
        timerActive = true;
        timerHandle = schedule(() => flushBatch(), batchMs);
    }

    /**
     * 整批 apply 成功后（若注入 persist 则还需 persist 成功）才推进 confirmed；
     * 任一环节抛错则丢弃本批且不推进，业务域可从 confirmed 重放（at-least-once）。
     */
    async function flushBatch(): Promise<void> {
        if (timerActive) {
            timerActive = false;
            if (timerHandle !== undefined) clear(timerHandle);
            timerHandle = undefined;
        }
        if (pending.length === 0 || !initialized || state === undefined) return;
        const batch = pending;
        pending = [];

        let next: T = state;
        let applied = 0;
        let cursor = confirmed;
        let eventEpoch = "";
        for (const event of batch) {
            const candidate = reduce(next, event);
            if (candidate !== next) {
                applied++;
                next = candidate;
            }
            cursor = mergeCursorMax(cursor, cursorFromEnvelope(event));
            const fromEvent = event.scope?.epoch;
            if (typeof fromEvent === "string" && fromEvent) eventEpoch = fromEvent;
        }
        if (applied === 0) return; // 全批幂等忽略：不推进水位

        const result: ReduceResult<T> = { state: next, cursor, applied, epoch: eventEpoch, events: batch };
        if (persist) await persist(result);

        state = next;
        confirmed = mergeCursorMax(confirmed, cursor);
        if (eventEpoch) epoch = eventEpoch; // 世代只做等值切换，不解析排序
        for (const listener of listeners) {
            for (const event of batch) listener(event, result);
        }
    }

    async function pump(cursor: Cursor): Promise<void> {
        let after = normalizeCursor(cursor);
        let drained = false;
        for (let pageIndex = 0; pageIndex < maxPages; pageIndex++) {
            const page: Page<T> = await log.readAfter(after, { epoch });
            observe(page.watermark, after, page.catchUp);
            observeEvents(page.events);
            if (needsReset()) {
                // gap 早退：本页及在途批次一律不应用，直接回到 snapshot，绝不假装追平。
                dropPending();
                await fallbackToSnapshot(resetFlag ? `reset-required:${page.catchUp}` : "replay-gap");
                return;
            }
            enqueue(page.events);

            let next = normalizeCursor(page.nextCursor);
            for (const event of page.events) next = mergeCursorMax(next, cursorFromEnvelope(event));
            if (compareCursor(next, after) <= 0) {
                // 服务端位点不推进：保守退出，不空转、不把半页当追平。
                drained = true;
                break;
            }
            after = next;
            if (!page.hasMore) {
                drained = true;
                break;
            }
        }
        // 未在 maxPages 内读到流尾时留在批量窗口里，由 schedule 统一 flush。
        if (drained) await flushBatch();
    }

    async function start(): Promise<void> {
        await ensureBaseline();
        observe(await log.head(), confirmed);
        if (needsReset()) {
            dropPending();
            await fallbackToSnapshot("head-gap");
            return;
        }
        await pump(confirmed);
    }

    async function resume(cursor: Cursor): Promise<void> {
        await ensureBaseline(cursor);
        observe(await log.head(), confirmed);
        if (needsReset()) {
            dropPending();
            await fallbackToSnapshot("head-gap");
            return;
        }
        await pump(confirmed);
    }

    function checkFreshness(): Freshness {
        const dynamicGap = lastWatermark ? hasGap(confirmed, lastWatermark) : false;
        const gap = gapFlag || dynamicGap;
        const epochMatches = !epoch || !lastWatermark || !lastWatermark.epoch || epoch === lastWatermark.epoch;
        return {
            observed: observedCursor,
            target,
            confirmed,
            caughtUp: !gap && !resetFlag && epochMatches && compareCursor(confirmed, target) >= 0,
            gap,
            resetRequired: resetFlag || gap,
            epoch,
        };
    }

    function onEvent(fn: (event: Envelope<T>, result: ReduceResult<T>) => void): () => void {
        listeners.add(fn);
        return () => { listeners.delete(fn); };
    }

    return {
        start,
        resume,
        checkFreshness,
        fallbackToSnapshot,
        onEvent,
        getState: () => state as T,
        getConfirmed: () => confirmed,
        getTarget: () => target,
        getObserved: () => observedCursor,
        getEpoch: () => epoch,
    };
}
