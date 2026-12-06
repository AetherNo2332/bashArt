// canvas 命令事件消费编排（PR189 D2 §10 切片 B；符合性基准=docs/design/canvas-frontend-event-consumption.md 轮4定稿 4bfa91bf）。
// 章节落点：§2 三层水位（按页确认=R1-R6 检查点↔确认基线配对协议；轮4 R5=A 锁/B 降级/C CAS/D reset 同权/E 排序口径）、
// §3 消费管道（单飞+40ms 合并批+50 页有界工作片）、§4 应用纪律（ignoredDetails 分类消费 D2-24）、
// §5 ACK（I-5：命中不跳过安装，仅触发回执侧收尾）、§6 状态机/reset（§6.5 草稿保护三谓词由接线缝求值）、
// §7 六审计点+deps 注入、§9 旧链保留、§13 D2-21/23/24/26/27/28。
//
// 定稿登记（SA-13b 报告同步）：
// - 两键（R1）：确认检查点键 CANVAS_EVENT_CONFIRM_CHECKPOINT_KEY（单记录={四要素, generation, baseline:{builtAtSeq,contentHash}}，
//   单键单次 setItem=整对原子提交边界）；确认基线键 CANVAS_CONFIRMED_BASELINES_KEY（既有键升级 v2 信封
//   {version:2, canvases:{id:{current,previous}}}，两代保留有界深度 2；旧项目数组读取时迁移=每项 current、previous=null、
//   anchored:false 显式哨兵——协调者 B3：哨兵永不与锚点匹配，真实 builtAtSeq=0 的新代携带 anchored=true，二者不混淆；
//   旧数据不丢弃，迁移包装仅供读取，下次写入即 v2）。
// - R5-A 锁：两键全部读改写在 scope 级独占锁 yingce:canvas-event-pair:<scope> 内（Web Locks；seam 可注入）；锁内完成
//   「新鲜读两键→CAS 条件校验→基线写（旧 current 降 previous）→验收缝（条件 (b)(c)）→检查点写」整序列，无锁外读-判断-写窗口。
//   验收缝置于基线写与检查点写之间=三者交集的唯一合法次序：§2 条件 (b) 先于确认推进强制 + 协调者 B1（CAS 拒→store/内存/持久全零污染，
//   暂存计算与可见安装分离）+ R2 崩溃窗口闭合（基线写后检查点写前异常→锚点命中 previous 可回退）。
// - R5-B 降级：锁能力缺失或存储写失败→确认持久写入关闭（会话内存镜像确认 persisted:false+一次性诊断+展示口径可区分）；
//   重载=无持久记录→after=0 全量重建（R4，安全）；不存在绕锁持久写路径（两键唯一写入口=本模块加锁访问器；
//   user-data-sync 基线读写已转发，见其 PR189-D2 锚点；登录基线/保存回执/reconcile/reset/共存入口经 writeCanvasConfirmedBaselinesLegacy 单点收敛）。
// - R5-C CAS：检查点 generation 每次成功提交 +1；请求前捕获 {expectedGeneration, expectedIdentity}，锁内对新鲜读重验；
//   失配=丢弃+两键零触碰+退出（下轮触发重新服务端核对）。identity=五元组等值串接；epoch 仅等值归属、绝不解析/排序（R5-E）。
// - R5-D：reset 提交与普通页同一锁+同一 CAS；迟到旧 epoch reset 携带过期 expected 在锁内被拒（两键/内存/store 不回退，草稿保持）。
// - P 构造纪律（R2-①，硬性）：P=在上一页确认基线（配对世代内容）上应用事件链的结果，恒不取渲染 store 当前态；
//   零有效配对→R4 after=0 重建，基链=幸存世代内容＞内存纯远端基线（confirmBaselineAnchor 钩子）＞空文档壳；
//   协调者补充令②：驳回任何「回退渲染 store 充确认基线」的过渡口径（本文件无该路径）。
//   P 出口统一管线=normalizeCanvasProject（§4 规范化单点）→projectCanvasReferenceConnections（与加载路径同一投影）→contentHash
//   （R2-① 同口径，闭合「增量路径与 reset 路径锚点口径不对称」审计缺陷）。
// - deps 形态定稿：冻结七项 fetcher/now/scope/epochProvider/apply/persist/abortSignal（apply=切片 A 冻结返回
//   CanvasChangeSetApplication，ignoredDetails 供 D2-24 逐类处置，禁止凭汇总 ignored 猜类型）；协作钩子
//   journal/acceptProjection/confirmBaselineAnchor（此前报备项，维持有效）。
// - 全写者锁收敛（B2）：基线键磁盘写路径唯一=persistConfirmedCanvasBaselines 转发 writeCanvasConfirmedBaselinesLegacy（加锁、
//   内容未变不触碰、变更时旧 current 降 previous）；防嵌套死锁=公开持锁函数（load/commit/writeLegacy）互不互调，
//   锁内仅走无锁私有路径；验收缝（runSeam）运行于锁内临界区，缝内禁止再调用任何基线/检查点持久函数。
// - 旧链零触碰：refreshRemoteCanvas/rebaseCanvasLocalEdits/applyAgentCanvasChange/refreshCanvasAfterAgent 导出面与行为原样；
//   本模块不清空、不改写 journal。

import { applyCanvasChangeSet, type CanvasChangeSet, type CanvasChangeSetApplication } from "@/lib/canvas/canvas-changes";
import { canvasContentHash, sameCanvasContent } from "@/lib/canvas/canvas-content";
import { normalizeCanvasProject } from "@/lib/canvas/canvas-document-normalization";
import { projectCanvasReferenceConnections } from "@/lib/canvas/canvas-reference-fields";
import { localForageStorageForScope } from "@/lib/localforage-storage";
import { getActiveUserScope } from "@/lib/user-scope";
import { getCanvasEventPage, type CanvasEventPageDto, type CanvasEventPageQuery } from "@/services/api/canvas-events";
import { ApiError } from "@/services/api/request";
import type { CanvasProject } from "@/stores/canvas/use-canvas-store";
import { useCanvasStore } from "@/stores/canvas/use-canvas-store";

/** 切片 A 冻结 DTO 面（D1 §3.3/3.4 json tag 镜像）：本模块只复用不复制本地副本；可空性以切片 A 为准。 */
export type { CanvasEventDto, CanvasEventPageDto, CanvasEventPageQuery, CanvasEventResetDto, CatchUpState } from "@/services/api/canvas-events";

/** 权威水位（§2）：服务端时点事实四要素，客户端不推进、不持久。 */
export type CanvasAuthoritativeWatermark = { canvasId: string; documentEpoch: string; revision: number; eventSeq: number };

/** 确认水位（§2/R1）：已完整安装的投影进度四要素；原子整体推进。 */
export type CanvasConfirmWatermark = CanvasAuthoritativeWatermark;

/** 基线锚点（R1）：确认基线世代的 (builtAtSeq, contentHash)；匹配与排序一律以 builtAtSeq 为准（contentHash 非单调，R5-E）。 */
export type CanvasCheckpointBaselineAnchor = { builtAtSeq: number; contentHash: string };

/**
 * 确认基线世代（R1 v2 信封条目）：anchored=false=旧链写入/旧数组迁移世代（builtAtSeq 无事件语义，永不参与锚点匹配——
 * 协调者 B3：显式标志区分，不以魔法数字 0 兼任两义）；anchored=true=事件锚定世代（配对提交产物）。
 */
export type CanvasBaselineGeneration = { remoteContentHash: string; builtAtSeq: number; content: CanvasProject; anchored: boolean };

/** v2 信封单画布条目：保留前两代（有界深度 2）。 */
export type CanvasBaselinePair = { current: CanvasBaselineGeneration | null; previous: CanvasBaselineGeneration | null };

