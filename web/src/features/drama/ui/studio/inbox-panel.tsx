import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'
import { Tag } from '@/shared/ui/tag'
import { inboxTone } from '../../model/inbox.rules'
import type { InboxItem, InboxKind } from '../../model/types'

const INBOX_KEYS: Record<InboxKind, MessageKey> = {
  mediaReady: 'drama.studio.inbox.mediaReady',
  review: 'drama.studio.inbox.review',
  error: 'drama.studio.inbox.error',
  paused: 'drama.studio.inbox.paused',
  castingFailed: 'drama.studio.inbox.castingFailed',
  segmentFailed: 'drama.studio.inbox.segmentFailed',
}

interface InboxPanelProps {
  inbox: InboxItem[]
  unavailable: boolean
}

/** 待处理收件箱：媒体就绪 / 待审阅 / 集错误 / 暂停 / 选角失败 / 段失败分级列表。 */
export function InboxPanel({ inbox, unavailable }: InboxPanelProps) {
  const t = useT()

  if (inbox.length === 0) {
    return (
      <div className="flex flex-1 items-center justify-center text-body text-muted">
        {t('drama.studio.inbox.empty')}
      </div>
    )
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto p-4">
      <h2 className="text-heading font-medium text-fg">{t('drama.studio.inbox.title')}</h2>
      <ul className="flex flex-col gap-2">
        {inbox.map((item) => (
          <li
            key={item.id}
            className="flex items-center justify-between gap-3 rounded-lg border border-line bg-surface px-4 py-3 shadow-xs"
          >
            <div className="flex min-w-0 items-center gap-3">
              <Tag tone={inboxTone(item.kind)}>
                {t(INBOX_KEYS[item.kind])}
              </Tag>
              <span className="truncate text-body font-medium text-fg">{item.message}</span>
              <span className="shrink-0 text-caption text-muted">{item.episodeId}</span>
            </div>
            <Button variant="ghost" size="sm" disabled={unavailable}>
              {t('drama.studio.inbox.retry')}
            </Button>
          </li>
        ))}
      </ul>
    </div>
  )
}
