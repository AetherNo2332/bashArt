import { useT } from '@/i18n/react'
import { cn } from '@/shared/ui/cn'
import type { OverviewDailyPoint } from '../model/overview'

export type OverviewTrendMetric = 'usage' | 'quality' | 'latency'

const WIDTH = 760
const HEIGHT = 252
const PAD_LEFT = 46
const PAD_RIGHT = 14
const PAD_TOP = 14
const PAD_BOTTOM = 30
const PLOT_W = WIDTH - PAD_LEFT - PAD_RIGHT
const PLOT_H = HEIGHT - PAD_TOP - PAD_BOTTOM

function niceMax(value: number): number {
  if (!Number.isFinite(value) || value <= 0) return 1
  const power = Math.pow(10, Math.floor(Math.log10(value)))
  const normalized = value / power
  const step = normalized <= 1 ? 1 : normalized <= 2 ? 2 : normalized <= 5 ? 5 : 10
  return step * power
}

function compact(value: number): string {
  if (value >= 1_000_000) return `${(value / 1_000_000).toFixed(1)}m`
  if (value >= 1000) return `${(value / 1000).toFixed(value % 1000 === 0 ? 0 : 1)}k`
  return value % 1 === 0 ? String(value) : value.toFixed(1)
}

function axisLabel(value: number, metric: OverviewTrendMetric): string {
  if (metric === 'quality') return `${Math.round(value)}%`
  if (metric === 'latency') return `${compact(value)}s`
  return compact(value)
}

/**
 * 运行总览趋势图（纯 SVG，无新图表依赖）：
 * 用量 = 请求总量 + 成功请求；质量 = 成功率；耗时 = 平均响应耗时。
 * 数据来自 `useOverviewDashboard` 的按日真实聚合。
 */