/** 确认检查点记录（R1 单记录整对原子提交）：四要素水位 W + 基线锚点 + 提交代次（R5-C CAS 令牌）同记录。 */
export type CanvasConfirmCheckpoint = CanvasAuthoritativeWatermark & { generation: number; baseline: CanvasCheckpointBaselineAnchor };

/** 目标水位（§2）：通知/响应即推进的进度提示，内存即可；各来源单一 max()，旧响应不回退（D2-20）。 */
export type CanvasTargetWatermark = { documentEpoch: string; revision: number; eventSeq: number; observedAt: number } | null;

/**
 * §5 journal 协作（本模块对其只读+一个收尾触发；journal 恒为草稿源（裁决 D2-9），本模块绝不清空或改写 journal）。
 * - inFlightMutationIds：该画布 journal 在飞 mutationId 等值集合（§5 ACK 匹配；多批含 sentMutationIds，D2-7；只等值比较、绝不解析格式 D2-8）；
 * - onSelfAck：ACK 命中触发的回执侧收尾（§5-I-5/D2-16：消费永不因命中跳过安装；收尾=调用方既有回执复核/重放排程，
 *   原 mutationId+原请求体，收尾粒度单条/单批，禁止整条丢 journal）。
 * §6.5 草稿保护三谓词由接线缝（acceptProjection 实现方）求值（其持有 journal/确认基线/store 三方数据）。
 */
export type CanvasEventJournalHook = {
    inFlightMutationIds(canvasId: string): readonly string[];
    onSelfAck?(canvasId: string, matchedOperationIds: readonly string[]): void;
};

/** 投影验收输入：kind="reset" 供调用方做进度文案迁移（§6.4-⑤）；watermark=本投影配对的确认水位 W。 */
export type CanvasCatchUpProjectionInput = {
    canvasId: string;
    /**
     * 纯远端投影 P（R2-①：在确认基线上应用事件链/reset 文档、经统一规范化与同一投影管线的结果，恒不含渲染 store 本地混入）。
     * incremental 附事件行 revision/updatedAt 盖章（哈希口径排除该二字段与 viewport，不影响配对锚）。
     * 草稿保留合并（§6.5 谓词为真时）由调用方在 store 落点执行；基线层恒=纯 P（三态不混同）。
     */
    projected: CanvasProject;
    /** 投影前 store 实时内容（草稿合并的 local 输入与视口连续性来源）；null=该画布未在本标签页打开。 */
    previous: CanvasProject | null;
    kind: "incremental" | "reset";
    watermark: CanvasAuthoritativeWatermark;
};

/** 内存纯远端基线读取钩子（R4 重建基链兜底）：返回确认基线层（acknowledgedProjects）视图；渲染 store 永远不是合法基源。 */
export type CanvasConfirmBaselineHook = { remoteContentHash?: string; content?: CanvasProject; builtAtSeq?: number } | null;

/** R5-A 锁 seam：生产=navigator.locks 独占适配器；测试=语义等价的真实互斥实现（D2-28 禁止顺序旧值桩冒充并发证据）。 */
export type CanvasPairLocks = {
    request<T>(name: string, callback: () => Promise<T>): Promise<T>;
};

/** R5-C CAS 预期：{expectedGeneration, expectedIdentity}，请求前捕获、锁内对新鲜读重验。 */
export type CanvasCommitExpectation = { generation: number; identity: string };

/** 提交结果：committed=整对成立；rejected-stale=CAS 失配丢弃（两键零触碰）；persisted=false=R5-B 降级（会话内存确认，展示层不得呈现为已持久）。 */
export type CanvasCommitResult = {
    status: "committed" | "rejected-stale";
    persisted: boolean;
    generation?: number;
    checkpoint?: CanvasConfirmCheckpoint;
};

/** R3 加载校验产物：checkpoint=仅当锚点命中配对（失配=null→R4）；paired=配对世代；survivor=幸存最佳世代（R4 重建基候选）；degraded=R5-B。 */
export type CanvasPairLoad = {
    checkpoint: CanvasConfirmCheckpoint | null;
    paired: CanvasBaselineGeneration | null;
    survivor: CanvasBaselineGeneration | null;
    expected: CanvasCommitExpectation;
    degraded: boolean;
};

/** 提交输入：runSeam=条件 (b)(c) 验收缝，锁内居于基线写与检查点写之间；缝异常=检查点不写（崩溃窗口闭合语义），异常原样上抛。 */
export type CanvasCommitInput = {
    canvasId: string;
    expected: CanvasCommitExpectation;
    watermark: CanvasAuthoritativeWatermark;
    content: CanvasProject;
    contentHash: string;
    builtAtSeq: number;
    runSeam?: () => Promise<void>;
};

/** 确认配对持久存储（两键、全读改写经 R5-A 锁）：缺省实现=createCanvasConfirmPairStore。 */
export type CanvasConfirmPairStore = {
    load(canvasId: string): Promise<CanvasPairLoad>;
    commit(input: CanvasCommitInput): Promise<CanvasCommitResult>;
    persistenceAvailable(): boolean;
};

/** 事件页抓取（两参冻结签名，signal 在 query 内；切片 A getCanvasEventPage 同型）。 */
export type CanvasEventFetcher = (canvasId: string, query: CanvasEventPageQuery) => Promise<CanvasEventPageDto>;

/**
 * 消费入口依赖（§7 deps 全注入）。冻结七项：fetcher/now/scope/epochProvider/apply/persist/abortSignal；
 * journal/acceptProjection/confirmBaselineAnchor 为 §5-I-5/§2(c)/R1-R2/R4 必需的可选协作钩子（缺省语义见各字段注释）。
 */
export type CanvasEventConsumerDeps = {
    /** 事件页抓取；缺省=切片 A getCanvasEventPage。 */
    fetcher?: CanvasEventFetcher;
    /** 时钟（可注入 mock）：目标水位观察时间等。 */
    now?: () => number;
    /** 当前账号 scope：§7 审计点①入口捕获、②③④⑤写入前复查的比对基准（活值读取）。 */
    scope: () => string;
    /** sessionEpoch 活值访问器；本模块入口捕获值后全程比较（B 定稿闭包注入，理由见文件头登记）。 */
    epochProvider: () => number;
    /** 变更集投影纯函数（§4）；缺省=切片 A applyCanvasChangeSet。返回值含 ignoredDetails，必须被消费（D2-24）。 */
    apply?: (project: CanvasProject, changes: CanvasChangeSet) => CanvasChangeSetApplication;
    /** 确认配对持久存储；缺省=本模块加锁访问器（R5-A/B/C 内建；scope 取自 deps.scope）。 */
    persist?: CanvasConfirmPairStore;
    /** 外部中止：切号/切画布=循环退出而非 throw 泄漏（§7⑥）。 */
    abortSignal?: AbortSignal;
    /** §5 ACK 匹配与回执侧收尾触发的 journal 协作；缺省=无在飞记录。 */
    journal?: CanvasEventJournalHook;
    /**
     * 投影验收缝（§2 条件 (b)(c)，§6）：调用方完成确认基线层内容提交（内存层=纯 P）+store 落点（§6.5 谓词为真经既有过渡单点合并保留草稿）
     * +本地持久 flush+编辑面监听同步；resolve=编辑面同步完成。缺省时投影结果无处落地，本模块拒绝推进并抛配置错误（接线层必须注入）。
     * 严禁在缝内调用任何基线/检查点持久函数（B2 防嵌套死锁：缝运行于锁内临界区）。
     */
    acceptProjection?: (input: CanvasCatchUpProjectionInput) => Promise<void>;
    /** R4 重建基链兜底=内存纯远端基线读取；缺省=无兜底（空文档壳）。渲染 store 内容不是合法基源（协调者补充令②硬性纪律）。 */
    confirmBaselineAnchor?: (canvasId: string) => CanvasConfirmBaselineHook;
};

