import { CheckCircle2, Circle, Loader2 } from 'lucide-react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Tag, type TagTone } from '@/shared/ui/tag'

/**
 * 执行计划条：done / doing / pending 步骤 + 本轮结束未完成项已停止提示。
 */

export type PlanStepState = 'done' | 'doing' | 'pending'

export interface PlanStep {
  id: string
  label: string
  state: PlanStepState
}

const STATE_TONE: Record<PlanStepState, TagTone> = {
  done: 'success',
  doing: 'info',
  pending: 'default',
}

const STATE_KEY: Record<PlanStepState, string> = {
  done: 'agent.message.plan.done',
  doing: 'agent.message.plan.doing',
  pending: 'agent.message.plan.pending',
}

export function AgentPlanBar({ steps, stopped }: { steps: readonly PlanStep[]; stopped: boolean }) {
  const t = useT()
  if (steps.length === 0 && !stopped) return null

  return (
    <div className="flex flex-col gap-1.5 rounded-md bg-sunken px-3 py-2">
      {steps.map((step) => {
        const Icon = step.state === 'done' ? CheckCircle2 : step.state === 'doing' ? Loader2 : Circle
        return (
          <div key={step.id} className="flex items-center gap-2">
            <Icon className="size-3.5 text-muted" />
            <span className="min-w-0 flex-1 truncate text-ui text-fg">{step.label}</span>
            <Tag tone={STATE_TONE[step.state]}>{t(STATE_KEY[step.state] as MessageKey)}</Tag>
          </div>
        )
      })}
      {stopped ? (
        <span className="text-caption text-warning">{t('agent.message.plan.stopped')}</span>
      ) : null}
    </div>
  )
}
