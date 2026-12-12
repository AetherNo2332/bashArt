// canvas 命令事件消费编排（PR189 D2 §10 切片 B；符合性基准=docs/design/canvas-frontend-event-consumption.md 轮4定稿 4bfa91bf；
// BC3 改道裁决 m-01fa62b69a71：弃用 localStorage 租约草案（读判写非 CAS/迟到覆盖/非原子删除均不成立），采用「隔离存储所有权」）。
// 章节落点：§2 三层水位（按页确认=R1-R6 检查点↔确认基线配对协议；轮4 R5=A 锁/B 降级/C CAS/D reset 同权/E 排序口径）、
// §3 消费管道（单飞+40ms 合并批+50 页有界工作片）、§4 应用纪律（ignoredDetails 分类消费 D2-24）、
// §5 ACK（I-5：命中不跳过安装，仅触发回执侧收尾）、§6 状态机/reset（§6.5 草稿保护三谓词由接线缝求值）、
// §7 六审计点+deps 注入、§9 旧链保留、§13 D2-21/23/24/26/27/28。
//
// 定稿登记（SA-13b 报告同步）：
// - 两键（R1，PAIRING 域=本模块专有）：确认检查点键 CANVAS_EVENT_CONFIRM_CHECKPOINT_KEY（单记录={四要素, generation,
//   baseline:{builtAtSeq,contentHash}}，单键单次 setItem=整对原子提交边界）；确认基线键 CANVAS_EVENT_CONFIRM_BASELINES_KEY
//   （v2 信封 {version:2, canvases:{id:{current,previous}}}，两代保留有界深度 2；未发布无迁移负担——LEGACY 域已分键，
//   旧数组迁移分支保留为防御：该键若被污染旧格式→包装 anchored:false 哨兵世代，永不与锚点匹配→安全 after=0 重建；
//   协调者 B3：哨兵与真实 builtAtSeq=0 的 anchored:true 世代以显式标志区分）。
// - 存储所有权不变式（BC3 改道核心）：**旧链代码路径永不读写 PAIRING 两键；配对路径永不读写 LEGACY 键**
//   （LEGACY=user-data-sync 旧链专有 yingce:canvas-confirmed-baselines，pre-D2 原数组格式直接 localforage 读写）。
//   其跨标签并发=pre-D2 既有口径、无新承诺、随旧链退役（§9）——租约/TTL/旧持有者概念由此结构性不存在。
// - R5-A 锁：两键全部读改写在 scope 级独占锁 yingce:canvas-event-pair:<scope> 内（Web Locks；seam 可注入）；锁内完成
//   「新鲜读两键→CAS 条件校验→基线写（旧 current 降 previous）→验收缝（条件 (b)(c)）→检查点写」整序列，无锁外读-判断-写窗口。
//   验收缝置于基线写与检查点写之间=三者交集的唯一合法次序：§2 条件 (b) 先于确认推进强制 + 协调者 B1（CAS 拒→store/内存/持久全零污染，
//   暂存计算与可见安装分离）+ R2 崩溃窗口闭合（基线写后检查点写前异常→锚点命中 previous 可回退）。
// - R5-B 降级：锁能力缺失或存储写失败→确认持久写入关闭（会话内存镜像确认 persisted:false+一次性诊断+展示口径可区分）；
//   重载=无持久记录→after=0 全量重建（R4，安全）；PAIRING 两键不存在绕锁持久写路径（唯一写者=本模块配对协议；
//   LEGACY 域归旧链自有磁盘读写闭环，与 pairing 开关无关——无锁时 core-recheck 面照旧）。
// - R5-C CAS：检查点 generation 每次成功提交 +1；请求前捕获 {expectedGeneration, expectedIdentity}，锁内对新鲜读重验；
//   失配=丢弃+两键零触碰+退出（下轮触发重新服务端核对）。identity=五元组等值串接；epoch 仅等值归属、绝不解析/排序（R5-E）。
// - R5-D：reset 提交与普通页同一锁+同一 CAS；迟到旧 epoch reset 携带过期 expected 在锁内被拒（两键/内存/store 不回退，草稿保持）。
// - P 构造纪律（R2-①，硬性）：P=在上一页确认基线（配对世代内容）上应用事件链的结果，恒不取渲染 store 当前态；
//   零有效配对→R4 after=0 重建，基链=幸存世代内容＞内存纯远端基线（confirmBaselineAnchor 钩子）＞**权威引导读（bootstrapProject；
//   A′ 裁决 m-6e2a768dcc03/D2-29：纯事件流不独立提供创建元数据——无合法远端基线必须先经权威引导，空壳永久排除出可确认基链）**；
//   协调者补充令②：驳回任何「回退渲染 store 充确认基线」的过渡口径（本文件无该路径）。
//   P 出口统一管线=normalizeCanvasProject（§4 规范化单点）→projectCanvasReferenceConnections（与加载路径同一投影）→contentHash
//   （R2-① 同口径，闭合「增量路径与 reset 路径锚点口径不对称」审计缺陷；引导内容入基前亦经同一管线）。
// - deps 形态定稿：冻结七项 fetcher/now/scope/epochProvider/apply/persist/abortSignal（apply=切片 A 冻结返回
//   CanvasChangeSetApplication，ignoredDetails 供 D2-24 逐类处置，禁止凭汇总 ignored 猜类型；serialize=BC1 执行缝）；协作钩子
//   journal/acceptProjection/confirmBaselineAnchor/bootstrapProject（A′ 引导读；计量=diagnostics.bootstrapReads，常规增量必为 0）。
// - B2/死锁防护（改道后口径）：PAIRING 两键公开持锁函数（load/commit）互不互调，锁内仅走无锁私有路径；验收缝（runSeam）
//   运行于锁内临界区——缝内禁止调用 PAIRING 域任何持久函数；缝内允许 LEGACY 域直写（persistConfirmedCanvasBaselines=
//   旧链 direct localforage 路径，与配对锁域零交集，无嵌套取锁）。
// - 旧链零触碰：refreshRemoteCanvas/rebaseCanvasLocalEdits/refreshCanvasAfterAgent 导出面与行为原样；
//   本模块不清空、不改写 journal。

