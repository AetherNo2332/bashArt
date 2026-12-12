/**
 * 画布事件同步协议契约（W10：自 canvas-event-consumer.ts 下沉）。
 *
 * 本文件只放「域协议形状」：水位/世代/检查点类型、两键配对存储端口、引擎提交端口、错误哨兵与等值判定纯函数。
 * 不含会话状态、存储实现与引擎接线——前者留在 canvas-event-consumer.ts（域编排/持久化），后者在 adapter.ts（域适配器）。
 * 消费者公开面保持不变：canvas-event-consumer.ts 继续再导出这些类型与错误类。
 */
import type { CanvasChangeSet, CanvasChangeSetApplication } from "@/lib/canvas/canvas-changes";
import type { CanvasEventPageDto, CanvasEventPageQuery, CanvasWatermarkDto } from "@/services/api/canvas-events";
import { ApiError } from "@/services/api/request";

/**
 * 画布文档投影类型：等价取自变更集投影结果，而不是再 import @/stores/canvas/use-canvas-store。
 * 前端架构守卫按 file:specifier 冻结 services→stores 存量边且额度只减不增，新文件不得再拉一条；
 * 该别名与 store 导出的 CanvasProject 结构完全一致（canvas-changes 自身即从 store 取该类型）。
 */
export type CanvasProject = CanvasChangeSetApplication["project"];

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
    /** 持锁提交（自取自放）：独立调用方/窄读路径使用；引擎路径必须用 commitLocked（锁不可重入）。 */
    commit(input: CanvasCommitInput): Promise<CanvasCommitResult>;
    /**
     * 锁内提交：调用方（L2 引擎）已持 pairLockName(scope) 时使用，内部绝不再取锁。
     * 缺省=commit（无锁假件/测试替身）；生产实现=commitPersisted 无锁私有路径 + 同 R5-B 降级承接。
     */
    commitLocked?(input: CanvasCommitInput, scopeAtRequest?: string): Promise<CanvasCommitResult>;
    /** 本存储的锁能力：引擎据此在同一锁名下串行提交（缺省=门面自动探测 resolvePairLocks）。 */
    locks?(): CanvasPairLocks | null;
    persistenceAvailable(): boolean;
};

/** 事件页抓取（两参冻结签名，signal 在 query 内；切片 A getCanvasEventPage 同型）。 */
export type CanvasEventFetcher = (canvasId: string, query: CanvasEventPageQuery) => Promise<CanvasEventPageDto>;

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
export class CanvasCatchUpAbortedError extends Error {
    constructor() {
        super("画布事件消费代次已切换");
        this.name = "CanvasCatchUpAbortedError";
    }
}

/** 缝内代次失效判定：适配器与存储层共用同一哨兵身份（单一类定义，禁止按 name 字符串猜）。 */
export function isSeamAborted(error: unknown) {
    return error instanceof CanvasCatchUpAbortedError;
}

export function isAbortError(error: unknown) {
    return (error instanceof DOMException && error.name === "AbortError") || (error instanceof Error && error.name === "AbortError");
}

// R13/D1-13：跨账号越权读=404+entity_deleted、与真正不存在不可区分（无侧信道）；只匹配该既定口径，不发明 403 分支。
export function isEntityDeletedError(error: unknown) {
    return error instanceof ApiError && error.status === 404 && error.reason === "entity_deleted";
}

/** R5-C 持久身份摘要：五元组等值串接；epoch 仅原样参与等值比较，绝不解析/排序（R5-E）。 */
export function checkpointIdentity(record: CanvasConfirmCheckpoint | null): string {
    if (!record) return "";
    return `${record.canvasId}|${record.documentEpoch}|${record.eventSeq}|${record.baseline.builtAtSeq}|${record.baseline.contentHash}`;
}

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

/** 单个画布的会话消费上下文（单飞/目标水位/诊断计数）；适配器与编排共用同一形状。 */
export type CanvasCatchUpContext = {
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
