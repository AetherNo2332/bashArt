import { useState } from 'react'
import { Link } from 'react-router-dom'
import {
  Activity,
  ArrowRight,
  ArrowUpRight,
  CalendarDays,
  CircleX,
  CreditCard,
  Download,
  Gauge,
  LogIn,
  Network,
  RefreshCw,
  ShieldCheck,
  SlidersHorizontal,
  Timer,
  TriangleAlert,
  Users,
  type LucideIcon,
} from 'lucide-react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { useDevice } from '@/shared/device/device-context'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Notice } from '@/shared/ui/notice'
import { Segmented } from '@/shared/ui/segmented'
import { cn } from '@/shared/ui/cn'
import { useOverviewDashboard } from '../../hooks/use-overview-dashboard'
import {
  OVERVIEW_RANGE_DAYS,
  type OverviewFilters,
  type OverviewRangeDays,
} from '../../model/overview'
import type { AdminPorts } from '../../model/ports'
import { OverviewTrendChart, type OverviewTrendMetric } from '../overview-trend-chart'

interface OverviewNotice {
  tone: 'info' | 'warning'
  textKey: 'admin.overview.notice.exported' | 'admin.overview.notice.exportUnavailable'
}

const TREND_OPTIONS: readonly { value: OverviewTrendMetric; labelKey: MessageKey }[] = [
  { value: 'usage', labelKey: 'admin.overview.trend.tab.usage' },
  { value: 'quality', labelKey: 'admin.overview.trend.tab.quality' },
  { value: 'latency', labelKey: 'admin.overview.trend.tab.latency' },
]

/**
 * 运行总览（对齐运营后台的运行看板形态）：
 * 时间范围 / 筛选 / 日期 / 刷新 / 导出工具栏，4×2 KPI 卡，按日趋势图，
 * 右侧“需要关注”与“快捷入口”。数据全部来自现有真实读轴（请求日志统计、
 * 用户 / 渠道 / 支付 / 登录日志总量、渠道健康）；未接入的余额/成本聚合
 * 不编造字段，页面底部用一行范围说明交代统计口径。
 */
