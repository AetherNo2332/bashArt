import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import type { AdminConfigData } from '../../hooks/use-admin-data'
import type { AdminConfig } from '../../model/types'
import { EmptyState } from '@/shared/ui/empty-state'
import { StatCard } from '../controls/stat-card'

/**
 * 运行总览：请求质量 / 任务队列 / 成本三张统计卡。
 * 聚合看板合同未接入时各指标为 null，渲染空态占位，不造假数据。
 */
export function OverviewPane(props: { config: AdminConfig; data: AdminConfigData }) {
  const t = useT()
  const overview = props.data.overview

  if (overview === null) {
    return (
      <EmptyState variant="prominent"
        title={t('admin.overview.emptyTitle')}
        description={t('admin.overview.emptyHint')}
      />
    )
  }

  return (
    <div className="grid gap-4 sm:grid-cols-3">
      <StatCard
        label={t('admin.overview.stat.quality')}
        value={overview.quality}
        hint={t('admin.overview.stat.qualityHint')}
      />
      <StatCard
        label={t('admin.overview.stat.queue')}
        value={overview.queueSize}
        hint={t('admin.overview.stat.queueHint')}
      />
      <StatCard
        label={t('admin.overview.stat.cost')}
        value={overview.cost}
        hint={t('admin.overview.stat.costHint')}
      />
    </div>
  )
}
