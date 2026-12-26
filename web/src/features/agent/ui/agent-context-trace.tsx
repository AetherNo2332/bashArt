import { useMemo, useState } from 'react'
import { Activity, ChevronDown } from 'lucide-react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Segmented } from '@/shared/ui/segmented'
import { cn } from '@/shared/ui/cn'
import { formatTokenCount } from '../model/context-usage'
import type { AgentTraceRow, AgentTraceStats } from '../model/types'
import { AgentViewHeader } from './agent-view-header'

/**
 * 上下文轨迹视图（运行级累计口径 `scope: 'run_total'`）：
 * 只展示后端真实持久化的运行轮次、输入/输出 Token、缓存命中/写入、模型与时间；
 * 不渲染尚未采集的单步拆分 / 字节数 / 锚点增量占位空字段。
 */

type ChartMode = 'tokens' | 'cache'

const CHART_MODES: readonly { value: ChartMode; labelKey: MessageKey }[] = [
  { value: 'tokens', labelKey: 'agent.trace.chart.tokens' as MessageKey },
  { value: 'cache', labelKey: 'agent.trace.chart.cache' as MessageKey },
]

function formatPercent(value: number | null | undefined): string {
  if (value === null || value === undefined || !Number.isFinite(value)) return '–'
  const rounded = Math.round(value * 1000) / 10
  return `${rounded}%`
}

function formatShortTime(ts: number): string {
  if (!Number.isFinite(ts) || ts <= 0) return ''
  const date = new Date(ts)
  return `${String(date.getHours()).padStart(2, '0')}:${String(date.getMinutes()).padStart(2, '0')}`
}

function formatFullTime(ts: number): string {
  if (!Number.isFinite(ts) || ts <= 0) return '–'
  return new Date(ts).toLocaleString()
}

function TraceStat({ labelKey, value }: { labelKey: MessageKey; value: string }) {
  const t = useT()
  return (
    <div className="flex flex-col gap-1 rounded-md bg-sunken p-3">
      <span className="text-caption text-muted">{t(labelKey)}</span>
      <span className="text-ui font-medium tabular-nums text-fg">{value}</span>
    </div>
  )
}

function TraceChart({
  rows,
  mode,
}: {
  rows: readonly AgentTraceRow[]
  mode: ChartMode
}) {
  const t = useT()
  // rows 为倒序（最新在前）；趋势图按时间升序从左到右排列。
  const ordered = useMemo(() => rows.slice().reverse(), [rows])
  const maxTotal = useMemo(() => {
    let max = 1
    for (const row of ordered) {
      const input = row.inputTokens ?? row.used
      const output = row.outputTokens ?? 0
      max = Math.max(max, input + output)
    }
    return max
  }, [ordered])

  return (
    <div className="flex flex-col gap-3">
      <div
        role="img"
        aria-label={t('agent.trace.chart.title')}
        data-trace-chart={mode}
        className="flex h-40 items-end gap-2 rounded-md bg-sunken px-3 pb-2 pt-4"
      >
        {ordered.map((row, idx) => {
          const runNo = idx + 1
          const input = row.inputTokens ?? row.used
          const output = row.outputTokens ?? 0
          const cacheRatio = Math.max(0, Math.min(1, row.cacheHitRatio ?? 0))
          const tooltip =
            mode === 'tokens'
              ? `#${runNo} · ${row.modelId} · ${t('agent.trace.legend.input')} ${formatTokenCount(input)}${row.outputTokens !== undefined ? ` / ${t('agent.trace.legend.output')} ${formatTokenCount(output)}` : ''}`
              : `#${runNo} · ${row.modelId} · ${formatPercent(row.cacheHitRatio)}`
          const inputPct = Math.max(input > 0 ? 4 : 0, (input / maxTotal) * 100)
          const outputPct = Math.max(output > 0 ? 3 : 0, (output / maxTotal) * 100)
          const cachePct = Math.max(cacheRatio > 0 ? 4 : 0, cacheRatio * 100)
          return (
            <div
              key={row.id}
              title={tooltip}
              data-trace-bar={row.id}
              className="flex h-full min-w-0 flex-1 flex-col items-center justify-end gap-1.5"
            >
              <div className="flex h-full w-full max-w-12 flex-col items-center justify-end">
                {mode === 'tokens' ? (
                  <div className="flex h-full w-full flex-col justify-end gap-0.5">
                    {output > 0 ? (
                      <div
                        className="w-full rounded-t-sm bg-muted/50 transition-[height] duration-[240ms] ease-out"
                        style={{ height: `${outputPct}%` }}
                      />
                    ) : null}
                    <div
                      className={cn(
                        'w-full bg-accent transition-[height] duration-[240ms] ease-out',
                        output > 0 ? 'rounded-b-sm' : 'rounded-sm',
                      )}
                      style={{ height: `${inputPct}%` }}
                    />
                  </div>
                ) : (
                  <div className="flex h-full w-full items-end overflow-hidden rounded-sm bg-control-track">
                    <div
                      className="w-full rounded-sm bg-accent transition-[height] duration-[240ms] ease-out"
                      style={{ height: `${cachePct}%` }}
                    />
                  </div>
                )}
              </div>
              <span className="font-mono text-label tabular-nums text-muted">#{runNo}</span>
            </div>
          )
        })}
      </div>
      {mode === 'tokens' ? (
        <div className="flex items-center gap-4 text-label text-muted">
          <span className="inline-flex items-center gap-1.5">
            <span className="size-2 rounded-xs bg-accent" aria-hidden="true" />
            {t('agent.trace.legend.input')}
          </span>
          <span className="inline-flex items-center gap-1.5">
            <span className="size-2 rounded-xs bg-muted/50" aria-hidden="true" />
            {t('agent.trace.legend.output')}
          </span>
        </div>
      ) : null}
    </div>
  )
}

