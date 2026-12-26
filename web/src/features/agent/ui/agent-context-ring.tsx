import { Activity } from 'lucide-react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { cn } from '@/shared/ui/cn'
import { Popover } from '@/shared/ui/popover'
import {
  CONTEXT_PHASE_KEYS,
  contextPhase,
  formatTokenCount,
  ratioOf,
} from '../model/context-usage'
import type { AgentContextUsage, ContextPhase } from '../model/types'

/**
 * 上下文预算环：精简 SVG 进度圆环 + 七档相位 + Popover 明细。
 * 默认态仅呈现干净圆环（无外圈胶囊底盘与内孔遮挡），hover/点击查看完整明细。
 */

const RING_RADIUS = 7.5
const RING_CIRCUMFERENCE = 2 * Math.PI * RING_RADIUS
const MIN_VISIBLE_RATIO = 0.04

const RING_STROKE_VAR: Record<ContextPhase, string> = {
  idle: '--bc-ring-fg',
  unknown: '--bc-ring-fg',
  ok: '--bc-ring-fg',
  watch: '--bc-warning',
  compress: '--bc-danger',
  compacting: '--bc-danger',
  stale: '--bc-ring-fg',
}

const PHASE_TONE: Record<ContextPhase, 'warning' | 'danger' | 'default'> = {
  idle: 'default',
  unknown: 'default',
  ok: 'default',
  watch: 'warning',
  compress: 'danger',
  compacting: 'danger',
  stale: 'default',
}

const PHASE_TONE_CLASS: Record<'warning' | 'danger' | 'default', string> = {
  default: 'bg-line-subtle text-fg-muted',
  warning: 'bg-warning-soft text-warning',
  danger: 'bg-danger-soft text-danger',
}

export interface AgentContextRingProps {
  usage: AgentContextUsage
  onOpenTrace?: () => void
}

