import type { MessageKey } from '@/i18n/index'
import { useT } from '@/i18n/react'
import { cn } from '@/shared/ui/cn'
import type { TaskFailure } from '../model/errors'
import { formatCredits } from '../model/format'
import type { TaskCancelResult, TaskRetryGateResult } from '../model/ports'
import { TaskErrorBanner } from './error-banner'

export interface TaskActionFeedbackProps {
  lastError: TaskFailure | null
  lastRetry: TaskRetryGateResult | null
  lastCancel: TaskCancelResult | null
  className?: string
}

/**
 * 写动作回执：取消回执按 Handle 区分“已取消 / 已请求取消”；
 * 重试只展示授权门禁结果与“不改变状态 / 金额”的说明，不渲染成重跑成功。
 */
export function TaskActionFeedback(props: TaskActionFeedbackProps) {
  const t = useT()
  const { lastError, lastRetry, lastCancel, className } = props
  if (lastError === null && lastRetry === null && lastCancel === null) return null

  const cancelKey: MessageKey =
    lastCancel === null
      ? 'tasks.action.cancelAccepted'
      : lastCancel.status === 'cancelled'
        ? 'tasks.action.cancelCompleted'
        : lastCancel.cancelRequested
          ? 'tasks.action.cancelRequested'
          : 'tasks.action.cancelAccepted'

  return (
    <div className={cn('flex flex-col gap-2', className)}>
      {lastError !== null ? <TaskErrorBanner failure={lastError} /> : null}
      {lastRetry !== null ? (
        <div
          role="status"
          className="flex flex-col gap-1 rounded-md border border-line bg-sunken p-3"
        >
          <p className="text-ui font-medium text-fg">
            {t('tasks.action.retryGatePassed', {
              orderId: lastRetry.orderId || '—',
              credits: formatCredits(lastRetry.maxChargeCredits) || '0',
            })}
          </p>
          <p className="text-caption text-muted">{t('tasks.action.retryGateNote')}</p>
        </div>
      ) : null}
      {lastCancel !== null ? (
        <div role="status" className="rounded-md border border-line bg-sunken p-3">
          <p className="text-ui font-medium text-fg">{t(cancelKey)}</p>
        </div>
      ) : null}
    </div>
  )
}
