import { useCallback, useEffect, useState } from 'react'
import type { MessageKey } from '@/i18n'
import { useLocale, useT } from '@/i18n/react'
import { useDevice } from '@/shared/device/device-context'
import { Button } from '@/shared/ui/button'
import { EmptyState } from '@/shared/ui/empty-state'
import { Notice } from '@/shared/ui/notice'
import type { AdminConfigData } from '../../hooks/use-admin-data'
import { formatCreditAmount } from '../../model/channel-pricing'
import { buildOverviewCsv } from '../../model/overview-export'
import type { AdminPorts } from '../../model/ports'
import type {
  AdminActivityMetrics,
  AdminActivityPeriod,
  AdminActivityTrendDay,
  AdminConfig,
  AdminOrderMetrics,
  AdminOrderMetricsGroup,
  AnalyticsFailureStat,
  AnalyticsModelStat,
  AnalyticsTrendPoint,
  AnalyticsUserStat,
} from '../../model/types'
import { StatCard } from '../controls/stat-card'

/** 成功率 0..1 → 百分比；空值渲染短横。 */
function formatPercent(rate: number | null): string {
  if (rate === null) return '—'
  return `${(rate * 100).toFixed(1)}%`
}

/** BPS 万分比 → 百分比（bps / 100 = %）；空值 / 非法值渲染短横。 */
function formatBpsPercent(bps: number | null | undefined): string {
  if (bps === null || bps === undefined || !Number.isFinite(bps)) return '—'
  return `${(bps / 100).toFixed(1)}%`
}

interface OverviewNotice {
  tone: 'info' | 'warning' | 'danger'
  messageKey: MessageKey
}

/**
 * 运行总览看板：KPI 汇总、按日趋势、模型 / 用户 / 失败归因统计与本地概览 CSV 导出。
 * 数据经 `AdminPorts` 投影；未接通 / 聚合失败归一为 null，走空态，不造假指标。
 */