import { applyCanvasChangeSet, mergeCanvasChangeSets, type CanvasChangeSet, type CanvasChangeSetApplication } from "@/lib/canvas/canvas-changes";
import { canvasContentHash, sameCanvasContent } from "@/lib/canvas/canvas-content";
import { normalizeCanvasProject } from "@/lib/canvas/canvas-document-normalization";
import { projectCanvasReferenceConnections } from "@/lib/canvas/canvas-reference-fields";
import { localForageStorageForScope } from "@/lib/localforage-storage";
import { getActiveUserScope } from "@/lib/user-scope";
import { getCanvasEventPage, type CanvasEventPageDto, type CanvasEventPageQuery, type CanvasWatermarkDto } from "@/services/api/canvas-events";
import { ApiError } from "@/services/api/request";
import type { CanvasProject } from "@/stores/canvas/use-canvas-store";
import { useCanvasStore } from "@/stores/canvas/use-canvas-store";

/** 切片 A 冻结 DTO 面（D1 §3.3/3.4 json tag 镜像）：本模块只复用不复制本地副本；可空性以切片 A 为准。 */
export type { CanvasEventDto, CanvasEventPageDto, CanvasEventPageQuery, CanvasEventResetDto, CanvasEventWatermarkDto, CanvasWatermarkDto, CatchUpState } from "@/services/api/canvas-events";

/** 权威水位（§2）：服务端时点事实四要素，客户端不推进、不持久；直接复用 DTO 单一定义。 */
export type CanvasAuthoritativeWatermark = CanvasWatermarkDto;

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

/** 目标水位（§2）：通知/响应即推进的进度提示，内存即可；各来源单一 max()，旧响应不回退（D2-20）。observedAt 是本端观察时间，不属于权威水位。 */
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
    /**
     * 本次 P 所属事件页的同源同序 delta（§3.2 E2）：页内逐事件 changes 按 mergeCanvasChangeSets 折叠。
     * 只覆盖构造本次 P 的那一页，不跨页累积、不取顶层水位；reset 路径与零事件页缺省（调用方走全量安装）。
     */
    changes?: CanvasChangeSet;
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
    /** 调用方会话守卫：等锁/读写之间切换账号、取消或 dispose 时中止，禁止旧任务继续落盘。 */
    guard?: () => void;
    runSeam?: () => Promise<void>;
};

