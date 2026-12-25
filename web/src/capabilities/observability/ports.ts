/**
 * observability 能力包客户端端口（只读性能快照）。
 *
 * 一条能力轴一个接口：进程子集与完整快照同属「只读性能快照」这一条轴，
 * 但分成两个方法，因为后端对两者的可用性承诺不同——
 * `/process` 不依赖外部端口（永不 503），完整快照在上游失败时是分类化 503。
 * 消费方据此在完整快照不可用时只展示进程子集，不把缺失指标当成零值。
 */

import type { PerformanceSnapshotDTO, ProcessSnapshotDTO } from './contracts'

/** 只读性能快照轴：真实 HTTP 适配在 `adapter.ts`，实现由 app 装配层注入。 */
export interface ObservabilitySnapshotPort {
  /** 读取完整快照；任一上游（数据库 / Redis）不可用时抛分类化 `ObservabilityError`（status 503）。 */
  getSnapshot(signal?: AbortSignal): Promise<PerformanceSnapshotDTO>
  /** 读取进程子集（含装配摘要）；不依赖外部端口，故上游故障时仍可读。 */
  getProcessSnapshot(signal?: AbortSignal): Promise<ProcessSnapshotDTO>
}