export function OverviewPane(props: {
  config: AdminConfig
  data: AdminConfigData
  ports: AdminPorts
}) {
  const t = useT()
  const device = useDevice()
  const { data, ports } = props
  const overview = data.overview
  const { locale } = useLocale()
  const [notice, setNotice] = useState<OverviewNotice | null>(null)
  const [exporting, setExporting] = useState(false)
  const [metrics, setMetrics] = useState<AdminOrderMetrics | null>(null)
  const [metricsLoading, setMetricsLoading] = useState(true)
  const [activity, setActivity] = useState<AdminActivityMetrics | null>(null)
  const [activityLoading, setActivityLoading] = useState(true)

  // 成本/利润概览只读聚合：随看板挂载并行拉取一次；未接通 / 失败归一 null，不造假零值，不轮询。
  useEffect(() => {
    let alive = true
    setMetricsLoading(true)
    ports
      .getOrderMetrics()
      .then((result) => {
        if (alive) setMetrics(result)
      })
      .catch(() => {
        if (alive) setMetrics(null)
      })
      .finally(() => {
        if (alive) setMetricsLoading(false)
      })
    return () => {
      alive = false
    }
  }, [ports])

  // 身份登录活跃指标只读聚合：随看板挂载并行拉取一次；未接线 / 失败归一 null，不造假零值与趋势，不轮询。
  useEffect(() => {
    let alive = true
    setActivityLoading(true)
    ports
      .getActivityMetrics()
      .then((result) => {
        if (alive) setActivity(result)
      })
      .catch(() => {
        if (alive) setActivity(null)
      })
      .finally(() => {
        if (alive) setActivityLoading(false)
      })
    return () => {
      alive = false
    }
  }, [ports])

  const onExport = useCallback(() => {
    if (overview === null) return
    setExporting(true)
    setNotice(null)
    try {
      const result = buildOverviewCsv(overview)
      if (!result.ok) {
        setNotice({ tone: 'warning', messageKey: 'admin.overview.exportTooManyRows' })
        return
      }
      const blob = new Blob([result.value.csv], { type: 'text/csv;charset=utf-8' })
      const url = device.download.createObjectUrl(blob)
      try {
        device.download.triggerDownload(url, result.value.filename)
      } finally {
        device.download.revokeObjectUrl(url)
      }
      setNotice({ tone: 'info', messageKey: 'admin.overview.exportDone' })
    } catch {
      setNotice({ tone: 'warning', messageKey: 'admin.overview.exportUnavailable' })
    } finally {
      setExporting(false)
    }
  }, [device, overview])

  if (overview === null) {
    return (
      <EmptyState
        variant="prominent"
        title={t('admin.overview.emptyTitle')}
        description={t('admin.overview.emptyHint')}
      />
    )
  }

  const kpi = overview.kpi
  const maxRequests = Math.max(1, ...overview.trend.map((point) => point.requests))

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-caption text-muted">{t('admin.config.overview.description')}</p>
        <Button variant="outline" size="sm" disabled={exporting} onClick={() => onExport()}>
          {t('admin.overview.exportCsv')}
        </Button>
      </div>

      {notice ? <Notice tone={notice.tone}>{t(notice.messageKey)}</Notice> : null}

      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-6">
        <StatCard label={t('admin.overview.kpi.total')} value={kpi.total} />
        <StatCard label={t('admin.overview.kpi.successRate')} value={formatPercent(kpi.successRate)} />
        <StatCard label={t('admin.overview.kpi.failed')} value={kpi.failed} />
        <StatCard label={t('admin.overview.kpi.avgLatency')} value={kpi.avgLatencyMs} />
        <StatCard label={t('admin.overview.kpi.p95Latency')} value={kpi.p95LatencyMs} />
        <StatCard label={t('admin.overview.kpi.uniqueUsers')} value={kpi.uniqueUsers} />
      </div>

      <section className="rounded-md border border-line bg-surface p-4">
        <h2 className="mb-3 text-heading font-semibold text-fg">{t('admin.overview.trend.title')}</h2>
        {overview.trend.length === 0 ? (
          <p className="text-caption text-muted">{t('admin.overview.trend.empty')}</p>
        ) : (
          <ul className="flex flex-col gap-2">
            {overview.trend.map((point) => (
              <TrendRow key={point.day} point={point} maxRequests={maxRequests} />
            ))}
          </ul>
        )}
      </section>

      <section className="rounded-md border border-line bg-surface p-4">
        <h2 className="mb-3 text-heading font-semibold text-fg">{t('admin.overview.models.title')}</h2>
        {overview.models.length === 0 ? (
          <p className="text-caption text-muted">{t('admin.overview.models.empty')}</p>
        ) : (
          <table className="w-full border-collapse text-ui">
            <thead>
              <tr className="border-b border-line bg-raised">
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">{t('admin.column.model')}</th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">{t('admin.column.capability')}</th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">{t('admin.overview.column.requests')}</th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">{t('admin.overview.column.succeeded')}</th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">{t('admin.overview.column.failed')}</th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">{t('admin.overview.column.successRate')}</th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">{t('admin.overview.column.uniqueUsers')}</th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">{t('admin.overview.column.avgLatencyMs')}</th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">{t('admin.overview.column.p50LatencyMs')}</th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">{t('admin.overview.column.p95LatencyMs')}</th>
              </tr>
            </thead>
            <tbody>
              {overview.models.map((row) => (
                <ModelRow key={row.model} row={row} />
              ))}
            </tbody>
          </table>
        )}
      </section>

      <section className="rounded-md border border-line bg-surface p-4">
        <h2 className="mb-3 text-heading font-semibold text-fg">{t('admin.overview.users.title')}</h2>
        {overview.users.length === 0 ? (
          <p className="text-caption text-muted">{t('admin.overview.users.empty')}</p>
        ) : (
          <table className="w-full border-collapse text-ui">
            <thead>
              <tr className="border-b border-line bg-raised">
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">{t('admin.overview.column.userId')}</th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">{t('admin.overview.column.requests')}</th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">{t('admin.overview.column.succeeded')}</th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">{t('admin.overview.column.failed')}</th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">{t('admin.overview.column.successRate')}</th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">{t('admin.overview.column.lastSeenAt')}</th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">{t('admin.overview.column.topModels')}</th>
              </tr>
            </thead>
            <tbody>
              {overview.users.map((row) => (
                <UserRow key={row.userId} row={row} />
              ))}
            </tbody>
          </table>
        )}
      </section>

      <section className="rounded-md border border-line bg-surface p-4">
        <h2 className="mb-3 text-heading font-semibold text-fg">{t('admin.overview.failures.title')}</h2>
        {overview.failures.length === 0 ? (
          <p className="text-caption text-muted">{t('admin.overview.failures.empty')}</p>
        ) : (
          <table className="w-full border-collapse text-ui">
            <thead>
              <tr className="border-b border-line bg-raised">
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">{t('admin.column.model')}</th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">{t('admin.column.capability')}</th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">{t('admin.overview.column.errorSummary')}</th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">{t('admin.overview.column.errorType')}</th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">{t('admin.overview.column.count')}</th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">{t('admin.overview.column.lastSeenAt')}</th>
              </tr>
            </thead>
            <tbody>
              {overview.failures.map((row) => (
                <FailureRow
                  key={`${row.model}:${row.capability}:${row.errorType ?? ''}:${row.errorSummary}`}
                  row={row}
                />
              ))}
            </tbody>
          </table>
        )}
      </section>

      <section className="rounded-md border border-line bg-surface p-4">
        <h2 className="mb-3 text-heading font-semibold text-fg">{t('admin.overview.metrics.title')}</h2>
        <p className="mb-3 text-caption text-muted">{t('admin.overview.metrics.scopeHint')}</p>
        {metricsLoading ? (
          <p className="text-caption text-muted">{t('admin.overview.metrics.loading')}</p>
        ) : metrics === null ? (
          <Notice tone="warning">{t('admin.overview.metrics.unavailable')}</Notice>
        ) : (
          <>
            <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-6">
              <StatCard
                label={t('admin.overview.metrics.revenue')}
                value={formatCreditAmount(metrics.total.revenueMicrocredits, locale)}
              />
              <StatCard
                label={t('admin.overview.metrics.cost')}
                value={formatCreditAmount(metrics.total.costMicrocredits, locale)}
              />
              <StatCard
                label={t('admin.overview.metrics.profit')}
                value={formatCreditAmount(metrics.total.profitMicrocredits, locale)}
              />
              <StatCard
                label={t('admin.overview.metrics.profitMargin')}
                value={formatBpsPercent(metrics.total.profitMarginBps)}
              />
              <StatCard
                label={t('admin.overview.metrics.coverage')}
                value={formatBpsPercent(metrics.total.costCoverageBps)}
              />
              <StatCard label={t('admin.overview.metrics.orders')} value={String(metrics.total.orders)} />
            </div>
            <p className="mt-3 text-caption text-muted">
              {t('admin.overview.metrics.orderCounts', {
                settled: metrics.total.settledOrders,
                known: metrics.total.knownCostOrders,
                unknown: metrics.total.unknownCostOrders,
              })}
            </p>
            {metrics.total.unknownCostOrders > 0 ? (
              <Notice tone="warning" className="mt-3">
                {t('admin.overview.metrics.unknownCost', { count: metrics.total.unknownCostOrders })}
              </Notice>
            ) : null}
            {metrics.groups.length > 0 ? (
              <table className="mt-3 w-full border-collapse text-ui">
                <thead>
                  <tr className="border-b border-line bg-raised">
                    <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                      {t('admin.column.capability')}
                    </th>
                    <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                      {t('admin.overview.metrics.group.orders')}
                    </th>
                    <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                      {t('admin.overview.metrics.revenue')}
                    </th>
                    <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                      {t('admin.overview.metrics.cost')}
                    </th>
                    <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                      {t('admin.overview.metrics.profit')}
                    </th>
                    <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                      {t('admin.overview.metrics.coverage')}
                    </th>
                  </tr>
                </thead>
                <tbody>
                  {metrics.groups.map((group) => (
                    <MetricsGroupRow key={group.capability} group={group} locale={locale} />
                  ))}
                </tbody>
              </table>
            ) : null}
          </>
        )}
      </section>

      <section className="rounded-md border border-line bg-surface p-4">
        <h2 className="mb-3 text-heading font-semibold text-fg">{t('admin.overview.activity.title')}</h2>
        <p className="mb-3 text-caption text-muted">{t('admin.overview.activity.scopeHint')}</p>
        {activityLoading ? (
          <p className="text-caption text-muted">{t('admin.overview.activity.loading')}</p>
        ) : activity === null ? (
          <Notice tone="warning">{t('admin.overview.activity.unavailable')}</Notice>
        ) : (
          <>
            <p className="mb-3 text-caption text-muted">
              {t('admin.overview.activity.asOf', { value: activity.asOf })}
              {' · '}
              {t('admin.overview.activity.window', { value: activity.windowDays })}
            </p>
            <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
              <ActivityPeriodCard label={t('admin.overview.activity.dau')} period={activity.dau} />
              <ActivityPeriodCard label={t('admin.overview.activity.wau')} period={activity.wau} />
              <ActivityPeriodCard label={t('admin.overview.activity.mau')} period={activity.mau} />
            </div>
            <h3 className="mb-3 mt-4 text-heading font-semibold text-fg">
              {t('admin.overview.activity.trendTitle')}
            </h3>
            {activity.trend.length === 0 ? (
              <p className="text-caption text-muted">{t('admin.overview.activity.trendEmpty')}</p>
            ) : (
              <>
                <div className="mb-2 flex items-center gap-3">
                  <span className="w-24 shrink-0 text-caption font-semibold text-muted">
                    {t('admin.overview.activity.day')}
                  </span>
                  <span className="w-20 shrink-0 text-caption font-semibold text-muted">
                    {t('admin.overview.activity.activeUsers')}
                  </span>
                  <span className="w-20 shrink-0 text-caption font-semibold text-muted">
                    {t('admin.overview.activity.logins')}
                  </span>
                </div>
                <ul className="flex flex-col gap-2">
                  {activity.trend.map((day) => (
                    <ActivityTrendRow key={day.day} day={day} />
                  ))}
                </ul>
              </>
            )}
          </>
        )}
      </section>
    </div>
  )
}