/** 确认配对持久存储（两键、全读改写经 R5-A 锁）：缺省实现=createCanvasConfirmPairStore。 */
export type CanvasConfirmPairStore = {
    load(canvasId: string, guard?: () => void): Promise<CanvasPairLoad>;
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
    /**
     * BC1 消费侧串行执行缝：40ms 合并批计时轮与收尾合并续跑轮统一经此排入调用方共享串行队列
     * （生产接线=withRemoteUserDataSyncExclusive 与保存同 tail——通知调度不得绕过共用 tail 并发写 store）。
     * 缺省=直接执行（兼容测试与无队列环境）；consumer 不反向 import 同步层，本缝不引入额外锁
     * （互斥语义由注入方保证；计时轮经 execute 缝=单次入队，不存在已持 tail 再入队的嵌套死锁路径）。
     */
    serialize?: (task: () => Promise<void>) => Promise<void>;
    /** §5 ACK 匹配与回执侧收尾触发的 journal 协作；缺省=无在飞记录。 */
    journal?: CanvasEventJournalHook;
    /**
     * 投影验收缝（§2 条件 (b)(c)，§6）：调用方完成确认基线层内容提交（内存层=纯 P）+store 落点（§6.5 谓词为真经既有过渡单点合并保留草稿）
     * +本地持久 flush+编辑面监听同步；resolve=编辑面同步完成。缺省时投影结果无处落地，本模块拒绝推进并抛配置错误（接线层必须注入）。
     * 严禁在缝内调用任何基线/检查点持久函数（B2 防嵌套死锁：缝运行于锁内临界区）。
     */
    acceptProjection?: (input: CanvasCatchUpProjectionInput) => Promise<void>;
    /** R4 重建基链第 3 兜底=内存纯远端基线读取；渲染 store 内容不是合法基源（协调者补充令②硬性纪律）。 */
    confirmBaselineAnchor?: (canvasId: string) => CanvasConfirmBaselineHook;
    /**
     * A′ 恢复前提（D2-29，裁决 m-6e2a768dcc03）权威引导读缝：无配对/幸存世代/内存基线时的**最后兜底**——
     * 生产接线=权威 GET 画布文档（直调 API，不读渲染 store、不依赖 acknowledgedProjects 播种）。
     * 引导内容经与加载路径同一管线（normalize→reference 投影）后作为 R4 重建基；缺省=未注入——
     * 无合法基线且未注入/返回 null/抛错=fail-fast：抛 CanvasEventBootstrapRequiredError（两键零写、store/journal 不改，
     * 调用方 warn+下次触发重试）。常规增量（有配对/锚）不得触发（计量 diagnostics.bootstrapReads=0 钉住）。
     */
    bootstrapProject?: (canvasId: string) => Promise<CanvasProject | null>;
};

/** A′ 引导失败原因（诊断口径固定，勿与网络错误混流）。 */
export type CanvasEventBootstrapFailureReason = "bootstrap-injection-missing" | "bootstrap-read-failed" | "bootstrap-returned-null";

/**
 * A′ 恢复前提（D2-29）：无合法远端基线且权威引导未成立→不得推进完成确认。可观测错误——
 * 两键零写、store/journal 不改、事件网络零消费；调用方 warn+下次触发重试（触发点机制承接）。
 */
export class CanvasEventBootstrapRequiredError extends Error {
    readonly reason: CanvasEventBootstrapFailureReason;
    constructor(canvasId: string, reason: CanvasEventBootstrapFailureReason, cause?: unknown) {
        super(`画布事件恢复缺少合法权威基线（canvas=${canvasId}，reason=${reason}）；等待下次触发重试`);
        this.name = "CanvasEventBootstrapRequiredError";
        this.reason = reason;
        this.cause = cause;
    }
}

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

/**
 * 确认基线键（PAIRING 域专有，BC3 改道重命名）：v2 信封 {version:2, canvases:{id:{current,previous}}}。
 * 与 LEGACY 域（user-data-sync 旧链 yingce:canvas-confirmed-baselines 数组格式）彻底分键分隔；未发布无迁移负担，
 * 命名与检查点键 CANVAS_EVENT_CONFIRM_CHECKPOINT_KEY 对齐（canvas-event-confirm-*）。
 */
export const CANVAS_EVENT_CONFIRM_BASELINES_KEY = "yingce:canvas-event-confirm-baselines";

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

