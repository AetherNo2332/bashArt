/**
 * 运行总览的纯日期/趋势投影（无 IO、无 React）：
 * 预置 7 / 30 / 60 自然日区间、按本地日历日切分、日边界 RFC3339。
 */

export type OverviewRangeDays = 7 | 30 | 60

export const OVERVIEW_RANGE_DAYS: readonly OverviewRangeDays[] = [7, 30, 60]

export interface OverviewDateRange {
  days: OverviewRangeDays
  /** 本地日历日 YYYY-MM-DD，升序，末项为今天。 */
  dates: string[]
  fromDate: string
  toDate: string
  fromIso: string
  toIso: string
}

export interface OverviewDayBounds {
  fromIso: string
  toIso: string
}

export interface OverviewDailyPoint {
  date: string
  requests: number
  succeeded: number
  failed: number
  /** null 表示后端未给出该日聚合。 */
  avgLatencyMs: number | null
}

export interface OverviewFilters {
  model: string
  user: string
}

function pad2(value: number): string {
  return value < 10 ? `0${value}` : String(value)
}

/** 本地日历日 YYYY-MM-DD。 */
export function localDateKey(date: Date): string {
  return `${date.getFullYear()}-${pad2(date.getMonth() + 1)}-${pad2(date.getDate())}`
}

function startOfDayLocal(date: Date): Date {
  const out = new Date(date)
  out.setHours(0, 0, 0, 0)
  return out
}

function endOfDayLocal(date: Date): Date {
  const out = new Date(date)
  out.setHours(23, 59, 59, 999)
  return out
}

/** 今天往前 days 天（含今天）的本地日历日与 RFC3339 边界。 */
export function buildOverviewRange(days: OverviewRangeDays, now: Date = new Date()): OverviewDateRange {
  const end = startOfDayLocal(now)
  const start = startOfDayLocal(end)
  start.setDate(end.getDate() - (days - 1))
  const dates: string[] = []
  for (let offset = days - 1; offset >= 0; offset--) {
    const date = startOfDayLocal(end)
    date.setDate(end.getDate() - offset)
    dates.push(localDateKey(date))
  }
  return {
    days,
    dates,
    fromDate: dates[0] ?? localDateKey(end),
    toDate: dates[dates.length - 1] ?? localDateKey(end),
    fromIso: start.toISOString(),
    toIso: endOfDayLocal(end).toISOString(),
  }
}

/** 一个本地日历日对应的查询边界（RFC3339 UTC ISO）。 */
export function overviewDayBounds(dateKey: string): OverviewDayBounds {
  const [year, month, day] = dateKey.split('-').map((part) => Number(part))
  const start = new Date(year ?? 1970, (month ?? 1) - 1, day ?? 1)
  return {
    fromIso: startOfDayLocal(start).toISOString(),
    toIso: endOfDayLocal(start).toISOString(),
  }
}

/** 总览趋势 CSV：纯字符串投影，时间范围只用于命名（不参与内容）。 */
export function overviewCsvFilename(range: Pick<OverviewDateRange, 'fromDate' | 'toDate'>): string {
  return `overview-${range.fromDate}-${range.toDate}.csv`
}

export function buildOverviewCsv(points: readonly OverviewDailyPoint[]): string {
  const header = 'date,requests,succeeded,failed,avg_latency_ms'
  const rows = points.map((point) => {
    const latency = point.avgLatencyMs === null ? '' : String(point.avgLatencyMs)
    return [point.date, point.requests, point.succeeded, point.failed, latency].join(',')
  })
  return `${header}\n${rows.join('\n')}\n`
}