function TrendRow(props: { point: AnalyticsTrendPoint; maxRequests: number }) {
  const { point, maxRequests } = props
  const width = `${(point.requests / maxRequests) * 100}%`
  return (
    <li className="flex items-center gap-3">
      <span className="w-24 shrink-0 text-caption text-muted">{point.day}</span>
      <div className="h-4 flex-1 overflow-hidden rounded bg-control-surface">
        <div className="h-full rounded bg-accent" style={{ width }} />
      </div>
      <span className="w-16 shrink-0 text-caption text-fg">{point.requests}</span>
      <span className="w-20 shrink-0 text-caption text-muted">{formatPercent(point.successRate)}</span>
      <span className="w-24 shrink-0 text-caption text-muted">{point.avgLatencyMs} ms</span>
    </li>
  )
}

function ModelRow(props: { row: AnalyticsModelStat }) {
  const { row } = props
  return (
    <tr className="border-b border-line last:border-b-0">
      <td className="max-w-64 truncate px-3 py-2 text-fg">{row.model}</td>
      <td className="px-3 py-2 text-fg">{row.capability}</td>
      <td className="px-3 py-2 text-fg">{row.requests}</td>
      <td className="px-3 py-2 text-fg">{row.succeeded}</td>
      <td className="px-3 py-2 text-fg">{row.failed}</td>
      <td className="px-3 py-2 text-fg">{formatPercent(row.successRate)}</td>
      <td className="px-3 py-2 text-fg">{row.uniqueUsers}</td>
      <td className="px-3 py-2 text-fg">{row.avgLatencyMs}</td>
      <td className="px-3 py-2 text-fg">{row.p50LatencyMs === undefined ? '—' : String(row.p50LatencyMs)}</td>
      <td className="px-3 py-2 text-fg">{row.p95LatencyMs === undefined ? '—' : String(row.p95LatencyMs)}</td>
    </tr>
  )
}

