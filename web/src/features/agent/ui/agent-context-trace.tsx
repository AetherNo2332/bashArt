import { useMemo, useState } from 'react'
import { Activity, ChevronDown } from 'lucide-react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Segmented } from '@/shared/ui/segmented'
import { cn } from '@/shared/ui/cn'
import { formatTokenCount } from '../model/context-usage'
import type {
  AgentTraceRow,
  AgentTraceStats,
  AgentUsageBreakdown,
  AgentUsageBucket,
} from '../model/types'
import { AgentViewHeader } from './agent-view-header'

/**
 * 上下文轨迹视图（运行级累计口径 `scope: 'run_total'`）：
 * 只展示后端真实持久化的运行轮次、输入/输出 Token、缓存命中/写入、模型与时间；
 * 新数据带 `usageBreakdown` 时另展示会话 / 压缩分项与“可统计输入”；
 * 不渲染尚未采集的单步拆分 / 字节数 / 锚点增量占位空字段。
 *
 * 缓存命中率口径：`null` / 缺值 / 可统计输入为 0 都是未知，不是 0%；
 * 只有明确上报的 0 才显示 0%，未知行不画命中率柱。
 */

type ChartMode = 'tokens' | 'cache'

const CHART_MODES: readonly { value: ChartMode; labelKey: MessageKey }[] = [
  { value: 'tokens', labelKey: 'agent.trace.chart.tokens' as MessageKey },
  { value: 'cache', labelKey: 'agent.trace.chart.cache' as MessageKey },
]

function formatPercent(value: number | null | undefined, unknown: string): string {
  if (value === null || value === undefined || !Number.isFinite(value)) return unknown
  const rounded = Math.round(value * 1000) / 10
  return `${rounded}%`
}

function finiteRatio(value: number | null | undefined): number | null {
  return typeof value === 'number' && Number.isFinite(value) ? value : null
}

function bucketCacheHitRatio(bucket: AgentUsageBucket): number | null {
  if (bucket.cacheCountableInputTokens <= 0 || bucket.cached === undefined) return null
  return bucket.cached / bucket.cacheCountableInputTokens
}

/** 与后端 `breakdownCacheHitRatio` 同口径：只把“可统计输入 > 0 且上报了 cached”的桶计入分母。 */
function breakdownCacheSummary(breakdown: AgentUsageBreakdown): {
  countableInputTokens: number
  hitRatio: number | null
} {
  let countableInputTokens = 0
  let denominatorInputTokens = 0
  let cachedTokens = 0
  for (const bucket of [breakdown.chat, breakdown.compaction]) {
    countableInputTokens += bucket.cacheCountableInputTokens
    if (bucket.cacheCountableInputTokens > 0 && bucket.cached !== undefined) {
      denominatorInputTokens += bucket.cacheCountableInputTokens
      cachedTokens += bucket.cached
    }
  }
  return {
    countableInputTokens,
    hitRatio: denominatorInputTokens > 0 ? cachedTokens / denominatorInputTokens : null,
  }
}

/** 行级命中率：有分项时以可统计输入为准（分母 0 → 未知，哪怕 cached / cacheHitRatio 写的是 0）；旧行看 cacheHitRatio，缺值未知。 */
function rowCacheHitRatio(row: AgentTraceRow): number | null {
  if (row.usageBreakdown !== undefined) return breakdownCacheSummary(row.usageBreakdown).hitRatio
  return finiteRatio(row.cacheHitRatio)
}

/** 汇总命中率：有分项时按分项口径；旧数据无分项时看 stats.cacheHitRatio，null / 缺省未知。 */
function statsCacheHitRatio(stats: AgentTraceStats): number | null {
  if (stats.usageBreakdown !== undefined) return breakdownCacheSummary(stats.usageBreakdown).hitRatio
  return finiteRatio(stats.cacheHitRatio)
}

