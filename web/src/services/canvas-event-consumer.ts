// canvas 命令事件消费编排（PR189 D2 §10 切片 B）。
// 唯一规格来源：docs/design/canvas-frontend-event-consumption.md（含设计核对轮、复审轮2/轮3修订：
// D2-6'/D2-16/D2-18/D2-20/D2-21 与 §2 R1-R6 配对协议、§4 ignored 分类处置 D2-24）。
// 章节落点：§2 三层水位（按页确认+R1-R6 检查点↔确认基线配对）、§3 消费管道（单飞+合并批+有界推进）、
// §4 应用纪律（ignored 分类消费）、§5 ACK（I-5：命中不跳过安装，仅触发回执侧收尾）、
// §6 状态机/reset（§6.5 草稿保护由接线缝求值）、§7 六审计点+deps 注入、§9 旧链保留。
//
// 登记（待复审项，SA-13 报告同步）：
// - 确认检查点键定稿（R1 两键定稿，替代实现自定键名）：CANVAS_EVENT_CONFIRM_CHECKPOINT_KEY；
//   最终 localforage 键 = 该值 + ":user:<scope>"（localForageStorageForScope 追加），
//   值为 JSON 对象 { canvasId: { 四要素, baseline:{builtAtSeq,contentHash} } }——四要素水位 W 与基线锚点整对同记录，
//   单键单次 setItem=整对原子提交边界（R1）。确认基线键=既有 yingce:canvas-confirmed-baselines，
//   两代保留（{current,previous}）结构升级涉及旧链持久化与写者治理归位，尚未实施（缺口登记于 SA-13 报告，待协调者裁决）。
// - sessionEpoch 访问方式 B 定稿：闭包注入 epochProvider（避免 user-data-sync ⇄ 本模块循环依赖；
//   本模块在入口捕获活值并对全程比较，满足 §7 审计点①③）。
// - nextCursor 为不透明游标（D1 §3.3 / D2-21：不得解析其编码当水位）：续传 after 一律取「本页最后一个已安装事件行的 eventSeq」，
//   本模块对 nextCursor 只判 null（完成信号），零解码。
// - R2-① P 构造基=确认基线（confirmBaselineAnchor 钩子注入；禁止取渲染 store 当前态）。过渡口径：
//   钩子缺内容时回退渲染 store（仅出现在接线未注入/基线未建立的窗口；生产接线恒注入+journal 在飞守卫），登记待复审。
// - deps 冻结七项之外新增三个可选协作钩子（journal / acceptProjection / confirmBaselineAnchor）：
//   §5-I-5 与 §6.5 需要 journal 协作、§2 条件 (c) 需要投影验收缝、R1/R2 需要确认基线锚与内容读取；
//   均向后兼容，已在 SA-13 报告报备协调者。
// - 旧链零触碰：不改 refreshRemoteCanvas/rebaseCanvasLocalEdits 行为，不删任何既有导出。

import { applyCanvasChangeSet, type CanvasChangeSet, type CanvasChangeSetApplication } from "@/lib/canvas/canvas-changes";
import { canvasContentHash, sameCanvasContent } from "@/lib/canvas/canvas-content";
import { normalizeCanvasProject } from "@/lib/canvas/canvas-document-normalization";
import { localForageStorageForScope } from "@/lib/localforage-storage";
import { getActiveUserScope } from "@/lib/user-scope";
import { getCanvasEventPage } from "@/services/api/canvas-events";
import { ApiError } from "@/services/api/request";
import type { CanvasProject } from "@/stores/canvas/use-canvas-store";
import { useCanvasStore } from "@/stores/canvas/use-canvas-store";

/** 追赶分类（D1 §3.5 裁决 D1-5；话术固定勿合并语义）。 */
export type CanvasEventCatchUpState = "contiguous" | "epochMismatch" | "missingOrStale" | "resetRequired";

/** 公共 reset DTO（D1 §3.3 裁决 D1-6）：document 与既有全量 GET 的原始文档 JSON 一致（与切片 A DTO 同型）。 */
export type CanvasEventResetDTO = {
    canvasId: string;
    documentEpoch: string;
    revision: number;
    eventSeq: number;
    document: CanvasProject;
};

/** 事件元素（D1 §3.4 白名单投影；内部写面字段已由服务端剥离，前端不再过滤）。 */
export type CanvasEventDTO = {
    eventSeq: number;
    documentEpoch: string;
    revision: number;
    operationId: string;
    actorKind?: string;
    changes: CanvasChangeSet;
    reset?: CanvasEventResetDTO | null;
    occurredAt?: string;
};

/** 事件页响应（D1 §3.3）：顶层四要素=查询时点权威事实（只读；仅完成点允许写为确认，D2-21）；nextCursor 不透明。 */
export type CanvasEventPage = {
    canvasId: string;
    documentEpoch: string;
    revision: number;
    eventSeq: number;
    events: CanvasEventDTO[];
    nextCursor: string | null;
    catchUpState: CanvasEventCatchUpState;
    reset?: CanvasEventResetDTO | null;
};