/** 云端画布已删除（R13/D1-13：404+entity_deleted，与真正不存在不可区分=无侧信道；不发明 403 分支）。 */
export class CanvasRemoteDeletedError extends Error {
    constructor(canvasId: string) {
        super(`云端画布已删除：${canvasId}`);
        this.name = "CanvasRemoteDeletedError";
    }
}

/** 缝内代次失效哨兵：检查点不写（基线已写时处于「锚点命中 previous」可回退窗口），运行静默退出。 */
class CanvasCatchUpAbortedError extends Error {
    constructor() {
        super("画布事件消费代次已切换");
        this.name = "CanvasCatchUpAbortedError";
    }
}

/** 存储读/写失败内部信号：触发 R5-B 降级判定（与缝异常、网络异常区分）。 */
class CanvasEventStorageError extends Error {
    constructor(cause: unknown) {
        super("画布确认配对存储失败");
        this.name = "CanvasEventStorageError";
        this.cause = cause;
    }
}

/** 确认检查点键（R1 定稿；最终 localforage 键=该值+":user:<scope>"）。 */
export const CANVAS_EVENT_CONFIRM_CHECKPOINT_KEY = "yingce:canvas-event-confirm-checkpoints";

/** 确认基线键（既有键；v2 信封 {version:2, canvases:{id:{current,previous}}}，D2-27）。 */
export const CANVAS_CONFIRMED_BASELINES_KEY = "yingce:canvas-confirmed-baselines";

/** R5-A scope 级独占锁名前缀（完整锁名=`yingce:canvas-event-pair:<scope>`；两键整 map 读改写同锁，跨 canvas 并发不互抹条目）。 */
export const CANVAS_EVENT_PAIR_LOCK_PREFIX = "yingce:canvas-event-pair:";

/** 单次运行页数上限（D2-6' 有界工作片）：让位不丢进展——按页确认逐页持久，下轮自持久位点续起。 */
export const CANVAS_EVENT_CATCH_UP_PAGE_LIMIT = 50;

/** 通知合并批窗口（§3.2，对齐仓内 agent-canvas-sync 单飞先例）；single-flight 防通知风暴放大。 */
export const CANVAS_EVENT_NOTIFY_BATCH_MS = 40;

/** ignored 数据承载未安装连续失败阈值（D2-24：重复失败→置 reset 核对标记触发权威核对，禁止静默已同步）。 */
const IGNORED_FAILURE_STREAK_FOR_RESET_CHECK = 2;

/** R5-B 一次性诊断去重（scope+reason 粒度：多阶段降级各自可观测一次）。 */
const degradedWarnedScopes = new Set<string>();

/**
 * R5-B 降级作用域登记（模块级=会话态，跨存储实例生效）：锁能力缺失或该 scope 存储读/写失败→确认持久写入关闭；
 * 重载（页面刷新=新 JS 上下文）自然复位，安全方向=after=0 全量重建。
 */
const degradedScopes = new Set<string>();

function emptyPairLoad(degraded: boolean): CanvasPairLoad {
    return { checkpoint: null, paired: null, survivor: null, expected: { generation: 0, identity: "" }, degraded };
}

function warnDegradedOnce(scope: string, reason: string) {
    const key = `${scope}|${reason}`;
    if (degradedWarnedScopes.has(key)) return;
    degradedWarnedScopes.add(key);
    // B4：降级=确认持久写入关闭；展示层不得把会话内存确认呈现为「已持久/已同步」（persisted:false / isCanvasEventPersistenceDegraded 口径）。
    console.warn("画布事件确认持久写入已关闭（互斥锁或存储不可用），本会话仅内存确认；重载后将自 after=0 全量重建", { scope, reason });
}

async function defaultFetcher(canvasId: string, query: CanvasEventPageQuery): Promise<CanvasEventPageDto> {
    // 切片 A 冻结签名：getCanvasEventPage(id, query)，signal 在 query 内（定稿登记①）。
    return getCanvasEventPage(canvasId, query);
}

// ===== R5-A 锁 seam 解析（生产=Web Locks；注入 seam=测试真实互斥件；null=R5-B 不可用） =====

let locksOverride: CanvasPairLocks | null | undefined;

/** 锁 seam 配置：undefined=恢复自动探测；null=强制不可用（R5-B 降级路径）；对象=注入实现。 */
export function configureCanvasPairLocks(seam: CanvasPairLocks | null | undefined) {
    locksOverride = seam;
}

function resolvePairLocks(seam?: CanvasPairLocks | null): CanvasPairLocks | null {
    if (seam !== undefined) return seam;
    if (locksOverride !== undefined) return locksOverride;
    const locks = (globalThis as { navigator?: { locks?: { request(name: string, options: { mode: string }, callback: () => Promise<unknown>): Promise<unknown> } } }).navigator?.locks;
    if (locks) {
        return {
            // Web Locks 值透传：callback 的 Promise 解决值原样传出（运行时形态一致，泛型经 unknown 桥接）。
            async request<T>(name: string, callback: () => Promise<T>): Promise<T> {
                return (await locks.request(name, { mode: "exclusive" }, callback as () => Promise<unknown>)) as T;
            },
        };
    }
    return null;
}

function pairLockName(scope: string) {
    return `${CANVAS_EVENT_PAIR_LOCK_PREFIX}${scope}`;
}

// ===== 两键存储抽象（持久=scope 化 localforage；降级=会话内存镜像） =====

type CanvasKeyValue = { getItem(name: string): Promise<string | null>; setItem(name: string, value: string): Promise<void> };

/** 持久键值：本地存储异常统一包装为 CanvasEventStorageError（R5-B 降级判定信号；读失败同样触发）。 */
function persistentKeyValue(scopeProvider: () => string): CanvasKeyValue {
    const storage = localForageStorageForScope(scopeProvider());
    return {
        getItem: async (name) => {
            try {
                return await storage.getItem(name);
            } catch (error) {
                throw new CanvasEventStorageError(error);
            }
        },
        setItem: async (name, value) => {
            try {
                await storage.setItem(name, value);
            } catch (error) {
                throw new CanvasEventStorageError(error);
            }
        },
    };
}

/** R5-B 会话内存镜像（降级期两键的会话内替身；重载即失=after=0 重建，安全）。 */
const degradedMirrors = new Map<string, Map<string, string>>();

function mirrorKeyValue(scope: string): CanvasKeyValue {
    let mirror = degradedMirrors.get(scope);
    if (!mirror) {
        mirror = new Map();
        degradedMirrors.set(scope, mirror);
    }
    return {
        getItem: async (name) => mirror!.get(name) ?? null,
        setItem: async (name, value) => {
            mirror!.set(name, value);
        },
    };
}

// ===== R1 v2 信封/检查点记录：解析、迁移、校验、身份摘要 =====

type CanvasBaselineEnvelope = { version: 2; canvases: Record<string, CanvasBaselinePair> };

function emptyEnvelope(): CanvasBaselineEnvelope {
    return { version: 2, canvases: {} };
}

function serializeEnvelope(envelope: CanvasBaselineEnvelope) {
    return JSON.stringify(envelope);
}

function normalizeGeneration(value: unknown): CanvasBaselineGeneration | null {
    if (!value || typeof value !== "object") return null;
    const generation = value as Record<string, unknown>;
    if (typeof generation.remoteContentHash !== "string" || !generation.remoteContentHash) return null;
    if (!Number.isSafeInteger(generation.builtAtSeq) || (generation.builtAtSeq as number) < 0) return null;
    const content = generation.content;
    if (!content || typeof content !== "object" || Array.isArray(content)) return null;
    if (typeof generation.anchored !== "boolean") return null;
    return { remoteContentHash: generation.remoteContentHash, builtAtSeq: generation.builtAtSeq as number, content: content as CanvasProject, anchored: generation.anchored as boolean };
}

