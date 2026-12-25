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
  CallLogRecoveryBatchResult,
  CallLogRecoveryDraft,
  CallLogRecoveryReceipt,
  CallLogUpstreamTaskBatchResult,
  CallLogUpstreamTaskDraft,
  CallLogUpstreamTaskOutcome,
  CallLogUrlRecoveryDraft,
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
  /** 单条媒体恢复；未接通 / 失败归一为 null，不伪造成功回执。 */
  recoverCallLogMedia(
    draft: CallLogRecoveryDraft,
  ): Promise<CallLogRecoveryReceipt | AnalyticsUnavailable>
  /** URL 转存恢复；未接通 / 失败归一为 null，不伪造成功回执。 */
  recoverCallLogUrl(
    draft: CallLogUrlRecoveryDraft,
  ): Promise<CallLogRecoveryReceipt | AnalyticsUnavailable>
  /** 批量媒体恢复；逐条回执；未接通 / 失败归一为 null。 */
  recoverCallLogMediaBatch(
    drafts: CallLogRecoveryDraft[],
  ): Promise<CallLogRecoveryBatchResult | AnalyticsUnavailable>
  /** 单条上游任务查询；退款决策字段由草稿携带；成功带快照，失败带分类原因。 */
  queryCallLogUpstreamTask(draft: CallLogUpstreamTaskDraft): Promise<CallLogUpstreamTaskOutcome>
  /** 批量上游任务查询；逐条回执；未接通 / 失败归一为 null。 */
  queryCallLogUpstreamTaskBatch(
    drafts: CallLogUpstreamTaskDraft[],
  ): Promise<CallLogUpstreamTaskBatchResult | AnalyticsUnavailable>
}