/** 事件页查询参数（D1 §3.2：after≥0；after>0 必带 epoch；limit 1..200 默认 200）。 */
export type CanvasEventPageQuery = { after: number; epoch?: string; limit?: number };

/** 权威水位（§2）：服务端时点事实四要素，客户端不推进、不持久。 */
export type CanvasAuthoritativeWatermark = { canvasId: string; documentEpoch: string; revision: number; eventSeq: number };

/** 确认水位（§2）：已完整安装的投影进度四要素；原子整体推进。 */
export type CanvasConfirmWatermark = CanvasAuthoritativeWatermark;

/** 基线锚点（R1）：确认基线世代的 (builtAtSeq, contentHash)；排序/匹配一律以 builtAtSeq 为准（contentHash 非单调）。 */
export type CanvasCheckpointBaselineAnchor = { builtAtSeq: number; contentHash: string };

/**
 * 确认检查点记录（R1 单记录整对原子提交）：四要素水位 W + 基线锚点同记录，经检查点键单次 setItem 原子落盘。
 * 键名=CANVAS_EVENT_CONFIRM_CHECKPOINT_KEY（R1 定稿）。
 */
export type CanvasConfirmCheckpoint = CanvasAuthoritativeWatermark & { baseline: CanvasCheckpointBaselineAnchor };

/** 目标水位（§2）：通知/响应即推进的进度提示，内存即可；各来源单一 max()，旧响应不回退（D2-20）。 */
export type CanvasTargetWatermark = { documentEpoch: string; revision: number; eventSeq: number; observedAt: number } | null;

/**
 * §5 journal 协作（本模块对其只读+一个收尾触发；journal 恒为草稿源（裁决 D2-9），本模块绝不清空或改写 journal）。
 * - inFlightMutationIds：该画布 journal 在飞 mutationId 等值集合（§5 ACK 匹配；多批含 sentMutationIds，D2-7）；
 * - onSelfAck：ACK 命中触发的回执侧收尾（§5-I-5/D2-16：消费永不因命中跳过安装；收尾=调用方既有回执复核/重放路径，
 *   原 mutationId+原请求体，收尾粒度单条/单批，禁止整条丢 journal）。
 * §6.5 草稿保护谓词由接线缝（acceptProjection）求值（其持有 journal/确认基线/store 三方数据），不在本协作面。
 */
export type CanvasEventJournalHook = {
    inFlightMutationIds(canvasId: string): readonly string[];
    onSelfAck?(canvasId: string, matchedOperationIds: readonly string[]): void;
};

/** 投影验收输入：kind="reset" 供调用方做进度文案迁移（§6-⑤）；watermark=本投影配对的确认水位 W。 */
export type CanvasCatchUpProjectionInput = {
    canvasId: string;
    /** 纯远端投影 P（R2-①：在确认基线上应用事件链/reset 文档的结果，恒不含渲染 store 本地混入）。
     *  incremental 附事件行 revision/updatedAt 盖章；草稿保留合并（§6.5 谓词为真时）由调用方在 store 落点执行。 */
    projected: CanvasProject;
    /** 投影前 store 实时内容（草稿合并的 local 输入与视口连续性来源）；null=该画布未在本标签页打开。 */
    previous: CanvasProject | null;
    kind: "incremental" | "reset";
    watermark: CanvasAuthoritativeWatermark;
};

/** 确认基线锚与内容读取（R1/R2）：配对校验比对当前世代的 contentHash；P 构造基=content（确认基线内容）。 */
export type CanvasConfirmBaselineHook = { remoteContentHash?: string; content?: CanvasProject; builtAtSeq?: number } | null;

/** 确认检查点持久读写（默认实现见 createScopeCanvasConfirmCheckpointStore；R5 写门内建于默认实现）。 */
export type CanvasConfirmCheckpointStore = {
    read(canvasId: string): Promise<CanvasConfirmCheckpoint | null>;
    write(canvasId: string, checkpoint: CanvasConfirmCheckpoint): Promise<void>;
};

export type CanvasEventFetcher = (canvasId: string, query: CanvasEventPageQuery, signal?: AbortSignal) => Promise<CanvasEventPage>;

/**
 * 消费入口依赖（§7 deps 全注入）。冻结七项：fetcher/now/scope/epochProvider/apply/persist/abortSignal；
 * journal/acceptProjection/confirmBaselineAnchor 为 §5-I-5/§2(c)/R1-R2 必需的可选协作钩子（缺省语义见各字段注释）。
 */
