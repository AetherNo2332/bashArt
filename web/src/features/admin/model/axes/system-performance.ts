/**
 * 轴：系统性能只读快照。
 *
 * 归属：observability 能力包（`GET /admin/system/performance` 完整快照，
 * `GET /admin/system/performance/process` 进程子集）。两个端点都是 GET only，
 * 后端没有缓存清理端点，故本轴只声明读方法，不声明任何写动作。
 *
 * 可用性表达：完整快照的「某项上游不可用」是分类化失败（`AdminPerformanceSnapshotResult`
 * 的 ok=false + wire code），不当作零值健康；进程子集未接通 / 失败返回
 * SystemPerformanceUnavailable（null）。
 */

import type { AdminPerformanceSnapshotResult, AdminProcessSnapshot } from '../types'

/** 进程子集读轴的「未接通 / 读取失败」值：null（不当作零值进程指标）。 */
export type SystemPerformanceUnavailable = null

/** 系统性能只读轴的端口：只含本轴读操作，实现由 app 装配层注入。 */
export interface SystemPerformancePorts {
  /** 读完整快照；任一上游失败时返回分类化失败（status 503 + wire code），不返回部分快照。 */
  getSystemPerformance(): Promise<AdminPerformanceSnapshotResult>
  /** 读进程子集（含装配摘要）；完整快照 503 时页面据此回退展示。 */
  getSystemPerformanceProcess(): Promise<AdminProcessSnapshot | SystemPerformanceUnavailable>
}
