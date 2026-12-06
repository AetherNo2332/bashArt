// canvas 命令事件消费编排（PR189 D2 §10 切片 B）。
// 唯一规格来源：docs/design/canvas-frontend-event-consumption.md（§2 三层水位 / §3 消费管道 / §4 应用纪律 /
// §5 ACK 与重试 / §6 reset / §7 代次隔离六审计点 / §9 旧链保留）。本模块只做同步副作用编排：
// 追赶循环、三层水位、ACK 等值匹配、reset 重装；变更集投影与事件页传输分别委托切片 A 的纯函数与 API 模块。
//
// 登记（待复审项，SA-13 报告同步）：
// - 确认水位持久键定稿：CANVAS_EVENT_CONFIRM_WATERMARK_KEY（§2「键名实现定稿，待复审」）；
//   最终 localforage 键 = 该值 + ":user:<scope>"（localForageStorageForScope 追加），值为 JSON 对象 { canvasId: 四要素 }。
// - sessionEpoch 访问方式 B 定稿：闭包注入 epochProvider（避免 user-data-sync ⇄ 本模块循环依赖；
//   本模块在入口捕获活值并对全程比较，满足 §7 审计点①③）。
// - nextCursor 为不透明游标（D1 §3.3 不得解析内部内容）：此处仅按其当前公共契约编码（十进制 seq 字符串）
//   用作 after 续传参数并做单调防御；格式演进时此处为唯一点更新位。
// - deps 冻结七项之外新增两个可选协作钩子（journal / acceptProjection）：§5 ACK 需要 journal 在飞集合、
//   §2 条件 (c)「编辑面同步完成」需要投影出口；均为只读/单点注入，向后兼容，已在 SA-13 报告报备协调者。
// - 旧链零触碰：不引用 refreshRemoteCanvas / rebaseCanvasLocalEdits 的旧调用行为，不删任何既有导出。

import { applyCanvasChangeSet, type CanvasChangeSet } from "@/lib/canvas/canvas-changes";
import { normalizeCanvasProject } from "@/lib/canvas/canvas-document-normalization";
import { localForageStorageForScope } from "@/lib/localforage-storage";
import { rebaseCanvasLocalEdits } from "@/lib/canvas/canvas-sync-rebase";
import { sameCanvasContent } from "@/lib/canvas/canvas-content";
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

/** 事件页响应（D1 §3.3）：顶层四要素=权威水位，只读；nextCursor 不透明，null=已到权威水位。 */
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

/** 确认水位（§2）：已完整安装的投影进度；四要素原子整体推进；scope 化 localforage 持久。 */
export type CanvasConfirmWatermark = CanvasAuthoritativeWatermark;

/** 目标水位（§2）：通知/响应即推进的进度提示，内存即可；epoch 变化即作废。 */
export type CanvasTargetWatermark = { documentEpoch: string; revision: number; eventSeq: number; observedAt: number } | null;

/**
 * §5/§6 journal 协作（全部只读；journal 恒为草稿源（裁决 D2-9），本模块绝不清空或改写 journal）。
 * - inFlightMutationIds：该画布在飞 mutationId 集合（§5 跨通道等值 ACK 匹配；多批提交含 sentMutationIds，D2-7）；
 * - hasPending/pendingBaseline：reset（§6-③）草稿保留时既有过渡单点合并的基线（journal 基线优先，缺省回退确认基线）。
 */
export type CanvasEventJournalHook = {
    inFlightMutationIds(canvasId: string): readonly string[];
    hasPending(canvasId: string): boolean;
    pendingBaseline(canvasId: string): CanvasProject | undefined;
};

/** 投影验收输入：§6 的 kind="reset" 供调用方做进度文案迁移（§6-⑤）；watermark 供展示/列表失效（D2-4 节流失效）。 */
export type CanvasCatchUpProjectionInput = {
    canvasId: string;
    /** incremental=逐页 applyCanvasChangeSet 链式结果；reset=新基线（含过渡单点合并保留草稿）后的重装投影。 */
    projected: CanvasProject;
    /** 投影前 store 实时内容；null=该画布未在本标签页打开。 */
    previous: CanvasProject | null;
    kind: "incremental" | "reset";
    watermark: CanvasAuthoritativeWatermark;
};