/**
 * 信封读取+旧格式迁移（R1/D2-27）：null/损坏→空信封（按键自愈）；旧项目数组→按 canvasId 归类包装为 v2
 * （每项 current=旧条目、previous=null、builtAtSeq=0、anchored=false 显式哨兵——B3：哨兵永不与锚点匹配，
 * 首份配对提交即写 anchored:true 新代，安全等价 after=0 重建；旧数据不丢弃）。
 */
function parseEnvelopeRaw(raw: string | null): CanvasBaselineEnvelope {
    if (!raw) return emptyEnvelope();
    let parsed: unknown;
    try {
        parsed = JSON.parse(raw);
    } catch {
        return emptyEnvelope();
    }
    if (Array.isArray(parsed)) {
        const envelope = emptyEnvelope();
        for (const item of parsed) {
            const project = item as CanvasProject | null;
            if (!project || typeof project !== "object" || typeof project.id !== "string" || !project.id) continue;
            if (!Array.isArray(project.nodes) || !Array.isArray(project.connections) || typeof project.remoteContentHash !== "string" || !project.remoteContentHash) continue;
            envelope.canvases[project.id] = { current: { remoteContentHash: project.remoteContentHash, builtAtSeq: 0, content: project, anchored: false }, previous: null };
        }
        return envelope;
    }
    if (parsed && typeof parsed === "object" && (parsed as { version?: unknown }).version === 2) {
        const canvases = (parsed as { canvases?: unknown }).canvases;
        if (canvases && typeof canvases === "object" && !Array.isArray(canvases)) {
            const envelope = emptyEnvelope();
            for (const [canvasId, pair] of Object.entries(canvases as Record<string, unknown>)) {
                if (!pair || typeof pair !== "object") continue;
                const entry = pair as { current?: unknown; previous?: unknown };
                envelope.canvases[canvasId] = { current: normalizeGeneration(entry.current), previous: normalizeGeneration(entry.previous ?? null) };
            }
            return envelope;
        }
    }
    return emptyEnvelope();
}

/** 世代完整性校验（R3-②：content 与 remoteContentHash 逐代校验、失配即弃；纪律延续到两代）。 */
async function verifyGeneration(generation: CanvasBaselineGeneration | null): Promise<CanvasBaselineGeneration | null> {
    if (!generation) return null;
    const actual = await canvasContentHash(generation.content);
    return actual === generation.remoteContentHash ? generation : null;
}

function normalizeCheckpoint(value: unknown): CanvasConfirmCheckpoint | null {
    if (!value || typeof value !== "object") return null;
    const record = value as Record<string, unknown>;
    if (typeof record.canvasId !== "string" || typeof record.documentEpoch !== "string") return null;
    if (!Number.isSafeInteger(record.revision) || !Number.isSafeInteger(record.eventSeq)) return null;
    if (!Number.isSafeInteger(record.generation) || (record.generation as number) < 0) return null;
    const baseline = record.baseline;
    if (!baseline || typeof baseline !== "object") return null;
    const anchor = baseline as Record<string, unknown>;
    if (!Number.isSafeInteger(anchor.builtAtSeq) || (anchor.builtAtSeq as number) < 0 || typeof anchor.contentHash !== "string" || !anchor.contentHash) return null;
    return {
        canvasId: record.canvasId,
        documentEpoch: record.documentEpoch,
        revision: record.revision as number,
        eventSeq: record.eventSeq as number,
        generation: record.generation as number,
        baseline: { builtAtSeq: anchor.builtAtSeq as number, contentHash: anchor.contentHash as string },
    };
}

function parseCheckpointMap(raw: string | null): Record<string, unknown> {
    if (!raw) return {};
    try {
        const parsed: unknown = JSON.parse(raw);
        if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) return parsed as Record<string, unknown>;
    } catch {
        // 损坏值整键自愈：按空表处理，下次写入重建。
    }
    return {};
}

/** R5-C 持久身份摘要：五元组等值串接；epoch 仅原样参与等值比较，绝不解析/排序（R5-E）。 */
function checkpointIdentity(record: CanvasConfirmCheckpoint | null): string {
    if (!record) return "";
    return `${record.canvasId}|${record.documentEpoch}|${record.eventSeq}|${record.baseline.builtAtSeq}|${record.baseline.contentHash}`;
}

async function readRawPair(kv: CanvasKeyValue, canvasId: string): Promise<{ checkpointRaw: CanvasConfirmCheckpoint | null; envelope: CanvasBaselineEnvelope }> {
    const [checkpointRaw, envelopeRaw] = await Promise.all([kv.getItem(CANVAS_EVENT_CONFIRM_CHECKPOINT_KEY), kv.getItem(CANVAS_CONFIRMED_BASELINES_KEY)]);
    let checkpoint: CanvasConfirmCheckpoint | null = null;
    try {
        checkpoint = normalizeCheckpoint(parseCheckpointMap(checkpointRaw)[canvasId]);
    } catch {
        checkpoint = null;
    }
    return { checkpointRaw: checkpoint, envelope: parseEnvelopeRaw(envelopeRaw) };
}

/**
 * R3 加载校验核心：逐代哈希校验→锚点匹配（仅 anchored 世代可比，(builtAtSeq, contentHash) 双字段相等）→
 * 命中 previous 时提升（canPromote=true 且持锁语境：单键整写 {current:前代, previous:null}，失配旧代弃置——
 * 保守，不制造可匹配的假世代）。checkpoint 仅当配对成立才返回（失配/缺失=null→调用方按 R4 处理）。
 */
async function loadPairVerified(kv: CanvasKeyValue, canvasId: string, canPromote: boolean): Promise<CanvasPairLoad> {
    const { checkpointRaw, envelope } = await readRawPair(kv, canvasId);
    const entry = envelope.canvases[canvasId] ?? { current: null, previous: null };
    const [current, previous] = await Promise.all([verifyGeneration(entry.current), verifyGeneration(entry.previous)]);
    const anchor = checkpointRaw?.baseline;
    let paired: CanvasBaselineGeneration | null = null;
    let pairedIsPrevious = false;
    if (anchor) {
        if (current?.anchored && current.builtAtSeq === anchor.builtAtSeq && current.remoteContentHash === anchor.contentHash) paired = current;
        else if (previous?.anchored && previous.builtAtSeq === anchor.builtAtSeq && previous.remoteContentHash === anchor.contentHash) {
            paired = previous;
            pairedIsPrevious = true;
        }
    }
    if (paired && pairedIsPrevious && canPromote) {
        // previous 提升（指针协议）：配对恢复为 (W, B_prev)；提升写失败不阻断加载（调用方持锁语境下按存储异常路径处理）。
        await kv.setItem(CANVAS_CONFIRMED_BASELINES_KEY, serializeEnvelope({ version: 2, canvases: { ...envelope.canvases, [canvasId]: { current: paired, previous: null } } }));
    }
    return {
        checkpoint: paired ? checkpointRaw : null,
        paired,
        survivor: current ?? previous,
        expected: { generation: checkpointRaw?.generation ?? 0, identity: checkpointIdentity(checkpointRaw) },
        degraded: false,
    };
}

/** R4 重建基链末端：空文档壳（规范化补默认集合）。事件史前画布的初始投影完整性依赖服务端事件自创建起连续（D1 合同），登记报告未尽项。 */
function emptyProjectShell(canvasId: string): CanvasProject {
    return normalizeCanvasProject({ id: canvasId, nodes: [], connections: [] } as unknown as CanvasProject);
}

/**
 * 缺省配对存储工厂（两键唯一写入口）：持久模式=全部读改写在 scope 锁内（R5-A 整序列）；
 * 锁能力缺失或该 scope 存储写失败=R5-B 会话内存镜像降级（persisted:false；无任何绕锁持久写路径）。
 */
