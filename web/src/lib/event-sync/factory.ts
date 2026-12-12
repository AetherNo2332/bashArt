/**
 * 领域无关的“持久化事件链对齐”编排。
 *
 * 复用 lib/event-bus/cursor 的位点语义（见 ./cursor），把三层水位、cursor 续传、
 * gap 早退、snapshot 回退固化在此；事件名 / payload / diff / 草稿保护等业务语义
 * 一律由 reduce 与 snapshotProvider 注入，本文件不感知事件含义。
 *
 * 确认协议（见 docs/design/event-layer-contract.md §6/§11）：
 * - reduce 显式返回 applied / ignored / blocked，不再以引用相等推断“已安装”；
 * - 提交走域注入的 commit 端口，CAS / 代次 / 两键原子写属域语义，引擎不解释；
 * - 有锁能力时提交在锁回调内执行，stale 时本批丢弃、确认不动；无锁能力时不调用
 *   commit，降级为会话内存确认并标记 Freshness.degraded；
 * - 逐页提交（commitPerPage）时每个页尾都提交（有事件 / 全 ignored / 零事件完成页收口），
 *   批窗口不得跨页合并；
 * - 批非空即提交（含全 ignored），只有空批跳过，避免“可安全忽略”的页被永久重读；
 * - 调度器路径失败经 onError 或 Freshness.lastError + console.error 可观测，
 *   不静默、不形成未处理 Promise 拒绝。
 */
import type { CatchUpState, CommitInput, CommitOutcome, Cursor, Envelope, EventSync, EventSyncOptions, Freshness, InitialState, Page, ReduceResult, ResetRequest, Snapshot, Watermark } from "./contracts";
import { compareCursor, cursorFromEnvelope, mergeCursorMax, normalizeCursor } from "./cursor";

/**
 * 数据承载类变更未安装（reduce.effect=blocked）时的可观测失败。
 * 引擎已丢弃整批、未提交、未推进确认；调用方不得把它当作已同步。
 */
export class EventSyncBlockedError extends Error {
    readonly scopeKey: string;
    readonly events: Envelope<unknown>[];

    constructor(scopeKey: string, events: Envelope<unknown>[]) {
        super(`event-sync blocked: ${events.length} 个数据承载类变更未安装（scope=${scopeKey}，eventIds=${events.map((event) => event.eventId).join(",")}）`);
        this.name = "EventSyncBlockedError";
        this.scopeKey = scopeKey;
        this.events = events;
    }
}

/**
 * 零事件完成页的协议异常：contiguous 且已到流尾，页顶层 headSeq 却超前本次读取位点，
 * 又没有任何事件行可安装。服务端本应判 missingOrStale；引擎不越界推进，抛错交给
 * 调用方核对权威或重试，不得只留下 caughtUp=false。
 */
export class EventSyncPageInconsistentError extends Error {
    readonly scopeKey: string;
    readonly after: Cursor;
    readonly headSeq: number;
    readonly watermark: Watermark;

    constructor(scopeKey: string, after: Cursor, watermark: Watermark) {
        super(`event-sync page inconsistent: 零事件完成页权威水位超前（scope=${scopeKey}，after=${after.seq}，headSeq=${watermark.headSeq}）`);
        this.name = "EventSyncPageInconsistentError";
        this.scopeKey = scopeKey;
        this.after = after;
        this.headSeq = watermark.headSeq;
        this.watermark = watermark;
    }
}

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

/**
 * 确认水位候选：取本批最后已安装事件的自身位点，不取响应顶层水位（§6）。
 * 顶层 headSeq 是查询时点的整域值，部分批会把未安装区间永久跳过。
 */
function confirmWatermark(base: Watermark | null, scopeKey: string, epoch: string, cursor: Cursor): Watermark {
    return {
        scopeKey: base?.scopeKey ?? scopeKey,
        headSeq: cursor.seq,
        revision: cursor.revision ?? base?.revision ?? 0,
        earliestSeq: base?.earliestSeq ?? 0,
        claimedSeq: cursor.seq,
        epoch: epoch || base?.epoch || "",
        gap: base?.gap ?? false,
    };
}

