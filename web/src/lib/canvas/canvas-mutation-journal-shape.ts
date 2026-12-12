import type { CanvasMutationBatchState } from "@/services/canvas-mutation-batches";

/**
 * `pendingCanvasMutations` journal 的字段分组（R3 结构解耦：只分层类型与存取门面，不改持久化形状）。
 *
 * 投递缓冲组：待投递写请求、分批余量、发送台账以及准备快照。
 * projectId / createdAt 是两组共用身份字段，归属投递组仅为边界声明，不改变扁平存储布局。
 * TCanvasProject 泛型避免 lib 反向依赖 stores；调用点用 CanvasProject 具体化。
 */
export type CanvasMutationDeliveryBuffer<TCanvasProject = unknown> = CanvasMutationBatchState & {
    sentMutationIds?: string[];
    projectId: string;
    prepared: TCanvasProject;
    localPrepared?: TCanvasProject;
    createdAt: string;
};

/** 副本基线组：确认基线、rebase 源、编辑会话与版本；后续退场只需动这一组和下面的门面。 */
export type CanvasMutationBaselineCopy<TCanvasProject = unknown> = {
    baseline?: TCanvasProject;
    rebaseSource?: TCanvasProject;
    editVersions?: Record<string, number>;
    editSession?: string;
};

/** 扁平交叉类型：历史 journal JSON 可直接反序列化，序列化字节形状保持原样。 */
export type PendingCanvasMutation<TCanvasProject = unknown> = CanvasMutationDeliveryBuffer<TCanvasProject> & CanvasMutationBaselineCopy<TCanvasProject>;

/**
 * 副本基线组的单一存取门面。
 * 读取一律走 get*；构造期写入走 baselineCopy(...)，运行期改写走 setMutationBaseline(...)。
 * 将来 baseline 退场时只改本文件，调用点不动。
 */
export function getMutationBaseline<TCanvasProject>(entry: CanvasMutationBaselineCopy<TCanvasProject> | undefined): TCanvasProject | undefined {
    return entry?.baseline;
}

export function setMutationBaseline<TCanvasProject>(entry: CanvasMutationBaselineCopy<TCanvasProject>, baseline: TCanvasProject | undefined): void {
    entry.baseline = baseline;
}

export function getMutationRebaseSource<TCanvasProject>(entry: CanvasMutationBaselineCopy<TCanvasProject> | undefined): TCanvasProject | undefined {
    return entry?.rebaseSource;
}

export function getMutationEditSession(entry: CanvasMutationBaselineCopy<unknown> | undefined): string | undefined {
    return entry?.editSession;
}

/** 语义与原表达式 `entry.editSession === session ? entry.editVersions || {} : {}` 完全一致。 */
export function getMutationEditVersions(entry: CanvasMutationBaselineCopy<unknown> | undefined, session: string): Record<string, number> {
    return entry?.editSession === session ? entry.editVersions || {} : {};
}

/** 构造期写入门面：返回原对象，展开位置决定序列化字段顺序，保持历史 JSON 形状。 */
export function baselineCopy<TCanvasProject>(fields: CanvasMutationBaselineCopy<TCanvasProject>): CanvasMutationBaselineCopy<TCanvasProject> {
    return fields;
}
