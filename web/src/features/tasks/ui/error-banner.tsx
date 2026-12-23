import { useT } from '@/i18n/react'
import { cn } from '@/shared/ui/cn'
import type { TaskFailure } from '../model/errors'
import { TASK_LABEL_KEYS } from '../model/labels'

export interface TaskErrorBannerProps {
  failure: TaskFailure
  className?: string
}

/** 可分类失败展示：本地化分类文案 + 保留后端 message 作为诊断信息（不解析 message 分支）。 */
export function TaskErrorBanner({ failure, className }: TaskErrorBannerProps) {
  const t = useT()
  const detail = failure.message.trim()
  return (
    <div
      role="alert"
      className={cn('flex flex-col gap-1 rounded-md border border-line bg-sunken p-3', className)}
    >
      <p className="text-ui font-medium text-danger">
        {t(TASK_LABEL_KEYS.failure[failure.kind])}
      </p>
      {detail !== '' && detail !== t(TASK_LABEL_KEYS.failure[failure.kind]) ? (
        <p className="break-words text-caption text-muted">{detail}</p>
      ) : null}
    </div>
  )
}