/** 确认水位持久读写（默认实现见 createScopeCanvasConfirmWatermarkStore）。 */
export type CanvasConfirmWatermarkStore = {
    read(canvasId: string): Promise<CanvasConfirmWatermark | null>;
    write(canvasId: string, watermark: CanvasConfirmWatermark): Promise<void>;
};

export type CanvasEventFetcher = (canvasId: string, query: CanvasEventPageQuery, signal?: AbortSignal) => Promise<CanvasEventPage>;

/**
 * 消费入口依赖（§7 deps 全注入）。冻结七项：fetcher/now/scope/epochProvider/apply/persist/abortSignal；
 * journal/acceptProjection 为 §5/§2(c)/§6 必需的可选协作钩子（缺省语义见各字段注释）。
 */
export type CanvasEventConsumerDeps = {
    /** 事件页抓取；缺省=getCanvasEventPage 适配器（D1 §3.2 参数规则）。 */
    fetcher?: CanvasEventFetcher;
    /** 时钟（可注入 mock）：目标水位观察时间等（§2 目标水位=通知/响应到达进度提示）。 */
    now?: () => number;
    /** 当前账号 scope：§7 审计点①入口捕获、②③④⑤写入前复查的比对基准（活值读取）。 */
    scope: () => string;
    /** sessionEpoch 活值访问器；本模块入口捕获值后全程比较（B 定稿闭包注入，理由见文件头登记）。 */
    epochProvider: () => number;
    /** 变更集投影纯函数（§4）；缺省=applyCanvasChangeSet（应用后统一走既有规范化，不引入第二套）。 */
    apply?: (project: CanvasProject, changes: CanvasChangeSet) => CanvasProject;
    /** 确认水位读写；缺省=scope 化 localforage（键名登记见文件头与 CANVAS_EVENT_CONFIRM_WATERMARK_KEY）。 */
    persist?: CanvasConfirmWatermarkStore;
    /** 外部中止：切号/切画布=循环退出而非 throw 泄漏（§7 审计点⑥）。 */
    abortSignal?: AbortSignal;
    /** §5 ACK 匹配与 §6 reset 草稿保留的 journal 只读协作；缺省=无在飞记录、无草稿（直接安装）。 */
    journal?: CanvasEventJournalHook;
    /**
     * 投影验收缝（§2 条件 (b)(c)，§6）：调用方完成 store 写入+本地持久+编辑面监听同步（+进度展示）；
     * resolve=编辑面同步完成。缺省时投影结果无处落地，本模块拒绝推进并抛配置错误（接线层必须注入）。
     */
    acceptProjection?: (input: CanvasCatchUpProjectionInput) => Promise<void>;
};

/** 云端画布已删除（R13/D1-13：404+entity_deleted，与真正不存在不可区分=无侧信道；不发明 403 分支）。 */
export class CanvasRemoteDeletedError extends Error {
    constructor(canvasId: string) {
        super(`云端画布已删除：${canvasId}`);
        this.name = "CanvasRemoteDeletedError";
    }
}

/**
 * 确认水位持久键（§2；实现定稿待复审，登记于文件头与 SA-13 报告）。
 * 值为 JSON 对象 { [canvasId]: 四要素 }；读写经既有串行独占队列串行化，单写者无竞争。
 */
export const CANVAS_EVENT_CONFIRM_WATERMARK_KEY = "yingce:canvas-event-confirm-watermarks";

/** 单次追赶页数上限（D2-6 首版，待复审）：超限让位下一触发点，确认水位不推进。 */
export const CANVAS_EVENT_CATCH_UP_PAGE_LIMIT = 50;