function mirrorHasData(scope: string) {
    const mirror = degradedMirrors.get(scope);
    return Boolean(mirror && [...mirror.values()].some((value) => Boolean(value)));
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
    const [checkpointRaw, envelopeRaw] = await Promise.all([kv.getItem(CANVAS_EVENT_CONFIRM_CHECKPOINT_KEY), kv.getItem(CANVAS_EVENT_CONFIRM_BASELINES_KEY)]);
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
async function loadPairVerified(kv: CanvasKeyValue, canvasId: string, canPromote: boolean, assertScope?: () => void): Promise<CanvasPairLoad> {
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
        assertScope?.();
        await kv.setItem(CANVAS_EVENT_CONFIRM_BASELINES_KEY, serializeEnvelope({ version: 2, canvases: { ...envelope.canvases, [canvasId]: { current: paired, previous: null } } }));
    }
    return {
        checkpoint: paired ? checkpointRaw : null,
        paired,
        survivor: current ?? previous,
        expected: { generation: checkpointRaw?.generation ?? 0, identity: checkpointIdentity(checkpointRaw) },
        degraded: false,
    };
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
        input.guard?.();
        const kv = mirrorKeyValue(scope);
        const { checkpointRaw, envelope } = await readRawPair(kv, input.canvasId);
        input.guard?.();
        const entry = envelope.canvases[input.canvasId] ?? { current: null, previous: null };
        const generation: CanvasBaselineGeneration = { remoteContentHash: input.contentHash, builtAtSeq: input.builtAtSeq, content: input.content, anchored: true };
        await kv.setItem(CANVAS_EVENT_CONFIRM_BASELINES_KEY, serializeEnvelope({ version: 2, canvases: { ...envelope.canvases, [input.canvasId]: { current: generation, previous: entry.current } } }));
        if (!skipSeam && input.runSeam) await input.runSeam();
        const checkpoint: CanvasConfirmCheckpoint = { ...input.watermark, generation: (checkpointRaw?.generation ?? 0) + 1, baseline: { builtAtSeq: input.builtAtSeq, contentHash: input.contentHash } };
        input.guard?.();
        await kv.setItem(CANVAS_EVENT_CONFIRM_CHECKPOINT_KEY, JSON.stringify({ ...parseCheckpointMap(await kv.getItem(CANVAS_EVENT_CONFIRM_CHECKPOINT_KEY)), [input.canvasId]: checkpoint }));
        return { status: "committed", persisted: false, generation: checkpoint.generation, checkpoint };
    }

    async function commitPersisted(kv: CanvasKeyValue, input: CanvasCommitInput, scope: string, assertScope: () => void): Promise<CanvasCommitResult> {
        assertScope();
        input.guard?.();
        const { checkpointRaw, envelope } = await readRawPair(kv, input.canvasId);
        // R5-C 锁内重验（CAS）：generation+identity 双要素；失配=结果过期→丢弃、两键零触碰、调用方重新服务端核对。
        const freshGeneration = checkpointRaw?.generation ?? 0;
        if (freshGeneration !== input.expected.generation || checkpointIdentity(checkpointRaw) !== input.expected.identity) {
            return { status: "rejected-stale", persisted: true };
        }
        const entry = envelope.canvases[input.canvasId] ?? { current: null, previous: null };
        const generation: CanvasBaselineGeneration = { remoteContentHash: input.contentHash, builtAtSeq: input.builtAtSeq, content: input.content, anchored: true };
        // ② 基线写：旧 current 降 previous（两代轮转、有界深度 2），单键整写原子。被拒写不可能发生于此之前（CAS 先行）——被拒结果对基线零触碰。
        assertScope();
        input.guard?.();
        await kv.setItem(CANVAS_EVENT_CONFIRM_BASELINES_KEY, serializeEnvelope({ version: 2, canvases: { ...envelope.canvases, [input.canvasId]: { current: generation, previous: entry.current } } }));
        // 验收缝（条件 (b)(c)）：基线写后、检查点写前；缝异常（含代次哨兵）=检查点不写，异常原样上抛。
        if (input.runSeam) await input.runSeam();
        const checkpoint: CanvasConfirmCheckpoint = { ...input.watermark, generation: freshGeneration + 1, baseline: { builtAtSeq: input.builtAtSeq, contentHash: input.contentHash } };
        try {
            assertScope();
            input.guard?.();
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
        async load(canvasId: string, guard?: () => void): Promise<CanvasPairLoad> {
            const scope = scopeOf();
            const kv = persistentKeyValue(() => scope);
            const assertActive = () => {
                if (scopeOf() !== scope) throw new CanvasCatchUpAbortedError();
                guard?.();
            };
            const readMirror = async () => (mirrorHasData(scope) ? loadPairVerified(mirrorKeyValue(scope), canvasId, false) : null);
            if (!locks) {
                warnDegradedOnce(scope, "locks-unavailable");
                // 无锁能力：只读校验（纯 getItem 原子读不涉读改写序列）；不做提升盘写（无锁不能安全 RMW），配对恢复走内存指针。
                try {
                    guard?.();
                    return { ...((await readMirror()) ?? (await loadPairVerified(kv, canvasId, false))), degraded: true };
                } catch (error) {
                    if (error instanceof CanvasCatchUpAbortedError) return emptyPairLoad(true);
                    if (!(error instanceof CanvasEventStorageError)) throw error;
                    // 存储读亦失败：零有效配对安全语义（after=0 重建）。
                    return emptyPairLoad(true);
                }
            }
            return locks.request(pairLockName(scope), async () => {
                try {
                    assertActive();
                    if (degradedScopes.has(scope)) {
                        // 存储不可写但该 scope 仍可读：只读校验，不提升。
                        return { ...((await readMirror()) ?? (await loadPairVerified(kv, canvasId, false))), degraded: true };
                    }
                    return await loadPairVerified(kv, canvasId, true, assertActive);
                } catch (error) {
                    if (error instanceof CanvasCatchUpAbortedError) return emptyPairLoad(false);
                    if (!(error instanceof CanvasEventStorageError)) throw error;
                    warnDegradedOnce(scope, "storage-read-failed");
                    degradedScopes.add(scope);
                    return emptyPairLoad(true);
                }
            });
        },
        async commit(input: CanvasCommitInput): Promise<CanvasCommitResult> {
            const scope = scopeOf();
            const kv = persistentKeyValue(() => scope);
            const assertScope = () => {
                if (scopeOf() !== scope) throw new CanvasCatchUpAbortedError();
            };
            if (locks && !degradedScopes.has(scope)) {
                try {
                    return await locks.request(pairLockName(scope), () => commitPersisted(kv, input, scope, assertScope));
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

// ===== 存储所有权模型（BC3 改道裁决：隔离存储所有权，弃用租约草案）=====
// 两键两写者域，代码层分隔（旧链代码路径永不读写 PAIRING 键；配对路径永不读写 LEGACY 键）：
// - PAIRING 域（本模块专有）：确认检查点键 CANVAS_EVENT_CONFIRM_CHECKPOINT_KEY + 确认基线键 CANVAS_EVENT_CONFIRM_BASELINES_KEY
//   （v2 信封两代结构）。全部写者=配对协议，一律经 Web Locks scope 锁；无锁能力=pairing 关闭（R5-B：会话镜像降级
//   persisted:false，检查点/基线两键磁盘永零写），不存在任何绕锁持久写路径。
// - LEGACY 域（user-data-sync 旧链专有）：yingce:canvas-confirmed-baselines（pre-D2 原数组格式，直接 localforage 读写）。
//   其跨标签并发=pre-D2 既有口径、无新承诺、随旧链退役（§9）——租约/TTL/旧持有者概念由此结构性不存在
//   （协调者 m-01fa62b69a71：朴素 localStorage 租约不成立=读判写非 CAS/迟到覆盖/非原子条件删除）。
// 无锁时一致性：LEGACY 照旧磁盘读写闭环（core-recheck 回归面）；PAIRING 关闭+降级可观测（R5-B）。
// confirmBaselineAnchor（内存 acknowledgedProjects）仅为 R4 构造基链 bootstrap 读取，不构成配对有效性
// （配对有效性只由 PAIRING 域两键+锚点规则判定）。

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
    /** A′ 权威引导读计数（D2-29 计量：常规增量（有配对/锚）必为 0——测试钉住）。 */
    bootstrapReads: number;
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
 * E-B/W2（2026-12-10 水位等值早退）纯判定：仅当能证明「帧水位 ≤ 已确认水位且同 documentEpoch」时返回 true。
 * 任何不确定（无确认检查点 / hint 缺 epoch 或缺 eventSeq / seq 非安全整数 / 异 epoch）一律 false=保守排程权威核对。
 * 零副作用：只读入参；不碰 store / 网络 / 检查点；D5 不变——changes 字段仍不安装，判定只用 epoch+seq 水位。
 */
export function isWatermarkCovered(
    hint: { revision?: number; documentEpoch?: string; eventSeq?: number },
    lastCommitted: CanvasConfirmCheckpoint | null,
): boolean {
    if (!lastCommitted) return false;
    if (typeof hint.documentEpoch !== "string" || !hint.documentEpoch) return false;
    if (hint.documentEpoch !== lastCommitted.documentEpoch) return false;
    if (typeof hint.eventSeq !== "number" || !Number.isSafeInteger(hint.eventSeq)) return false;
    return hint.eventSeq <= lastCommitted.eventSeq;
}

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
    // E-B/W2 水位已覆盖则跳过事件页往返（纯 AS-IS 早退）：上面 target/reset 标记已按原逻辑推进，早退不回退任何水位。
    // 仅省「零事件的事件页 GET」：只有同 epoch 且帧 seq ≤ 已确认 seq 才成立；reset 需求 / 异 epoch（上已置标记）/
    // 无 seq / 无确认检查点 / flight 在途（保留合并逻辑）一律照常排程权威核对，真实新事件绝不跳过。
    if (!context.resetCheckRequired && !context.flight && isWatermarkCovered(hint, context.lastCommitted)) return;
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
        // BC1：合并批计时轮与收尾合并续跑轮统一经执行缝排入调用方共享串行队列（缺省=直接执行兼容）；
        // 计时回调在 flight 之外触发=单次入队，注入方（exclusive 队列）不会发生已持 tail 再入队。
        const execute = context.deps.serialize ?? ((task: () => Promise<void>) => task());
        void Promise.resolve()
            .then(() =>
                execute(() => {
                    // 排队期间已完成 dispose/切号：旧任务不得在队列放行后复活。
                    if (context.disposed) return Promise.resolve();
                    return consumeCanvasEvents(canvasId, context.deps);
                }),
            )
            .catch((error) => {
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
        context = { deps, target: null, resetCheckRequired: false, ignoredFailureStreak: 0, ignoredOrderTotal: 0, bootstrapReads: 0, degraded: false, lastCommitted: null, flight: null, mergeQueued: false, timer: null, aborter: null, disposed: false };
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
export type CanvasCatchUpDiagnostics = { ignoredOrderTotal: number; ignoredFailureStreak: number; bootstrapReads: number; degraded: boolean; lastCommitted: CanvasConfirmCheckpoint | null };

/** 诊断读取（D2-24/D2-25 可观测义务；切片 C 展示降级/ignored 诊断用）。 */
export function getCanvasCatchUpDiagnostics(canvasId: string): CanvasCatchUpDiagnostics | null {
    const context = catchUpContexts.get(canvasId);
    if (!context) return null;
    return { ignoredOrderTotal: context.ignoredOrderTotal, ignoredFailureStreak: context.ignoredFailureStreak, bootstrapReads: context.bootstrapReads, degraded: context.degraded, lastCommitted: context.lastCommitted };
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
    const assertActive = () => {
        if (!sessionAlive()) throw new CanvasCatchUpAbortedError();
    };
    let loaded: CanvasPairLoad;
    try {
        loaded = await persist.load(canvasId, assertActive);
    } catch (error) {
        if (isSeamAborted(error)) return;
        throw error;
    }
    if (!sessionAlive()) return; // 审计点①补：首个 await 后复查（读取期间恰逢切换/中止=零网络零写回）。
    context.degraded = loaded.degraded;
    const expectedRef: { value: CanvasCommitExpectation } = { value: loaded.expected };
    // 有效配对才携带确认位点；零有效配对→R4（after=0 全量重建，全程保草稿：不清 journal、不覆盖 store 未落盘编辑、不触碰在途请求）。
    let confirm = loaded.checkpoint;
    let after = confirm?.eventSeq ?? 0;
    // 无有效配对=首次恢复/重建：即使零事件或幂等页，也必须把权威基线和编辑面实际安装一次后才推进确认。
    let requiresAuthoritativeInstall = loaded.checkpoint === null;
    // R2-① P 构造基=配对确认基线内容；R4 基链（A′ 裁决 m-6e2a768dcc03/D2-29）=幸存世代＞内存纯远端基线＞权威引导读——
    // 空壳永久排除出可确认基链（纯事件流不独立提供创建元数据）；恒不取渲染 store（协调者补充令②）。
    let baseline: CanvasProject | null = loaded.paired?.content ?? loaded.survivor?.content ?? deps.confirmBaselineAnchor?.(canvasId)?.content ?? null;
    if (!baseline) {
        // A′ 引导 fail-fast：入循环前基链必须合法成立——无合法基线且未注入/返回 null/抛错=可观测错误，
        // 此时零网络消费、两键零写、store/journal 不改（调用方 warn+下次触发重试）。
        if (!deps.bootstrapProject) throw new CanvasEventBootstrapRequiredError(canvasId, "bootstrap-injection-missing");
        let bootstrapped: CanvasProject | null = null;
        try {
            bootstrapped = await deps.bootstrapProject(canvasId);
        } catch (error) {
            throw new CanvasEventBootstrapRequiredError(canvasId, "bootstrap-read-failed", error);
        }
        // 审计点覆盖：bootstrap await 前后复查（代次切换/abort=静默退出零写回）。
        if (!sessionAlive()) return;
        if (!bootstrapped) throw new CanvasEventBootstrapRequiredError(canvasId, "bootstrap-returned-null");
        // 引导内容经与加载路径同一管线（§4 规范化单点+同一投影）后作为重建基。
        baseline = projectCanvasReferenceConnections(normalizeCanvasProject(bootstrapped));
        context.bootstrapReads += 1;
    }
    // fail-fast 后基链恒合法（显式收窄标注，杜绝循环推断）；循环内 base=本页构造基（首次=引导/配对基，后续=上页确认基）。
    let base: CanvasProject = baseline;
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
        // E2：delta 严格按本次页的事件序列聚合——每页新数组，不跨页累积、不取顶层水位。
        const pageChanges: CanvasChangeSet[] = [];
        let projected = base;
        for (const event of page.events) {
            if (event.operationId && inFlight.includes(event.operationId)) matched.push(event.operationId);
            pageChanges.push(event.changes);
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
        // E2：仅本页事件同源同序折叠；零事件页=undefined（投影缝走全量安装），不继承上一页或顶层水位。
        const changes = page.events.length > 0 ? mergeCanvasChangeSets(pageChanges) : undefined;
        // P 出口统一管线（§4 规范化单点+R2-① 与加载路径同一投影）：normalize→reference 投影→哈希（与世代校验/锚点同口径）。
        const pFinal = projectCanvasReferenceConnections(normalizeCanvasProject(projected));
        const contentHash = await canvasContentHash(pFinal);
        const contentChanged = page.events.length > 0 && !sameCanvasContent(pFinal, base);
        const installRequired = contentChanged || (completed && requiresAuthoritativeInstall);
        if (installRequired && !deps.acceptProjection) throw new Error("画布事件消费缺少投影验收注入（acceptProjection）");
        if (!sessionAlive()) return; // 审计点③：确认写入前复查（防切代后把旧代基线写回新账号）。
        const projectionInput: CanvasCatchUpProjectionInput | null = installRequired
            ? {
                  canvasId,
                  // 事件行 revision/occurredAt 盖章=安装完成后的服务端事实（哈希口径排除该二字段，不影响配对锚）。
                  projected: { ...pFinal, revision: lastEvent?.revision ?? watermark.revision, updatedAt: lastEvent?.occurredAt ?? pFinal.updatedAt },
                  previous: live,
                  kind: contentChanged ? "incremental" : "reset",
                  watermark,
                  changes,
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
                guard: assertActive,
                // 缝=条件 (b)(c)：锁内、基线写后、检查点写前；代次哨兵=静默退出（基线已写时处于可回退窗口），其余缝异常=检查点不写、原样上抛。
                runSeam: projectionInput
                    ? async () => {
                          if (!sessionAlive()) throw new CanvasCatchUpAbortedError();
                          // 锁/哈希等待期间页面可能已有新编辑；安装前重新读取最新 store，旧 previous 只作兜底。
                          projectionInput.previous = useCanvasStore.getState().openProject(canvasId) ?? projectionInput.previous;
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
            requiresAuthoritativeInstall = false;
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
            guard: () => {
                if (!sessionAlive()) throw new CanvasCatchUpAbortedError();
            },
            runSeam: async () => {
                if (!sessionAlive()) throw new CanvasCatchUpAbortedError();
                input.previous = useCanvasStore.getState().openProject(canvasId) ?? input.previous;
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
