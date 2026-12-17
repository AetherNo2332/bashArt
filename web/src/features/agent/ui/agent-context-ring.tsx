import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Popover } from '@/shared/ui/popover'
import {
  CONTEXT_PHASE_KEYS,
  contextPhase,
  contextRingDeg,
  formatTokenCount,
  ratioOf,
} from '../model/context-usage'
import type { AgentContextUsage } from '../model/types'

/**
 * 上下文预算环：conic-gradient 环 + 七档相位 + Popover 明细。
 * 未实测时显示"尚未测量"占位；比例 → 角度 / 相位纯投影在 model/context-usage。
 */

export function AgentContextRing({ usage }: { usage: AgentContextUsage }) {
  const t = useT()
  const phase = contextPhase(usage)
  const ratio = ratioOf(usage)
  const deg = contextRingDeg(ratio)

  const ariaLabel = usage.measured
    ? t('agent.ring.aria' as MessageKey, {
        phase: t(CONTEXT_PHASE_KEYS[phase] as MessageKey),
        used: formatTokenCount(usage.used),
        budget: formatTokenCount(usage.budget),
      })
    : t('agent.ring.measured')

  return (
    <Popover
      ariaLabel={ariaLabel}
      trigger={
        <button
          type="button"
          role="button"
          aria-label={ariaLabel}
          data-agent-context-ring
          className="relative inline-flex size-9 items-center justify-center rounded-full"
          style={{ background: `conic-gradient(var(--bc-accent) ${deg}deg, var(--bc-sunken) 0deg)` }}
        >
          <span className="flex size-6 items-center justify-center rounded-full bg-raised text-caption font-medium text-fg">
            {usage.measured ? `${Math.round(ratio * 100)}` : '–'}
          </span>
        </button>
      }
    >
      <div className="flex w-56 flex-col gap-2">
        <div className="flex items-center justify-between text-ui text-fg">
          <span>{t('agent.ring.used')}</span>
          <span className="font-mono">{formatTokenCount(usage.used)}</span>
        </div>
        <div className="flex items-center justify-between text-ui text-fg">
          <span>{t('agent.ring.budget')}</span>
          <span className="font-mono">{formatTokenCount(usage.budget)}</span>
        </div>
        <div className="flex items-center justify-between text-ui text-muted">
          <span>{t('agent.ring.remaining')}</span>
          <span className="font-mono">{formatTokenCount(usage.remaining)}</span>
        </div>
        <div className="h-1.5 overflow-hidden rounded-full bg-sunken">
          <div
            className="h-full rounded-full bg-accent"
            style={{ width: `${Math.round(ratio * 100)}%` }}
            role="progressbar"
            aria-valuenow={Math.round(ratio * 100)}
          />
        </div>
        <div className="flex items-center justify-between text-caption text-muted">
          <span>{t('agent.ring.cacheHit')}</span>
          <span className="font-mono">
            {usage.cacheHitRatio === null ? '–' : `${Math.round(usage.cacheHitRatio * 100)}%`}
          </span>
        </div>
        {usage.breakdown.length > 0 ? (
          <div className="flex flex-col gap-1 border-t border-line-subtle pt-2">
            <span className="text-caption text-faint">{t('agent.ring.breakdown')}</span>
            {usage.breakdown.map((item) => (
              <div key={item.label} className="flex items-center justify-between text-caption text-muted">
                <span>{item.label}</span>
                <span className="font-mono">{formatTokenCount(item.tokens)}</span>
              </div>
            ))}
          </div>
        ) : null}
        {!usage.measured ? (
          <span className="text-caption text-faint">{t('agent.ring.measured')}</span>
        ) : null}
      </div>
    </Popover>
  )
}
