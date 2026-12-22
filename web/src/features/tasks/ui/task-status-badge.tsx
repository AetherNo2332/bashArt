import { useT } from '@/i18n/react'
import { Tag, type TagTone } from '@/shared/ui/tag'
import type { TaskStatus } from '../model/types'
import { TASK_LABEL_KEYS } from '../model/labels'

const STATUS_TONE: Record<TaskStatus, TagTone> = {
  queued: 'info',
  running: 'info',
  succeeded: 'success',
  failed: 'danger',
  cancelled: 'default',
}

/** 状态胶囊：圆点 + 文案，颜色随 tone，文案走状态枚举映射。 */
export function TaskStatusBadge({ status }: { status: TaskStatus }) {
  const t = useT()
  return (
    <Tag tone={STATUS_TONE[status]}>
      <span className="size-1.5 rounded-full bg-current" aria-hidden />
      {t(TASK_LABEL_KEYS.status[status])}
    </Tag>
  )
}
