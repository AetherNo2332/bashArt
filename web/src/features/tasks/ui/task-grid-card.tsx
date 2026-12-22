import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import {
  canvasDisplayName,
  formatCredits,
  formatTaskTime,
  modelDisplayName,
  progressPercent,
  showsProgress,
} from '../model/format'
import { retryGateAvailability } from '../model/status'
import type { TaskItem } from '../model/types'
import { KindIcon } from './kind-icon'
import { ProgressBar } from './progress-bar'
import { TaskStatusBadge } from './task-status-badge'
import { TASK_LABEL_KEYS } from '../model/labels'

export interface TaskGridCardProps {
  task: TaskItem
  /** 重试授权门禁轴可用且当前无进行中动作。 */
  retryAvailable: boolean
  onOpen: (task: TaskItem) => void
  onRetry: (task: TaskItem) => void
}

/** 网格卡：封面叠状态胶囊、底部进度、失败原因与重试门禁入口，整卡点击进详情。 */
export function TaskGridCard({ task, retryAvailable, onOpen, onRetry }: TaskGridCardProps) {
  const t = useT()
  const retryGate = retryGateAvailability(task)
  const retryDisabled = !retryAvailable || !retryGate.allowed
  const retryTitle = !retryAvailable
    ? t('tasks.detail.gapAction')
    : retryGate.allowed
      ? t('tasks.action.retryHint')
      : (retryGate.reason ?? t('tasks.action.retryBlocked'))
  const progress = progressPercent(task)
  const creditsText =
    task.credits !== null ? t('tasks.row.credits', { credits: formatCredits(task.credits) }) : ''
  const timeText = formatTaskTime(task.updatedAt)
  const metaParts = [
    modelDisplayName(task),
    canvasDisplayName(task),
    creditsText,
    timeText,
  ].filter((part) => part.trim() !== '')

  return (
    <div className="flex flex-col gap-1 rounded-lg border border-line-subtle bg-surface p-1.5">
      <button
        type="button"
        onClick={() => onOpen(task)}
        className="relative flex aspect-video items-center justify-center overflow-hidden rounded-lg bg-sunken"
      >
        <KindIcon kind={task.kind} className="size-8 text-faint" />
        <div className="absolute left-2 top-2">
          <TaskStatusBadge status={task.status} />
        </div>
        {showsProgress(task) && progress !== null ? (
          <div className="absolute inset-x-0 bottom-0 p-2">
            <ProgressBar value={progress} />
          </div>
        ) : null}
      </button>

      <div className="min-w-0">
        <p className="truncate text-ui font-medium text-fg">{task.title}</p>
        <p className="truncate text-caption text-muted">{metaParts.join(' · ')}</p>
        <p className="truncate text-caption text-muted">{t(TASK_LABEL_KEYS.kind[task.kind])}</p>
        {task.status === 'failed' ? (
          <p className="truncate text-caption text-danger">
            {task.error?.trim() !== '' && task.error !== null
              ? task.error
              : t('tasks.row.emptyReason')}
          </p>
        ) : null}
        {task.cancelRequested && task.status === 'running' ? (
          <p className="truncate text-caption text-muted">{t('tasks.action.cancelAlreadyRequested')}</p>
        ) : null}
      </div>

      <div className="flex justify-end gap-2">
        <Button variant="ghost" size="sm" onClick={() => onOpen(task)}>
          {t('tasks.row.details')}
        </Button>
        <Button
          variant="outline"
          size="sm"
          disabled={retryDisabled}
          title={retryTitle}
          onClick={() => onRetry(task)}
        >
          {t('tasks.row.retry')}
        </Button>
      </div>
    </div>
  )
}