export function createCanvasConfirmPairStore(options: { locks?: CanvasPairLocks | null; scopeProvider?: () => string } = {}): CanvasConfirmPairStore {
    const scopeOf = options.scopeProvider ?? getActiveUserScope;
    const locks = options.locks !== undefined ? options.locks : resolvePairLocks();

    function persistenceAvailable() {
        return locks !== null && !degradedScopes.has(scopeOf());
    }

    async function commitMirror(scope: string, input: CanvasCommitInput, skipSeam: boolean): Promise<CanvasCommitResult> {
        // 降级镜像提交：单标签页会话态由既有串行独占队列保证单写者，CAS 为跨标签页共享态的门禁，此处按镜像新鲜读直接整对提交。
        const kv = mirrorKeyValue(scope);
        const { checkpointRaw, envelope } = await readRawPair(kv, input.canvasId);
        const entry = envelope.canvases[input.canvasId] ?? { current: null, previous: null };
        const generation: CanvasBaselineGeneration = { remoteContentHash: input.contentHash, builtAtSeq: input.builtAtSeq, content: input.content, anchored: true };
        await kv.setItem(CANVAS_CONFIRMED_BASELINES_KEY, serializeEnvelope({ version: 2, canvases: { ...envelope.canvases, [input.canvasId]: { current: generation, previous: entry.current } } }));
        if (!skipSeam && input.runSeam) await input.runSeam();
        const checkpoint: CanvasConfirmCheckpoint = { ...input.watermark, generation: (checkpointRaw?.generation ?? 0) + 1, baseline: { builtAtSeq: input.builtAtSeq, contentHash: input.contentHash } };
        await kv.setItem(CANVAS_EVENT_CONFIRM_CHECKPOINT_KEY, JSON.stringify({ ...parseCheckpointMap(await kv.getItem(CANVAS_EVENT_CONFIRM_CHECKPOINT_KEY)), [input.canvasId]: checkpoint }));
        return { status: "committed", persisted: false, generation: checkpoint.generation, checkpoint };
    }

    async function commitPersisted(kv: CanvasKeyValue, input: CanvasCommitInput, scope: string): Promise<CanvasCommitResult> {
        const { checkpointRaw, envelope } = await readRawPair(kv, input.canvasId);
        // R5-C 锁内重验（CAS）：generation+identity 双要素；失配=结果过期→丢弃、两键零触碰、调用方重新服务端核对。
        const freshGeneration = checkpointRaw?.generation ?? 0;
        if (freshGeneration !== input.expected.generation || checkpointIdentity(checkpointRaw) !== input.expected.identity) {
            return { status: "rejected-stale", persisted: true };
        }
        const entry = envelope.canvases[input.canvasId] ?? { current: null, previous: null };
        const generation: CanvasBaselineGeneration = { remoteContentHash: input.contentHash, builtAtSeq: input.builtAtSeq, content: input.content, anchored: true };
        // ② 基线写：旧 current 降 previous（两代轮转、有界深度 2），单键整写原子。被拒写不可能发生于此之前（CAS 先行）——被拒结果对基线零触碰。
        await kv.setItem(CANVAS_CONFIRMED_BASELINES_KEY, serializeEnvelope({ version: 2, canvases: { ...envelope.canvases, [input.canvasId]: { current: generation, previous: entry.current } } }));
        // 验收缝（条件 (b)(c)）：基线写后、检查点写前；缝异常（含代次哨兵）=检查点不写，异常原样上抛。
        if (input.runSeam) await input.runSeam();
        const checkpoint: CanvasConfirmCheckpoint = { ...input.watermark, generation: freshGeneration + 1, baseline: { builtAtSeq: input.builtAtSeq, contentHash: input.contentHash } };
        try {
            await kv.setItem(CANVAS_EVENT_CONFIRM_CHECKPOINT_KEY, JSON.stringify({ ...parseCheckpointMap(await kv.getItem(CANVAS_EVENT_CONFIRM_CHECKPOINT_KEY)), [input.canvasId]: checkpoint }));
        } catch (error) {
            if (!(error instanceof CanvasEventStorageError)) throw error;
            // R5-B：检查点写失败（基线已写=「锚点命中 previous」可回退窗口）→该 scope 持久写入关闭；返回值按未持久口径（B4 展示纪律）。
            warnDegradedOnce(scope, "checkpoint-write-failed");
            degradedScopes.add(scope);
            return { status: "committed", persisted: false, generation: checkpoint.generation, checkpoint };
        }
        return { status: "committed", persisted: true, generation: checkpoint.generation, checkpoint };
    }

    return {
        async load(canvasId: string): Promise<CanvasPairLoad> {
            const scope = scopeOf();
            if (!locks) {
                warnDegradedOnce(scope, "locks-unavailable");
                // 无锁能力：只读校验（纯 getItem 原子读不涉读改写序列）；不做提升盘写（无锁不能安全 RMW），配对恢复走内存指针。
                try {
                    return { ...(await loadPairVerified(persistentKeyValue(scopeOf), canvasId, false)), degraded: true };
                } catch (error) {
                    if (!(error instanceof CanvasEventStorageError)) throw error;
                    // 存储读亦失败：零有效配对安全语义（after=0 重建）。
                    return emptyPairLoad(true);
                }
            }
            return locks.request(pairLockName(scope), async () => {
                try {
                    if (degradedScopes.has(scope)) {
                        // 存储不可写但该 scope 仍可读：只读校验，不提升。
                        return { ...(await loadPairVerified(persistentKeyValue(scopeOf), canvasId, false)), degraded: true };
                    }
                    return await loadPairVerified(persistentKeyValue(scopeOf), canvasId, true);
                } catch (error) {
                    if (!(error instanceof CanvasEventStorageError)) throw error;
                    warnDegradedOnce(scope, "storage-read-failed");
                    degradedScopes.add(scope);
                    return emptyPairLoad(true);
                }
            });
        },
        async commit(input: CanvasCommitInput): Promise<CanvasCommitResult> {
            const scope = scopeOf();
            if (locks && !degradedScopes.has(scope)) {
                try {
                    return await locks.request(pairLockName(scope), () => commitPersisted(persistentKeyValue(scopeOf), input, scope));
                } catch (error) {
                    if (isSeamAborted(error)) throw error;
                    if (!(error instanceof CanvasEventStorageError)) throw error;
                    // R5-B：存储不可写→该 scope 确认持久写入关闭，降级会话内存镜像（缝已行进到的阶段不重跑）。
                    warnDegradedOnce(scope, "storage-write-failed");
                    degradedScopes.add(scope);
                    return commitMirror(scope, input, false);
                }
            }
            if (!locks) warnDegradedOnce(scope, "locks-unavailable");
            return commitMirror(scope, input, false);
        },
        persistenceAvailable,
    };
}

function isSeamAborted(error: unknown) {
    return error instanceof CanvasCatchUpAbortedError;
}

// ===== R1 写者清单单点收敛：旧链基线键读写转发（登录基线/保存回执/reconcile/reset/共存入口——全部经此二函数） =====

/**
 * 旧链基线读取（user-data-sync.loadConfirmedCanvasBaselines 转发目标）：只读路径不进锁（纯 getItem 原子读；R5-A 约束读改写序列）；
 * 含旧数组迁移包装与逐代哈希校验（失配即弃）；返回 current 世代内容列表（内存视图=单代，与既有语义一致）。
 */
export async function readCanvasConfirmedBaselineEntries(scope = getActiveUserScope()): Promise<CanvasProject[]> {
    const kv = persistentKeyValue(() => scope);
    const raw = await kv.getItem(CANVAS_CONFIRMED_BASELINES_KEY);
    const envelope = parseEnvelopeRaw(raw);
    const entries: CanvasProject[] = [];
    for (const pair of Object.values(envelope.canvases)) {
        const generation = await verifyGeneration(pair.current);
        if (!generation) continue;
        entries.push(generation.content);
    }
    return entries;
}

