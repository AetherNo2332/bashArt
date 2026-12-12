// canvas 命令事件消费编排（PR189 D2 §10 切片 B；符合性基准=docs/design/canvas-frontend-event-consumption.md 轮4定稿 4bfa91bf；
// BC3 改道裁决 m-01fa62b69a71：弃用 localStorage 租约草案（读判写非 CAS/迟到覆盖/非原子删除均不成立），采用「隔离存储所有权」）。
// 章节落点：§2 三层水位（按页确认=R1-R6 检查点↔确认基线配对协议；轮4 R5=A 锁/B 降级/C CAS/D reset 同权/E 排序口径）、
// §3 消费管道（单飞+40ms 合并批+50 页有界工作片）、§4 应用纪律（ignoredDetails 分类消费 D2-24）、
// §5 ACK（I-5：命中不跳过安装，仅触发回执侧收尾）、§6 状态机/reset（§6.5 草稿保护三谓词由接线缝求值）、
// §7 六审计点+deps 注入、§9 旧链保留、§13 D2-21/23/24/26/27/28。
// W7（事件追赶内核回流，docs/design/event-layer-contract.md §6/§7/§11）：分页与位点推进、按页水位（完成页顶层四要素/
// 非完成页末事件+不倒退守卫）、逐事件 applied/ignored/blocked、零事件完成页收口与协议异常、stale/degraded 结果语义
// 全部由 web/src/lib/event-sync 的 createEventSync 承担（commitPerPage=true）；本文件只留画布域协议（两键配对/CAS/
// 基线链/投影缝/reset 五步/诊断/通知单飞），不再自建第二套水位或分页循环。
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

import { applyCanvasChangeSet } from "@/lib/canvas/canvas-changes";
import { canvasContentHash } from "@/lib/canvas/canvas-content";
import { normalizeCanvasProject } from "@/lib/canvas/canvas-document-normalization";
import { projectCanvasReferenceConnections } from "@/lib/canvas/canvas-reference-fields";
import { createEventSync, EventSyncBlockedError, EventSyncPageInconsistentError } from "@/lib/event-sync";
import type { LocksPort as EventSyncLocksPort, ResetRequest as EventSyncResetRequest } from "@/lib/event-sync";
import { localForageStorageForScope } from "@/lib/localforage-storage";
import { getActiveUserScope } from "@/lib/user-scope";
import { getCanvasEventPage, type CanvasEventDto, type CanvasEventPageDto, type CanvasEventPageQuery } from "@/services/api/canvas-events";
import { commitCanvasPage, commitUnderLock, readCanvasEventPage, reduceCanvasEvent, resolveCatchUpBaseline, type CanvasCatchUpRun } from "@/services/canvas-event-sync/adapter";
// W10：域协议类型/错误/等值判定已下沉到 canvas-event-sync/contracts；本文件只留域编排与两键配对存储实现。
import {
    CanvasCatchUpAbortedError,
    checkpointIdentity,
    isAbortError,
    isSeamAborted,
    type CanvasBaselineGeneration,
    type CanvasBaselinePair,
    type CanvasCatchUpContext,
    type CanvasCatchUpProjectionInput,
    type CanvasCommitInput,
    type CanvasCommitResult,
    type CanvasConfirmCheckpoint,
    type CanvasConfirmPairStore,
    type CanvasEventConsumerDeps,
    type CanvasPairLocks,
    type CanvasPairLoad,
    type CanvasProject,
    type CanvasTargetWatermark,
} from "@/services/canvas-event-sync/contracts";
import { useCanvasStore } from "@/stores/canvas/use-canvas-store";

