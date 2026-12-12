/**
 * 画布事件域适配器（W10：自 canvas-event-consumer.ts 下沉）。
 *
 * 职责边界：只做「画布 DTO ↔ 引擎 Page/Watermark/Cursor/CommitInput」翻译与逐页提交的域侧语义，
 * 不含会话单飞、两键配对存储实现、reset 五步与通知调度（那些留在 canvas-event-consumer.ts 的域编排里）。
 * 本文件不 import canvas-event-consumer.ts（无循环依赖）；渲染 store 以 liveProject 注入，不直接 import store
 * （前端架构守卫按 file:specifier 冻结 services→stores 存量，新文件不得再拉一条）。
 */
import { mergeCanvasChangeSets, type CanvasChangeSet, type CanvasChangeSetApplication } from "@/lib/canvas/canvas-changes";
import { canvasContentHash, sameCanvasContent } from "@/lib/canvas/canvas-content";
import { normalizeCanvasProject } from "@/lib/canvas/canvas-document-normalization";
import { projectCanvasReferenceConnections } from "@/lib/canvas/canvas-reference-fields";
import type {
    CommitInput as EventSyncCommitInput,
    CommitOutcome as EventSyncCommitOutcome,
    Cursor as EventSyncCursor,
    Envelope as EventSyncEnvelope,
    Page as EventSyncPage,
    ReduceOutcome as EventSyncReduceOutcome,
    Watermark as EventSyncWatermark,
} from "@/lib/event-sync";
import type { CanvasEventDto, CanvasEventPageDto, CanvasEventPageQuery } from "@/services/api/canvas-events";
import {
    CanvasCatchUpAbortedError,
    CanvasEventBootstrapRequiredError,
    CanvasRemoteDeletedError,
    checkpointIdentity,
    isAbortError,
    isEntityDeletedError,
    type CanvasAuthoritativeWatermark,
    type CanvasCatchUpContext,
    type CanvasCommitExpectation,
    type CanvasCommitInput,
    type CanvasCommitResult,
    type CanvasConfirmPairStore,
    type CanvasCatchUpProjectionInput,
    type CanvasEventConsumerDeps,
    type CanvasPairLoad,
    type CanvasProject,
} from "./contracts";

/**
 * 单轮追赶共享态：引擎回调、配对协议与投影缝之间唯一的桥。
 * 由 canvas-event-consumer.ts 的 runCatchUp 构造；本模块只读写这些字段，不持有额外状态。
 */
export type CanvasCatchUpRun = {
    canvasId: string;
    deps: CanvasEventConsumerDeps;
    context: CanvasCatchUpContext;
    signal: AbortSignal;
    fetchPage: (canvasId: string, query: CanvasEventPageQuery) => Promise<CanvasEventPageDto>;
    applyChanges: (project: CanvasProject, changes: CanvasChangeSet) => CanvasChangeSetApplication;
    persist: CanvasConfirmPairStore;
    /** R5-C 预期：请求前捕获、锁内重验（引擎持锁 → commitLocked）。 */
    expected: { value: CanvasCommitExpectation };
    /** 续传 query 的确认 epoch（最近一次提交水位的 documentEpoch；R5-E 只做等值归属）。 */
    epoch: { value: string };
    /** 是否已有有效配对：决定 after>0 是否携带 epoch（与旧链 query 构造同口径）。 */
    hasPair: { value: boolean };
    /** 无有效配对的首轮必须在完成页实际安装一次权威投影（A′/D2-29）。 */
    requiresInstall: boolean;
    /** 本页首个数据承载未安装事件（错误文案/诊断）。 */
    blocked: { eventSeq: number; ignored: number } | null;
    /** 适配器读到的画布页 DTO：reset 参照是域字段，引擎 Page 不携带。 */
    lastPage: { dto: CanvasEventPageDto | null };
    /** 渲染 store 实时读（草稿合并 local 输入/视口来源）；null=该画布未在本标签页打开。 */
    liveProject: (canvasId: string) => CanvasProject | null;
    sessionAlive: () => boolean;
    assertActive: () => void;
};