export type CanvasEventConsumerDeps = {
    /** 事件页抓取；缺省=getCanvasEventPage 适配器（D1 §3.2 参数规则，signal 走 query.signal）。 */
    fetcher?: CanvasEventFetcher;
    /** 时钟（可注入 mock）：目标水位观察时间等（§2 目标水位=通知/响应到达进度提示）。 */
    now?: () => number;
    /** 当前账号 scope：§7 审计点①入口捕获、②③④⑤写入前复查的比对基准（活值读取）。 */
    scope: () => string;
    /** sessionEpoch 活值访问器；本模块入口捕获值后全程比较（B 定稿闭包注入，理由见文件头登记）。 */
    epochProvider: () => number;
    /** 变更集投影纯函数（§4）；缺省=applyCanvasChangeSet。返回值 {project,applied,ignored} 必须被消费（D2-24：禁止一律当成功）。 */
    apply?: (project: CanvasProject, changes: CanvasChangeSet) => CanvasChangeSetApplication;
    /** 确认检查点读写；缺省=scope 化 localforage 检查点键（R1 定稿键名；R5 写门内建）。 */
    persist?: CanvasConfirmCheckpointStore;
    /** 外部中止：切号/切画布=循环退出而非 throw 泄漏（§7 审计点⑥）。 */
    abortSignal?: AbortSignal;
    /** §5 ACK 匹配与回执侧收尾触发的 journal 协作；缺省=无在飞记录。 */
    journal?: CanvasEventJournalHook;
    /**
     * 投影验收缝（§2 条件 (b)(c)，§6）：调用方完成确认基线层内容提交+本地持久（flush 对象=与检查点配对的确认基线，
     * 非混有 pending 的渲染 store）+编辑面监听同步（§6.5 谓词为真时在 store 落点保留草稿）+进度展示；
     * resolve=编辑面同步完成。缺省时投影结果无处落地，本模块拒绝推进并抛配置错误（接线层必须注入）。
     */
    acceptProjection?: (input: CanvasCatchUpProjectionInput) => Promise<void>;
    /** R1/R2 确认基线锚与内容：配对校验（contentHash 比对；过渡口径见文件头）+ P 构造基（content）。 */
    confirmBaselineAnchor?: (canvasId: string) => CanvasConfirmBaselineHook;
};

/** 云端画布已删除（R13/D1-13：404+entity_deleted，与真正不存在不可区分=无侧信道；不发明 403 分支）。 */
export class CanvasRemoteDeletedError extends Error {
    constructor(canvasId: string) {
        super(`云端画布已删除：${canvasId}`);
        this.name = "CanvasRemoteDeletedError";
    }
}

/**
 * 确认检查点持久键（R1「两键定稿」指定键名；最终 localforage 键=该值+":user:<scope>"）。
 * 值为 JSON 对象 { [canvasId]: { 四要素, baseline:{builtAtSeq,contentHash} } }；
 * 单写者=既有串行独占队列；跨标签页迟到写由 R5 写门（默认实现内建）拦截。
 */
export const CANVAS_EVENT_CONFIRM_CHECKPOINT_KEY = "yingce:canvas-event-confirm-checkpoints";

/** 单次运行页数上限（D2-6' 有界工作片，待复审）：让位不丢进展——按页确认逐页持久，下轮自持久位点续起。 */
export const CANVAS_EVENT_CATCH_UP_PAGE_LIMIT = 50;

/** 通知合并批窗口（§3.2，对齐仓内 agent-canvas-sync 单飞先例）；single-flight 防通知风暴放大。 */
export const CANVAS_EVENT_NOTIFY_BATCH_MS = 40;

/** ignored 数据承载未安装连续失败阈值（D2-24：重复失败→触发权威核对标记，展示层呈现异常，禁止静默已同步）。 */
const IGNORED_FAILURE_STREAK_FOR_RESET_CHECK = 2;

async function defaultFetcher(canvasId: string, query: CanvasEventPageQuery, signal?: AbortSignal): Promise<CanvasEventPage> {
    // 切片 A 冻结签名：getCanvasEventPage(id, query)，signal 走 query.signal（A/B 一致性登记于 SA-13 报告）。
    return getCanvasEventPage(canvasId, { after: query.after, ...(query.epoch ? { epoch: query.epoch } : {}), ...(query.limit ? { limit: query.limit } : {}), ...(signal ? { signal } : {}) });
}

/**
 * 确认检查点默认持久化：scope 化 localforage（`yingce:` 前缀纪律，R1 同源）。
 * R5 写门：同 epoch 内 eventSeq 回退的写入一律丢弃（跨标签页/迟到旧响应零写入，持久值不劣化）；
 * epoch 切换不经写门（reset 裁决路径整对覆盖=新代天然生效）。损坏值按「无检查点」自愈（→R4 全量重追）。
 */
