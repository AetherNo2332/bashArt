import { useCallback, useState } from 'react'
import type { MessageKey } from '@/i18n'
import { useT } from '@/i18n/react'
import { useDevice } from '@/shared/device/device-context'
import { Button } from '@/shared/ui/button'
import { EmptyState } from '@/shared/ui/empty-state'
import { Notice } from '@/shared/ui/notice'
import type { AdminConfigData } from '../../hooks/use-admin-data'
import { emptyLogQuery } from '../../model/log-query'
import type { AdminPorts } from '../../model/ports'
import type {
  AdminConfig,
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

interface OverviewNotice {
  tone: 'info' | 'warning' | 'danger'
  messageKey: MessageKey
}

/**
 * 运行总览看板：KPI 汇总、按日趋势、模型 / 用户 / 失败归因统计与明细 CSV 导出。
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
  const [notice, setNotice] = useState<OverviewNotice | null>(null)
  const [exporting, setExporting] = useState(false)

  const onExport = useCallback(async () => {
    setExporting(true)
    setNotice(null)
    // 导出按默认查询导出全部命中行（后端上限 200 行 / 次）。
    const blob = await ports.exportCallLogsCsv(emptyLogQuery())
    setExporting(false)
    if (blob === null) {
      setNotice({ tone: 'warning', messageKey: 'admin.overview.exportUnavailable' })
      return
    }
    const url = device.download.createObjectUrl(blob)
    try {
      device.download.triggerDownload(url, 'api-call-logs.csv')
    } finally {
      device.download.revokeObjectUrl(url)
    }
    setNotice({ tone: 'info', messageKey: 'admin.logs.notice.done' })
  }, [device, ports])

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
        <Button variant="outline" size="sm" disabled={exporting} onClick={() => void onExport()}>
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
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">{t('admin.overview.column.count')}</th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">{t('admin.overview.column.lastSeenAt')}</th>
              </tr>
            </thead>
            <tbody>
              {overview.failures.map((row) => (
                <FailureRow key={`${row.model}:${row.errorSummary}`} row={row} />
              ))}
            </tbody>
          </table>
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
    </tr>
  )
}

function UserRow(props: { row: AnalyticsUserStat }) {
  const { row } = props
  return (
    <tr className="border-b border-line last:border-b-0">
      <td className="max-w-64 truncate px-3 py-2 text-fg">{row.userId}</td>
      <td className="px-3 py-2 text-fg">{row.requests}</td>
      <td className="px-3 py-2 text-fg">{row.succeeded}</td>
      <td className="px-3 py-2 text-fg">{row.failed}</td>
      <td className="px-3 py-2 text-fg">{formatPercent(row.successRate)}</td>
      <td className="px-3 py-2 text-fg">{row.lastSeenAt}</td>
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
      <td className="px-3 py-2 text-fg">{row.count}</td>
      <td className="px-3 py-2 text-fg">{row.lastSeenAt}</td>
    </tr>
  )
}
