import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { formatCredits, formatTaskTime, progressPercent, showsProgress } from '../model/format'
import { isRetryBlocked } from '../model/status'
import type { TaskItem } from '../model/types'
import { KindIcon } from './kind-icon'
import { ProgressBar } from './progress-bar'
import { TaskStatusBadge } from './task-status-badge'
import { TASK_LABEL_KEYS } from './task-labels'

export interface TaskListRowProps {
  task: TaskItem
  available: boolean
  onOpen: (task: TaskItem) => void
  onRetry: (task: TaskItem) => void
}

/** 列表行：缩略图、标题、类型/模型/画布/积分/时间、状态胶囊、进度与失败原因、重试入口。 */
export function TaskListRow({ task, available, onOpen, onRetry }: TaskListRowProps) {
  const t = useT()

  const creditsText =
    task.credits !== null ? t('tasks.row.credits', { credits: formatCredits(task.credits) }) : ''
  const timeText = formatTaskTime(task.updatedAt)
  const metaParts = [t(TASK_LABEL_KEYS.kind[task.kind]), task.modelName, task.canvasName, creditsText, timeText].filter(
    (part) => part.trim() !== '',
  )
  const retryBlocked = isRetryBlocked(task.status)
  const progress = progressPercent(task)

  return (
    <div className="flex items-center gap-4 rounded-lg border border-line-subtle bg-surface p-3 hover:bg-line-subtle">
      <button
        type="button"
        onClick={() => onOpen(task)}
        className="flex min-w-0 flex-1 items-center gap-3 text-left"
      >
        <div className="flex h-12 w-16 shrink-0 items-center justify-center rounded-md bg-sunken text-muted">
          <KindIcon kind={task.kind} className="size-5" />
        </div>
        <div className="flex min-w-0 flex-col gap-1">
          <span className="truncate text-body font-medium text-fg">{task.title}</span>
          <span className="truncate text-caption text-muted">{metaParts.join(' · ')}</span>
          {showsProgress(task) && progress !== null ? (
            <ProgressBar value={progress} className="w-40" />
          ) : null}
          {task.status === 'failed' ? (
            <span className="truncate text-caption text-danger">
              {task.error?.trim() !== '' ? task.error : t('tasks.row.emptyReason')}
            </span>
          ) : null}
        </div>
      </button>

      <div className="flex shrink-0 items-center gap-2">
        <TaskStatusBadge status={task.status} />
        <Button variant="ghost" size="sm" onClick={() => onOpen(task)}>
          {t('tasks.row.details')}
        </Button>
        <Button
          variant="outline"
          size="sm"
          disabled={!available || retryBlocked}
          title={retryBlocked ? t('tasks.action.retryBlocked') : t('tasks.detail.gapAction')}
          onClick={() => onRetry(task)}
        >
          {t('tasks.row.retry')}
        </Button>
      </div>
    </div>
  )
}
