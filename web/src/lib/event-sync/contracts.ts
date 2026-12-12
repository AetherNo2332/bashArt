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
    /** 服务端权威 revision（canvas 四要素之一）；域未提供时为 0，不用于排序。 */
    revision: number;
    earliestSeq: number;
    /** 消费端自称的续传位点（ReadAfter 回填请求 cursor），不是服务端确认。 */
    claimedSeq: number;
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
export interface EventLog<T, P = T> {
    readAfter(cursor: Cursor, options?: ReadOptions): Promise<Page<P>>;
    /**
     * 可选权威 head 读取。域的事件页响应自身携带顶层权威水位（canvas 四要素）时可省略：
     * 每次触发只发一次事件页请求是既有计量口径（web/test/canvas-event-consumer.test.ts:264 的
     * fetchLog 收集 + :465 逐条断言、docs/design/event-layer-contract.md §2 权威层由页响应裁决），
     * 强制 head() 会把每次触发放大成两次 GET，并让页级四态分类与 head 观测互相覆盖。
     * 缺省时引擎只依赖 Page.watermark。
     */
    head?(): Promise<Watermark>;
    /**
     * 可选快照通道。域明确不提供快照（canvas 适配器返回 ErrCanvasEventSnapshotUnsupported，
     * 见 web/src/services/canvas-event-consumer.ts:1289 与 docs/design/event-layer-contract.md §8）
     * 时省略：基线改由域注入 InitialState，reset 由
     * onResetRequired 接管。start/resume 只在未注入 InitialState 时才读快照。
     */
    snapshot?(): Promise<Snapshot>;
}

/**
 * 域注入的初始基线（替代 log.snapshot() 的合法通道）。
 *
 * canvas 的确认基线来自配对存储/幸存世代/内存锚/权威引导读（web/src/services/canvas-event-consumer.ts:1119
 * 的 R2/R4 基链），适配器明确不支持 snapshot（同文件:1289）；为取基线再发一次快照请求既不成立
 * 也会破坏“每次触发一次事件页请求”的计量。resume(cursor, initial) 后引擎不再读取 snapshot()。
 */
export interface InitialState<T> {
    /** 合法远端基线（域保证：恒不是渲染 store 当前态）。 */
    state: T;
    /** 初始世代标签；引擎只做等值比较，不解析。缺省取 initial.watermark?.epoch ?? ""。 */
    epoch?: string;
    /** 初始确认水位的底座（scopeKey/earliestSeq/revision 回退用）；域以配对四要素给出。 */
    watermark?: Watermark;
}

/**
 * reduce 的显式效果分类（D2-24 的通用化）：
 * - applied：本事件已安装，state 为新投影；
 * - ignored：可安全忽略（如指向已删除实体的顺序项），放行并计数；
 * - blocked：数据承载类变更未安装，本页不得提交、不得推进确认。
 */
export type ReduceEffect = "applied" | "ignored" | "blocked";

/** reduce 必须显式声明效果，不能只靠 "state 引用是否变化" 推断是否安装。 */
export interface ReduceOutcome<T> {
    state: T;
    effect: ReduceEffect;
}

/**
 * 一批事件应用成功后的通用结果。state 对门面不透明；
 * cursor 是该批最大事件位点，只有整批 apply 且提交状态非 stale/discarded 后才用于推进 confirmed。
 */
export interface ReduceResult<T, P = T> {
    state: T;
    cursor: Cursor;
    /** 已安装事件数（effect=applied）。 */
    applied: number;
    /** 可安全忽略事件数（effect=ignored），仅用于诊断计数，不阻塞确认推进。 */
    ignored: number;
    epoch: string;
    events: Envelope<P>[];
}

/**
 * checkFreshness 返回的三层水位快照（规范名见 docs/design/event-layer-contract.md §2）：
 * - authoritative：服务端权威 head 的单调 max（只读，客户端不推进）。旧名 observed 语义相同，
 *   但"仅进度提示"的旧注释作废——它就是权威层；Cursor 只带 seq，Watermark.revision
 *   作为四要素镜像保留，暂不并入三层水位。
 * - target：已知最新进度，取各来源 max；通知到达即推进，不持久化。
 * - confirmed：apply 且提交非 stale/丢弃后推进，只用于续传起点。
 */
export interface Freshness {
    authoritative: Cursor;
    target: Cursor;
    confirmed: Cursor;
    caughtUp: boolean;
    gap: boolean;
    resetRequired: boolean;
    /**
     * 存在"仅内存确认"（未落盘）：无锁能力时恒为 true，提交返回 degraded 后置位且本会话不再清除。
     * 展示层必须区分"已持久确认"与"仅内存确认"，**不得**把 degraded 展示为已同步。
     */
    degraded: boolean;
    epoch: string;
    /**
     * 调度器路径的最近一次失败（仅未注入 onError 时记录）：下一次成功提交后清除。
     * start/resume 路径的失败直接抛给调用方，不在此记录。
     */
    lastError?: unknown;
}