export function OverviewTrendChart(props: { points: OverviewDailyPoint[]; metric: OverviewTrendMetric }) {
  const t = useT()
  const { points, metric } = props
  const n = points.length
  const requestValues = points.map((point) => point.requests)
  const successValues = points.map((point) => point.succeeded)
  const rateValues = points.map((point) => (point.requests > 0 ? (point.succeeded / point.requests) * 100 : 0))
  const latencyValues = points.map((point) => (point.avgLatencyMs === null ? 0 : point.avgLatencyMs / 1000))

  const primaryValues = metric === 'usage' ? requestValues : metric === 'quality' ? rateValues : latencyValues
  const secondaryValues = metric === 'usage' ? successValues : null
  const maxValue =
    metric === 'quality'
      ? 100
      : niceMax(Math.max(1, ...primaryValues, ...(secondaryValues ?? [])))
  const ticks = [0, 0.25, 0.5, 0.75, 1].map((ratio) => maxValue * ratio)

  const xFor = (index: number) => (n <= 1 ? PAD_LEFT + PLOT_W / 2 : PAD_LEFT + (index / (n - 1)) * PLOT_W)
  const yFor = (value: number) => PAD_TOP + PLOT_H - (Math.min(maxValue, Math.max(0, value)) / maxValue) * PLOT_H

  const pathFor = (values: number[]) =>
    values.map((value, index) => `${index === 0 ? 'M' : 'L'} ${xFor(index).toFixed(1)} ${yFor(value).toFixed(1)}`).join(' ')

  const primaryPath = pathFor(primaryValues)
  const secondaryPath = secondaryValues === null ? null : pathFor(secondaryValues)
  const areaPath =
    n > 0
      ? `${primaryPath} L ${xFor(n - 1).toFixed(1)} ${(PAD_TOP + PLOT_H).toFixed(1)} L ${xFor(0).toFixed(1)} ${(PAD_TOP + PLOT_H).toFixed(1)} Z`
      : ''

  const labelIndices: number[] = []
  if (n <= 8) {
    for (let index = 0; index < n; index++) labelIndices.push(index)
  } else {
    const count = 6
    for (let step = 0; step < count; step++) {
      const index = Math.round((step * (n - 1)) / (count - 1))
      if (!labelIndices.includes(index)) labelIndices.push(index)
    }
  }

  const primaryLabel =
    metric === 'usage'
      ? t('admin.overview.trend.series.requests')
      : metric === 'quality'
        ? t('admin.overview.trend.series.successRate')
        : t('admin.overview.trend.series.avgLatency')
  const primaryColor = metric === 'quality' ? 'text-info' : 'text-success'
  const pointTitle = (index: number): string => {
    const point = points[index]
    if (point === undefined) return ''
    const clock = point.date.slice(5)
    if (metric === 'quality') return `${clock} · ${rateValues[index]?.toFixed(1) ?? '0'}%`
    if (metric === 'latency') return `${clock} · ${latencyValues[index]?.toFixed(1) ?? '0'}s`
    return `${clock} · ${point.requests} / ${point.succeeded}`
  }

  return (
    <div data-overview-trend-chart className="w-full">
      <svg
        viewBox={`0 0 ${WIDTH} ${HEIGHT}`}
        className="block h-auto w-full"
        role="img"
        aria-label={t('admin.overview.trend.aria')}
      >
        <g className="text-line-subtle" fill="none" stroke="currentColor" strokeWidth="1">
          {ticks.map((tick) => (
            <line key={tick} x1={PAD_LEFT} x2={WIDTH - PAD_RIGHT} y1={yFor(tick)} y2={yFor(tick)} />
          ))}
        </g>
        <g className="text-caption" fill="var(--bc-fg-faint)">
          {ticks.map((tick) => (
            <text key={tick} x={PAD_LEFT - 8} y={yFor(tick) + 4} textAnchor="end">
              {axisLabel(tick, metric)}
            </text>
          ))}
          {labelIndices.map((index) => {
            const point = points[index]
            if (point === undefined) return null
            return (
              <text
                key={point.date}
                x={xFor(index)}
                y={HEIGHT - 8}
                textAnchor={index === 0 ? 'start' : index === n - 1 ? 'end' : 'middle'}
              >
                {point.date.slice(5)}
              </text>
            )
          })}
        </g>

        <g className={primaryColor}>
          <path d={areaPath} fill="currentColor" stroke="none" opacity="0.1" />
          <path d={primaryPath} fill="none" stroke="currentColor" strokeWidth="2" strokeLinejoin="round" strokeLinecap="round" />
          {n <= 31
            ? primaryValues.map((value, index) => (
                <circle key={`p-${points[index]?.date ?? index}`} cx={xFor(index)} cy={yFor(value)} r="2.6" fill="var(--bc-raised)" stroke="currentColor" strokeWidth="1.5">
                  <title>{pointTitle(index)}</title>
                </circle>
              ))
            : null}
        </g>

        {secondaryValues !== null && secondaryPath !== null ? (
          <g className="text-faint">
            <path d={secondaryPath} fill="none" stroke="currentColor" strokeWidth="1.5" strokeDasharray="3 4" strokeLinecap="round" />
            {n <= 31
              ? secondaryValues.map((value, index) => (
                  <circle key={`s-${points[index]?.date ?? index}`} cx={xFor(index)} cy={yFor(value)} r="2" fill="currentColor" opacity="0.7" />
                ))
              : null}
          </g>
        ) : null}
      </svg>

      <div className="mt-3 flex flex-wrap items-center gap-x-5 gap-y-1 text-caption text-muted">
        <span className="inline-flex items-center gap-2">
          <span className={cn('inline-block h-0.5 w-4 rounded-full', metric === 'quality' ? 'bg-info' : 'bg-success')} aria-hidden />
          {primaryLabel}
        </span>
        {metric === 'usage' ? (
          <span className="inline-flex items-center gap-2">
            <span className="inline-block h-0.5 w-4 rounded-full border-t border-dashed border-faint" aria-hidden />
            {t('admin.overview.trend.series.succeeded')}
          </span>
        ) : null}
      </div>
    </div>
  )
}
