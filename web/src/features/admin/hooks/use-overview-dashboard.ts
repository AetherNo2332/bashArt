import { useEffect, useState } from 'react'
import { useDevice } from '@/shared/device/device-context'
import type { AdminPorts } from '../model/ports'
import {
  buildOverviewCsv,
  buildOverviewRange,
  overviewDayBounds,
  overviewCsvFilename,
  type OverviewDailyPoint,
  type OverviewDateRange,
  type OverviewFilters,
  type OverviewRangeDays,
} from '../model/overview'
import type { AnalyticsLogQuery, AnalyticsLogStats } from '../model/types'

/**
 * 运行总览取数：把现有真实读轴组合成看板，不新造后端聚合合同、不造假数。
 * - 请求统计与按日趋势：`getCallLogStats`（按所选时间范围；日趋势逐日读取同一真实读轴）
 * - 用户 / 渠道 / 支付 / 登录记录总量：各自目录端口的总数
 * - 渠道关注数：`listChannelHealth` 中近 24h 有失败的渠道数
 * 任一端口不可用时该项保持 null，由 UI 显示 “—”，不拖垮其它卡片。
 */

export interface OverviewCounts {
  users: number | null
  channels: number | null
  payments: number | null
  loginLogs: number | null
}

export interface OverviewDashboardState {
  loading: boolean
  dailyLoading: boolean
  stats: AnalyticsLogStats | null
  counts: OverviewCounts
  daily: OverviewDailyPoint[]
  channelIssues: number | null
  unavailable: boolean
  refreshedAt: number | null
  range: OverviewDateRange
}

export interface OverviewDashboard extends OverviewDashboardState {
  reload: () => void
  exportCsv: () => OverviewExportOutcome
}

export type OverviewExportOutcome = 'exported' | 'empty' | 'unavailable'

const EMPTY_COUNTS: OverviewCounts = { users: null, channels: null, payments: null, loginLogs: null }

async function read<T>(fn: () => Promise<T | null>): Promise<T | null> {
  try {
    return await fn()
  } catch {
    return null
  }
}

function totalOf(page: { total: number } | null): number | null {
  return page === null ? null : page.total
}

function queryForRange(
  range: Pick<OverviewDateRange, 'fromIso' | 'toIso'>,
  filters: OverviewFilters,
): AnalyticsLogQuery {
  return {
    page: 1,
    pageSize: 1,
    status: null,
    model: filters.model.trim() || null,
    user: filters.user.trim() || null,
    keyword: null,
    from: range.fromIso,
    to: range.toIso,
  }
}

export function useOverviewDashboard(
  ports: AdminPorts,
  days: OverviewRangeDays,
  filters: OverviewFilters,
): OverviewDashboard {
  const device = useDevice()
  const [revision, setRevision] = useState(0)
  const [state, setState] = useState<OverviewDashboardState>(() => ({
    loading: true,
    dailyLoading: true,
    stats: null,
    counts: EMPTY_COUNTS,
    daily: [],
    channelIssues: null,
    unavailable: false,
    refreshedAt: null,
    range: buildOverviewRange(days),
  }))

  useEffect(() => {
    let alive = true
    const range = buildOverviewRange(days)
    setState((prev) => ({
      ...prev,
      loading: true,
      dailyLoading: true,
      daily: [],
      unavailable: false,
      range,
    }))

    void (async () => {
      const query = queryForRange(range, filters)
      const [stats, users, channels, payments, loginLogs, health] = await Promise.all([
        read(() => ports.getCallLogStats(query)),
        read(() => ports.listUsers({ page: 1, pageSize: 1 })),
        read(() => ports.listChannels()),
        // payment 订单读轴的 from/to 是 YYYY-MM-DD 自然日边界，不是 RFC3339。
        read(() => ports.listPayments({ page: 1, pageSize: 1, from: range.fromDate, to: range.toDate })),
        read(() => ports.listLoginLogs({ page: 1, pageSize: 1, from: range.fromIso, to: range.toIso })),
        read(() => ports.listChannelHealth()),
      ])
      if (!alive) return

      const counts: OverviewCounts = {
        users: totalOf(users),
        channels: totalOf(channels),
        payments: totalOf(payments),
        loginLogs: totalOf(loginLogs),
      }
      const channelIssues = health === null ? null : health.filter((entry) => entry.failure24h > 0).length
      // 列表读轴的"未接入回退"是空页（0 条可读作真实空目录），无法据此判定不可用；
      // 请求统计与渠道健康显式返回 null 才是看板级不可用的可靠信号。
      const unavailable = stats === null && channelIssues === null
      const needsDaily = stats !== null && stats.total > 0

      setState((prev) => ({
        ...prev,
        loading: false,
        dailyLoading: needsDaily,
        stats,
        counts,
        channelIssues,
        daily: needsDaily ? prev.daily : [],
        unavailable,
        refreshedAt: Date.now(),
        range,
      }))

      if (!needsDaily) return
      const daily = await Promise.all(
        range.dates.map(async (date): Promise<OverviewDailyPoint> => {
          const bounds = overviewDayBounds(date)
          const result = await read(() => ports.getCallLogStats(queryForRange(bounds, filters)))
          return {
            date,
            requests: result?.total ?? 0,
            succeeded: result?.succeeded ?? 0,
            failed: result?.failed ?? 0,
            avgLatencyMs: result?.avgLatencyMs ?? null,
          }
        }),
      )
      if (!alive) return
      setState((prev) => ({ ...prev, daily, dailyLoading: false }))
    })()

    return () => {
      alive = false
    }
    // filters.model / filters.user are primitives; range is rebuilt per days.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [ports, days, filters.model, filters.user, revision])

  const exportCsv = (): OverviewExportOutcome => {
    if (state.stats === null) return 'unavailable'
    if (!state.daily.some((point) => point.requests > 0)) return 'empty'
    const blob = new Blob([buildOverviewCsv(state.daily)], { type: 'text/csv;charset=utf-8' })
    const url = device.download.createObjectUrl(blob)
    try {
      device.download.triggerDownload(url, overviewCsvFilename(state.range))
    } finally {
      device.download.revokeObjectUrl(url)
    }
    return 'exported'
  }

  return { ...state, reload: () => setRevision((value) => value + 1), exportCsv }
}