export function createScopeCanvasConfirmCheckpointStore(scopeProvider: () => string = getActiveUserScope): CanvasConfirmCheckpointStore {
    return {
        async read(canvasId) {
            const raw = await localForageStorageForScope(scopeProvider()).getItem(CANVAS_EVENT_CONFIRM_CHECKPOINT_KEY);
            if (!raw) return null;
            try {
                const parsed: unknown = JSON.parse(raw);
                if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) return null;
                return normalizeConfirmCheckpoint((parsed as Record<string, unknown>)[canvasId]);
            } catch {
                return null;
            }
        },
        async write(canvasId, checkpoint) {
            const storage = localForageStorageForScope(scopeProvider());
            const map = await readCheckpointMap(storage);
            const existing = normalizeConfirmCheckpoint(map[canvasId]);
            // R5 写门：同 epoch 迟到旧 W（eventSeq 更小）零写入；异 epoch 放行（reset 整对覆盖）。
            if (existing && existing.documentEpoch === checkpoint.documentEpoch && checkpoint.eventSeq < existing.eventSeq) return;
            map[canvasId] = { ...checkpoint };
            await storage.setItem(CANVAS_EVENT_CONFIRM_CHECKPOINT_KEY, JSON.stringify(map));
        },
    };
}

async function readCheckpointMap(storage: { getItem(name: string): Promise<string | null> }): Promise<Record<string, unknown>> {
    const raw = await storage.getItem(CANVAS_EVENT_CONFIRM_CHECKPOINT_KEY);
    if (!raw) return {};
    try {
        const parsed: unknown = JSON.parse(raw);
        if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) return parsed as Record<string, unknown>;
    } catch {
        // 损坏值整键自愈：按空表处理，下次写入重建。
    }
    return {};
}

function normalizeConfirmCheckpoint(value: unknown): CanvasConfirmCheckpoint | null {
    if (!value || typeof value !== "object") return null;
    const record = value as Record<string, unknown>;
    if (typeof record.canvasId !== "string" || typeof record.documentEpoch !== "string") return null;
    if (!Number.isSafeInteger(record.revision) || !Number.isSafeInteger(record.eventSeq)) return null;
    const baseline = record.baseline;
    if (!baseline || typeof baseline !== "object") return null;
    const anchor = baseline as Record<string, unknown>;
    if (!Number.isSafeInteger(anchor.builtAtSeq) || typeof anchor.contentHash !== "string" || !anchor.contentHash) return null;
    return { canvasId: record.canvasId, documentEpoch: record.documentEpoch, revision: record.revision as number, eventSeq: record.eventSeq as number, baseline: { builtAtSeq: anchor.builtAtSeq as number, contentHash: anchor.contentHash as string } };
}

/** 确认检查点窄读（R1；scope 化 localforage）；scope 缺省=当前活动账号。 */
export async function readCanvasEventConfirmCheckpoint(canvasId: string, scope = getActiveUserScope()): Promise<CanvasConfirmCheckpoint | null> {
    return createScopeCanvasConfirmCheckpointStore(() => scope).read(canvasId);
}

/** 确认检查点窄写（四要素+基线锚整对；直接写不经 R5 写门场景由调用方保证，常规路径走消费循环）。 */
export async function writeCanvasEventConfirmCheckpoint(canvasId: string, checkpoint: CanvasConfirmCheckpoint, scope = getActiveUserScope()): Promise<void> {
    await createScopeCanvasConfirmCheckpointStore(() => scope).write(canvasId, checkpoint);
}

type CanvasCatchUpContext = {
    deps: CanvasEventConsumerDeps;
    /** 目标水位（§2）内存态；各来源单一 max()（D2-20）。 */
    target: CanvasTargetWatermark;
    /** 「需 reset 核对」标记（§6.1 catchingUp 派生原料之一）：异 epoch 通知/重复 ignored 失败置位，完成/reset 收口清除。 */
    resetCheckRequired: boolean;
    /** ignored 数据承载未安装连续失败计数（D2-24 权威核对触发）。 */
    ignoredFailureStreak: number;
    /** 单飞在途追赶（§3.2）。 */
    flight: Promise<void> | null;
    /** 在飞期间到达的通知合并位：flight 收尾后补一轮核对。 */
    mergeQueued: boolean;
    timer: ReturnType<typeof setTimeout> | null;
    aborter: AbortController | null;
    disposed: boolean;
};

const catchUpContexts = new Map<string, CanvasCatchUpContext>();

/**
 * 通知入口（§3.1 去 actor 特判：frontend/agent/program 任意面同一判据）。
 * 零副作用纪律（§2）：回调内只做目标水位 max 推进/标记 + 合并排程；零 await、零网络、零 store 写入。
 * D2-20 观察时点限定：epoch 不按字符串比较——异 epoch 迟到通知不覆盖已知更新世代，只置「需 reset 核对」标记。
 * 无注册上下文（该画布本会话未被消费过）=静默忽略；初始追赶由触发点（§8）驱动，不依赖通知。
 */
