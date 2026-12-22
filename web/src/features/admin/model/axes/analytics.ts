/**
 * 轴：分析看板与调用日志。
 *
 * 归属：channeladmin 能力包的调用日志与分析聚合。
 *
 * 归属判定：看板 KPI、调用日志列表 / 详情 / 统计 / 媒体字节与导出同属一条调用台账的不同投影，共享同一份筛选语义。
 *
 * 可用性表达：详情 / 统计 / 媒体 / 导出 / 看板读轴未接通或失败返回 AnalyticsUnavailable（null），不造假指标或文件。
 *
 * 失败语义：读轴 null = 不可用；列表读轴失败抛错。
 */

import type {
  AdminListPage,
  AdminRow,
  AnalyticsLogQuery,
  AnalyticsLogStats,
  AnalyticsOverview,
} from '../types'

/** 分析轴的「未接通 / 读取失败」值：null（不造假指标或下载文件）。 */
export type AnalyticsUnavailable = null

/** 分析看板与调用日志轴的端口：只含本轴操作，实现由 app 装配层注入。 */
export interface AnalyticsPorts {
  getAnalyticsOverview(): Promise<AnalyticsOverview | AnalyticsUnavailable>
  listAnalyticsLogs(query: AnalyticsLogQuery): Promise<AdminListPage<AdminRow>>
  getCallLogDetail(id: string): Promise<AdminRow | AnalyticsUnavailable>
  getCallLogStats(query: AnalyticsLogQuery): Promise<AnalyticsLogStats | AnalyticsUnavailable>
  readCallLogMedia(id: string): Promise<Blob | AnalyticsUnavailable>
  exportCallLogsCsv(query: AnalyticsLogQuery, signal?: AbortSignal): Promise<Blob | AnalyticsUnavailable>
}