/**
 * 旧链基线写入唯一入口（user-data-sync.persistConfirmedCanvasBaselines 转发目标；返回是否真实持久）：
 * 锁内信封新鲜读→逐画布：内容未变（哈希相等）不触碰（保护事件锚定世代存活）；变更=旧 current 降 previous、
 * current={anchored:false 显式哨兵（B3）, builtAtSeq:0, content}。B2 防嵌套死锁：公开持锁入口、内部走无锁私有路径、
 * 不回调任何其它持锁公开函数；调用方若已持锁（缝内）严禁调用本函数。
 *
 * R5-B 边界澄清（回归修复；**实施方修复建议，待协调者复审——尚无已批裁决**）：「确认持久写入关闭」约束的是
 * **新确认协议**（检查点键=新协议门禁，无锁/降级时永不落盘；配对提交降级 persisted:false 语义不变）。
 * 旧链基线键=D2 前既存缓存面，且读取侧（readCanvasConfirmedBaselineEntries）恒读磁盘——写入侧若在无锁环境
 * 只写会话镜像即构成读写不对称，破坏旧链「持久→重载回读」闭环（既有回归测试证明该语义在 D2 前是通的）。
 * 故无 Web Locks 环境旧链写入回退为**兼容 D2 前的整 map 直写**（不新增跨标签页承诺；并发面与 D2 前等价，
 * 但「无 Web Locks ≠ 单上下文」，与 R5-A「全写者同锁」的边界冲突由整阶段复审裁决）+诊断；磁盘不可写才镜像。
 * 本处置=实施方建议，协调者复审裁决后才可写入设计文字。
 */
export async function writeCanvasConfirmedBaselinesLegacy(entries: Array<{ canvasId: string; project: CanvasProject }>): Promise<boolean> {
    const scope = getActiveUserScope();
    const locks = resolvePairLocks();
    if (!locks) {
        warnDegradedOnce(scope, "locks-unavailable-baseline-disk-fallback");
        try {
            return await applyLegacyToKeyValue(
                persistentKeyValue(() => scope),
                entries,
            );
        } catch (error) {
            if (!(error instanceof CanvasEventStorageError)) throw error;
            warnDegradedOnce(scope, "baseline-disk-unwritable-mirror");
            await applyLegacyToKeyValue(mirrorKeyValue(scope), entries);
            return false;
        }
    }
    try {
        return await locks.request(pairLockName(scope), () =>
            applyLegacyToKeyValue(
                persistentKeyValue(() => scope),
                entries,
            ),
        );
    } catch (error) {
        if (!(error instanceof CanvasEventStorageError)) throw error;
        warnDegradedOnce(scope, "baseline-storage-failed");
        await applyLegacyToKeyValue(mirrorKeyValue(scope), entries);
        return false;
    }
}

async function applyLegacyToKeyValue(kv: CanvasKeyValue, entries: Array<{ canvasId: string; project: CanvasProject }>): Promise<boolean> {
    const envelope = parseEnvelopeRaw(await kv.getItem(CANVAS_CONFIRMED_BASELINES_KEY));
    const canvases = { ...envelope.canvases };
    for (const { canvasId, project } of entries) {
        const pair = canvases[canvasId] ?? { current: null, previous: null };
        const storedHash = pair.current?.remoteContentHash;
        const contentHash = storedHash && storedHash === (await canvasContentHash(project)) ? storedHash : await canvasContentHash(project);
        if (pair.current && pair.current.remoteContentHash === contentHash) continue; // 内容未变不触碰（防无谓轮转挤出锚定世代）。
        canvases[canvasId] = { current: { remoteContentHash: contentHash, builtAtSeq: 0, content: project, anchored: false }, previous: pair.current };
    }
    await kv.setItem(CANVAS_CONFIRMED_BASELINES_KEY, serializeEnvelope({ version: 2, canvases }));
    return true;
}

// ===== 消费上下文与入口 =====

type CanvasCatchUpContext = {
    deps: CanvasEventConsumerDeps;
    /** 目标水位（§2）内存态；各来源单一 max()（D2-20）。 */
    target: CanvasTargetWatermark;
    /** 「需 reset 核对」标记（§6.1 catchingUp 派生原料之一）：异 epoch 通知/重复 ignored 失败置位，完成/reset 收口清除。 */
    resetCheckRequired: boolean;
    /** ignored 数据承载未安装连续失败计数（D2-24 权威核对触发）。 */
    ignoredFailureStreak: number;
    /** 顺序项忽略诊断累计（D2-24：可观测、非阻塞）。 */
    ignoredOrderTotal: number;
    /** R5-B 降级态（B4：展示层不得呈现为已持久）。 */
    degraded: boolean;
    /** 最近一次成功提交的检查点（展示/测试钩子；持久真相以存储为准）。 */
    lastCommitted: CanvasConfirmCheckpoint | null;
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
            // 同 epoch 内单调 max（D2-20）：迟到旧通知不回退目标；revision 同律取 max。
            if (hasSeq && (hint.eventSeq as number) > target.eventSeq)
                context.target = { documentEpoch: hint.documentEpoch, revision: Math.max(target.revision, hint.revision ?? 0), eventSeq: hint.eventSeq as number, observedAt: (context.deps.now ?? Date.now)() };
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
            if (!isAbortError(error)) console.warn("画布事件追赶失败，保留确认检查点等待下次触发", error);
        });
    }, CANVAS_EVENT_NOTIFY_BATCH_MS);
}

/**
 * 消费唯一入口（§7 签名）：自确认检查点追赶。单飞：同画布并发触发合并（在途时置合并位并返回同一 promise）。
 * 静默退出（零写回、不 throw）：代次切换/abort（§7⑥）、画布未打开、跨画布响应、CAS 过期丢弃（R5-C）。
 * 画布已删除=抛 CanvasRemoteDeletedError 由调用方按既有「云端画布已删除」口径处理（§6.4/R13）；
 * 网络/协议/ignored 数据承载错误=原样抛出：已持久确认位点保留（§3.2 有界推进保证），由触发点（§8）或下次通知自该位点续追。
 */