/** 页顶层四要素转确认水位：完成页与零事件收口页都只认这一个来源。 */
function pageWatermark<T>(page: Page<T>, scopeKey: string, fallbackEpoch: string): Watermark {
    return {
        scopeKey: page.watermark.scopeKey || scopeKey,
        headSeq: page.watermark.headSeq,
        revision: page.watermark.revision,
        earliestSeq: page.watermark.earliestSeq,
        claimedSeq: page.watermark.headSeq,
        epoch: page.watermark.epoch || fallbackEpoch,
        gap: page.watermark.gap,
    };
}

/**
 * 完成页（§6）的确认位点：分页到达流尾且 contiguous 时才允许取页顶层四要素。
 * 守卫确认水位永不倒退：顶层 seq 不得落后于本页末事件，且四要素不得低于本页读取位点
 * 或当前已确认位点；任一不满足即返回 null，由调用方退回末事件四要素。
 */
function resolveCompletionCursor<T>(page: Page<T>, after: Cursor, confirmedCursor: Cursor): Cursor | null {
    if (page.hasMore || page.catchUp !== "contiguous" || page.events.length === 0) return null;
    const top: Cursor = { seq: page.watermark.headSeq, revision: page.watermark.revision };
    const lastEvent = cursorFromEnvelope(page.events[page.events.length - 1]);
    if (top.seq < lastEvent.seq) return null;
    if (compareCursor(top, lastEvent) < 0) return null;
    if (compareCursor(top, after) < 0) return null;
    if (compareCursor(top, confirmedCursor) < 0) return null;
    return normalizeCursor(top);
}