export function notifyCanvasEventChange(canvasId: string, hint: { revision?: number; documentEpoch?: string; eventSeq?: number } = {}) {
    const context = catchUpContexts.get(canvasId);
    if (!context || context.disposed) return;
    const target = context.target;
    const hasSeq = typeof hint.eventSeq === "number" && Number.isSafeInteger(hint.eventSeq);
    if (typeof hint.documentEpoch === "string" && hint.documentEpoch) {
        if (!target) {
            if (hasSeq) context.target = { documentEpoch: hint.documentEpoch, revision: hint.revision ?? 0, eventSeq: hint.eventSeq as number, observedAt: (context.deps.now ?? Date.now)() };
        } else if (target.documentEpoch === hint.documentEpoch) {
            // 同 epoch 内 eventSeq 单调 max：迟到旧通知不回退目标（D2-20）。
            if (hasSeq && (hint.eventSeq as number) > target.eventSeq) context.target = { documentEpoch: hint.documentEpoch, revision: hint.revision ?? target.revision, eventSeq: hint.eventSeq as number, observedAt: (context.deps.now ?? Date.now)() };
        } else {
            context.resetCheckRequired = true;
        }
    }
    scheduleCatchUpRun(canvasId, context);
}

function scheduleCatchUpRun(canvasId: string, context: CanvasCatchUpContext) {
    if (context.disposed) return;
    if (context.flight) {
        // 单飞在途：合并入批，收尾后补一轮（§3.2），通知风暴不放大请求数。
        context.mergeQueued = true;
        return;
    }
    if (context.timer) return;
    context.timer = setTimeout(() => {
        context.timer = null;
        void consumeCanvasEvents(canvasId, context.deps).catch((error) => {
            if (!isAbortError(error)) console.warn("画布事件追赶失败，保留确认位点等待下次触发", error);
        });
    }, CANVAS_EVENT_NOTIFY_BATCH_MS);
}

/**
 * 消费唯一入口（§7 签名）：自确认检查点追赶。单飞：同画布并发触发合并（在途时置合并位并返回同一 promise）。
 * 静默退出（零写回、不 throw）：代次切换/abort（§7⑥）、画布未打开、跨画布响应。
 * 画布已删除=抛 CanvasRemoteDeletedError 由调用方按既有「云端画布已删除」口径处理（§6.4/R13）；
 * 网络/协议/ignored 数据承载错误=原样抛出：已持久确认位点保留（§3.2 有界推进保证），由触发点（§8）或下次通知自该位点续追，
 * 同步状态不得显示已同步（D2-24）。
 */
export function consumeCanvasEvents(canvasId: string, deps: CanvasEventConsumerDeps): Promise<void> {
    let context = catchUpContexts.get(canvasId);
    if (!context || context.disposed) {
        context = { deps, target: null, resetCheckRequired: false, ignoredFailureStreak: 0, flight: null, mergeQueued: false, timer: null, aborter: null, disposed: false };
        catchUpContexts.set(canvasId, context);
    } else {
        context.deps = deps;
    }
    if (context.flight) {
        context.mergeQueued = true;
        return context.flight;
    }
    const controller = new AbortController();
    const external = deps.abortSignal;
    const onExternalAbort = () => controller.abort();
    if (external) {
        if (external.aborted) controller.abort();
        else external.addEventListener("abort", onExternalAbort, { once: true });
    }
    context.aborter = controller;
    context.flight = runCatchUp(canvasId, deps, context, controller.signal).finally(() => {
        external?.removeEventListener("abort", onExternalAbort);
        if (context.disposed) return;
        context.flight = null;
        context.aborter = null;
        if (context.mergeQueued) {
            context.mergeQueued = false;
            scheduleCatchUpRun(canvasId, context);
        }
    });
    return context.flight;
}

/** 目标水位读取（内存，§2）：展示与测试钩子；不变式确认≤目标≤权威（同 epoch）由通知/响应双入口单调维护。 */
export function getCanvasTargetWatermark(canvasId: string): CanvasTargetWatermark {
    return catchUpContexts.get(canvasId)?.target ?? null;
}

/** 「需 reset 核对」标记读取（§6.1 catchingUp 派生原料；D2-20/D2-24：异 epoch 通知或重复 ignored 失败置位，完成/reset 收口清除）。 */
export function hasCanvasEventResetCheck(canvasId: string): boolean {
    return catchUpContexts.get(canvasId)?.resetCheckRequired ?? false;
}

/**
 * 消费处置/重置协作点：中止在途追赶 + 注销上下文（目标水位内存清空；检查点持久值按 scope 隔离不受影响）。
 * 账号/会话切换由 user-data-sync.resetRemoteUserDataSync 调用（无参=全部）；关画布可传 canvasId 单独处置。
 */