/** 汇总可统计输入：只有新数据带分项时才知道；旧数据缺失 → null（未知，不伪造 0）。 */
function statsCountableInput(stats: AgentTraceStats): number | null {
  if (stats.usageBreakdown === undefined) return null
  return breakdownCacheSummary(stats.usageBreakdown).countableInputTokens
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

function TraceStat({
  labelKey,
  value,
  title,
}: {
  labelKey: MessageKey
  value: string
  title?: string
}) {
  const t = useT()
  return (
    <div className="flex flex-col gap-1 rounded-md bg-sunken p-3">
      <span className="text-caption text-muted">{t(labelKey)}</span>
      <span className="text-ui font-medium tabular-nums text-fg" title={title}>
        {value}
      </span>
    </div>
  )
}

function UsageBucketCard({
  purpose,
  bucket,
}: {
  purpose: 'chat' | 'compaction'
  bucket: AgentUsageBucket
}) {
  const t = useT()
  const unknownText = (() => t('agent.trace.unknown' as MessageKey))()
  const fields: { labelKey: MessageKey; value: string }[] = [
    { labelKey: 'agent.trace.breakdown.steps' as MessageKey, value: String(bucket.steps) },
    { labelKey: 'agent.trace.breakdown.input' as MessageKey, value: formatTokenCount(bucket.inputTokens) },
    { labelKey: 'agent.trace.breakdown.output' as MessageKey, value: formatTokenCount(bucket.outputTokens) },
  ]
  if (bucket.cached !== undefined) {
    fields.push({
      labelKey: 'agent.trace.desc.cachedTokens' as MessageKey,
      value: formatTokenCount(bucket.cached),
    })
  }
  if (bucket.cacheWriteTokens !== undefined) {
    fields.push({
      labelKey: 'agent.trace.desc.cacheWriteTokens' as MessageKey,
      value: formatTokenCount(bucket.cacheWriteTokens),
    })
  }
  fields.push({
    labelKey: 'agent.trace.breakdown.countableInput' as MessageKey,
    value:
      bucket.cacheCountableInputTokens > 0
        ? formatTokenCount(bucket.cacheCountableInputTokens)
        : unknownText,
  })
  fields.push({
    labelKey: 'agent.trace.breakdown.cacheHit' as MessageKey,
    value: formatPercent(bucketCacheHitRatio(bucket), unknownText),
  })

  return (
    <div
      data-trace-breakdown-bucket={purpose}
      className="flex flex-col gap-1.5 rounded-md bg-sunken p-3"
    >
      <span className="text-caption font-semibold text-fg">
        {t(
          purpose === 'chat'
            ? ('agent.trace.breakdown.chat' as MessageKey)
            : ('agent.trace.breakdown.compaction' as MessageKey),
        )}
      </span>
      <dl className="grid gap-1 sm:grid-cols-2 sm:gap-x-4">
        {fields.map((field) => (
          <div key={field.labelKey} className="flex items-center justify-between gap-2 text-caption">
            <dt className="text-muted">{t(field.labelKey)}</dt>
            <dd className="font-mono tabular-nums text-fg">{field.value}</dd>
          </div>
        ))}
      </dl>
    </div>
  )
}

function UsageBreakdownGrid({ breakdown }: { breakdown: AgentUsageBreakdown }) {
  return (
    <div className="grid gap-2 lg:grid-cols-2" data-trace-usage-breakdown="">
      <UsageBucketCard purpose="chat" bucket={breakdown.chat} />
      <UsageBucketCard purpose="compaction" bucket={breakdown.compaction} />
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
  const unknownText = (() => t('agent.trace.unknown' as MessageKey))()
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
          const rawCacheRatio = rowCacheHitRatio(row)
          const cacheKnown = rawCacheRatio !== null
          const cacheRatio = cacheKnown ? Math.max(0, Math.min(1, rawCacheRatio)) : 0
          const tooltip =
            mode === 'tokens'
              ? `#${runNo} · ${row.modelId} · ${t('agent.trace.legend.input')} ${formatTokenCount(input)}${row.outputTokens !== undefined ? ` / ${t('agent.trace.legend.output')} ${formatTokenCount(output)}` : ''}`
              : `#${runNo} · ${row.modelId} · ${formatPercent(rawCacheRatio, unknownText)}`
          const inputPct = Math.max(input > 0 ? 4 : 0, (input / maxTotal) * 100)
          const outputPct = Math.max(output > 0 ? 3 : 0, (output / maxTotal) * 100)
          const cachePct = cacheKnown ? Math.max(cacheRatio > 0 ? 4 : 0, cacheRatio * 100) : 0
          return (
            <div
              key={row.id}
              title={tooltip}
              data-trace-bar={row.id}
              data-trace-cache-known={mode === 'cache' ? (cacheKnown ? 'true' : 'false') : undefined}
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
                  <div
                    className="relative flex h-full w-full items-end overflow-hidden rounded-sm bg-control-track"
                    data-trace-cache-track={row.id}
                  >
                    {cacheKnown ? (
                      <div
                        data-trace-cache-fill=""
                        className="w-full rounded-sm bg-accent transition-[height] duration-[240ms] ease-out"
                        style={{ height: `${cachePct}%` }}
                      />
                    ) : (
                      // 未知命中率不画柱：空轨道 + 未知标记，不能把缺值画成 0%。
                      <span
                        aria-hidden="true"
                        className="absolute inset-0 grid place-items-center font-mono text-label text-faint"
                      >
                        –
                      </span>
                    )}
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
      {row.usageBreakdown !== undefined ? (
        <div className="flex flex-col gap-2 lg:col-span-2" data-trace-breakdown="row">
          <span className="text-caption font-semibold text-fg">{t('agent.trace.breakdown.title')}</span>
          <UsageBreakdownGrid breakdown={row.usageBreakdown} />
        </div>
      ) : null}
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
  const unknownText = (() => t('agent.trace.unknown' as MessageKey))()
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
  const countableInput = statsCountableInput(stats)
  const cacheRate = statsCacheHitRatio(stats)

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
          <div className="grid grid-cols-2 gap-2 sm:grid-cols-3 xl:grid-cols-5">
            <TraceStat labelKey="agent.trace.stat.requests" value={String(stats.requests)} />
            <TraceStat labelKey="agent.trace.stat.inputTokens" value={formatTokenCount(stats.totalUsed)} />
            <TraceStat
              labelKey="agent.trace.stat.outputTokens"
              value={totalOutputTokens === null ? '–' : formatTokenCount(totalOutputTokens)}
            />
            <TraceStat
              labelKey="agent.trace.stat.countableInput"
              value={countableInput === null || countableInput <= 0 ? unknownText : formatTokenCount(countableInput)}
              title={t('agent.trace.breakdown.hint')}
            />
            <TraceStat labelKey="agent.trace.stats.cache" value={formatPercent(cacheRate, unknownText)} />
          </div>

          {stats.usageBreakdown !== undefined ? (
            <section
              className="flex flex-col gap-2 rounded-xl border border-line-subtle bg-surface p-4"
              data-trace-breakdown="stats"
            >
              <div className="flex flex-wrap items-baseline justify-between gap-2">
                <span className="text-caption font-semibold text-fg">{t('agent.trace.breakdown.title')}</span>
                <span className="text-label text-faint">{t('agent.trace.breakdown.hint')}</span>
              </div>
              <UsageBreakdownGrid breakdown={stats.usageBreakdown} />
            </section>
          ) : null}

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
                    <span className="shrink-0 whitespace-nowrap text-right font-mono text-caption tabular-nums text-fg">
                      {formatPercent(rowCacheHitRatio(row), unknownText)}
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