/** 通知合并批窗口（§3.2，对齐仓内 agent-canvas-sync 单飞先例）；single-flight 防通知风暴放大。 */
export const CANVAS_EVENT_NOTIFY_BATCH_MS = 40;

async function defaultFetcher(canvasId: string, query: CanvasEventPageQuery, signal?: AbortSignal): Promise<CanvasEventPage> {
    // 切片 A 冻结签名：getCanvasEventPage(id, query)，signal 走 query.signal（A/B 一致性登记于 SA-13 报告）。
    return getCanvasEventPage(canvasId, { after: query.after, ...(query.epoch ? { epoch: query.epoch } : {}), ...(query.limit ? { limit: query.limit } : {}), ...(signal ? { signal } : {}) });
}

/**
 * 确认水位默认持久化：scope 化 localforage（`yingce:` 前缀纪律）。
 * 损坏值按「无确认记录」处理→after=0 全量投影自愈，绝不让存储脏数据卡死同步。
 */
export function createScopeCanvasConfirmWatermarkStore(scopeProvider: () => string = getActiveUserScope): CanvasConfirmWatermarkStore {
    return {
        async read(canvasId) {
            const raw = await localForageStorageForScope(scopeProvider()).getItem(CANVAS_EVENT_CONFIRM_WATERMARK_KEY);
            if (!raw) return null;
            try {
                const parsed: unknown = JSON.parse(raw);
                if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) return null;
                return normalizeConfirmWatermark((parsed as Record<string, unknown>)[canvasId]);
            } catch {
                return null;
            }
        },
        async write(canvasId, watermark) {
            const storage = localForageStorageForScope(scopeProvider());
            const raw = await storage.getItem(CANVAS_EVENT_CONFIRM_WATERMARK_KEY);
            let map: Record<string, unknown> = {};
            try {
                const parsed: unknown = raw ? JSON.parse(raw) : {};
                if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) map = parsed as Record<string, unknown>;
            } catch {
                map = {};
            }
            map[canvasId] = { ...watermark };
            await storage.setItem(CANVAS_EVENT_CONFIRM_WATERMARK_KEY, JSON.stringify(map));
        },
    };
}

function normalizeConfirmWatermark(value: unknown): CanvasConfirmWatermark | null {
    if (!value || typeof value !== "object") return null;
    const record = value as Record<string, unknown>;
    if (typeof record.canvasId !== "string" || typeof record.documentEpoch !== "string") return null;
    if (!Number.isSafeInteger(record.revision) || !Number.isSafeInteger(record.eventSeq)) return null;
    return { canvasId: record.canvasId, documentEpoch: record.documentEpoch, revision: record.revision as number, eventSeq: record.eventSeq as number };
}

/** 确认水位窄读（§2；scope 化 localforage，键名登记见文件头）；scope 缺省=当前活动账号。 */
export async function readCanvasEventConfirmWatermark(canvasId: string, scope = getActiveUserScope()): Promise<CanvasConfirmWatermark | null> {
    return createScopeCanvasConfirmWatermarkStore(() => scope).read(canvasId);
}

/** 确认水位窄写（§2 四要素原子整体推进的持久面）；scope 缺省=当前活动账号。 */
export async function writeCanvasEventConfirmWatermark(canvasId: string, watermark: CanvasConfirmWatermark, scope = getActiveUserScope()): Promise<void> {
    await createScopeCanvasConfirmWatermarkStore(() => scope).write(canvasId, watermark);
}