export function disposeCanvasEventCatchUps(canvasId?: string) {
    const ids = canvasId === undefined ? [...catchUpContexts.keys()] : [canvasId];
    for (const id of ids) {
        const context = catchUpContexts.get(id);
        if (!context) continue;
        context.disposed = true;
        if (context.timer) clearTimeout(context.timer);
        context.timer = null;
        context.aborter?.abort();
        catchUpContexts.delete(id);
    }
}

async function runCatchUp(canvasId: string, deps: CanvasEventConsumerDeps, context: CanvasCatchUpContext, signal: AbortSignal) {
    // 审计点①：入口捕获 epoch+scope+canvasId 三元组（canvasId=入参恒等；两处活值在此定格为比较基准）。
    const entryEpoch = deps.epochProvider();
    const entryScope = deps.scope();
    const sessionAlive = () => !signal.aborted && deps.epochProvider() === entryEpoch && deps.scope() === entryScope;
    const persist = deps.persist ?? createScopeCanvasConfirmCheckpointStore();
    const fetch = deps.fetcher ?? defaultFetcher;
    const applyChanges = deps.apply ?? applyCanvasChangeSet;
    let confirmed = await persist.read(canvasId);
    // R3 加载校验（过渡口径：基线两代结构未升级前按当前世代锚 contentHash 比对；升级后扩展至 current/previous）：
    // 锚失配（flush 基线与写检查点之间崩溃、基线不可核验）→检查点无效→R4 零有效配对恢复（after=0 全量重建，全程保草稿）。
    if (confirmed?.baseline && deps.confirmBaselineAnchor) {
        const anchorHash = deps.confirmBaselineAnchor(canvasId)?.remoteContentHash;
        if (anchorHash !== confirmed.baseline.contentHash) confirmed = null;
    }
    // 审计点①补：首个 await 后复查捕获值（检查点读取期间恰逢切换/中止=零网络零写回）。
    if (!sessionAlive()) return;
    // 在途工作确认位（查询 epoch 与锚携带用）；持久化仅发生在有完整锚点的写入点。
    let working: (CanvasConfirmWatermark & { baseline?: CanvasCheckpointBaselineAnchor }) | null = confirmed;
    let after = confirmed?.eventSeq ?? 0;
    let pages = 0;
    while (pages < CANVAS_EVENT_CATCH_UP_PAGE_LIMIT) {
        // 审计点⑥：切号/切画布 abort=循环退出而非 throw 泄漏（交错矩阵 #9「旧代零写回」同一守卫）。
        if (!sessionAlive()) return;
        // §3.2：after=0 初始全量投影不带 epoch；after>0 必带确认 epoch（D1 §3.2 参数规则；确认 epoch=最近工作检查点值）。
        const query: CanvasEventPageQuery = working && after > 0 ? { after, epoch: working.documentEpoch } : { after: 0 };
        let page: CanvasEventPage;
        try {
            page = await fetch(canvasId, query, signal);
        } catch (error) {
            // 审计点⑥：abort/代次切换静默退出；已持久确认位点保留，由触发点重试（§3.2）。
            if (!sessionAlive() || isAbortError(error)) return;
            if (isEntityDeletedError(error)) throw new CanvasRemoteDeletedError(canvasId);
            throw error;
        }
        pages += 1;
        // 归属校验（D1 §4 代次钩子）：响应必须属于当前画布；跨画布迟到响应=零写回静默丢弃。
        if (page.canvasId !== canvasId) return;
        noteAuthoritativeTarget(context, page, deps);
        if (page.catchUpState !== "contiguous") {
            // 三 reset 态（epochMismatch/missingOrStale/resetRequired）→reset 路径（§3.2/§6.4），本趟在此终止。
            if (!page.reset) return;
            await applyResetCatchUp(canvasId, page, deps, persist, sessionAlive);
            context.resetCheckRequired = false;
            context.ignoredFailureStreak = 0;
            return;
        }
        const live = useCanvasStore.getState().openProject(canvasId);
        if (!live) return; // 画布未在本标签页打开：零写回退出，重开后再触发（§8 初始订阅）
        // 审计点②：每页应用前复查（不等→静默丢弃本页，零写回）。
        if (!sessionAlive()) return;
        // 审计点④：journal 交互前复查；在飞集合仅用于 ACK 收尾触发（I-5：命中绝不跳过安装，应用幂等兜底）。
        const inFlight = deps.journal?.inFlightMutationIds(canvasId) ?? [];
        if (!sessionAlive()) return;
        // R2-①：P 构造基=确认基线内容（协议层封死 pending 污染，恒不取渲染 store 当前态）；
        // 过渡回退=锚钩子未注入/基线内容缺失时用 store 实时内容（生产接线恒注入+journal 在飞守卫兜底，登记待复审）。
        const baselineState = deps.confirmBaselineAnchor ? deps.confirmBaselineAnchor(canvasId) : null;
        const base = baselineState?.content ?? live;
        const matched: string[] = [];
        let projected = base;
        for (const event of page.events) {
            if (event.operationId && inFlight.includes(event.operationId)) matched.push(event.operationId);
            const application = applyChanges(projected, event.changes);
            // D2-24 ignored 分类消费（禁止一律当成功）：顺序项「重排目标不存在/重复」可证明无数据承载→逐类放行+诊断日志；
            // 其余（未知键前缀/空 ID/缺 value/id 不一致/数组名误作字段名等）=数据承载未安装→本页非完整安装，按可观测失败处置。
            const provablyIgnorable = countProvablyIgnorableOrderItems(projected, event.changes);
            const ignored = application.ignored || 0;
            const dataBearing = Math.max(0, ignored - provablyIgnorable);
            if (dataBearing > 0) {
                context.ignoredFailureStreak += 1;
                if (context.ignoredFailureStreak >= IGNORED_FAILURE_STREAK_FOR_RESET_CHECK) context.resetCheckRequired = true;
                throw new Error(`画布事件数据承载变更未安装（canvas=${canvasId} eventSeq=${event.eventSeq} ignored=${ignored}）`);
            }
            if (ignored > 0) console.debug("画布事件顺序项忽略（可证明无数据承载）", { canvasId, eventSeq: event.eventSeq, ignored, provablyIgnorable });
            projected = application.project;
        }
        context.ignoredFailureStreak = 0;
        const lastEvent = page.events[page.events.length - 1];
        // 零行≠完成（§3.2）：contiguous 下服务端不应给出「水位超前却无行」（应判 missingOrStale）；防御性终止不越界。
        if (page.events.length === 0 && page.eventSeq > after) throw new Error("画布事件页与权威水位不一致");
        // 确认水位 W（D2-6'/D2-21）：按页=本页最后已安装事件行四要素（不得取顶层拼接）；唯完成点=顶层四要素+最终权威核对收口。
        const completed = page.nextCursor === null;
        if (completed && page.eventSeq < after) return; // 防御：权威落后于工作位点=异常序，保留确认位点（水位单调）
        const watermark: CanvasAuthoritativeWatermark | null = completed
            ? toAuthoritativeWatermark(page)
            : lastEvent
              ? { canvasId, documentEpoch: lastEvent.documentEpoch, revision: lastEvent.revision, eventSeq: lastEvent.eventSeq }
              : null;
        if (!watermark) return; // contiguous 零行且 nextCursor 非空=服务端不可达形态：保守退出（不推进、不解析游标）
        // R2-②③：投影验收缝（确认基线内容提交+本地持久+编辑面同步，§6.5 草稿合并在 store 落点由调用方执行）→ 检查点整对写入。
        let anchor: CanvasCheckpointBaselineAnchor | undefined = working?.baseline;
        if (page.events.length > 0 && !sameCanvasContent(projected, base)) {
            const input: CanvasCatchUpProjectionInput = { canvasId, projected: { ...projected, revision: lastEvent!.revision, updatedAt: lastEvent!.occurredAt ?? projected.updatedAt }, previous: live, kind: "incremental", watermark };
            if (!deps.acceptProjection) throw new Error("画布事件消费缺少投影验收注入（acceptProjection）");
            await deps.acceptProjection(input);
            anchor = { builtAtSeq: watermark.eventSeq, contentHash: await canvasContentHash(input.projected) };
            // 审计点⑤：store 落盘与编辑面同步之后、确认检查点与收尾信号写入之前复查（flush 时间长，代次可中途切换）。
            if (!sessionAlive()) return;
        }
        // 无锚点（本趟未发生投影且无携带锚）→不写检查点：宁可下轮 after=0 重投影，不写无法配对校验的半记录（R3/R4）。
        if (anchor) {
            const checkpoint: CanvasConfirmCheckpoint = { ...watermark, baseline: anchor };
            await advanceConfirmCheckpoint(canvasId, checkpoint, persist, sessionAlive);
        }
        working = { ...watermark, ...(anchor ? { baseline: anchor } : {}) };
        after = watermark.eventSeq;
        // §5-I-5/D2-16：ACK 收尾触发恒在「安装+检查点持久」之后（无锚未写时同样不早于安装事实）。
        if (matched.length && sessionAlive()) deps.journal?.onSelfAck?.(canvasId, matched);
        if (completed) {
            context.resetCheckRequired = false;
            break;
        }
    }
    // pages 达到上限（D2-6' 有界工作片）：让位下一触发点；确认检查点已逐页持久，续跑自持久位点不丢进展。
}