export function AgentContextRing({ usage, onOpenTrace }: AgentContextRingProps) {
  const t = useT()
  const phase = contextPhase(usage)
  const ratio = ratioOf(usage)
  const strokeVar = `var(${RING_STROKE_VAR[phase]})`
  const clampedRatio = usage.measured ? Math.max(0, Math.min(1, ratio)) : 0
  const visualRatio = clampedRatio > 0 ? Math.max(MIN_VISIBLE_RATIO, clampedRatio) : 0
  const dashOffset = RING_CIRCUMFERENCE * (1 - visualRatio)

  const ariaLabel = usage.measured
    ? t('agent.ring.aria' as MessageKey, {
        phase: t(CONTEXT_PHASE_KEYS[phase] as MessageKey),
        used: formatTokenCount(usage.used),
        budget: formatTokenCount(usage.budget),
      })
    : t('agent.ring.measured')

  const compacting = phase === 'compacting'
  const dimmed = phase === 'unknown' || phase === 'stale'
  const percent = usage.measured ? Math.round(ratio * 100) : null
  const percentLabel = !usage.measured
    ? null
    : clampedRatio > 0 && percent === 0
      ? '<1%'
      : `${percent}%`

  return (
    <Popover
      width={348}
      ariaLabel={ariaLabel}
      trigger={
        <button
          type="button"
          aria-label={ariaLabel}
          title={ariaLabel}
          data-phase={phase}
          data-agent-context-ring
          className="grid size-7 flex-none place-items-center rounded-full border-0 bg-transparent p-0 text-muted transition-colors duration-[var(--motion-dur-fast)] ease-out hover:bg-control-surface-hover hover:text-fg focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--bc-focus)] data-[state=open]:bg-control-surface-hover data-[state=open]:text-fg"
        >
          <svg
            width={18}
            height={18}
            viewBox="0 0 20 20"
            aria-hidden="true"
            className={cn(
              'block -rotate-90',
              compacting && 'animate-agent-ring-spin',
              dimmed && 'opacity-70',
            )}
          >
            <circle
              cx={10}
              cy={10}
              r={RING_RADIUS}
              fill="none"
              stroke="var(--bc-ring-track)"
              strokeWidth={2.5}
            />
            {clampedRatio > 0 ? (
              <circle
                cx={10}
                cy={10}
                r={RING_RADIUS}
                fill="none"
                stroke={strokeVar}
                strokeWidth={2.5}
                strokeDasharray={RING_CIRCUMFERENCE}
                strokeDashoffset={dashOffset}
                strokeLinecap="round"
                className="transition-[stroke-dashoffset,stroke] duration-[280ms] ease-out"
              />
            ) : null}
          </svg>
        </button>
      }
      className="max-w-[calc(100vw-32px)] p-[14px_15px_12px]"
    >
      <div className="flex flex-col gap-2 text-caption leading-4">
        <span className="block text-label tracking-[0.02em] text-muted">
          {usage.source === 'provider'
            ? t('agent.ring.eyebrow.provider')
            : t('agent.ring.eyebrow.estimate')}
        </span>

        <div className="flex items-start justify-between gap-3">
          <strong className="min-w-0 text-heading font-bold tabular-nums tracking-[-0.015em] text-fg">
            {usage.measured
              ? `${t('agent.ring.used')} ${percentLabel ?? ''}`
              : t(CONTEXT_PHASE_KEYS[phase] as MessageKey)}
          </strong>
          {phase !== 'ok' && usage.measured ? (
            <span
              className={`flex-none rounded-full px-2 py-0.5 text-label leading-tight ${PHASE_TONE_CLASS[PHASE_TONE[phase]]}`}
            >
              {t(CONTEXT_PHASE_KEYS[phase] as MessageKey)}
            </span>
          ) : null}
        </div>

        <div className="mt-1 flex items-baseline gap-1 text-muted">
          <strong className="text-title tracking-[-0.04em] text-fg">{formatTokenCount(usage.used)}</strong>
          <span className="text-ui">/ {formatTokenCount(usage.budget)}</span>
          <em className="ml-auto text-caption not-italic text-muted">
            {t('agent.ring.remaining')} {formatTokenCount(usage.remaining)}
          </em>
        </div>

        <div className="mt-1 flex items-baseline justify-between gap-3 text-label font-semibold text-muted">
          <span>{t('agent.ring.used')}</span>
          <strong className="text-ui tabular-nums text-fg">
            {percentLabel ?? '–'}
          </strong>
        </div>
        <div
          className="h-3 overflow-hidden rounded-full bg-control-track"
          role="progressbar"
          aria-label={t('agent.ring.used')}
          aria-valuemin={0}
          aria-valuemax={100}
          aria-valuenow={percent ?? undefined}
        >
          <div
            className="h-full min-w-1.5 rounded-full bg-accent transition-[width] duration-[240ms] ease-out"
            style={{ width: `${Math.max(0, Math.min(1, ratio)) * 100}%` }}
          />
        </div>

        <div className="mt-1 flex items-center justify-between gap-2.5 border-t border-line-subtle pt-2.5 text-label text-muted">
          <span>
            {usage.source === 'provider'
              ? t('agent.ring.source.provider')
              : t('agent.ring.source.estimate')}
          </span>
          <span className="tabular-nums">
            {t('agent.ring.cacheHit')}{' '}
            {usage.cacheHitRatio === null
              ? t('agent.ring.cache.none')
              : `${Math.round(usage.cacheHitRatio * 1000) / 10}%`}
          </span>
        </div>

        {usage.breakdown.length > 0 ? (
          <ul className="flex flex-col gap-1">
            {usage.breakdown.map((item) => (
              <li key={item.label} className="flex items-center justify-between gap-2 text-label text-muted">
                <span>{item.label}</span>
                <strong className="tabular-nums text-fg">{formatTokenCount(item.tokens)}</strong>
              </li>
            ))}
          </ul>
        ) : null}

        {usage.lastCompaction ? (
          <p className="text-label text-muted">{usage.lastCompaction}</p>
        ) : phase === 'compacting' ? (
          <p className="text-label text-muted">{t('agent.ring.compactedNote')}</p>
        ) : null}

        {!usage.measured ? (
          <p className="text-label text-faint">{t('agent.ring.measured')}</p>
        ) : null}

        {onOpenTrace ? (
          <div className="flex justify-end border-t border-line-subtle pt-1.5">
            <button
              type="button"
              onClick={onOpenTrace}
              className="inline-flex items-center gap-1.5 text-label text-muted hover:text-fg"
            >
              <Activity className="size-3.5" />
              {t('agent.ring.traceLink')}
            </button>
          </div>
        ) : null}
      </div>
    </Popover>
  )
}