/**
 * 一页提交的输入：水位四要素 + 续传起点 + 已应用后的投影 + 本批事件。
 * 域在 commit 内完成 generation/CAS 与两键原子写；引擎不解释 generation。
 *
 * 三种形态（域据 events 与分页是否完成区分，不需要额外标志）：
 * - 非完成页事件页（含全 ignored 页）：events 非空，水位取本页最后已安装事件行四要素；
 * - 完成页事件页：events 非空且分页已达流尾（hasMore=false、catchUp=contiguous），
 *   水位与 cursor 均取该页顶层四要素；守卫要求顶层 headSeq 不低于本页末事件 seq，
 *   且四要素不低于本次读取位点与当前已确认位点，否则退回末事件四要素——确认水位永不倒退；
 * - 零事件完成页：events 为空，水位取该页顶层四要素，做一次幂等收口提交
 *   （投影不重装、水位不前进，但完成核对本身必须落一次写）；顶层超前已读位点属协议异常，
 *   引擎抛 EventSyncPageInconsistentError 且不提交、不推进。
 */
export interface CommitInput<T, P = T> {
    /** 本页四要素（含 revision）：非完成页事件取最后已安装事件行，完成页取页顶层。 */
    watermark: Watermark;
    /** 续传起点：事件页取最后已安装事件位点，零事件完成页取页顶层位点（不前进）。 */
    cursor: Cursor;
    /** 已应用本批后的投影（纯远端，由引擎从上一确认态推导）；零事件完成页为当前投影。 */
    state: T;
    /**
     * 本页构造基：应用本页事件之前已确认的投影（与 state 构成基线的前后两态）。
     * 域需要两侧终态才能判定内容是否真的变化与做两代轮转——canvas 的
     * contentChanged = events.length>0 && !sameCanvasContent(pFinal, previousState)
     * （web/src/services/canvas-event-consumer.ts:1055 的 P 构造纪律；单看 state 无法区分
     * “幂等重放”与“真实增量”，会误触发投影安装）。零事件完成页与 state 相等。
     */
    previousState: T;
    /**
     * 本页是否已到达分页流尾（完成页：hasMore=false 且 catchUp=contiguous）。
     * 域的首轮权威安装判定需要它（canvas：web/src/services/canvas-event-consumer.ts:1057 的
     * installRequired = contentChanged || (completed && requiresInstall)），引擎内部已有的
     * 完成页判定不重复推导。
     */
    completed: boolean;
    /** 本页事件；零事件完成页为空数组。 */
    events: Envelope<P>[];
}

/** 提交结果：committed 才推进确认；stale 本批丢弃；degraded 仅内存推进且标记降级。 */
export interface CommitOutcome<T = unknown> {
    status: "committed" | "stale" | "degraded";
    /** 域侧可见的代次自增结果，仅用于诊断。 */
    generation?: number;
    /**
     * 域规范化后的提交态回交：引擎以它作为下一页构造基（并写入 getState()）。
     * canvas 的 P 出口统一管线（web/src/services/canvas-event-consumer.ts:1053 的
     * normalizeCanvasProject→projectCanvasReferenceConnections→contentHash）只在域内跑一次，
     * 不能把未规范化的 apply 链直接当下一页基线（同一份事件链若逐页收敛口径不同，锚点哈希会漂移）。
     * 缺省=本批 apply 结果；stale 时忽略。
     */
    state?: T;
}

/** 域提交端口：CAS / 代次比较 / 两键原子写由域实现，引擎只负责顺序与结果语义。 */
export type CommitPort<T, P = T> = (input: CommitInput<T, P>) => Promise<CommitOutcome<T>>;

/** Web Locks 形态的最小端口；无锁能力时引擎不调用 commit，降级为会话内存确认。 */
export interface LocksPort {
    request<R>(key: string, callback: () => Promise<R>): Promise<R>;
}

/** 接管 reset 的触发来源：页级四态分类，或 start/resume 的 head 缺口探测。 */
export type ResetReason = "page-classification" | "head-gap";

/**
 * 域接管 reset 的请求：引擎已判定本轮必须重置（页分类非连续 / head 缺口），
 * 处置权与基线重建全部归域（引擎不解释 reset 文档、不调用 snapshot）。
 * page=触发页（head-gap 时为 null）；catchUp=该页的服务端分类，仅用于域内诊断/文案。
 */
export interface ResetRequest<P = unknown> {
    reason: ResetReason;
    page: Page<P> | null;
    catchUp: CatchUpState | null;
}

/** reset 处理器：在 lockKey 锁回调内执行；抛错=本轮失败向上抛（不推进确认）。 */
export type ResetHandler<P = unknown> = (request: ResetRequest<P>) => void | Promise<void>;

/**
 * createEventSync 注入项。事件名 / payload 结构 / diff / shrink / covers /
 * 草稿保护 / 审批等全部由业务域在 reduce 与 snapshotProvider 内实现，
 * 通用层不感知事件含义。
 */