/** reset 路径（§6.4 五步，保留草稿重装；reset≠清空创作 §6-13；§6.5 草稿谓词与合并由验收缝在 store 落点执行）。 */
async function applyResetCatchUp(canvasId: string, page: CanvasEventPage, deps: CanvasEventConsumerDeps, persist: CanvasConfirmCheckpointStore, sessionAlive: () => boolean) {
    const reset = page.reset;
    if (!reset) return;
    // ① 中止在途追赶：本趟剩余页作废（调用方在此 return；确认位点之前的页不确认，重装后被新基线覆盖）。
    // ② reset document（与既有全量 GET 原始文档 JSON 一致，D1 裁决 D1-6）走既有 normalizeCanvasProject 管线为纯远端新基线 P，不引入第二套规范化。
    if (!reset.document || typeof reset.document !== "object") return;
    const newBaseline = normalizeCanvasProject(reset.document);
    const live = useCanvasStore.getState().openProject(canvasId);
    if (!deps.acceptProjection) throw new Error("画布事件消费缺少投影验收注入（acceptProjection）");
    const input: CanvasCatchUpProjectionInput = {
        canvasId,
        // 纯远端投影（R2-① 同律）：草稿保留（§6.5 谓词为真时的既有过渡单点合并）由验收缝在 store 落点执行；journal 恒为草稿源，消费不清空。
        projected: { ...newBaseline, revision: reset.revision },
        previous: live,
        kind: "reset",
        watermark: { canvasId, documentEpoch: reset.documentEpoch, revision: reset.revision, eventSeq: reset.eventSeq },
    };
    await deps.acceptProjection(input);
    if (!sessionAlive()) return; // 审计点⑤/③：reset 安装后、确认切换前复查（切代零写回，§7）
    // ④ 确认检查点整对切换为 reset DTO 四要素+新基线锚（§2 崩溃一致性次序=先落基线后写检查点）。
    const checkpoint: CanvasConfirmCheckpoint = { canvasId, documentEpoch: reset.documentEpoch, revision: reset.revision, eventSeq: reset.eventSeq, baseline: { builtAtSeq: reset.eventSeq, contentHash: await canvasContentHash(input.projected) } };
    await advanceConfirmCheckpoint(canvasId, checkpoint, persist, sessionAlive);
    // ⑤ 进度文案迁移：由验收缝消费 kind="reset" 按既有口径处理（本模块不新造文案，展示层归切片 C）。
}