/** 画布事件 → 引擎 Envelope（eventId 仅本地 tiebreaker；type/scope 对引擎不解释）。 */
export function toCanvasEnvelope(canvasId: string, dto: CanvasEventDto): EventSyncEnvelope<CanvasEventDto> {
    return {
        eventId: dto.documentEpoch + ":" + dto.eventSeq,
        type: "canvas.command-event",
        scope: { user: "", domain: "canvas", id: canvasId, epoch: dto.documentEpoch },
        seq: dto.eventSeq,
        revision: dto.revision,
        payload: dto,
    };
}

/** 画布页 → 引擎 Page：顶层四要素完整映射，nextCursor 保持不透明（不解析线上编码，D2-21）。 */
export function toEnginePage(canvasId: string, page: CanvasEventPageDto, after: number): EventSyncPage<CanvasEventDto> {
    const events = page.events.map((event) => toCanvasEnvelope(canvasId, event));
    const last = events[events.length - 1];
    return {
        events,
        // 续传位点=本页最后已安装事件；零事件页=本次读取位点（不推进，引擎据此保守退出）。
        nextCursor: { seq: last ? last.seq : after, revision: last ? last.revision : undefined },
        // revision 必须带入：revision=0 会让完成页守卫退回末事件四要素（完成点顶层四元组不可复现）。
        watermark: { scopeKey: "", headSeq: page.eventSeq, revision: page.revision, earliestSeq: 0, claimedSeq: page.eventSeq, epoch: page.documentEpoch, gap: false },
        hasMore: page.nextCursor !== null,
        catchUp: page.catchUpState,
    };
}

/** 引擎水位 → 画布权威四要素（确认水位 W 的唯一取值口径）。 */
export function toCanvasWatermark(canvasId: string, watermark: EventSyncWatermark): CanvasAuthoritativeWatermark {
    return { canvasId, documentEpoch: watermark.epoch, revision: watermark.revision, eventSeq: watermark.headSeq };
}

/**
 * 目标水位推进（响应入口）：同 epoch 单调 max；异 epoch 响应=服务端裁决收口，整体替换为目标。
 * 本端点事务性读取：contiguous 页恒同请求 epoch，异 epoch 只出现于初始投影/换代响应。
 */
export function noteAuthoritativeTarget(context: CanvasCatchUpContext, page: CanvasEventPageDto, deps: CanvasEventConsumerDeps) {
    const target = context.target;
    if (target && target.documentEpoch === page.documentEpoch) {
        if (page.eventSeq <= target.eventSeq) return;
    }
    context.target = { documentEpoch: page.documentEpoch, revision: page.revision, eventSeq: page.eventSeq, observedAt: (deps.now ?? Date.now)() };
}

/**
 * 事件页读取（引擎 log.readAfter）：域适配器承担 query 口径、归属校验与审计点②/§8。
 * epoch 不取引擎传入值：canvas 的续传 epoch=最近一次已提交水位的 documentEpoch（D1 §3.2；测试对 fetchLog 逐条断言）。
 */
export async function readCanvasEventPage(run: CanvasCatchUpRun, cursor: EventSyncCursor): Promise<EventSyncPage<CanvasEventDto>> {
    run.assertActive();
    const query: CanvasEventPageQuery = run.hasPair.value && cursor.seq > 0 ? { after: cursor.seq, epoch: run.epoch.value, signal: run.signal } : { after: 0, signal: run.signal };
    let page: CanvasEventPageDto;
    try {
        page = await run.fetchPage(run.canvasId, query);
    } catch (error) {
        // 审计点⑥：abort/代次切换静默退出（确认位点保留）；删除=既有 R13 口径；其余原样上抛。
        if (!run.sessionAlive() || isAbortError(error)) throw new CanvasCatchUpAbortedError();
        if (isEntityDeletedError(error)) throw new CanvasRemoteDeletedError(run.canvasId);
        throw error;
    }
    // 归属校验（D1 §4 代次钩子）：跨画布迟到响应=零写回静默丢弃。
    if (page.canvasId !== run.canvasId) throw new CanvasCatchUpAbortedError();
    noteAuthoritativeTarget(run.context, page, run.deps);
    run.lastPage.dto = page;
    if (page.catchUpState === "contiguous") {
        // 审计点②/§8：本页应用前复查切号/切画布/画布未打开（非连续页由 reset 路径自行守卫）。
        run.assertActive();
        if (!run.liveProject(run.canvasId)) throw new CanvasCatchUpAbortedError();
    }
    return toEnginePage(run.canvasId, page, cursor.seq);
}