function UserRow(props: { row: AnalyticsUserStat }) {
  const { row } = props
  const topModels = (row.topModels ?? []).join(', ')
  return (
    <tr className="border-b border-line last:border-b-0">
      <td className="max-w-64 truncate px-3 py-2 text-fg">{row.userDisplayName || row.userId}</td>
      <td className="px-3 py-2 text-fg">{row.requests}</td>
      <td className="px-3 py-2 text-fg">{row.succeeded}</td>
      <td className="px-3 py-2 text-fg">{row.failed}</td>
      <td className="px-3 py-2 text-fg">{formatPercent(row.successRate)}</td>
      <td className="px-3 py-2 text-fg">{row.lastSeenAt}</td>
      <td className="max-w-64 truncate px-3 py-2 text-fg">{topModels || '—'}</td>
    </tr>
  )
}

function FailureRow(props: { row: AnalyticsFailureStat }) {
  const { row } = props
  return (
    <tr className="border-b border-line last:border-b-0">
      <td className="max-w-56 truncate px-3 py-2 text-fg">{row.model}</td>
      <td className="px-3 py-2 text-fg">{row.capability}</td>
      <td className="max-w-72 truncate px-3 py-2 text-fg">{row.errorSummary}</td>
      <td className="max-w-56 truncate px-3 py-2 text-fg">{row.errorType ? row.errorType : '—'}</td>
      <td className="px-3 py-2 text-fg">{row.count}</td>
      <td className="px-3 py-2 text-fg">{row.lastSeenAt}</td>
    </tr>
  )
}

