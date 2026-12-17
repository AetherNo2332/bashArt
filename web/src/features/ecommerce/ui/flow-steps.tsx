import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { cn } from '@/shared/ui/cn'
import type { EcommerceFlowStepId } from '../model/types'

const STEP_KEYS: Record<EcommerceFlowStepId, MessageKey> = {
  material: 'ecommerce.flow.material',
  direction: 'ecommerce.flow.direction',
  plan: 'ecommerce.flow.plan',
  generate: 'ecommerce.flow.generate',
  deliver: 'ecommerce.flow.deliver',
}

/** 流程步骤指示器：done / current / todo 三态圆点 + 标签。 */
export function FlowSteps(props: { steps: readonly EcommerceFlowStepId[]; current: number }) {
  const t = useT()
  const { steps, current } = props

  return (
    <ol className="flex flex-wrap items-center gap-3">
      {steps.map((step, index) => {
        const status = index < current ? 'done' : index === current ? 'current' : 'todo'
        return (
          <li key={step} className="flex items-center gap-1.5">
            <span
              aria-current={status === 'current' ? 'step' : undefined}
              className={cn(
                'size-2 rounded-full',
                status === 'done' && 'bg-control-track',
                status === 'current' && 'bg-accent',
                status === 'todo' && 'bg-line-strong',
              )}
            />
            <span
              className={cn(
                'text-caption',
                status === 'current' && 'font-semibold text-fg',
                status === 'done' && 'text-muted',
                status === 'todo' && 'text-faint',
              )}
            >
              {t(STEP_KEYS[step]!)}
            </span>
          </li>
        )
      })}
    </ol>
  )
}
