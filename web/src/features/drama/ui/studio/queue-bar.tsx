import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'
import { Tag } from '@/shared/ui/tag'
import { queueStatusTone } from '../../model/rules'
import type { QueueItem, QueueStatus } from '../../model/types'

const QUEUE_KEYS: Record<QueueStatus, MessageKey> = {
  queued: 'drama.studio.queue.queued',
  running: 'drama.studio.queue.running',
  succeeded: 'drama.studio.queue.succeeded',
  failed: 'drama.studio.queue.failed',
  canceled: 'drama.studio.queue.canceled',
}

interface QueueBarProps {
  queue: QueueItem[]
  unavailable: boolean
}

/** 底部任务队列条：状态图标 / 详情 / 重试 / 跳转（占位 disabled）。 */
export function QueueBar({ queue, unavailable }: QueueBarProps) {
  const t = useT()

  return (
    <footer className="flex items-center gap-3 border-t border-line-subtle bg-surface px-4 py-2">
      <span className="shrink-0 text-caption font-medium text-muted">
        {t('drama.studio.queue.title')}
      </span>
      {queue.length === 0 ? (
        <span className="text-caption text-faint">{t('drama.studio.queue.empty')}</span>
      ) : (
        <div className="flex min-w-0 flex-1 items-center gap-2 overflow-x-auto">
          {queue.map((item) => (
            <div
              key={item.id}
              className="flex shrink-0 items-center gap-2 rounded-md bg-control-surface px-2 py-1"
            >
              <Tag tone={queueStatusTone(item.status)}>
                {t(QUEUE_KEYS[item.status])}
              </Tag>
              <span className="text-caption text-fg">{item.label}</span>
              <Button variant="ghost" size="sm" disabled={unavailable}>
                {t('drama.studio.queue.retry')}
              </Button>
              <Button variant="ghost" size="sm" disabled={unavailable}>
                {t('drama.studio.queue.jump')}
              </Button>
            </div>
          ))}
        </div>
      )}
    </footer>
  )
}