/**
 * 逐事件应用（引擎 reduce）：只做 D2-24 分类与顺序项诊断计数，投影语义由返回值唯一决定。
 * 诊断计数（ignoredOrderTotal）在 reduce 内累加属观测口径：引擎逐事件串行调用，不参与安装判定。
 */
export function reduceCanvasEvent(run: CanvasCatchUpRun, baseline: CanvasProject, event: EventSyncEnvelope<CanvasEventDto>): EventSyncReduceOutcome<CanvasProject> {
    // 审计点②：每页应用前复查（切号/切画布=本页静默丢弃，零写回）。
    run.assertActive();
    const dto = event.payload;
    const application = run.applyChanges(baseline, dto.changes);
    const details = application.ignoredDetails;
    const dataBearing = details ? details.entities + details.fields + details.recreated : application.ignored;
    if (dataBearing > 0) {
        // D2-24：数据承载类未安装→本页非「完整安装」，引擎整批丢弃、零提交、不推进确认。
        if (!run.blocked) run.blocked = { eventSeq: dto.eventSeq, ignored: application.ignored };
        return { state: baseline, effect: "blocked" };
    }
    if (details && details.order > 0) {
        // 顺序项类（order）=可证明无数据承载：逐类放行、不阻塞确认推进，计入诊断（可观测、非阻塞）。
        run.context.ignoredOrderTotal += details.order;
        console.debug("画布事件顺序项忽略（可证明无数据承载）", { canvasId: run.canvasId, eventSeq: dto.eventSeq, order: details.order });
    }
    return { state: application.project, effect: "applied" };
}

/** 锁内提交：引擎已持 pairLockName(scope)（R5-A 不可重入），真实存储只走无锁私有路径。 */
export function commitUnderLock(persist: CanvasConfirmPairStore, input: CanvasCommitInput): Promise<CanvasCommitResult> {
    return persist.commitLocked ? persist.commitLocked(input) : persist.commit(input);
}

/**
 * 一页提交（引擎 commit 端口）：把引擎水位/前后两态映射回画布四要素与两键配对协议。
 * 锁内次序（基线写→验收缝→检查点写→ACK）由 persist.commitLocked 保证；本函数不取锁。
 */