export function OverviewPane(props: { ports: AdminPorts }) {
  const t = useT()
  const device = useDevice()
  const [days, setDays] = useState<OverviewRangeDays>(30)
  const [metric, setMetric] = useState<OverviewTrendMetric>('usage')
  const [filtersOpen, setFiltersOpen] = useState(false)
  const [modelDraft, setModelDraft] = useState('')
  const [userDraft, setUserDraft] = useState('')
  const [filters, setFilters] = useState<OverviewFilters>({ model: '', user: '' })
  const [notice, setNotice] = useState<OverviewNotice | null>(null)
  const data = useOverviewDashboard(props.ports, days, filters)

  const activeFilters = (filters.model ? 1 : 0) + (filters.user ? 1 : 0)
  const rangeLabel = `${data.range.fromDate} → ${data.range.toDate}`
  const quality =
    data.stats !== null && data.stats.total > 0 ? (data.stats.succeeded / data.stats.total) * 100 : null
  const qualityText = quality === null ? '—' : `${quality.toFixed(1)}%`
  const latencyText =
    data.stats !== null && data.stats.total > 0 && data.stats.avgLatencyMs >= 0
      ? `${(data.stats.avgLatencyMs / 1000).toFixed(1)} s`
      : '—'
  const countText = (value: number | null) => (value === null ? '—' : value.toLocaleString())
  const requestCount = data.stats === null ? '—' : countText(data.stats.total)

  const kpis: readonly { id: string; icon: LucideIcon; label: string; value: string; hint: string }[] = [
    {
      id: 'users',
      icon: Users,
      label: t('admin.overview.kpi.users'),
      value: countText(data.counts.users),
      hint: t('admin.overview.kpi.usersHint'),
    },
    {
      id: 'requests',
      icon: Activity,
      label: t('admin.overview.kpi.requests'),
      value: requestCount,
      hint: t('admin.overview.kpi.requestsHint'),
    },
    {
      id: 'quality',
      icon: Gauge,
      label: t('admin.overview.kpi.quality'),
      value: qualityText,
      hint: t('admin.overview.kpi.qualityHint'),
    },
    {
      id: 'latency',
      icon: Timer,
      label: t('admin.overview.kpi.latency'),
      value: latencyText,
      hint: t('admin.overview.kpi.latencyHint'),
    },
    {
      id: 'failed',
      icon: CircleX,
      label: t('admin.overview.kpi.failed'),
      value: data.stats === null ? '—' : countText(data.stats.failed),
      hint: t('admin.overview.kpi.failedHint'),
    },
    {
      id: 'channels',
      icon: Network,
      label: t('admin.overview.kpi.channels'),
      value: countText(data.counts.channels),
      hint: t('admin.overview.kpi.channelsHint'),
    },
    {
      id: 'payments',
      icon: CreditCard,
      label: t('admin.overview.kpi.payments'),
      value: countText(data.counts.payments),
      hint: t('admin.overview.kpi.paymentsHint'),
    },
    {
      id: 'login-logs',
      icon: LogIn,
      label: t('admin.overview.kpi.loginLogs'),
      value: countText(data.counts.loginLogs),
      hint: t('admin.overview.kpi.loginLogsHint'),
    },
  ]

  const failedWarn = data.stats !== null && data.stats.failed > 0
  const channelsWarn = data.channelIssues !== null && data.channelIssues > 0
  const statsWarn = data.stats === null
  const warningCount = (failedWarn ? 1 : 0) + (channelsWarn ? 1 : 0) + (statsWarn ? 1 : 0)

  const hasTrend = data.daily.length > 0 && data.daily.some((point) => point.requests > 0)
  const trendEmpty = !data.dailyLoading && !hasTrend

  const applyFilters = () => {
    setFilters({ model: modelDraft.trim(), user: userDraft.trim() })
    setFiltersOpen(false)
  }
  const resetFilters = () => {
    setModelDraft('')
    setUserDraft('')
    setFilters({ model: '', user: '' })
  }

  const onRefresh = () => {
    setNotice(null)
    data.reload()
  }

  const onExport = () => {
    if (data.stats === null || !hasTrend) {
      setNotice({ tone: 'warning', textKey: 'admin.overview.notice.exportUnavailable' })
      return
    }
    const header = 'date,requests,succeeded,failed,avg_latency_ms'
    const rows = data.daily.map((point) => {
      const latency = point.avgLatencyMs === null ? '' : String(point.avgLatencyMs)
      return [point.date, point.requests, point.succeeded, point.failed, latency].join(',')
    })
    const csv = `${header}\n${rows.join('\n')}\n`
    const blob = new Blob([csv], { type: 'text/csv;charset=utf-8' })
    const url = device.download.createObjectUrl(blob)
    try {
      device.download.triggerDownload(url, `overview-${data.range.fromDate}-${data.range.toDate}.csv`)
    } finally {
      device.download.revokeObjectUrl(url)
    }
    setNotice({ tone: 'info', textKey: 'admin.overview.notice.exported' })
  }

  return (
    <div data-overview-dashboard className="flex flex-col gap-5" aria-busy={data.loading}>
      {notice !== null ? (
        <Notice tone={notice.tone === 'warning' ? 'warning' : 'info'}>{t(notice.textKey)}</Notice>
      ) : null}
      {!data.loading && data.unavailable ? (
        <Notice tone="warning">{t('admin.overview.unavailable')}</Notice>
      ) : null}

      {/* 工具栏：左时间范围 + 筛选；右日期区间 + 刷新 + 导出 CSV */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <Segmented
            options={OVERVIEW_RANGE_DAYS.map((value) => ({
              value: String(value),
              label: t('admin.overview.range.days', { count: value }),
            }))}
            value={String(days)}
            onValueChange={(value) => {
              const next = Number(value) as OverviewRangeDays
              if (OVERVIEW_RANGE_DAYS.includes(next)) setDays(next)
            }}
            aria-label={t('admin.overview.range.aria')}
          />
          <Button
            variant="outline"
            size="sm"
            aria-expanded={filtersOpen}
            onClick={() => setFiltersOpen((open) => !open)}
            className="h-9 gap-1.5 rounded-md"
          >
            <SlidersHorizontal aria-hidden className="size-3.5" />
            {t('admin.overview.filter.button')}
            {activeFilters > 0 ? (
              <span className="inline-flex size-4 items-center justify-center rounded-full bg-accent text-label font-semibold text-accent-fg">
                {activeFilters}
              </span>
            ) : null}
          </Button>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <div
            role="group"
            aria-label={t('admin.overview.dateRangeAria')}
            className="inline-flex h-9 items-center gap-2 rounded-md border border-line-subtle bg-raised px-3 text-caption text-muted"
          >
            <CalendarDays aria-hidden className="size-3.5 shrink-0 text-faint" />
            <span className="tabular-nums text-fg">{data.range.fromDate}</span>
            <ArrowRight aria-hidden className="size-3.5 shrink-0 text-faint" />
            <span className="tabular-nums text-fg">{data.range.toDate}</span>
          </div>
          <Button
            variant="outline"
            size="sm"
            onClick={onRefresh}
            disabled={data.loading}
            className="h-9 gap-1.5 rounded-md"
          >
            <RefreshCw aria-hidden className={cn('size-3.5', data.loading && 'animate-spin')} />
            {t('admin.overview.refresh')}
          </Button>
          <Button
            variant="outline"
            size="sm"
            onClick={onExport}
            disabled={data.loading}
            className="h-9 gap-1.5 rounded-md"
          >
            <Download aria-hidden className="size-3.5" />
            {t('admin.overview.export')}
          </Button>
        </div>
      </div>

      {filtersOpen ? (
        <div
          data-overview-filters
          className="flex flex-wrap items-end gap-3 rounded-xl border border-line-subtle bg-raised p-4"
        >
          <label className="flex min-w-48 flex-1 flex-col gap-1.5 text-caption text-muted">
            <span>{t('admin.overview.filter.model')}</span>
            <Input
              value={modelDraft}
              onChange={(event) => setModelDraft(event.target.value)}
              placeholder={t('admin.overview.filter.modelPlaceholder')}
              className="h-9"
            />
          </label>
          <label className="flex min-w-48 flex-1 flex-col gap-1.5 text-caption text-muted">
            <span>{t('admin.overview.filter.user')}</span>
            <Input
              value={userDraft}
              onChange={(event) => setUserDraft(event.target.value)}
              placeholder={t('admin.overview.filter.userPlaceholder')}
              className="h-9"
            />
          </label>
          <div className="flex items-center gap-2">
            <Button size="sm" onClick={applyFilters} className="h-9 rounded-md">
              {t('admin.overview.filter.apply')}
            </Button>
            <Button variant="ghost" size="sm" onClick={resetFilters} className="h-9 rounded-md">
              {t('admin.overview.filter.clear')}
            </Button>
          </div>
        </div>
      ) : null}

      <div data-overview-kpis className="grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-4">
        {kpis.map((kpi) => {
          const Icon = kpi.icon
          return (
            <div
              key={kpi.id}
              data-overview-kpi={kpi.id}
              className="rounded-xl border border-line-subtle bg-raised p-4 sm:p-5"
            >
              <div className="flex items-center gap-2 text-caption font-medium text-muted">
                <Icon aria-hidden className="size-3.5 shrink-0" strokeWidth={1.75} />
                <span className="truncate">{kpi.label}</span>
              </div>
              <p
                className={cn(
                  'mt-3 text-title font-semibold tracking-[-0.02em] tabular-nums',
                  kpi.value === '—' ? 'text-muted' : 'text-fg',
                )}
              >
                {kpi.value}
              </p>
              <p className="mt-2 text-caption leading-[var(--lh-body)] text-muted">{kpi.hint}</p>
            </div>
          )
        })}
      </div>

      <div className="grid gap-4 xl:grid-cols-[minmax(0,1fr)_320px]">
        <section
          data-overview-trend
          className="min-w-0 rounded-xl border border-line-subtle bg-raised p-4 sm:p-5"
        >
          <div className="flex flex-wrap items-start justify-between gap-3">
            <div className="min-w-0">
              <h2 className="text-ui font-semibold text-fg">{t('admin.overview.trend.title')}</h2>
              <p className="mt-1 text-caption leading-[var(--lh-body)] text-muted">
                {t('admin.overview.trend.desc')}
              </p>
            </div>
            <Segmented
              options={TREND_OPTIONS.map((option) => ({ value: option.value, label: t(option.labelKey) }))}
              value={metric}
              onValueChange={setMetric}
              aria-label={t('admin.overview.trend.tabsAria')}
            />
          </div>

          <div className="mt-5 min-h-[264px]">
            {data.dailyLoading ? (
              <div className="flex h-[264px] items-center justify-center rounded-lg border border-dashed border-line-subtle text-caption text-muted">
                {t('admin.overview.trend.loading')}
              </div>
            ) : trendEmpty ? (
              <div className="flex h-[264px] flex-col items-center justify-center gap-2 rounded-lg border border-dashed border-line-subtle px-4 text-center">
                <Activity aria-hidden className="size-5 text-faint" />
                <p className="text-ui font-medium text-fg">{t('admin.overview.trend.emptyTitle')}</p>
                <p className="text-caption text-muted">{t('admin.overview.trend.emptyHint')}</p>
              </div>
            ) : (
              <OverviewTrendChart points={data.daily} metric={metric} />
            )}
          </div>
        </section>

        <aside className="flex min-w-0 flex-col gap-4">
          <section
            data-overview-attention
            className="rounded-xl border border-line-subtle bg-raised p-4 sm:p-5"
          >
            <div className="flex items-center justify-between gap-2">
              <h2 className="text-ui font-semibold text-fg">{t('admin.overview.attention.title')}</h2>
              <span
                className={cn(
                  'inline-flex shrink-0 items-center gap-1.5 text-caption',
                  warningCount > 0 ? 'text-warning' : 'text-success',
                )}
              >
                <span className="size-1.5 rounded-full bg-current" aria-hidden />
                {warningCount > 0
                  ? t('admin.overview.attention.anomalies', { count: warningCount })
                  : t('admin.overview.attention.allClear')}
              </span>
            </div>
            <p className="mt-1 text-caption leading-[var(--lh-body)] text-muted">
              {t('admin.overview.attention.desc')}
            </p>

            <ul className="mt-4 flex flex-col gap-3">
              <AttentionRow
                tone={data.stats === null ? 'muted' : failedWarn ? 'warning' : 'ok'}
                icon={data.stats === null ? CircleX : failedWarn ? TriangleAlert : ShieldCheck}
                title={t('admin.overview.attention.failed')}
                value={data.stats === null ? '—' : countText(data.stats.failed)}
                hint={
                  data.stats === null
                    ? t('admin.overview.attention.unavailable')
                    : failedWarn
                      ? t('admin.overview.attention.failedHint')
                      : t('admin.overview.attention.failedOk')
                }
              />
              <AttentionRow
                tone={data.channelIssues === null ? 'muted' : channelsWarn ? 'warning' : 'ok'}
                icon={data.channelIssues === null ? Network : channelsWarn ? TriangleAlert : ShieldCheck}
                title={t('admin.overview.attention.channels')}
                value={data.channelIssues === null ? '—' : countText(data.channelIssues)}
                hint={
                  data.channelIssues === null
                    ? t('admin.overview.attention.channelsUnavailable')
                    : channelsWarn
                      ? t('admin.overview.attention.channelsHint')
                      : t('admin.overview.attention.channelsOk')
                }
              />
              <AttentionRow
                tone={data.stats === null ? 'warning' : 'ok'}
                icon={data.stats === null ? TriangleAlert : ShieldCheck}
                title={t('admin.overview.attention.stats')}
                value={
                  data.stats === null
                    ? '—'
                    : data.stats.total > 0
                      ? qualityText
                      : t('admin.overview.attention.statsEmptyValue')
                }
                hint={
                  data.stats === null
                    ? t('admin.overview.attention.statsUnavailable')
                    : data.stats.total > 0
                      ? t('admin.overview.attention.statsOk', {
                          total: data.stats.total,
                          rate: quality === null ? '—' : quality.toFixed(1),
                        })
                      : t('admin.overview.attention.statsEmpty')
                }
              />
            </ul>
          </section>

          <section
            data-overview-shortcuts
            className="rounded-xl border border-line-subtle bg-raised p-4 sm:p-5"
          >
            <h2 className="text-ui font-semibold text-fg">{t('admin.overview.shortcuts.title')}</h2>
            <p className="mt-1 text-caption leading-[var(--lh-body)] text-muted">
              {t('admin.overview.shortcuts.desc')}
            </p>
            <div className="mt-3 flex flex-col">
              <ShortcutLink to="/admin/logs" label={t('admin.config.logs.title')} icon={Activity} />
              <ShortcutLink to="/admin/users" label={t('admin.config.users.title')} icon={Users} />
              <ShortcutLink to="/admin/channels" label={t('admin.config.channels.title')} icon={Network} />
              <ShortcutLink to="/admin/payments" label={t('admin.config.payments.title')} icon={CreditCard} />
            </div>
          </section>
        </aside>
      </div>

      <p className="flex items-start gap-2 text-caption leading-[var(--lh-body)] text-faint">
        <ShieldCheck aria-hidden className="mt-0.5 size-3.5 shrink-0" />
        <span>{t('admin.overview.footnote')}</span>
      </p>
    </div>
  )
}

function AttentionRow(props: {
  tone: 'warning' | 'ok' | 'muted'
  icon: LucideIcon
  title: string
  value: string
  hint: string
}) {
  const Icon = props.icon
  return (
    <li className="flex items-start gap-3">
      <span
        className={cn(
          'grid size-8 shrink-0 place-items-center rounded-lg border',
          props.tone === 'warning'
            ? 'border-warning/25 bg-warning-soft text-warning'
            : props.tone === 'ok'
              ? 'border-success/25 bg-success-soft text-success'
              : 'border-line-subtle bg-surface text-muted',
        )}
      >
        <Icon aria-hidden className="size-4" strokeWidth={1.75} />
      </span>
      <div className="min-w-0 flex-1">
        <div className="flex items-baseline justify-between gap-2">
          <span className="truncate text-ui font-medium text-fg">{props.title}</span>
          <span className="shrink-0 text-ui font-semibold tabular-nums text-fg">{props.value}</span>
        </div>
        <p className="mt-0.5 text-caption leading-[var(--lh-body)] text-muted">{props.hint}</p>
      </div>
    </li>
  )
}

function ShortcutLink(props: { to: string; label: string; icon: LucideIcon }) {
  const Icon = props.icon
  return (
    <Link
      to={props.to}
      className="group -mx-2 flex h-9 items-center gap-2.5 rounded-lg px-2 text-ui text-muted transition-colors hover:bg-surface hover:text-fg"
    >
      <Icon aria-hidden className="size-4 shrink-0 opacity-80" strokeWidth={1.75} />
      <span className="min-w-0 flex-1 truncate">{props.label}</span>
      <ArrowUpRight aria-hidden className="size-3.5 shrink-0 text-faint transition-colors group-hover:text-fg" />
    </Link>
  )
}
