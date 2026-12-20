import { useState } from 'react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Segmented } from '@/shared/ui/segmented'
import { Tag } from '@/shared/ui/tag'
import { formatRecordTime } from '../../model/format'
import type { FeedbackStatus } from '../../model/types'
import { EmptyState } from '@/shared/ui/empty-state'
import { SettingsCard } from '../controls/settings-card'
import type { PaneProps } from './shared'

/**
 * 反馈收件箱：进行中 / 归档筛选、类型标签、提交入口。
 * 反馈模块合同未建（B-06），列表与提交 disabled，空态先行。
 */
export function FeedbacksPane({ data }: PaneProps) {
  const t = useT()
  const [status, setStatus] = useState<FeedbackStatus>('open')

  const filtered = data.feedbacks.filter((item) => item.status === status)

  const options = [
    { value: 'open', label: t('account.feedback.status.open') },
    { value: 'archived', label: t('account.feedback.status.archived') },
  ] as const

  return (
    <SettingsCard title={t('account.feedback.title')} description={t('account.feedback.description')}>
      <div className="flex items-center justify-between gap-2">
        <Segmented value={status} options={options} onValueChange={setStatus} aria-label={t('account.feedback.status')} />
        <Button variant="outline" size="sm" disabled>
          {t('account.feedback.submit')}
        </Button>
      </div>

      {filtered.length === 0 ? (
        <EmptyState title={t('account.feedback.empty')} description={t('account.feedback.emptyHint')} />
      ) : (
        <ul className="flex flex-col gap-2">
          {filtered.map((item) => (
            <li
              key={item.id}
              className="flex items-center gap-3 rounded-md border border-line-subtle bg-control-surface px-3 py-2"
            >
              <Tag tone={item.status === 'open' ? 'info' : 'default'}>{item.type}</Tag>
              <span className="min-w-0 flex-1 truncate text-ui text-fg">{item.title}</span>
              <span className="shrink-0 text-caption text-muted">{formatRecordTime(item.createdAt)}</span>
            </li>
          ))}
        </ul>
      )}
    </SettingsCard>
  )
}