function MetricsGroupRow(props: { group: AdminOrderMetricsGroup; locale: string }) {
  const { group, locale } = props
  const { bucket } = group
  return (
    <tr className="border-b border-line last:border-b-0">
      <td className="max-w-56 truncate px-3 py-2 text-fg">{group.capability}</td>
      <td className="px-3 py-2 text-fg">{bucket.orders}</td>
      <td className="px-3 py-2 text-fg">{formatCreditAmount(bucket.revenueMicrocredits, locale)}</td>
      <td className="px-3 py-2 text-fg">{formatCreditAmount(bucket.costMicrocredits, locale)}</td>
      <td className="px-3 py-2 text-fg">{formatCreditAmount(bucket.profitMicrocredits, locale)}</td>
      <td className="px-3 py-2 text-fg">{formatBpsPercent(bucket.costCoverageBps)}</td>
    </tr>
  )
}

function ActivityPeriodCard(props: { label: string; period: AdminActivityPeriod }) {
  const t = useT()
  const { label, period } = props
  const delta = `${period.delta >= 0 ? '+' : ''}${period.delta}`
  return (
    <div className="rounded-md border border-line bg-raised p-4">
      <p className="text-label font-semibold uppercase tracking-[var(--ls-caps)] text-muted">{label}</p>
      <p className="mt-2 text-title font-semibold text-fg">{period.current}</p>
      <p className="mt-2 text-caption text-muted">
        {t('admin.overview.activity.previous', { value: period.previous })}
        {' · '}
        {t('admin.overview.activity.delta', { value: delta })}
        {' · '}
        {t('admin.overview.activity.rate', { value: formatBpsPercent(period.rateBps) })}
      </p>
    </div>
  )
}

function ActivityTrendRow(props: { day: AdminActivityTrendDay }) {
  const { day } = props
  return (
    <li className="flex items-center gap-3">
      <span className="w-24 shrink-0 text-caption text-muted">{day.day}</span>
      <span className="w-20 shrink-0 text-caption text-fg">{day.activeUsers}</span>
      <span className="w-20 shrink-0 text-caption text-muted">{day.logins}</span>
    </li>
  )
}