type CanvasCatchUpContext = {
    deps: CanvasEventConsumerDeps;
    /** 目标水位（§2）内存态；epoch 变化作废置 null。 */
    target: CanvasTargetWatermark;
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
 * 零副作用纪律（§2）：回调内只做目标水位 max 推进/作废 + 合并排程；零 await、零网络、零 store 写入。
 * 无注册上下文（该画布本会话未被消费过）=静默忽略；初始追赶由触发点（§8）驱动，不依赖通知。
 */
export function notifyCanvasEventChange(canvasId: string, hint: { revision?: number; documentEpoch?: string; eventSeq?: number } = {}) {
    const context = catchUpContexts.get(canvasId);
    if (!context || context.disposed) return;
    const target = context.target;
    if (typeof hint.documentEpoch === "string" && hint.documentEpoch && typeof hint.eventSeq === "number" && Number.isSafeInteger(hint.eventSeq)) {
        if (target && target.documentEpoch !== hint.documentEpoch) {
            // epoch 变化→目标水位作废，强制走 reset 路径核对（§2；换代判定以服务端 catchUpState 为准）。
            context.target = null;
        } else if (!target || hint.eventSeq > target.eventSeq) {
            context.target = { documentEpoch: hint.documentEpoch, revision: hint.revision ?? target?.revision ?? 0, eventSeq: hint.eventSeq, observedAt: (context.deps.now ?? Date.now)() };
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
            if (!isAbortError(error)) console.warn("画布事件追赶失败，保留确认水位等待下次触发", error);
        });
    }, CANVAS_EVENT_NOTIFY_BATCH_MS);
}

/**
 * 消费唯一入口（§7 签名）：自确认水位追赶。单飞：同画布并发触发合并（在途时置合并位并返回同一 promise）。
 * 静默退出（零写回、不 throw）：代次切换/abort（§7⑥）、画布未打开、跨画布响应。
 * 画布已删除=抛 CanvasRemoteDeletedError 由调用方按既有「云端画布已删除」口径处理（§6/R13）；
 * 网络/协议错误=原样抛出：确认水位保留，由触发点（§8）重试。
 */
