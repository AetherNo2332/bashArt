import { useT } from '@/i18n/react'
import type { TaskGroup } from '../model/types'

export interface TaskGroupHeaderProps {
  group: TaskGroup
}

/** 分组头：画布名 + 进行中 / 已完成 / 失败 / 已取消小计（当前页内计数）。 */
export function TaskGroupHeader({ group }: TaskGroupHeaderProps) {
  const t = useT()
  const name = group.canvasName.trim() !== '' ? group.canvasName : t('tasks.filter.canvas.all')
  return (
    <header className="flex flex-wrap items-center gap-x-3 gap-y-1">
      <h2 className="text-ui font-semibold text-fg">{name}</h2>
      <span className="text-caption text-muted">{t('tasks.group.active', { count: group.counts.active })}</span>
      <span className="text-caption text-muted">
        {t('tasks.group.succeeded', { count: group.counts.succeeded })}
      </span>
      <span className="text-caption text-muted">{t('tasks.group.failed', { count: group.counts.failed })}</span>
      {group.counts.cancelled > 0 ? (
        <span className="text-caption text-muted">
          {t('tasks.group.cancelled', { count: group.counts.cancelled })}
        </span>
      ) : null}
    </header>
  )
}