function TraceRowDetail({ row }: { row: AgentTraceRow }) {
  const t = useT()
  const details: { labelKey: MessageKey; value: string }[] = [
    { labelKey: 'agent.trace.desc.run' as MessageKey, value: row.runId ?? row.id },
    { labelKey: 'agent.trace.desc.model' as MessageKey, value: row.modelId || '–' },
    { labelKey: 'agent.trace.desc.time' as MessageKey, value: formatFullTime(row.at) },
    { labelKey: 'agent.trace.desc.inputTokens' as MessageKey, value: formatTokenCount(row.inputTokens ?? row.used) },
  ]
  if (row.outputTokens !== undefined) {
    details.push({
      labelKey: 'agent.trace.desc.outputTokens' as MessageKey,
      value: formatTokenCount(row.outputTokens),
    })
  }
  if (row.cached !== undefined) {
    details.push({
      labelKey: 'agent.trace.desc.cachedTokens' as MessageKey,
      value: formatTokenCount(row.cached),
    })
  }
  if (row.cacheWriteTokens !== undefined) {
    details.push({
      labelKey: 'agent.trace.desc.cacheWriteTokens' as MessageKey,
      value: formatTokenCount(row.cacheWriteTokens),
    })
  }

  return (
    <div className="grid gap-3 border-t border-line-subtle px-3 py-2.5 lg:grid-cols-2">
      {details.map((detail) => (
        <div key={detail.labelKey} className="flex items-center justify-between gap-3 text-caption">
          <span className="text-muted">{t(detail.labelKey)}</span>
          <span className="truncate font-mono tabular-nums text-fg">{detail.value}</span>
        </div>
      ))}
      <p className="pt-0.5 text-label text-faint lg:col-span-2">{t('agent.trace.segments.empty')}</p>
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
  const [chartMode, setChartMode] = useState<ChartMode>('tokens')
  const [expandedId, setExpandedId] = useState<string | null>(null)

  const totalOutputTokens = useMemo(() => {
    let hasOutput = false
    let sum = 0
    for (const row of rows) {
      if (row.outputTokens !== undefined) {
        hasOutput = true
        sum += row.outputTokens
      }
    }
    return hasOutput ? sum : null
  }, [rows])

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

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <AgentViewHeader titleKey="agent.trace.title" subtitleKey="agent.trace.subtitle" onBack={onBack} />
      <div className="thin-scrollbar min-h-0 flex-1 overflow-y-auto px-4 py-6">
        <div className="mx-auto w-full max-w-[760px] space-y-4">
          <div className="grid grid-cols-2 gap-2 xl:grid-cols-4">
            <TraceStat labelKey="agent.trace.stat.requests" value={String(stats.requests)} />
            <TraceStat labelKey="agent.trace.stat.inputTokens" value={formatTokenCount(stats.totalUsed)} />
            <TraceStat
              labelKey="agent.trace.stat.outputTokens"
              value={totalOutputTokens === null ? '–' : formatTokenCount(totalOutputTokens)}
            />
            <TraceStat labelKey="agent.trace.stats.cache" value={formatPercent(stats.cacheHitRatio)} />
          </div>

          {rows.length > 0 ? (
            <div className="flex flex-col gap-3 rounded-xl border border-line-subtle bg-surface p-4">
              <div className="flex items-center justify-between gap-2">
                <span className="text-caption font-semibold text-fg">{t('agent.trace.chart.title')}</span>
                <Segmented
                  value={chartMode}
                  options={CHART_MODES.map((mode) => ({ value: mode.value, label: t(mode.labelKey) }))}
                  onValueChange={(value) => setChartMode(value === 'cache' ? 'cache' : 'tokens')}
                  aria-label={t('agent.trace.chart.title')}
                />
              </div>
              <TraceChart rows={rows} mode={chartMode} />
            </div>
          ) : null}

          <div className="flex flex-col gap-1.5">
            <span className="text-caption font-semibold text-fg">{t('agent.trace.detail.title')}</span>
            {rows.map((row, index) => {
              const expanded = row.id === expandedId
              const runNo = rows.length - index
              const timeText = formatShortTime(row.at)
              return (
                <div key={row.id} className="flex flex-col rounded-xl border border-line-subtle bg-surface">
                  <button
                    type="button"
                    onClick={() => setExpandedId(expanded ? null : row.id)}
                    className="flex items-center gap-3 px-3 py-2 text-left"
                    aria-expanded={expanded}
                  >
                    <span className="w-7 shrink-0 font-mono text-label tabular-nums text-muted">#{runNo}</span>
                    <span className="min-w-0 flex-1 truncate font-mono text-label text-fg">
                      {row.modelId}
                    </span>
                    {timeText !== '' ? (
                      <span className="hidden shrink-0 font-mono text-label tabular-nums text-faint sm:inline">
                        {timeText}
                      </span>
                    ) : null}
                    <span className="shrink-0 font-mono text-caption tabular-nums text-fg">
                      {t('agent.trace.legend.input')} {formatTokenCount(row.inputTokens ?? row.used)}
                    </span>
                    {row.outputTokens !== undefined ? (
                      <span className="hidden shrink-0 font-mono text-caption tabular-nums text-muted sm:inline">
                        {t('agent.trace.legend.output')} {formatTokenCount(row.outputTokens)}
                      </span>
                    ) : null}
                    <span className="w-12 shrink-0 text-right font-mono text-caption tabular-nums text-fg">
                      {formatPercent(row.cacheHitRatio)}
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