export function createEventSync<T, P = T>(options: EventSyncOptions<T, P>): EventSync<T, P> {
    const { domain, subject, schemaVersion, log, reduce, snapshotProvider, commit, locks } = options;
    if (typeof commit !== "function") throw new TypeError("createEventSync: commit 端口必填");
    const onReset = options.onReset;
    const onResetRequired = options.onResetRequired;
    const onError = options.onError;
    const commitPerPage = options.commitPerPage === true;
    const batchMs = options.batchMs ?? 0;
    const maxPages = options.maxPages ?? 32;
    const schedule =
        options.schedule ??
        ((callback, delayMs) =>
            setTimeout(() => {
                void callback();
            }, delayMs));
    const clear =
        options.clear ??
        ((handle: unknown) => {
            clearTimeout(handle as ReturnType<typeof setTimeout>);
        });
    const scopeKey = `${domain}|${subject}|${schemaVersion}`;
    const lockKey = options.lockKey ?? scopeKey;

    const listeners = new Set<(event: Envelope<P>, result: ReduceResult<T, P>) => void>();

    let state: T | undefined;
    let initialized = false;
    let confirmed: Cursor = { seq: 0 };
    let target: Cursor = { seq: 0 };
    let authoritativeCursor: Cursor = { seq: 0 };
    let lastWatermark: Watermark | null = null;
    let epoch = "";
    let gapFlag = false;
    let resetFlag = false;
    /** 无锁能力时任何确认都无法落盘；置位后本会话不清除，避免展示层误称“已同步”。 */
    let degraded = locks === undefined;

    let pending: Envelope<P>[] = [];
    let timerActive = false;
    let timerHandle: unknown;
    /** 调度器路径失败记录：仅未注入 onError 时写入，下一次成功提交后清除。 */
    let lastError: unknown;

    function dropPending(): void {
        pending = [];
        if (!timerActive) return;
        timerActive = false;
        if (timerHandle !== undefined) clear(timerHandle);
        timerHandle = undefined;
    }

    /**
     * 调度器路径（timer flush）没有调用方可承接异常：注入 onError 时交给调用方，
     * 否则记录 Freshness.lastError 并 console.error，绝不留下悬空的 Promise 拒绝。
     */
    function reportError(error: unknown): void {
        if (onError) {
            try {
                onError(error);
            } catch (handlerError) {
                console.error("[event-sync] onError handler threw", scopeKey, handlerError);
            }
            return;
        }
        lastError = error;
        console.error("[event-sync] scheduled flush failed", scopeKey, error);
    }

    /** 观察一次权威水位：authoritative 收敛服务端 head 的单调 max；target 同步取各来源 max 供进度展示。 */
    function observe(watermark: Watermark | null | undefined, cursorUsed: Cursor, catchUp?: CatchUpState): void {
        if (!watermark) return;
        lastWatermark = watermark;
        authoritativeCursor = mergeCursorMax(authoritativeCursor, { seq: watermark.headSeq });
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

    function observeEvents(events: Envelope<P>[]): void {
        for (const event of events) target = mergeCursorMax(target, cursorFromEnvelope(event));
    }

    function needsReset(): boolean {
        return gapFlag || resetFlag;
    }

    async function loadBaseline(): Promise<{ baseline: T; watermark: Watermark }> {
        if (!log.snapshot || !snapshotProvider) {
            throw new Error("createEventSync: 未提供快照通道（log.snapshot / snapshotProvider），且未注入 InitialState 基线");
        }
        const snapshot: Snapshot = await log.snapshot();
        const baseline = await snapshotProvider(snapshot);
        const watermark: Watermark = {
            scopeKey: snapshot?.key ?? scopeKey,
            headSeq: snapshot?.headSeq ?? 0,
            // Snapshot 不带 revision：门面不自造四要素，按契约记为 0。
            revision: 0,
            earliestSeq: 0,
            claimedSeq: snapshot?.headSeq ?? 0,
            epoch: snapshot?.epoch ?? "",
            gap: false,
        };
        return { baseline, watermark };
    }

    async function ensureBaseline(cursor?: Cursor, initial?: InitialState<T>): Promise<void> {
        if (initialized) {
            if (cursor !== undefined) confirmed = mergeCursorMax(confirmed, normalizeCursor(cursor));
            return;
        }
        if (initial) {
            // 域注入基线：不回读 snapshot，也不以空壳基线替域裁决（canvas 的 R2/R4 基链是唯一合法基源，
            // 证据 web/src/services/canvas-event-consumer.ts:1119 与 :1289）。
            state = initial.state;
            initialized = true;
            lastWatermark = initial.watermark ?? null;
            epoch = initial.epoch ?? initial.watermark?.epoch ?? "";
            const start = cursor !== undefined ? normalizeCursor(cursor) : { seq: initial.watermark?.headSeq ?? 0 };
            confirmed = start;
            target = start;
            authoritativeCursor = { seq: Math.max(start.seq, initial.watermark?.headSeq ?? 0) };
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
        authoritativeCursor = { seq: watermark.headSeq };
    }

    async function fallbackToSnapshot(reason: string): Promise<void> {
        dropPending();
        const { baseline, watermark } = await loadBaseline();
        state = baseline;
        confirmed = { seq: watermark.headSeq };
        target = confirmed;
        authoritativeCursor = { seq: watermark.headSeq };
        epoch = watermark.epoch;
        lastWatermark = watermark;
        gapFlag = false;
        resetFlag = false;
        initialized = true;
        onReset?.(reason);
    }

    function enqueue(events: Envelope<P>[]): void {
        if (events.length === 0) return;
        pending.push(...events);
        if (timerActive) return;
        timerActive = true;
        timerHandle = schedule(async () => {
            try {
                await flushBatch();
            } catch (error: unknown) {
                reportError(error);
            }
        }, batchMs);
    }

    /**
     * 提交端口调用：有锁能力时在锁回调内执行（域侧 CAS 与两键原子写都受锁保护）；
     * 无锁能力时不调用 commit，降级为会话内存确认（R5-B）。
     */
    async function requestCommit(input: CommitInput<T, P>): Promise<CommitOutcome<T>> {
        if (!locks) return { status: "degraded" };
        return locks.request(lockKey, () => commit(input));
    }

    /**
     * reset 接管：与普通页同一把锁（R5-D 要求迟到旧 epoch 的 reset 必须在锁内被既有 generation
     * CAS 拒绝；证据 web/test/canvas-event-consumer.test.ts 的 D2-28④ 与
     * web/src/services/canvas-event-consumer.ts:30 的 R5-D）。无锁能力时直调域处理器，
     * 由域自身的降级口径承接。处理器抛错原样上抛（本轮失败、确认不推进、两键零触碰）。
     */
    async function requestReset(request: ResetRequest<P>): Promise<void> {
        if (!onResetRequired) throw new Error("createEventSync: 缺少 reset 处理器与快照回退通道");
        if (!locks) {
            await onResetRequired(request);
            return;
        }
        await locks.request(lockKey, async () => {
            await onResetRequired(request);
        });
    }

    /**
     * 应用并提交一批事件：整批 apply 且提交非 stale 后才推进 confirmed；任一环节抛错则丢弃
     * 本批且不推进，业务域可从 confirmed 重放（at-least-once）。
     * 批非空就提交（含 applied===0 的全 ignored 批）：ignored 是“可安全消费”而非“无需确认”，
     * 不推进会让同一页被永久重读；只有空批才跳过提交。逐页模式的零事件完成页不经过本函数，
     * 由 closePage 用页顶层四要素收口；批量模式没有页边界，空批一律跳过。
     * 逐页模式传入 completion（该页及其读取位点）：完成页成功时 watermark 与 cursor 均取
     * 页顶层四要素，守卫不过才退回本页末事件四要素；非完成页语义不变。
     * blocked：整批丢弃、不提交、不推进，抛 EventSyncBlockedError 交给调用方路径；
     * stale：另一写者已先提交，本批及在途一律丢弃并结束本轮。
     */
    async function applyBatch(batch: Envelope<P>[], completion?: { page: Page<P>; after: Cursor }): Promise<"ok" | "stale"> {
        if (batch.length === 0) return "ok";
        const current = state;
        if (current === undefined) return "ok"; // 未取到基线：无投影可提交（调用方先 ensureBaseline）

        let next: T = current;
        let applied = 0;
        let ignored = 0;
        let blocked: Envelope<P>[] = [];
        let cursor = confirmed;
        let eventEpoch = "";
        for (const event of batch) {
            const outcome = reduce(next, event);
            if (outcome.effect === "applied") {
                applied += 1;
                next = outcome.state;
            } else if (outcome.effect === "ignored") {
                ignored += 1;
            } else {
                blocked.push(event);
            }
            cursor = mergeCursorMax(cursor, cursorFromEnvelope(event));
            const fromEvent = event.scope?.epoch;
            if (typeof fromEvent === "string" && fromEvent) eventEpoch = fromEvent;
        }

        if (blocked.length > 0) {
            // 数据承载类未安装：整批丢弃、不提交、不推进确认，并按可观测失败中止本轮（D2-24）。
            dropPending();
            throw new EventSyncBlockedError(scopeKey, blocked);
        }

        // 完成页取页顶层四要素；守卫不过（顶层落后/陈旧）退回本页末事件四要素，确认永不倒退。
        const completedCursor = completion ? resolveCompletionCursor(completion.page, completion.after, confirmed) : null;
        const commitCursor = completedCursor ?? cursor;
        const commitWatermark = completedCursor ? pageWatermark(completion!.page, scopeKey, epoch) : confirmWatermark(lastWatermark, scopeKey, eventEpoch, commitCursor);
        const result: ReduceResult<T, P> = { state: next, cursor, applied, ignored, epoch: eventEpoch, events: batch };
        // 完成页判定只在引擎内成立：域据 completed + contentChanged 决定是否安装权威投影
        // （canvas 首轮重建，证据 web/src/services/canvas-event-consumer.ts:1057）。
        const completed = completion !== undefined && !completion.page.hasMore && completion.page.catchUp === "contiguous";
        const input: CommitInput<T, P> = {
            watermark: commitWatermark,
            cursor: commitCursor,
            state: next,
            previousState: current,
            completed,
            events: batch,
        };
        const outcome = await requestCommit(input);
        if (outcome.status === "stale") {
            // 另一标签页已推进确认：本批投影作废，禁止用旧基线覆盖；下次触发自 confirmed 重读。
            dropPending();
            return "stale";
        }

        // 域可回交规范化提交态（canvas 的 P 出口统一管线只跑一次，证据
        // web/src/services/canvas-event-consumer.ts:1053）；缺省=本批 apply 结果。
        state = outcome.state ?? next;
        confirmed = mergeCursorMax(confirmed, commitCursor);
        const nextEpoch = completion?.page.watermark.epoch || eventEpoch;
        if (nextEpoch) epoch = nextEpoch; // 世代只做等值切换，不解析排序
        // degraded = 仅内存确认：投影已安装但未落盘，展示层不得据此宣称已同步。
        if (outcome.status === "degraded") degraded = true;
        lastError = undefined; // 已成功推进：清除上一次调度器路径失败记录
        for (const listener of listeners) {
            for (const event of batch) listener(event, result);
        }
        return "ok";
    }

    /** 清掉批量窗口后提交当前批；pending 为空或未初始化时直接跳过。 */
    async function flushBatch(): Promise<"ok" | "stale"> {
        if (timerActive) {
            timerActive = false;
            if (timerHandle !== undefined) clear(timerHandle);
            timerHandle = undefined;
        }
        if (pending.length === 0 || !initialized || state === undefined) return "ok";
        const batch = pending;
        pending = [];
        return applyBatch(batch);
    }

    /**
     * 零事件完成页的幂等收口提交（§6）：分页已达流尾、页顶层 headSeq 与本页读取位点相等
     * （即安装范围已追至权威）时，用该页顶层四要素提交一次；投影不重装、不通知监听者、
     * confirmed 不越过页顶层。顶层超前（零行≠完成）是协议异常，抛
     * EventSyncPageInconsistentError（不提交、不推进）；落后（陈旧页）静默不收口，
     * 避免把未安装区间记成已确认。
     */
    async function closePage(page: Page<P>, after: Cursor): Promise<"ok" | "stale"> {
        const current = state;
        if (current === undefined) return "ok";
        if (page.hasMore || page.catchUp !== "contiguous") return "ok";
        if (page.events.length > 0) return "ok";
        // 零行≠完成：contiguous 完成页权威超前却无行可安装，服务端本应判 missingOrStale。
        // 引擎不越界推进，抛可观测错误交给调用方核对权威，不得只留 caughtUp=false。
        if (page.watermark.headSeq > after.seq) throw new EventSyncPageInconsistentError(scopeKey, after, page.watermark);
        // 陈旧页（权威落后于已读位点）：静默不收口，确认水位永不倒退。
        if (page.watermark.headSeq < after.seq) return "ok";
        const pageCursor: Cursor = { seq: page.watermark.headSeq, revision: page.watermark.revision };
        // 同 seq 但 revision 更旧，或落后于已确认四要素：同样不得覆盖已确认水位。
        if (compareCursor(pageCursor, after) < 0) return "ok";
        if (compareCursor(pageCursor, confirmed) < 0) return "ok";

        const cursor: Cursor = pageCursor;
        const input: CommitInput<T, P> = {
            watermark: pageWatermark(page, scopeKey, epoch),
            cursor,
            state: current,
            // 零事件完成页：无事件可应用，前后两态相同；completed=true 供域判首轮权威安装。
            previousState: current,
            completed: true,
            events: [],
        };
        const outcome = await requestCommit(input);
        if (outcome.status === "stale") {
            dropPending();
            return "stale";
        }
        confirmed = mergeCursorMax(confirmed, cursor);
        if (outcome.status === "degraded") degraded = true;
        lastError = undefined;
        return "ok";
    }

    async function pump(cursor: Cursor): Promise<void> {
        let after = normalizeCursor(cursor);
        let drained = false;
        for (let pageIndex = 0; pageIndex < maxPages; pageIndex++) {
            const page: Page<P> = await log.readAfter(after, { epoch });
            observe(page.watermark, after, page.catchUp);
            observeEvents(page.events);
            if (needsReset()) {
                // 缺口/换代早退：本页及在途批次一律不应用，绝不假装追平。
                // 注入了域 reset 处理器时由域在同一把锁内执行 reset 协议
                // （canvas 五步见 web/src/services/canvas-event-consumer.ts:1169，同锁同 CAS 见同文件:30），
                // 本轮随即终止；只有无域处理器时才回退 snapshot。
                dropPending();
                if (onResetRequired) {
                    await requestReset({ reason: "page-classification", page, catchUp: page.catchUp });
                    return;
                }
                await fallbackToSnapshot(resetFlag ? `reset-required:${page.catchUp}` : "replay-gap");
                return;
            }
            if (commitPerPage) {
                // 页边界即确认点：有事件页（含全 ignored）走 applyBatch，零事件完成页走
                // closePage 收口；都不进批窗口，batchMs 不得延迟。
                // blocked / commit 异常沿 pump → start/resume 直接抛出；stale 立即终止本轮。
                const pageOutcome = page.events.length > 0 ? await applyBatch(page.events, { page, after }) : await closePage(page, after);
                if (pageOutcome === "stale") return;
            } else {
                enqueue(page.events);
            }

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
        // 逐页模式已在页尾提交，不存在待 flush 的跨页批次。
        // 批量模式未在 maxPages 内读到流尾时留在窗口里，由 schedule 统一 flush。
        if (!commitPerPage && drained && (await flushBatch()) === "stale") return;
    }

    /**
     * 可选 head 观测：域无 head()（页响应自带权威水位）时跳过，不为每次触发多发一次 GET。
     * 返回 false 表示本轮已因 head 缺口终止（snapshot 回退或域 reset 接管）。
     */
    async function observeHead(): Promise<boolean> {
        if (!log.head) return true;
        observe(await log.head(), confirmed);
        if (!needsReset()) return true;
        dropPending();
        if (onResetRequired) {
            await requestReset({ reason: "head-gap", page: null, catchUp: null });
            return false;
        }
        await fallbackToSnapshot("head-gap");
        return false;
    }

    async function start(initial?: InitialState<T>): Promise<void> {
        await ensureBaseline(undefined, initial);
        if (!(await observeHead())) return;
        await pump(confirmed);
    }

    async function resume(cursor: Cursor, initial?: InitialState<T>): Promise<void> {
        await ensureBaseline(cursor, initial);
        if (!(await observeHead())) return;
        await pump(confirmed);
    }

    function checkFreshness(): Freshness {
        const dynamicGap = lastWatermark ? hasGap(confirmed, lastWatermark) : false;
        const gap = gapFlag || dynamicGap;
        const epochMatches = !epoch || !lastWatermark || !lastWatermark.epoch || epoch === lastWatermark.epoch;
        return {
            authoritative: authoritativeCursor,
            target,
            confirmed,
            caughtUp: !gap && !resetFlag && epochMatches && compareCursor(confirmed, target) >= 0,
            gap,
            resetRequired: resetFlag || gap,
            degraded,
            epoch,
            lastError,
        };
    }

    function onEvent(fn: (event: Envelope<P>, result: ReduceResult<T, P>) => void): () => void {
        listeners.add(fn);
        return () => {
            listeners.delete(fn);
        };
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
        getAuthoritative: () => authoritativeCursor,
        getEpoch: () => epoch,
    };
}