/** 切片 A 冻结 DTO 面（D1 §3.3/3.4 json tag 镜像）：本模块只复用不复制本地副本；可空性以切片 A 为准。 */
export type { CanvasEventDto, CanvasEventPageDto, CanvasEventPageQuery, CanvasEventResetDto, CanvasEventWatermarkDto, CanvasWatermarkDto, CatchUpState } from "@/services/api/canvas-events";
// 公开面不变：域协议类型与错误类现由 canvas-event-sync/contracts 定义，本模块继续再导出（导入方无需改路径）。
export type {
    CanvasAuthoritativeWatermark,
    CanvasBaselineGeneration,
    CanvasBaselinePair,
    CanvasCatchUpProjectionInput,
    CanvasCheckpointBaselineAnchor,
    CanvasConfirmBaselineHook,
    CanvasConfirmCheckpoint,
    CanvasConfirmPairStore,
    CanvasConfirmWatermark,
    CanvasCommitExpectation,
    CanvasCommitInput,
    CanvasCommitResult,
    CanvasEventBootstrapFailureReason,
    CanvasEventConsumerDeps,
    CanvasEventFetcher,
    CanvasEventJournalHook,
    CanvasPairLoad,
    CanvasPairLocks,
    CanvasTargetWatermark,
} from "@/services/canvas-event-sync/contracts";
export { CanvasEventBootstrapRequiredError, CanvasRemoteDeletedError } from "@/services/canvas-event-sync/contracts";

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

    /**
     * 引擎锁内提交（R5-A Web Locks 不可重入）：调用方已持 pairLockName(scope)，此处绝不再取锁。
     * 与 commit 共用同一 R5-B 承接：存储写失败=该 scope 持久写入关闭 + 会话镜像（persisted:false）。
     */
    async function commitLocked(input: CanvasCommitInput, scopeAtRequest?: string): Promise<CanvasCommitResult> {
        // 引擎路径由引擎持锁，scopeAtRequest 省略=调用时捕获；自取锁入口传入等锁前捕获值。
        const scope = scopeAtRequest ?? scopeOf();
        const kv = persistentKeyValue(() => scope);
        const assertScope = () => {
            if (scopeOf() !== scope) throw new CanvasCatchUpAbortedError();
        };
        if (locks && !degradedScopes.has(scope)) {
            try {
                return await commitPersisted(kv, input, scope, assertScope);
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
            // R5-A 自取锁入口（窄读/外部调用方）：scope 必须在等锁前捕获，锁放行后由 assertScope
            // 检出期间的账号切换（旧口径 P1-D2-01），锁内序列全部下沉到 commitLocked。
            if (locks && !degradedScopes.has(scope)) return locks.request(pairLockName(scope), () => commitLocked(input, scope));
            return commitLocked(input, scope);
        },
        commitLocked,
        locks: () => locks,
        persistenceAvailable,
    };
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

const catchUpContexts = new Map<string, CanvasCatchUpContext>();

/**
 * E-B/W2（2026-12-10 水位等值早退）纯判定：仅当能证明「帧水位 ≤ 已确认水位且同 documentEpoch」时返回 true。
 * 任何不确定（无确认检查点 / hint 缺 epoch 或缺 eventSeq / seq 非安全整数 / 异 epoch）一律 false=保守排程权威核对。
 * 零副作用：只读入参；不碰 store / 网络 / 检查点；D5 不变——changes 字段仍不安装，判定只用 epoch+seq 水位。
 */
export function isWatermarkCovered(hint: { revision?: number; documentEpoch?: string; eventSeq?: number }, lastCommitted: CanvasConfirmCheckpoint | null): boolean {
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

// ===== L2 引擎接线（web/src/lib/event-sync）：通用协议回流，域内只留画布语义 =====
// 回流清单（本文件对应实现已删除）：
// - 分页循环/位点推进 → 引擎 pump（commitPerPage=true：页边界即确认点，批量窗口不得跨页）；
// - 按页水位（完成页顶层四要素 / 非完成页末事件，带不倒退守卫）→ 引擎 commitWatermark/resolveCompletionCursor；
// - 逐事件 applied/ignored/blocked 分类与 blocked 整批丢弃 → 引擎 applyBatch + EventSyncBlockedError；
// - 零事件完成页协议异常 → 引擎 EventSyncPageInconsistentError（本文件只做旧文案映射）；
// - rejected-stale / persisted:false → 引擎 CommitOutcome stale/degraded。
// 留在域内：两键配对存储/CAS/两代轮转/锚点、基线链（配对→幸存→内存锚→引导）、投影安装缝与锁内次序、
// ignoredDetails 明细与失败连续计数、reset 五步（同锁同 CAS）、通知单飞与诊断。

/** 引擎隔离键版本（domain/subject/schemaVersion 拼 scopeKey；域内不解析）。 */
const CANVAS_EVENT_SYNC_SCHEMA_VERSION = "canvas-project-v1";

/** 失败映射：abort/切代静默退出；零事件页协议异常与 blocked 保留既有文案；其余原样上抛。 */
function handleCatchUpFailure(run: CanvasCatchUpRun, error: unknown): void {
    if (isSeamAborted(error) || isAbortError(error)) return;
    if (error instanceof EventSyncPageInconsistentError) throw new Error("画布事件页与权威水位不一致");
    if (error instanceof EventSyncBlockedError) {
        // D2-24：数据承载类未安装=本页不确认；连续失败→置 reset 核对标记（禁止静默已同步）。
        run.context.ignoredFailureStreak += 1;
        if (run.context.ignoredFailureStreak >= IGNORED_FAILURE_STREAK_FOR_RESET_CHECK) run.context.resetCheckRequired = true;
        const blocked = run.blocked;
        throw new Error("画布事件数据承载变更未安装（canvas=" + run.canvasId + " eventSeq=" + (blocked ? blocked.eventSeq : "") + " ignored=" + (blocked ? blocked.ignored : "") + "）");
    }
    throw error;
}

/**
 * 四态 reset 域接管（引擎 onResetRequired，已在 lockKey 锁回调内）：§6.4 五步 + 同 CAS。
 * reset 参照取自适配器留存的画布页 DTO（引擎 Page 不解释 reset 文档）。
 */
async function resetCanvasCatchUp(run: CanvasCatchUpRun, request: EventSyncResetRequest<CanvasEventDto>): Promise<void> {
    const page = request.page ? run.lastPage.dto : null;
    if (!page) return; // 缺 reset 参照=服务端异常形态：静默退出保留确认位点
    const committed = await applyResetCatchUp(run, page);
    if (committed) {
        run.context.resetCheckRequired = false;
        run.context.ignoredFailureStreak = 0;
    }
}

/**
 * reset 五步（§6.4，保留草稿重装；reset≠清空创作；§6.5 草稿谓词与过渡合并由验收缝在 store 落点执行；journal 恒为草稿源）。
 * R5-D：与普通页提交同一锁+同一 CAS——迟到旧 epoch 的 reset 携带过期 expected 在锁内被拒（两键/内存/store 不回退）。
 * 返回是否成立：false=缺 reset 参照或 CAS 过期（静默保留确认位点）。
 */
async function applyResetCatchUp(run: CanvasCatchUpRun, page: CanvasEventPageDto): Promise<boolean> {
    const reset = page.reset;
    if (!reset) return false;
    // ① 中止在途追赶：本趟剩余页作废（此后 return；确认位点之前的页不确认，重装后由新基线覆盖）。
    // ② reset document（与既有全量 GET 原始文档 JSON 一致）走既有规范化管线+同一投影=纯远端新确认基线（§4 单点规范化）。
    if (!reset.document || typeof reset.document !== "object") return false;
    const live = run.liveProject(run.canvasId);
    const newBaseline = projectCanvasReferenceConnections(normalizeCanvasProject(reset.document));
    const contentHash = await canvasContentHash(newBaseline);
    if (!run.deps.acceptProjection) throw new Error("画布事件消费缺少投影验收注入（acceptProjection）");
    const input: CanvasCatchUpProjectionInput = {
        canvasId: run.canvasId,
        projected: { ...newBaseline, revision: reset.revision },
        previous: live,
        kind: "reset",
        // ③ 草稿保护：谓词（§6.5 三取或）为真→验收缝以新基线为 remote 走既有过渡单点合并落 store，journal 保留待重放由服务端终裁；全假→直接安装。
        watermark: { canvasId: run.canvasId, documentEpoch: reset.documentEpoch, revision: reset.revision, eventSeq: reset.eventSeq },
    };
    let result: CanvasCommitResult;
    try {
        result = await commitUnderLock(run.persist, {
            canvasId: run.canvasId,
            expected: run.expected.value,
            watermark: input.watermark,
            content: newBaseline,
            contentHash,
            builtAtSeq: reset.eventSeq,
            guard: run.assertActive,
            runSeam: async () => {
                if (!run.sessionAlive()) throw new CanvasCatchUpAbortedError();
                input.previous = run.liveProject(run.canvasId) ?? input.previous;
                await run.deps.acceptProjection?.(input);
                if (!run.sessionAlive()) throw new CanvasCatchUpAbortedError(); // 审计点⑤/③：重装后、确认切换前复查。
            },
        });
    } catch (error) {
        if (isSeamAborted(error)) return false;
        throw error;
    }
    if (result.status === "rejected-stale") {
        console.debug("迟到 reset 被 CAS 拒绝（过期代结果，两键零触碰），重新向服务端核对", { canvasId: run.canvasId, eventSeq: reset.eventSeq });
        return false;
    }
    run.expected.value = { generation: result.generation!, identity: checkpointIdentity(result.checkpoint!) };
    // ④ 确认水位切换为 reset DTO 四要素+新基线锚（原子整体；崩溃一致性次序=先基线后检查点，见 store commit 序列）。
    // ⑤ 进度文案迁移：由验收缝消费 kind="reset" 按既有口径处理（本模块不新造文案，展示层归切片 C）。
    return true;
}

/**
 * 消费唯一一轮（单飞由 consumeCanvasEvents 保证）：加载配对→R4 基链→交给 L2 引擎逐页追赶。
 * 静默退出（零写回、不 throw）：代次切换/abort、画布未打开、跨画布响应、CAS 过期丢弃。
 * 画布已删除=CanvasRemoteDeletedError；网络/协议/blocked=原样抛出（已持久位点保留，下轮自该位点续追）。
 */
async function runCatchUp(canvasId: string, deps: CanvasEventConsumerDeps, context: CanvasCatchUpContext, signal: AbortSignal) {
    // 审计点①：入口捕获 epoch+scope+canvasId 三元组（两处活值在此定格为比较基准）。
    const entryEpoch = deps.epochProvider();
    const entryScope = deps.scope();
    const sessionAlive = () => !signal.aborted && deps.epochProvider() === entryEpoch && deps.scope() === entryScope;
    const assertActive = () => {
        if (!sessionAlive()) throw new CanvasCatchUpAbortedError();
    };
    const persist = deps.persist ?? createCanvasConfirmPairStore({ scopeProvider: deps.scope });
    const run: CanvasCatchUpRun = {
        canvasId,
        deps,
        context,
        signal,
        fetchPage: deps.fetcher ?? defaultFetcher,
        applyChanges: deps.apply ?? applyCanvasChangeSet,
        persist,
        expected: { value: { generation: 0, identity: "" } },
        epoch: { value: "" },
        hasPair: { value: false },
        requiresInstall: true,
        blocked: null,
        lastPage: { dto: null },
        // 渲染 store 读取以端口注入（适配器不 import store：前端架构守卫冻结 services→stores 存量边，只减不增）。
        liveProject: (id) => useCanvasStore.getState().openProject(id),
        sessionAlive,
        assertActive,
    };
    // R3 加载校验（锁内）：逐代哈希校验+锚点匹配+previous 提升；CAS 预期=新鲜持久记录（R5-C 请求前捕获）。
    let loaded: CanvasPairLoad;
    try {
        loaded = await persist.load(canvasId, assertActive);
    } catch (error) {
        if (isSeamAborted(error)) return;
        throw error;
    }
    if (!sessionAlive()) return; // 审计点①补：首个 await 后复查（读取期间恰逢切换/中止=零网络零写回）。
    context.degraded = loaded.degraded;
    run.expected.value = loaded.expected;
    run.epoch.value = loaded.checkpoint?.documentEpoch ?? "";
    run.hasPair.value = loaded.checkpoint !== null;
    // 无有效配对=首次恢复/重建：即使零事件或幂等页，也必须把权威基线和编辑面实际安装一次后才推进确认。
    run.requiresInstall = loaded.checkpoint === null;
    const baseline = await resolveCatchUpBaseline(run, loaded);
    if (!baseline) return;
    const pairLocks = persist.locks ? persist.locks() : resolvePairLocks();
    // R5-A：引擎与两键存储共用同一把 scope 锁（lockKey=pairLockName(entryScope)，跨标签页兼容）。
    // 无锁能力时保留直通端口：提交仍走 store 的 R5-B 会话镜像（persisted:false → 引擎 degraded），
    // 不得因「无锁」跳过提交——那会连镜像确认/续追位点一起丢（readCanvasEventConfirmCheckpoint 会话内仍须可读）。
    const engineLocks: EventSyncLocksPort = pairLocks ?? { request: (_key, callback) => callback() };
    const sync = createEventSync<CanvasProject, CanvasEventDto>({
        domain: "canvas",
        subject: canvasId,
        schemaVersion: CANVAS_EVENT_SYNC_SCHEMA_VERSION,
        // log.head 省略：页响应自带顶层权威水位，每次触发只发一次事件页请求（既有计量口径）。
        log: { readAfter: (cursor) => readCanvasEventPage(run, cursor) },
        reduce: (base, event) => reduceCanvasEvent(run, base, event),
        commit: (input) => commitCanvasPage(run, input),
        locks: engineLocks,
        lockKey: pairLockName(entryScope),
        // 页边界即确认点：批量窗口不得跨页（D2-6'/D2-22 有界工作片按页持久）。
        commitPerPage: true,
        maxPages: CANVAS_EVENT_CATCH_UP_PAGE_LIMIT,
        onResetRequired: (request) => resetCanvasCatchUp(run, request),
    });
    try {
        // 基线由域注入（不走 snapshot：canvas 适配器 ErrCanvasEventSnapshotUnsupported）。
        await sync.resume({ seq: loaded.checkpoint?.eventSeq ?? 0, revision: loaded.checkpoint?.revision }, { state: baseline, epoch: run.epoch.value });
    } catch (error) {
        handleCatchUpFailure(run, error);
    }
}
