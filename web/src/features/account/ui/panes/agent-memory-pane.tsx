import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { formatRecordTime } from '../../model/format'
import { EmptyState } from '../controls/empty-state'
import { SettingsCard } from '../controls/settings-card'
import type { PaneProps } from './shared'

/**
 * Agent 记忆：容量上限、条目编辑 / 新增 / 删除、修订历史。
 * 记忆条目合同未对齐前，写操作 disabled，列表与历史走空态。
 */
export function AgentMemoryPane({ data }: PaneProps) {
  const t = useT()

  return (
    <div className="flex flex-col gap-4">
      <SettingsCard title={t('account.memory.title')} description={t('account.memory.description')}>
        <div className="flex items-center justify-between gap-4">
          <div className="flex flex-col gap-1">
            <span className="text-ui text-fg">{t('account.memory.capacity')}</span>
            <span className="text-caption text-muted">{t('account.memory.capacityHint')}</span>
          </div>
          <Button variant="outline" size="sm" disabled>
            {t('account.memory.add')}
          </Button>
        </div>

        {data.memory.length === 0 ? (
          <EmptyState title={t('account.memory.empty')} description={t('account.memory.emptyHint')} />
        ) : (
          <ul className="flex flex-col gap-2">
            {data.memory.map((item) => (
              <li
                key={item.id}
                className="flex flex-col gap-1 rounded-md border border-line-subtle bg-control-surface px-3 py-2"
              >
                <div className="flex items-center justify-between gap-2">
                  <span className="truncate text-ui text-fg">{item.label}</span>
                  <span className="flex shrink-0 items-center gap-1.5">
                    <Button variant="ghost" size="sm" disabled>
                      {t('account.memory.edit')}
                    </Button>
                    <Button variant="ghost" size="sm" disabled>
                      {t('account.memory.delete')}
                    </Button>
                  </span>
                </div>
                <p className="text-caption leading-[var(--lh-body)] text-muted">{item.note}</p>
                <p className="text-caption text-muted">{formatRecordTime(item.updatedAt)}</p>
              </li>
            ))}
          </ul>
        )}
      </SettingsCard>

      <SettingsCard title={t('account.memory.history')}>
        <EmptyState title={t('account.memory.historyEmpty')} description={t('account.memory.historyHint')} />
      </SettingsCard>
    </div>
  )
}