export function consumeCanvasEvents(canvasId: string, deps: CanvasEventConsumerDeps): Promise<void> {
    let context = catchUpContexts.get(canvasId);
    if (!context || context.disposed) {
        context = { deps, target: null, resetCheckRequired: false, ignoredFailureStreak: 0, ignoredOrderTotal: 0, degraded: false, lastCommitted: null, flight: null, mergeQueued: false, timer: null, aborter: null, disposed: false };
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

/** R5-B 降级可观测（B4）：true=确认仅会话内存、未持久；展示层不得呈现为「已持久/已同步」。 */
export function isCanvasEventPersistenceDegraded(canvasId: string): boolean {
    const context = catchUpContexts.get(canvasId);
    return Boolean(context?.degraded) || resolvePairLocks() === null;
}

/** 诊断快照形态（实验性登记：形态随 D2 定向证据批可能增补字段，消费方以可选链读取）。 */
export type CanvasCatchUpDiagnostics = { ignoredOrderTotal: number; ignoredFailureStreak: number; degraded: boolean; lastCommitted: CanvasConfirmCheckpoint | null };

/** 诊断读取（D2-24/D2-25 可观测义务；切片 C 展示降级/ignored 诊断用）。 */
export function getCanvasCatchUpDiagnostics(canvasId: string): CanvasCatchUpDiagnostics | null {
    const context = catchUpContexts.get(canvasId);
    if (!context) return null;
    return { ignoredOrderTotal: context.ignoredOrderTotal, ignoredFailureStreak: context.ignoredFailureStreak, degraded: context.degraded, lastCommitted: context.lastCommitted };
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

/** §6.1 派生展示相位（纯函数）：优先级 conflict > resetting > submitting > catching_up > pending_local > synced；UI 不得以单一枚举代替三类数据标志。 */
export type CanvasSyncDisplayPhase = "synced" | "pending_local" | "submitting" | "catching_up" | "resetting" | "conflict";

export function deriveCanvasSyncPhase(input: { conflict?: boolean; resetting?: boolean; inFlight?: boolean; catchingUp?: boolean; pendingLocal?: boolean }): CanvasSyncDisplayPhase {
    if (input.conflict) return "conflict";
    if (input.resetting) return "resetting";
    if (input.inFlight) return "submitting";
    if (input.catchingUp) return "catching_up";
    if (input.pendingLocal) return "pending_local";
    return "synced";
}

/** 确认检查点窄读（R1/R3：仅返回锚点配对校验有效的记录；无效/缺失=null→调用方按 R4 语义处理）。 */
export async function readCanvasEventConfirmCheckpoint(canvasId: string, scope = getActiveUserScope()): Promise<CanvasConfirmCheckpoint | null> {
    return (await createCanvasConfirmPairStore({ scopeProvider: () => scope }).load(canvasId)).checkpoint;
}

async function runCatchUp(canvasId: string, deps: CanvasEventConsumerDeps, context: CanvasCatchUpContext, signal: AbortSignal) {
    // 审计点①：入口捕获 epoch+scope+canvasId 三元组（canvasId=入参恒等；两处活值在此定格为比较基准）。
    const entryEpoch = deps.epochProvider();
    const entryScope = deps.scope();
    const sessionAlive = () => !signal.aborted && deps.epochProvider() === entryEpoch && deps.scope() === entryScope;
    const fetch = deps.fetcher ?? defaultFetcher;
    const applyChanges = deps.apply ?? applyCanvasChangeSet;
    const persist = deps.persist ?? createCanvasConfirmPairStore({ scopeProvider: deps.scope });
    // R3 加载校验（锁内）：逐代哈希校验+锚点匹配+previous 提升；CAS 预期=新鲜持久记录（R5-C 请求前捕获）。
    const loaded = await persist.load(canvasId);
    if (!sessionAlive()) return; // 审计点①补：首个 await 后复查（读取期间恰逢切换/中止=零网络零写回）。
    context.degraded = loaded.degraded;
    const expectedRef: { value: CanvasCommitExpectation } = { value: loaded.expected };
    // 有效配对才携带确认位点；零有效配对→R4（after=0 全量重建，全程保草稿：不清 journal、不覆盖 store 未落盘编辑、不触碰在途请求）。
    let confirm = loaded.checkpoint;
    let after = confirm?.eventSeq ?? 0;
    // R2-① P 构造基=配对确认基线内容；R4 基链=幸存世代＞内存纯远端基线＞空壳（恒不取渲染 store——协调者补充令②硬性纪律）。
    let base: CanvasProject = loaded.paired?.content ?? loaded.survivor?.content ?? deps.confirmBaselineAnchor?.(canvasId)?.content ?? emptyProjectShell(canvasId);
    let pages = 0;
    while (pages < CANVAS_EVENT_CATCH_UP_PAGE_LIMIT) {
        // 审计点⑥：切号/切画布 abort=循环退出而非 throw 泄漏（交错矩阵 #9「旧代零写回」同一守卫）。
        if (!sessionAlive()) return;
        // §3.2：after=0 初始全量投影不带 epoch；after>0 必带确认 epoch（D1 §3.2 参数规则）；AbortSignal 全程（§7）。
        const query: CanvasEventPageQuery = confirm && after > 0 ? { after, epoch: confirm.documentEpoch, signal } : { after: 0, signal };
        let page: CanvasEventPageDto;
        try {
            page = await fetch(canvasId, query);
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
            // 三 reset 态（epochMismatch/missingOrStale/resetRequired）→§6.4 五步（R5-D：同锁同 CAS），本趟在此终止。
            if (!page.reset) return;
            const committed = await applyResetCatchUp(canvasId, page, deps, persist, expectedRef, sessionAlive);
            if (committed) {
                context.resetCheckRequired = false;
                context.ignoredFailureStreak = 0;
            }
            return;
        }
        const live = useCanvasStore.getState().openProject(canvasId);
        if (!live) return; // 画布未在本标签页打开：零写回退出，重开后再触发（§8 初始订阅）。
        // 审计点②：每页应用前复查（不等→静默丢弃本页，零写回）。
        if (!sessionAlive()) return;
        // 审计点④：journal 交互前复查；在飞集合仅用于 ACK 收尾触发（I-5：命中绝不跳过安装，应用幂等兜底）。
        const inFlight = deps.journal?.inFlightMutationIds(canvasId) ?? [];
        if (!sessionAlive()) return;
        const matched: string[] = [];
        let projected = base;
        for (const event of page.events) {
            if (event.operationId && inFlight.includes(event.operationId)) matched.push(event.operationId);
            const application = applyChanges(projected, event.changes);
            // D2-24 分类处置（禁止一律当成功、禁止凭汇总猜类型）：数据承载类（entities/fields/recreated）未安装→本页非「完整安装」，
            // 按页确认不得推进，按可观测失败处置（抛出→下次触发重试本页；同步状态不得显示已同步；连续失败→reset 核对标记触发权威核对）。
            // ignoredDetails 缺失（注入假件旧形态）=保守全按数据承载处理。
            const details = application.ignoredDetails;
            const dataBearing = details ? details.entities + details.fields + details.recreated : application.ignored;
            if (dataBearing > 0) {
                context.ignoredFailureStreak += 1;
                if (context.ignoredFailureStreak >= IGNORED_FAILURE_STREAK_FOR_RESET_CHECK) context.resetCheckRequired = true;
                throw new Error(`画布事件数据承载变更未安装（canvas=${canvasId} eventSeq=${event.eventSeq} ignored=${application.ignored}）`);
            }
            // 顺序项类（order）=可证明无数据承载：逐类放行、不阻塞确认推进，计入诊断（可观测、非阻塞）。
            if (details && details.order > 0) {
                context.ignoredOrderTotal += details.order;
                console.debug("画布事件顺序项忽略（可证明无数据承载）", { canvasId, eventSeq: event.eventSeq, order: details.order });
            }
            projected = application.project;
        }
        if (page.events.length > 0) context.ignoredFailureStreak = 0;
        const lastEvent = page.events[page.events.length - 1];
        // 零行≠完成（§3.2）：contiguous 下服务端不应给出「水位超前却无行」（应判 missingOrStale）；防御性终止不越界。
        if (page.events.length === 0 && page.eventSeq > after) throw new Error("画布事件页与权威水位不一致");
        const completed = page.nextCursor === null;
        // 完成收口（D2-6'/D2-21）：唯安装范围确已追至顶层权威（分页达 nextCursor==null）且零行核对通过，此时才允许写顶层四要素为确认。
        if (completed && page.eventSeq < after) return; // 防御：权威落后于工作位点=异常序，保留确认位点（水位单调）。
        // 确认水位 W（D2-6'/D2-21）：按页=本页最后已安装事件行四要素（不得取响应顶层拼接）；完成点=顶层四要素。
        const watermark: CanvasAuthoritativeWatermark | null = completed ? toAuthoritativeWatermark(page) : lastEvent ? { canvasId, documentEpoch: lastEvent.documentEpoch, revision: lastEvent.revision, eventSeq: lastEvent.eventSeq } : null;
        if (!watermark) return; // contiguous 零行且 nextCursor 非空=服务端不可达形态：保守退出（不推进、不解析游标）。
        // P 出口统一管线（§4 规范化单点+R2-① 与加载路径同一投影）：normalize→reference 投影→哈希（与世代校验/锚点同口径）。
        const pFinal = projectCanvasReferenceConnections(normalizeCanvasProject(projected));
        const contentHash = await canvasContentHash(pFinal);
        const contentChanged = page.events.length > 0 && !sameCanvasContent(pFinal, base);
        if (contentChanged && !deps.acceptProjection) throw new Error("画布事件消费缺少投影验收注入（acceptProjection）");
        if (!sessionAlive()) return; // 审计点③：确认写入前复查（防切代后把旧代基线写回新账号）。
        const projectionInput: CanvasCatchUpProjectionInput | null = contentChanged
            ? {
                  canvasId,
                  // 事件行 revision/occurredAt 盖章=安装完成后的服务端事实（哈希口径排除该二字段，不影响配对锚）。
                  projected: { ...pFinal, revision: lastEvent?.revision ?? watermark.revision, updatedAt: lastEvent?.occurredAt ?? pFinal.updatedAt },
                  previous: live,
                  kind: "incremental",
                  watermark,
              }
            : null;
        let result: CanvasCommitResult;
        try {
            result = await persist.commit({
                canvasId,
                expected: expectedRef.value,
                watermark,
                content: pFinal,
                contentHash,
                builtAtSeq: watermark.eventSeq,
                // 缝=条件 (b)(c)：锁内、基线写后、检查点写前；代次哨兵=静默退出（基线已写时处于可回退窗口），其余缝异常=检查点不写、原样上抛。
                runSeam: projectionInput
                    ? async () => {
                          if (!sessionAlive()) throw new CanvasCatchUpAbortedError();
                          await deps.acceptProjection?.(projectionInput);
                          if (!sessionAlive()) throw new CanvasCatchUpAbortedError(); // 审计点⑤：落盘与编辑面同步后、检查点写前复查。
                      }
                    : undefined,
            });
        } catch (error) {
            if (isSeamAborted(error)) return;
            throw error;
        }
        if (result.status === "rejected-stale") {
            // R5-C：过期结果丢弃——两键零触碰、store/内存/journal 零污染（B1：暂存计算未发生可见安装）；下轮触发重新服务端核对。
            console.debug("画布事件检查点提交被 CAS 拒绝（结果过期），两键零触碰，等待重新核对", { canvasId, eventSeq: watermark.eventSeq });
            return;
        }
        const checkpoint = result.checkpoint!;
        expectedRef.value = { generation: result.generation!, identity: checkpointIdentity(checkpoint) };
        confirm = checkpoint;
        context.lastCommitted = checkpoint;
        context.degraded = context.degraded || !result.persisted;
        // 下一页构造基=本页确认基线（R2-①：链式建立在确认基线上，恒不回流渲染 store）。
        base = pFinal;
        after = watermark.eventSeq;
        // §5-I-5/D2-16：ACK 收尾触发恒在「安装+检查点持久」之后；单批命中不整条丢 journal（收尾集合=命中子集）。
        if (matched.length && sessionAlive()) deps.journal?.onSelfAck?.(canvasId, matched);
        if (completed) {
            context.resetCheckRequired = false;
            context.ignoredFailureStreak = 0;
            break;
        }
    }
    // pages 达到上限（D2-6' 有界工作片）：让位下一触发点；确认检查点已逐页持久，续跑自持久位点不丢进展。
}

/**
 * reset 路径（§6.4 五步，保留草稿重装；reset≠清空创作；§6.5 草稿谓词与过渡合并由验收缝在 store 落点执行；journal 恒为草稿源）。
 * R5-D：与普通页提交同一锁+同一 CAS——迟到旧 epoch reset 携带过期 expected 在锁内被拒（两键/内存/store 不回退）。
 */
async function applyResetCatchUp(canvasId: string, page: CanvasEventPageDto, deps: CanvasEventConsumerDeps, persist: CanvasConfirmPairStore, expectedRef: { value: CanvasCommitExpectation }, sessionAlive: () => boolean): Promise<boolean> {
    const reset = page.reset;
    if (!reset) return false;
    // ① 中止在途追赶：本趟剩余页作废（此后 return；确认位点之前的页不确认，重装后由新基线覆盖）。
    // ② reset document（与既有全量 GET 原始文档 JSON 一致）走既有规范化管线+同一投影=纯远端新确认基线（§4 单点规范化）。
    if (!reset.document || typeof reset.document !== "object") return false;
    const live = useCanvasStore.getState().openProject(canvasId);
    const newBaseline = projectCanvasReferenceConnections(normalizeCanvasProject(reset.document));
    const contentHash = await canvasContentHash(newBaseline);
    if (!deps.acceptProjection) throw new Error("画布事件消费缺少投影验收注入（acceptProjection）");
    const input: CanvasCatchUpProjectionInput = {
        canvasId,
        projected: { ...newBaseline, revision: reset.revision },
        previous: live,
        kind: "reset",
        // ③ 草稿保护：谓词（§6.5 三取或）为真→验收缝以新基线为 remote 走既有过渡单点合并落 store，journal 保留待重放由服务端终裁；全假→直接安装。
        watermark: { canvasId, documentEpoch: reset.documentEpoch, revision: reset.revision, eventSeq: reset.eventSeq },
    };
    let result: CanvasCommitResult;
    try {
        result = await persist.commit({
            canvasId,
            expected: expectedRef.value,
            watermark: input.watermark,
            content: newBaseline,
            contentHash,
            builtAtSeq: reset.eventSeq,
            runSeam: async () => {
                if (!sessionAlive()) throw new CanvasCatchUpAbortedError();
                await deps.acceptProjection?.(input);
                if (!sessionAlive()) throw new CanvasCatchUpAbortedError(); // 审计点⑤/③：重装后、确认切换前复查。
            },
        });
    } catch (error) {
        if (isSeamAborted(error)) return false;
        throw error;
    }
    if (result.status === "rejected-stale") {
        console.debug("迟到 reset 被 CAS 拒绝（过期代结果，两键零触碰），重新向服务端核对", { canvasId, eventSeq: reset.eventSeq });
        return false;
    }
    expectedRef.value = { generation: result.generation!, identity: checkpointIdentity(result.checkpoint!) };
    // ④ 确认水位切换为 reset DTO 四要素+新基线锚（原子整体；崩溃一致性次序=先基线后检查点，见 commit 序列）。
    // ⑤ 进度文案迁移：由验收缝消费 kind="reset" 按既有口径处理（本模块不新造文案，展示层归切片 C）。
    return true;
}

function noteAuthoritativeTarget(context: CanvasCatchUpContext, page: CanvasEventPageDto, deps: CanvasEventConsumerDeps) {
    const target = context.target;
    if (target && target.documentEpoch === page.documentEpoch) {
        if (page.eventSeq <= target.eventSeq) return;
    }
    // 异 epoch 响应=服务端裁决收口（本端点事务性读取：contiguous 页恒同请求 epoch，异 epoch 只出现于初始投影/换代响应），整体替换为目标；
    // 通知路径的异 epoch 迟到才走「只置标记」（D2-20）——两条路径的裁决来源不同。
    context.target = { documentEpoch: page.documentEpoch, revision: page.revision, eventSeq: page.eventSeq, observedAt: (deps.now ?? Date.now)() };
}

function toAuthoritativeWatermark(page: CanvasEventPageDto): CanvasAuthoritativeWatermark {
    return { canvasId: page.canvasId, documentEpoch: page.documentEpoch, revision: page.revision, eventSeq: page.eventSeq };
}

function isAbortError(error: unknown) {
    return (error instanceof DOMException && error.name === "AbortError") || (error instanceof Error && error.name === "AbortError");
}

// R13/D1-13：跨账号越权读=404+entity_deleted、与真正不存在不可区分（无侧信道）；只匹配该既定口径，不发明 403 分支。
function isEntityDeletedError(error: unknown) {
    return error instanceof ApiError && error.status === 404 && error.reason === "entity_deleted";
}
