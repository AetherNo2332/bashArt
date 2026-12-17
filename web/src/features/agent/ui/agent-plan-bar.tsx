import { useState } from 'react'
import { CheckCircle2, ChevronDown, CircleAlert, CircleDot, ListChecks, Loader2 } from 'lucide-react'
import { useT } from '@/i18n/react'
import type { PlanStep, PlanStepState } from '../model/types'

/**
 * 执行计划条：可折叠头部（标题 + done/total 计数 + 终态提示）+ 限高步骤列表。
 * 步骤状态视觉：done 划线弱化、doing 旋转、pending 圆点、终态未完成告警弱化。
 */

export type { PlanStep, PlanStepState }

const STATE_ICON: Record<PlanStepState, typeof CircleDot> = {
  done: CheckCircle2,
  doing: Loader2,
  pending: CircleDot,
}

interface AgentPlanBarProps {
  steps: readonly PlanStep[]
  stopped: boolean
}

export function AgentPlanBar({ steps, stopped }: AgentPlanBarProps) {
  const t = useT()
  const [expanded, setExpanded] = useState(true)

  if (steps.length === 0 && !stopped) return null

  const doneCount = steps.filter((step) => step.state === 'done').length
  const terminal = stopped && doneCount < steps.length

  return (
    <div className="flex flex-col gap-1.5 rounded-xl bg-control-surface px-3 py-2">
      <button
        type="button"
        aria-expanded={expanded}
        onClick={() => setExpanded((value) => !value)}
        className="flex w-full items-center gap-2 px-1 py-1.5 text-left text-caption"
      >
        <ListChecks className={`size-3.5 shrink-0 ${terminal ? 'text-muted' : doneCount === steps.length ? 'text-success' : 'text-muted'}`} />
        <span className="whitespace-nowrap font-semibold text-fg">{t('agent.message.plan.title')}</span>
        <span className="text-label tabular-nums text-muted">
          {doneCount}/{steps.length}
        </span>
        {terminal ? (
          <span className="min-w-0 flex-1 text-label text-warning">{t('agent.message.plan.stopped')}</span>
        ) : null}
        <span className="min-w-0 flex-1" />
        <span className="shrink-0 text-label text-muted">
          {expanded ? t('agent.message.plan.collapse') : t('agent.message.plan.expand')}
        </span>
        <ChevronDown className={`size-3.5 shrink-0 opacity-50 text-faint transition-transform ${expanded ? 'rotate-180' : ''}`} />
      </button>

      {expanded ? (
        <ul className="flex max-h-40 flex-col gap-1 overflow-y-auto px-1 pb-1">
          {steps.map((step) => {
            const Icon = STATE_ICON[step.state]
            const terminalItem = stopped && step.state !== 'done'
            return (
              <li key={step.id} className="flex min-w-0 items-start gap-1.5 text-caption">
                <Icon
                  className={`mt-[3px] size-3 shrink-0 ${
                    step.state === 'done'
                      ? 'text-success'
                      : step.state === 'doing'
                        ? 'animate-spin text-info'
                        : terminalItem
                          ? 'text-muted'
                          : 'text-muted'
                  }`}
                />
                <span
                  className={`min-w-0 flex-1 break-words ${
                    step.state === 'done'
                      ? 'line-through text-muted'
                      : terminalItem
                        ? 'text-muted'
                        : 'text-fg'
                  }`}
                >
                  {step.label}
                </span>
                {terminalItem ? <CircleAlert className="size-3 mt-[3px] shrink-0 text-muted" /> : null}
              </li>
            )
          })}
        </ul>
      ) : null}
    </div>
  )
}