export interface EventSyncOptions<T, P = T> {
    domain: string;
    subject: string;
    schemaVersion: string;
    log: EventLog<T, P>;
    /**
     * 纯函数：必须显式返回 applied / ignored / blocked，不得以引用相等推断安装结果。
     * baseline/返回态 = 域投影 T（对门面不透明）；event.payload = 线上事件载荷 P。
     * 两者不是同一类型：canvas 的投影是 CanvasProject，事件载荷是 CanvasEventDto
     * （changes/operationId/occurredAt；web/src/services/api/canvas-events.ts:38）。把二者压成
     * 同一个 T 会迫使域对载荷做类型断言，等于把协议细节塞回通用层。
     */
    reduce: (baseline: T, event: Envelope<P>) => ReduceOutcome<T>;
    /**
     * 快照通道的基线解释器。仅当 resume/start 未注入 InitialState 且 log.snapshot 存在时被调用；
     * canvas 这类无快照域省略它，改由 InitialState + onResetRequired 提供基线。
     */
    snapshotProvider?: (snapshot?: Snapshot) => T | Promise<T>;
    onReset?: (reason: string) => void;
    /**
     * 四态 reset 的域接管：页分类非 contiguous（epochMismatch/missingOrStale/resetRequired）
     * 或页级 gap/head 缺口时，引擎不再自行回退 snapshot，而是在 lockKey 锁回调内调用本处理器，
     * 随后终止本轮（由域决定后续触发）。
     *
     * canvas：reset 必走既有配对协议（web/src/services/canvas-event-consumer.ts:1169 的
     * applyResetCatchUp 五步 + 同一 generation CAS + 同一把锁，同文件:30 的 R5-D 迟到旧 epoch
     * 必须在锁内被拒），通用层无法表达“新基线来自 reset DTO 文档”这一域内
     * 语义（docs/design/event-layer-contract.md §8 禁止消费端拼装第二套 reset 通道）。
     * 与 snapshotProvider 同时存在时本处理器优先。
     */
    onResetRequired?: ResetHandler<P>;
    /** 批量窗口毫秒数，0 表示由调度器尽快执行。默认 0。 */
    batchMs?: number;
    /** 单次 catch-up 最多读取页数，防止异常游标空转。默认 32。 */
    maxPages?: number;
    /**
     * 逐页提交：为真时每个页尾都提交一次，页边界即确认点，不跨页合并、batchMs 不得延迟。
     * 三类页尾都必须提交：有事件页（含全 ignored 批）、零事件完成页（页顶层四要素幂等收口）。
     * 零事件完成页若权威超前已读位点，抛 EventSyncPageInconsistentError（不提交、不推进）。
     * 某页提交返回 stale 时立即终止本轮并丢弃在途。
     * 默认 false：保留批量窗口，窗口内多页合并为一次提交；空批跳过（窗口内无页边界，
     * 无法判断是否为“零事件完成页”，故不做收口提交）。
     */
    commitPerPage?: boolean;
    /** 必填提交端口：锁内 CAS + 持久化确认由域实现；抛错则本批不推进并向上抛出。 */
    commit: CommitPort<T, P>;
    /** 可选锁能力；缺省时不得调用 commit，按 R5-B 降级为会话内存确认。 */
    locks?: LocksPort;
    /** 锁键；缺省用 scopeKey（domain|subject|schemaVersion）。 */
    lockKey?: string;
    /** 可选调度器，便于测试确定性地驱动批量窗口。 */
    schedule?: (callback: () => Promise<void>, delayMs: number) => unknown;
    clear?: (handle: unknown) => void;
    /**
     * 调度器（批量窗口 timer）路径的失败回调：blocked 与 commit 异常在该路径没有调用方
     * 可以承接，必须经此上报。缺省时写入 Freshness.lastError 并 console.error，
     * 禁止静默吞掉或形成未处理 Promise 拒绝。
     */
    onError?: (error: unknown) => void;
}

/** createEventSync 对外 API。 */
export interface EventSync<T, P = T> {
    /**
     * 冷启动：以注入基线（缺省读 snapshot）为基，自历史 high-water 起续传。
     * 注入 InitialState 后不再读取 snapshot；每次触发只发一次事件页请求。
     */
    start(initial?: InitialState<T>): Promise<void>;
    /**
     * 热启动：以给定 cursor 为 confirmed 起点续传（不回退已有水位）。
     * initial 语义同 start：域已有合法远端基线与世代标签时注入，禁止引擎回读快照或空壳基线。
     */
    resume(cursor: Cursor, initial?: InitialState<T>): Promise<void>;
    /** 只读水位快照：权威 / 目标 / 确认 / 追平 / 缺口 / 是否需 reset。 */
    checkFreshness(): Freshness;
    /** 回退到 snapshot：重置 state、confirmed、target，并回调 onReset。 */
    fallbackToSnapshot(reason: string): Promise<void>;
    /** 订阅每批成功应用的事件；返回退订函数。 */
    onEvent(fn: (event: Envelope<P>, result: ReduceResult<T, P>) => void): () => void;
    getState(): T;
    getConfirmed(): Cursor;
    getTarget(): Cursor;
    getAuthoritative(): Cursor;
    getEpoch(): string;
}
