/**
 * 运行总览聚合 CSV 构建（纯函数，无 DOM / React / IO）。
 * 只消费 `AnalyticsOverview`；列集合与行序由本模块裁决，字段净化走 foundation/csv。
 */

import { renderCsv } from '@/foundation/csv'
import { err, ok, type Result } from '@/foundation/result'
import type { AnalyticsOverview } from './types'

/** 数据行上限（不含表头）；恰好 200 行允许。 */
export const OVERVIEW_EXPORT_MAX_ROWS = 200

/** 导出产物：下载文件名 + 已渲染 CSV 文本。 */
export interface OverviewCsvArtifact {
  filename: string
  csv: string
}

export type OverviewCsvError = 'too_many_rows'

/** 表头（21 列，固定顺序，snake_case，无 BOM）。 */
const HEADER: ReadonlyArray<string> = [
  'section',
  'window_from',
  'window_to',
  'day',
  'model',
  'capability',
  'user_id',
  'user_display_name',
  'requests',
  'succeeded',
  'failed',
  'success_rate',
  'avg_latency_ms',
  'p50_latency_ms',
  'p95_latency_ms',
  'unique_users',
  'count',
  'error_type',
  'error_summary',
  'last_seen_at',
  'top_models',
]

/** 数值 / 文案统一转字符串；null / undefined 输出空串，绝不造 0。 */
function cell(value: number | string | null | undefined): string {
  return value === null || value === undefined ? '' : String(value)
}

/** 解析 RFC3339 时间为 UTC `YYYYMMDD`；不可解析返回 null。 */
function utcYmd(value: string): string | null {
  const time = Date.parse(value)
  if (Number.isNaN(time)) return null
  const date = new Date(time)
  const year = date.getUTCFullYear()
  const month = String(date.getUTCMonth() + 1).padStart(2, '0')
  const day = String(date.getUTCDate()).padStart(2, '0')
  return `${year}${month}${day}`
}

function buildFilename(overview: AnalyticsOverview): string {
  const from = utcYmd(overview.from)
  const to = utcYmd(overview.to)
  if (from === null || to === null) return 'overview-analytics.csv'
  return `overview-analytics-${from}-${to}.csv`
}

/**
 * 把总览聚合构建为 CSV 产物。行序：kpi（恒存在）→ trend → model → user → failure（空集合跳过）。
 * 数据行（不含表头）超过 200 时返回 `err('too_many_rows')`，不产出 csv。
 */
export function buildOverviewCsv(
  overview: AnalyticsOverview,
): Result<OverviewCsvArtifact, OverviewCsvError> {
  const dataRows: string[][] = []

  const kpi = overview.kpi
  dataRows.push([
    'kpi',
    overview.from,
    overview.to,
    '',
    '',
    '',
    '',
    '',
    cell(kpi.total),
    cell(kpi.succeeded),
    cell(kpi.failed),
    cell(kpi.successRate),
    cell(kpi.avgLatencyMs),
    '',
    cell(kpi.p95LatencyMs),
    cell(kpi.uniqueUsers),
    '',
    '',
    '',
    '',
    '',
  ])

  for (const trend of overview.trend) {
    dataRows.push([
      'trend',
      '',
      '',
      trend.day,
      '',
      '',
      '',
      '',
      cell(trend.requests),
      cell(trend.succeeded),
      cell(trend.failed),
      cell(trend.successRate),
      cell(trend.avgLatencyMs),
      '',
      '',
      '',
      '',
      '',
      '',
      '',
      '',
    ])
  }

  for (const model of overview.models) {
    dataRows.push([
      'model',
      '',
      '',
      '',
      model.model,
      model.capability,
      '',
      '',
      cell(model.requests),
      cell(model.succeeded),
      cell(model.failed),
      cell(model.successRate),
      cell(model.avgLatencyMs),
      cell(model.p50LatencyMs),
      cell(model.p95LatencyMs),
      cell(model.uniqueUsers),
      '',
      '',
      '',
      '',
      '',
    ])
  }

  for (const user of overview.users) {
    dataRows.push([
      'user',
      '',
      '',
      '',
      '',
      '',
      user.userId,
      user.userDisplayName ?? '',
      cell(user.requests),
      cell(user.succeeded),
      cell(user.failed),
      cell(user.successRate),
      '',
      '',
      '',
      '',
      '',
      '',
      '',
      user.lastSeenAt,
      (user.topModels ?? []).join('|'),
    ])
  }

  for (const failure of overview.failures) {
    dataRows.push([
      'failure',
      '',
      '',
      '',
      failure.model,
      failure.capability,
      '',
      '',
      '',
      '',
      '',
      '',
      '',
      '',
      '',
      '',
      cell(failure.count),
      failure.errorType ?? '',
      failure.errorSummary,
      failure.lastSeenAt,
      '',
    ])
  }

  if (dataRows.length > OVERVIEW_EXPORT_MAX_ROWS) {
    return err('too_many_rows')
  }

  const rendered = renderCsv([HEADER, ...dataRows], 0)
  if (!rendered.ok) {
    return err(rendered.error)
  }
  return ok({ filename: buildFilename(overview), csv: rendered.value })
}
