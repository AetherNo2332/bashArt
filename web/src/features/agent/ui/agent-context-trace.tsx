import { useState } from 'react'
import { Activity, ChevronDown } from 'lucide-react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Segmented } from '@/shared/ui/segmented'
import { Tag } from '@/shared/ui/tag'
import { cn } from '@/shared/ui/cn'
import { formatTokenCount } from '../model/context-usage'
import type { AgentTraceRow, AgentTraceStats } from '../model/types'
import { AgentViewHeader } from './agent-view-header'

/**
 * 上下文轨迹视图：统计卡四项 + 趋势分段占位 + 请求明细（可展开段）。
 * 间距 / 卡片对齐老 `AgentContextTraceView`：统计卡 2→4 列，趋势卡 h-64，明细可展开。
 * 轨迹数据缺口 B-02/B-03；未收到模型请求时显示空态占位。
 */

const CHART_MODES = [
  { value: 'all', labelKey: 'agent.trace.chart.all' as MessageKey },
  { value: 'cache', labelKey: 'agent.trace.chart.cache' as MessageKey },
  { value: 'tokens', labelKey: 'agent.trace.chart.tokens' as MessageKey },
]

function formatPercent(value: number | null | undefined): string {
  if (value === null || value === undefined) return '–'
  return `${Math.round(value * 100)}%`
}

function formatDelta(value: number | null | undefined): string {
  if (value === null || value === undefined) return '–'
  return value > 0 ? `+${value}` : `${value}`
}

function TraceStat({ labelKey, value }: { labelKey: MessageKey; value: string }) {
  const t = useT()
  return (
    <div className="flex flex-col gap-1 rounded-md bg-sunken p-3">
      <span className="text-caption text-muted">{t(labelKey)}</span>
      <span className="text-ui font-medium text-fg">{value}</span>
    </div>
  )
}

function TraceRowDetail({ row }: { row: AgentTraceRow }) {
  const t = useT()
  const details = [
    { labelKey: 'agent.trace.desc.run' as MessageKey, value: row.runId ?? row.requestId ?? '–' },
    { labelKey: 'agent.trace.desc.systemTokens' as MessageKey, value: row.systemTokens === undefined ? '–' : formatTokenCount(row.systemTokens) },
    { labelKey: 'agent.trace.desc.toolTokens' as MessageKey, value: row.toolTokens === undefined ? '–' : formatTokenCount(row.toolTokens) },
    { labelKey: 'agent.trace.desc.messageTokens' as MessageKey, value: row.messageTokens === undefined ? '–' : formatTokenCount(row.messageTokens) },
    { labelKey: 'agent.trace.desc.totalBytes' as MessageKey, value: row.totalBytes === undefined ? '–' : String(row.totalBytes) },
    { labelKey: 'agent.trace.desc.envelopeBytes' as MessageKey, value: row.envelopeBytes === undefined ? '–' : String(row.envelopeBytes) },
  ]
  return (
    <div className="grid gap-3 border-t border-line-subtle px-3 py-2 lg:grid-cols-2">
      {details.map((detail) => (
        <div key={detail.labelKey} className="flex items-center justify-between gap-3 text-caption">
          <span className="text-muted">{t(detail.labelKey)}</span>
          <span className="font-mono text-fg">{detail.value}</span>
        </div>
      ))}
      <p className="pt-1 text-label text-faint lg:col-span-2">{t('agent.trace.segments.empty')}</p>
    </div>
  )
}

export interface AgentContextTraceProps {
  stats: AgentTraceStats
  rows: AgentTraceRow[]
  onBack: () => void
  loading?: boolean
}