export async function commitCanvasPage(run: CanvasCatchUpRun, input: EventSyncCommitInput<CanvasProject, CanvasEventDto>): Promise<EventSyncCommitOutcome<CanvasProject>> {
    const dtos = input.events.map((event) => event.payload);
    const lastEvent = dtos[dtos.length - 1];
    // 审计点④：journal 交互前复查；在飞集合只用于 ACK 收尾触发（I-5：命中绝不跳过安装，应用幂等兜底）。
    const inFlight = run.deps.journal?.inFlightMutationIds(run.canvasId) ?? [];
    const matched: string[] = [];
    for (const dto of dtos) if (dto.operationId && inFlight.includes(dto.operationId)) matched.push(dto.operationId);
    if (dtos.length > 0) run.context.ignoredFailureStreak = 0;
    run.assertActive();
    // P 出口统一管线（§4 规范化单点+R2-① 与加载路径同一投影）：normalize→reference 投影→哈希。
    const pFinal = projectCanvasReferenceConnections(normalizeCanvasProject(input.state));
    const contentHash = await canvasContentHash(pFinal);
    const contentChanged = dtos.length > 0 && !sameCanvasContent(pFinal, input.previousState);
    const watermark = toCanvasWatermark(run.canvasId, input.watermark);
    const installRequired = contentChanged || (input.completed && run.requiresInstall);
    // E2：仅本页事件同源同序折叠；零事件页=undefined（投影缝走全量安装），不继承上一页或顶层水位。
    // 本页 delta 直接取自本页事件（同源同序），不再维护跨回调累加器：页边界即提交边界（E2 不跨页累积）。
    const changes = dtos.length > 0 ? mergeCanvasChangeSets(dtos.map((dto) => dto.changes)) : undefined;
    if (installRequired && !run.deps.acceptProjection) throw new Error("画布事件消费缺少投影验收注入（acceptProjection）");
    run.assertActive(); // 审计点③：确认写入前复查（防切代后把旧代基线写回新账号）。
    const live = run.liveProject(run.canvasId);
    const projectionInput: CanvasCatchUpProjectionInput | null = installRequired
        ? {
              canvasId: run.canvasId,
              // 事件行 revision/occurredAt 盖章=安装完成后的服务端事实（哈希口径排除该二字段，不影响配对锚）。
              projected: { ...pFinal, revision: lastEvent ? lastEvent.revision : watermark.revision, updatedAt: lastEvent ? lastEvent.occurredAt : pFinal.updatedAt },
              previous: live,
              kind: contentChanged ? "incremental" : "reset",
              watermark,
              changes,
          }
        : null;
    const result = await commitUnderLock(run.persist, {
        canvasId: run.canvasId,
        expected: run.expected.value,
        watermark,
        content: pFinal,
        contentHash,
        builtAtSeq: watermark.eventSeq,
        guard: run.assertActive,
        // 缝=条件 (b)(c)：锁内、基线写后、检查点写前；代次哨兵=静默退出（基线已写时处于可回退窗口），其余缝异常=检查点不写、原样上抛。
        runSeam: projectionInput
            ? async () => {
                  if (!run.sessionAlive()) throw new CanvasCatchUpAbortedError();
                  // 锁/哈希等待期间页面可能已有新编辑；安装前重新读取最新 store，旧 previous 只作兜底。
                  projectionInput.previous = run.liveProject(run.canvasId) ?? projectionInput.previous;
                  await run.deps.acceptProjection?.(projectionInput);
                  if (!run.sessionAlive()) throw new CanvasCatchUpAbortedError(); // 审计点⑤：落盘与编辑面同步后、检查点写前复查。
              }
            : undefined,
    });
    if (result.status === "rejected-stale") {
        // R5-C：过期结果丢弃——两键零触碰、store/内存/journal 零污染（B1：暂存计算未发生可见安装）；下轮触发重新服务端核对。
        console.debug("画布事件检查点提交被 CAS 拒绝（结果过期），两键零触碰，等待重新核对", { canvasId: run.canvasId, eventSeq: watermark.eventSeq });
        return { status: "stale", generation: result.generation };
    }
    run.expected.value = { generation: result.generation!, identity: checkpointIdentity(result.checkpoint!) };
    run.epoch.value = watermark.documentEpoch;
    run.hasPair.value = true;
    run.context.lastCommitted = result.checkpoint!;
    run.context.degraded = run.context.degraded || !result.persisted;
    if (input.completed) {
        run.context.resetCheckRequired = false;
        run.context.ignoredFailureStreak = 0;
        run.requiresInstall = false;
    }
    // §5-I-5/D2-16：ACK 收尾触发恒在「安装+检查点持久」之后；命中集合=本页子集。
    if (matched.length && run.sessionAlive()) run.deps.journal?.onSelfAck?.(run.canvasId, matched);
    return { status: result.persisted ? "committed" : "degraded", generation: result.generation, state: pFinal };
}

/**
 * R4 基链（A′ 裁决 m-6e2a768dcc03/D2-29）：配对世代＞幸存世代＞内存纯远端基线＞权威引导读；
 * 空壳永久排除出可确认基链，恒不取渲染 store（协调者补充令②）。引导失败=fail-fast 可观测错误。
 */
export async function resolveCatchUpBaseline(run: CanvasCatchUpRun, loaded: CanvasPairLoad): Promise<CanvasProject | null> {
    const baseline = loaded.paired?.content ?? loaded.survivor?.content ?? run.deps.confirmBaselineAnchor?.(run.canvasId)?.content ?? null;
    if (baseline) return baseline;
    if (!run.deps.bootstrapProject) throw new CanvasEventBootstrapRequiredError(run.canvasId, "bootstrap-injection-missing");
    let bootstrapped: CanvasProject | null = null;
    try {
        bootstrapped = await run.deps.bootstrapProject(run.canvasId);
    } catch (error) {
        throw new CanvasEventBootstrapRequiredError(run.canvasId, "bootstrap-read-failed", error);
    }
    // 审计点覆盖：bootstrap await 前后复查（代次切换/abort=静默退出零写回）。
    if (!run.sessionAlive()) return null;
    if (!bootstrapped) throw new CanvasEventBootstrapRequiredError(run.canvasId, "bootstrap-returned-null");
    // 引导内容经与加载路径同一管线（§4 规范化单点+同一投影）后作为重建基。
    run.context.bootstrapReads += 1;
    return projectCanvasReferenceConnections(normalizeCanvasProject(bootstrapped));
}