/** 审计点③：确认检查点写入前复查（防切号后把旧代基线写回新账号），通过后才持久整对记录。 */
async function advanceConfirmCheckpoint(canvasId: string, checkpoint: CanvasConfirmCheckpoint, persist: CanvasConfirmCheckpointStore, sessionAlive: () => boolean) {
    if (!sessionAlive()) return;
    await persist.write(canvasId, checkpoint);
}

/**
 * D2-24 顺序项可证明忽略计数：与切片 A reorderCanvasItems 同口径（目标不存在/重复项=无数据承载效果），
 * 用于把 applyCanvasChangeSet 的 ignored 总数拆分为「放行顺序项」与「数据承载未安装」两类；不许全量豁免。
 */
function countProvablyIgnorableOrderItems(project: CanvasProject, changes: CanvasChangeSet) {
    let provablyIgnorable = 0;
    const countOrder = (ids: string[] | undefined, existing: Set<string>) => {
        if (!ids) return;
        const placed = new Set<string>();
        for (const id of ids) {
            if (!existing.has(id) || placed.has(id)) provablyIgnorable += 1;
            else placed.add(id);
        }
    };
    countOrder(changes.nodeOrder, new Set(project.nodes.map((item) => item.id)));
    countOrder(changes.connectionOrder, new Set(project.connections.map((item) => item.id)));
    return provablyIgnorable;
}

/**
 * 目标水位随响应到达推进（§2/D2-20 观察时点限定）：响应=服务端裁决（单一来源内 max()，旧响应不回退）；
 * 同 epoch 仅前进；异 epoch 以响应顶层为准整体替换（客户端不自行解析/排序 epoch 身份）。
 */
function noteAuthoritativeTarget(context: CanvasCatchUpContext, page: CanvasEventPage, deps: CanvasEventConsumerDeps) {
    const target = context.target;
    if (target && target.documentEpoch === page.documentEpoch) {
        if (page.eventSeq <= target.eventSeq) return;
    }
    context.target = { documentEpoch: page.documentEpoch, revision: page.revision, eventSeq: page.eventSeq, observedAt: (deps.now ?? Date.now)() };
}

function toAuthoritativeWatermark(page: CanvasEventPage): CanvasAuthoritativeWatermark {
    return { canvasId: page.canvasId, documentEpoch: page.documentEpoch, revision: page.revision, eventSeq: page.eventSeq };
}

function isAbortError(error: unknown) {
    return (error instanceof DOMException && error.name === "AbortError") || (error instanceof Error && error.name === "AbortError");
}

// R13/D1-13：跨账号越权读=404+entity_deleted、与真正不存在不可区分（无侧信道）；只匹配该既定口径，不发明 403 分支。
function isEntityDeletedError(error: unknown) {
    return error instanceof ApiError && error.status === 404 && error.reason === "entity_deleted";
}