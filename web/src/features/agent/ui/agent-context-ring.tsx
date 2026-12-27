import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { cn } from '@/shared/ui/cn'
import { Popover } from '@/shared/ui/popover'
import {
  CONTEXT_PHASE_KEYS,
  contextPhase,
  formatTokenCount,
  ratioOf,
  type ContextPhase,
} from '../model/context-usage'
import type { AgentContextUsage } from '../model/types'

/**
 * 上下文预算环：精简 SVG 进度圆环 + 极简居中三行 Popover。
 * 默认态仅呈现干净圆环（无外圈胶囊底盘与内孔遮挡），点击查看当前窗口占比与 Token 用量。
 * 估算态不画比例弧、不展示百分比；compacting 只跟随真实运行状态并旋转圆环。
 */

const RING_RADIUS = 7.5
const RING_CIRCUMFERENCE = 2 * Math.PI * RING_RADIUS
const MIN_VISIBLE_RATIO = 0.04

const RING_STROKE_VAR: Record<ContextPhase, string> = {
  idle: '--bc-ring-fg',
  unknown: '--bc-ring-fg',
  estimated: '--bc-ring-fg',
  ok: '--bc-ring-fg',
  watch: '--bc-warning',
  compress: '--bc-danger',
  compacting: '--bc-danger',
  stale: '--bc-ring-fg',
}

export interface AgentContextRingProps {
  usage: AgentContextUsage
  /** 真实运行状态（conversation.runStatus === 'compacting'）；不从用量比例推导。 */
  compacting?: boolean
  onOpenTrace?: () => void
}

export function AgentContextRing({ usage, compacting = false }: AgentContextRingProps) {
  const t = useT()
  const phase = contextPhase(usage, { compacting })
  const estimated = phase === 'estimated'
  const spinning = phase === 'compacting'
  const ratio = ratioOf(usage)
  const strokeVar = `var(${RING_STROKE_VAR[phase]})`
  const clampedRatio = usage.measured ? Math.max(0, Math.min(1, ratio)) : 0
  const visualRatio = clampedRatio > 0 ? Math.max(MIN_VISIBLE_RATIO, clampedRatio) : 0
  const dashOffset = RING_CIRCUMFERENCE * (1 - visualRatio)
  // 估算态不画占用比例弧：比例来自压缩后的本地估算，画成进度环会被误读为精确占用百分比。
  const showProgressArc = usage.measured && !estimated && clampedRatio > 0

  const ariaLabel = !usage.measured
    ? t('agent.ring.measured')
    : estimated
      ? t('agent.ring.ariaEstimated' as MessageKey, {
          used: formatTokenCount(usage.used),
          budget: formatTokenCount(usage.budget),
        })
      : t('agent.ring.aria' as MessageKey, {
          phase: t(CONTEXT_PHASE_KEYS[phase] as MessageKey),
          used: formatTokenCount(usage.used),
          budget: formatTokenCount(usage.budget),
        })

  const dimmed = phase === 'unknown' || phase === 'stale' || estimated
  const percent = usage.measured ? Math.round(ratio * 100) : null
  const isTinyNonZero = usage.measured && clampedRatio > 0 && percent === 0
  const usedPct = isTinyNonZero ? '<1%' : `${percent ?? 0}%`
  const remainingPct = isTinyNonZero ? '>99%' : `${Math.max(0, 100 - (percent ?? 0))}%`

  return (
    <Popover
      side="top"
      align="center"
      sideOffset={8}
      ariaLabel={ariaLabel}
      trigger={
        <button
          type="button"
          aria-label={ariaLabel}
          title={ariaLabel}
          data-phase={phase}
          data-agent-context-ring
          aria-busy={spinning || undefined}
          className="grid size-7 flex-none place-items-center rounded-full border-0 bg-transparent p-0 text-muted transition-colors duration-[var(--motion-dur-fast)] ease-out hover:bg-control-surface-hover hover:text-fg focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--bc-focus)] data-[state=open]:bg-control-surface-hover data-[state=open]:text-fg"
        >
          <svg
            width={18}
            height={18}
            viewBox="0 0 20 20"
            aria-hidden="true"
            className={cn(
              'block -rotate-90',
              spinning && 'animate-agent-ring-spin',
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
            {estimated ? (
              <circle
                cx={10}
                cy={10}
                r={RING_RADIUS}
                fill="none"
                stroke={strokeVar}
                strokeWidth={2.5}
                strokeDasharray="2 3"
                strokeLinecap="round"
                data-ring-estimated=""
              />
            ) : showProgressArc ? (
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
                data-ring-progress=""
                className="transition-[stroke-dashoffset,stroke] duration-[280ms] ease-out"
              />
            ) : null}
          </svg>
        </button>
      }
      className="w-auto max-w-[calc(100vw-32px)] px-4 py-2.5"
    >
      <div className="flex flex-col items-center gap-0.5 whitespace-nowrap text-center leading-5">
        <span className="text-caption text-muted">{t('agent.ring.windowTitle' as MessageKey)}</span>
        {estimated ? (
          <>
            <span className="text-ui font-medium text-fg" data-ring-estimated-title="">
              {t('agent.ring.estimatedTitle' as MessageKey)}
            </span>
            <span className="text-ui tabular-nums text-fg-muted">
              {t('agent.ring.estimatedTokens' as MessageKey, {
                used: formatTokenCount(usage.used),
                budget: formatTokenCount(usage.budget),
              })}
            </span>
            <span className="text-label text-faint">{t('agent.ring.estimatedNote' as MessageKey)}</span>
          </>
        ) : usage.measured ? (
          <>
            {spinning ? (
              <span className="text-label font-medium text-accent">
                {t('agent.ring.phase.compacting' as MessageKey)}
              </span>
            ) : null}
            <span className="text-ui font-medium tabular-nums text-fg">
              {t('agent.ring.windowUsage' as MessageKey, { usedPct, remainingPct })}
            </span>
            <span className="text-ui tabular-nums text-fg-muted">
              {t('agent.ring.windowTokens' as MessageKey, {
                used: formatTokenCount(usage.used),
                budget: formatTokenCount(usage.budget),
              })}
            </span>
          </>
        ) : (
          <span className="text-ui font-medium text-fg">
            {t(CONTEXT_PHASE_KEYS[phase] as MessageKey)}
          </span>
        )}
      </div>
    </Popover>
  )
}