export function AgentContextTrace({ stats, rows, onBack, loading = false }: AgentContextTraceProps) {
  const t = useT()
  const [chartMode, setChartMode] = useState('all')
  const [expandedId, setExpandedId] = useState<string | null>(null)

  if (stats.requests === 0 && rows.length === 0) {
    return (
      <div className="flex min-h-0 flex-1 flex-col">
        <AgentViewHeader titleKey="agent.trace.title" subtitleKey="agent.trace.subtitle" onBack={onBack} />
        <div className="flex min-h-0 flex-1 flex-col items-center justify-center gap-2 px-6 py-8 text-center">
          <Activity className={loading ? 'size-5 animate-pulse opacity-60' : 'size-5 opacity-50'} />
          <span className="text-body text-muted">
            {loading ? t('agent.trace.loading') : t('agent.trace.empty')}
          </span>
        </div>
      </div>
    )
  }

  const recentInputTokens = stats.recentInputTokens ?? stats.totalUsed ?? 0
  const recentCacheHit = stats.recentCacheHitRatio ?? stats.cacheHitRatio

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <AgentViewHeader titleKey="agent.trace.title" subtitleKey="agent.trace.subtitle" onBack={onBack} />
      <div className="thin-scrollbar min-h-0 flex-1 overflow-y-auto px-4 py-6">
        <div className="mx-auto w-full max-w-[760px] space-y-4">
          <div className="grid grid-cols-2 gap-2 xl:grid-cols-4">
            <TraceStat labelKey="agent.trace.stat.requests" value={String(stats.requests)} />
            <TraceStat labelKey="agent.trace.stat.inputTokens" value={formatTokenCount(recentInputTokens)} />
            <TraceStat labelKey="agent.trace.stats.cache" value={formatPercent(recentCacheHit)} />
            <TraceStat labelKey="agent.trace.stat.delta" value={formatDelta(stats.recentDelta)} />
          </div>

          <div className="flex flex-col gap-3 rounded-xl border border-line-subtle bg-surface p-4">
            <div className="flex items-center justify-between gap-2">
              <span className="text-caption font-semibold text-fg">{t('agent.trace.chart.title')}</span>
              <Segmented
                value={chartMode}
                options={CHART_MODES.map((mode) => ({ value: mode.value, label: t(mode.labelKey) }))}
                onValueChange={setChartMode}
                aria-label={t('agent.trace.chart.title')}
              />
            </div>
            <div className="grid h-64 min-h-56 place-items-center rounded-md bg-sunken text-body text-muted">
              {t('agent.trace.empty')}
            </div>
          </div>

          <div className="flex flex-col gap-1.5">
            <span className="text-caption font-semibold text-fg">{t('agent.trace.detail.title')}</span>
            {rows.map((row) => {
              const expanded = row.id === expandedId
              return (
                <div key={row.id} className="flex flex-col rounded-xl border border-line-subtle bg-surface">
                  <button
                    type="button"
                    onClick={() => setExpandedId(expanded ? null : row.id)}
                    className="flex items-center gap-3 px-3 py-2 text-left"
                    aria-expanded={expanded}
                  >
                    <Tag tone={row.phase === 'after' ? 'success' : 'default'}>
                      {row.phase === 'after' ? t('agent.trace.phase.after') : t('agent.trace.phase.before')}
                    </Tag>
                    <span className="min-w-0 flex-1 truncate font-mono text-label text-muted">
                      {row.requestId ?? row.modelId}
                    </span>
                    <span className="font-mono text-caption text-fg">{formatPercent(row.cacheHitRatio)}</span>
                    <span className="font-mono text-caption text-fg">{formatTokenCount(row.inputTokens ?? row.used)}</span>
                    <span className={cn('font-mono text-caption', row.delta && row.delta > 0 ? 'text-success' : 'text-faint')}>
                      {formatDelta(row.delta)}
                    </span>
                    <ChevronDown className={cn('size-4 shrink-0 text-faint transition-transform', expanded && 'rotate-180')} />
                  </button>
                  {expanded ? <TraceRowDetail row={row} /> : null}
                </div>
              )
            })}
          </div>
        </div>
      </div>
    </div>
  )
}