export function consumeCanvasEvents(canvasId: string, deps: CanvasEventConsumerDeps): Promise<void> {
    let context = catchUpContexts.get(canvasId);
    if (!context || context.disposed) {
        context = { deps, target: null, flight: null, mergeQueued: false, timer: null, aborter: null, disposed: false };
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

/**
 * 消费处置/重置协作点：中止在途追赶 + 注销上下文（目标水位内存清空；确认水位持久值按 scope 隔离不受影响）。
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
    const persist = deps.persist ?? createScopeCanvasConfirmWatermarkStore();
    const fetch = deps.fetcher ?? defaultFetcher;
    // 切片 A 冻结签名：applyCanvasChangeSet 返回 {project, applied, ignored} 计数器；消费编排只取投影本体，
    // 默认适配器在此解包（deps.apply 契约保持 project→project 纯函数）。
    const applyChanges = deps.apply ?? ((project: CanvasProject, changes: CanvasChangeSet) => applyCanvasChangeSet(project, changes).project);
    let confirm = await persist.read(canvasId);
    // 审计点①补：首个 await 后复查捕获值（确认水位读取期间恰逢切换/中止=零网络零写回）。
    if (!sessionAlive()) return;
    let after = confirm?.eventSeq ?? 0;
    let pages = 0;
    while (pages < CANVAS_EVENT_CATCH_UP_PAGE_LIMIT) {
        // 审计点⑥：切号/切画布 abort=循环退出而非 throw 泄漏（交错矩阵 #9「旧代零写回」同一守卫）。
        if (!sessionAlive()) return;
        // §3.2：after=0 初始全量投影不带 epoch；after>0 必带确认 epoch（D1 §3.2 参数规则）。
        const query: CanvasEventPageQuery = confirm && after > 0 ? { after, epoch: confirm.documentEpoch } : { after: 0 };
        let page: CanvasEventPage;
        try {
            page = await fetch(canvasId, query, signal);
        } catch (error) {
            // 审计点⑥：abort/代次切换静默退出；确认水位保留，由触发点重试（§3.2）。
            if (!sessionAlive() || isAbortError(error)) return;
            if (isEntityDeletedError(error)) throw new CanvasRemoteDeletedError(canvasId);
            throw error;
        }
        pages += 1;
        // 归属校验（D1 §4 代次钩子）：响应必须属于当前画布；跨画布迟到响应=零写回静默丢弃。
        if (page.canvasId !== canvasId) return;
        noteAuthoritativeTarget(context, page, deps);
        if (page.catchUpState !== "contiguous") {
            // 三 reset 态（epochMismatch/missingOrStale/resetRequired）→reset 路径（§3.2/§6），本趟在此终止。
            if (!page.reset) return;
            await applyResetCatchUp(canvasId, page, deps, persist, sessionAlive);
            return;
        }
        const live = useCanvasStore.getState().openProject(canvasId);
        if (!live) return; // 画布未在本标签页打开：零写回退出，重开后再触发（§8 初始订阅）
        // 审计点②：每页应用前复查（不等→静默丢弃本页，零写回）。
        if (!sessionAlive()) return;
        // 审计点④：journal 交互前复查；等值匹配集合命中=自身 ACK（§5：回执路径为准，事件路径只推进水位）。
        const inFlight = deps.journal?.inFlightMutationIds(canvasId) ?? [];
        if (!sessionAlive()) return;
        let projected = live;
        let applied = 0;
        for (const event of page.events) {
            if (inFlight.includes(event.operationId)) continue;
            projected = applyChanges(projected, event.changes);
            applied += 1;
        }
        if (applied > 0 && !sameCanvasContent(projected, live)) {
            const input: CanvasCatchUpProjectionInput = { canvasId, projected: { ...projected, viewport: live.viewport }, previous: live, kind: "incremental", watermark: toAuthoritativeWatermark(page) };
            if (!deps.acceptProjection) throw new Error("画布事件消费缺少投影验收注入（acceptProjection）");
            await deps.acceptProjection(input);
            // 审计点⑤：store 落盘与编辑面同步之后、确认水位与上层信号写入之前复查（flush 时间长，代次可中途切换）。
            if (!sessionAlive()) return;
        } else if (page.events.length === 0 && page.eventSeq > after) {
            // 零行≠完成（§3.2）：contiguous 下服务端不应给出「水位超前却无行」（应判 missingOrStale）；防御性终止不越界。
            throw new Error("画布事件页与权威水位不一致");
        }
        if (page.nextCursor === null) {
            // 确认水位推进（§2 三条件全满足）：(a) 已按序应用至 nextCursor==null；(b) 验收缝内含 store+本地持久；(c) 编辑面同步完成。
            if (page.eventSeq < after) return; // 防御：权威落后于确认=异常序，保留确认水位（水位单调）
            await advanceConfirmWatermark(canvasId, toAuthoritativeWatermark(page), deps, persist, sessionAlive);
            confirm = toAuthoritativeWatermark(page);
            after = confirm.eventSeq;
            break; // 已追平权威水位；目标水位已随响应推进，不变式确认≤目标≤权威（同 epoch）成立
        }
        const nextAfter = decodeEventPageCursor(page.nextCursor);
        if (nextAfter === null || nextAfter <= after) return; // 游标不可解码/非单调=异常：保留确认水位退出（§3.3 不解析防御）
        after = nextAfter;
    }
    // pages 达到上限（D2-6）：让位下一触发点续追；确认水位停留在已完整安装的边界。
}

/** reset 路径（§6 五步，保留草稿重装；reset≠清空创作 §6-13）。 */
async function applyResetCatchUp(canvasId: string, page: CanvasEventPage, deps: CanvasEventConsumerDeps, persist: CanvasConfirmWatermarkStore, sessionAlive: () => boolean) {
    const reset = page.reset;
    if (!reset) return;
    // ① 中止在途追赶：本趟剩余页作废（调用方在此 return；确认水位之前已安装页不确认，重装后被新基线覆盖）。
    // ② reset document（与既有全量 GET 原始文档 JSON 一致，D1 裁决 D1-6）走既有 normalizeCanvasProject 管线为新确认基线，不引入第二套规范化。
    if (!reset.document || typeof reset.document !== "object") return;
    const newBaseline = normalizeCanvasProject(reset.document);
    const live = useCanvasStore.getState().openProject(canvasId);
    let projected: CanvasProject;
    if (deps.journal?.hasPending(canvasId)) {
        // ③ 有 journal/pending：journal 恒为草稿源（D2-9）；以新基线为 remote 走既有过渡单点合并（退役对象复用，§9），journal 保留待重放由服务端终裁。
        const base = deps.journal.pendingBaseline(canvasId);
        projected = rebaseCanvasLocalEdits(base, newBaseline, live ?? newBaseline);
    } else {
        // ③ 无 journal：直接安装（D2-9 不动本地缓存副本）；视口连续性保留本地值。
        projected = live ? { ...newBaseline, viewport: live.viewport } : newBaseline;
    }
    if (!deps.acceptProjection) throw new Error("画布事件消费缺少投影验收注入（acceptProjection）");
    const input: CanvasCatchUpProjectionInput = {
        canvasId,
        projected: { ...projected, viewport: projected.viewport ?? live?.viewport },
        previous: live,
        kind: "reset",
        watermark: { canvasId, documentEpoch: reset.documentEpoch, revision: reset.revision, eventSeq: reset.eventSeq },
    };
    await deps.acceptProjection(input);
    if (!sessionAlive()) return; // 审计点⑤/③：reset 安装后、确认切换前复查（切代零写回，§7）
    // ④ 确认水位切换为 reset DTO 四要素（原子整体推进）。
    await advanceConfirmWatermark(canvasId, { canvasId, documentEpoch: reset.documentEpoch, revision: reset.revision, eventSeq: reset.eventSeq }, deps, persist, sessionAlive);
    // ⑤ 进度文案迁移：由验收缝消费 kind="reset" 按既有口径处理（本模块不新造文案，展示层归切片 C）。
}

/** 审计点③：确认水位写入前复查（防切号后把旧代基线写回新账号），通过后才持久四要素。 */
async function advanceConfirmWatermark(canvasId: string, watermark: CanvasAuthoritativeWatermark, deps: CanvasEventConsumerDeps, persist: CanvasConfirmWatermarkStore, sessionAlive: () => boolean) {
    if (!sessionAlive()) return;
    await persist.write(canvasId, watermark);
}

/** 目标水位随响应到达推进（§2）：同 epoch 仅前进；epoch 变化作废（下轮核对将以确认 epoch 触发 reset 分类）。 */
function noteAuthoritativeTarget(context: CanvasCatchUpContext, page: CanvasEventPage, deps: CanvasEventConsumerDeps) {
    const target = context.target;
    if (target && target.documentEpoch !== page.documentEpoch) {
        context.target = null;
        return;
    }
    if (!target || page.eventSeq > target.eventSeq) {
        context.target = { documentEpoch: page.documentEpoch, revision: page.revision, eventSeq: page.eventSeq, observedAt: (deps.now ?? Date.now)() };
    }
}

function toAuthoritativeWatermark(page: CanvasEventPage): CanvasAuthoritativeWatermark {
    return { canvasId: page.canvasId, documentEpoch: page.documentEpoch, revision: page.revision, eventSeq: page.eventSeq };
}

/**
 * nextCursor 为不透明游标（D1 §3.3：客户端不得解析其内部内容）。当前公共契约编码为十进制 seq 字符串，
 * 这里仅取其唯一整数语义用作 after 续传参数，并以单调性防御（必须大于当前 after）兜底异常值。
 */
function decodeEventPageCursor(nextCursor: string | null): number | null {
    if (nextCursor === null) return null;
    const value = Number(nextCursor);
    return Number.isSafeInteger(value) && value >= 0 ? value : null;
}

function isAbortError(error: unknown) {
    return (error instanceof DOMException && error.name === "AbortError") || (error instanceof Error && error.name === "AbortError");
}

// R13/D1-13：跨账号越权读=404+entity_deleted、与真正不存在不可区分（无侧信道）；只匹配该既定口径，不发明 403 分支。
function isEntityDeletedError(error: unknown) {
    return error instanceof ApiError && error.status === 404 && error.reason === "entity_deleted";
}
