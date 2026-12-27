import { useT } from '@/i18n/react'
import type { TaskStats } from '../model/stats'

export interface TaskStatsCardsProps {
  stats: TaskStats
}

/**
 * 任务中心顶部统计卡：总数取服务端匹配总数，今日 / 进行中 / 已完成 / 失败由已加载集合
 * 本地派生（后端无聚合端点，桶数只覆盖已加载页口径，不回填服务端总数）。
 */
export function TaskStatsCards({ stats }: TaskStatsCardsProps) {
  const t = useT()
  const cards = [
    { label: t('tasks.stats.total'), value: stats.total },
    { label: t('tasks.stats.today'), value: stats.today },
    { label: t('tasks.status.active'), value: stats.active },
    { label: t('tasks.status.succeeded'), value: stats.succeeded },
    { label: t('tasks.status.failed'), value: stats.failed },
  ]
  return (
    <div className="grid grid-cols-2 gap-2 sm:grid-cols-5">
      {cards.map((card) => (
        <div key={card.label} className="flex flex-col gap-1 rounded-md border border-line bg-sunken p-3">
          <span className="text-caption text-muted">{card.label}</span>
          <span className="text-ui font-semibold text-fg">{card.value}</span>
        </div>
      ))}
    </div>
  )
}
