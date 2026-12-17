import { Pause, Pin, Play, RefreshCw, Trash2, Zap } from 'lucide-react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'
import { Tag, type TagTone } from '@/shared/ui/tag'
import type { AgentQueueEntry, QueueEntryStatus } from '../model/types'

/**
 * 待发队列：编辑 / 插队 / 移除 / 暂停续发 / 重试。
 * 队列提交链路缺口 B-04/B-06；本组件只维护前端本地态。
 */

const STATUS_TONE: Record<QueueEntryStatus, TagTone> = {
  pending: 'default',
  sending: 'info',
  failed: 'danger',
}

const STATUS_KEY: Record<QueueEntryStatus, string> = {
  pending: 'agent.queue.status.pending',
  sending: 'agent.queue.status.sending',
  failed: 'agent.queue.status.failed',
}

export interface AgentMessageQueueProps {
  queue: readonly AgentQueueEntry[]
  paused: boolean
  onEdit: (id: string, text: string) => void
  onPromote: (id: string) => void
  onRemove: (id: string) => void
  onRetry: (id: string) => void
  onTogglePause: () => void
}

export function AgentMessageQueue(props: AgentMessageQueueProps) {
  const t = useT()

  if (props.queue.length === 0) return null

  return (
    <div className="flex flex-col gap-1.5 rounded-md bg-sunken px-2 py-1.5">
      <div className="flex items-center gap-2">
        <Zap className="size-3.5 text-muted" />
        <span className="text-caption font-medium text-fg">{t('agent.queue.title')}</span>
        <Tag tone="default">{props.queue.length}</Tag>
        <div className="flex-1" />
        <Button
          variant="ghost"
          size="icon-sm"
          onClick={props.onTogglePause}
          aria-label={props.paused ? t('agent.queue.resume') : t('agent.queue.paused')}
        >
          {props.paused ? <Play className="size-3.5" /> : <Pause className="size-3.5" />}
        </Button>
      </div>

      {props.queue.map((entry) => (
        <div
          key={entry.id}
          className="flex items-center gap-2 rounded-md bg-surface px-2 py-1.5"
        >
          <span className="min-w-0 flex-1 truncate text-ui text-fg">{entry.text}</span>
          <Tag tone={entry.mode === 'interject' ? 'info' : 'default'}>
            {entry.mode === 'queue' ? t('agent.composer.queue') : t('agent.composer.interject')}
          </Tag>
          <Tag tone={STATUS_TONE[entry.status]}>{t(STATUS_KEY[entry.status] as MessageKey)}</Tag>
          <Button variant="ghost" size="icon-sm" onClick={() => props.onPromote(entry.id)} aria-label={t('agent.queue.promote')}>
            <Pin className="size-3.5" />
          </Button>
          {entry.status === 'failed' ? (
            <Button variant="ghost" size="icon-sm" onClick={() => props.onRetry(entry.id)} aria-label={t('agent.queue.retry')}>
              <RefreshCw className="size-3.5" />
            </Button>
          ) : null}
          <Button variant="ghost" size="icon-sm" onClick={() => props.onRemove(entry.id)} aria-label={t('agent.queue.remove')}>
            <Trash2 className="size-3.5" />
          </Button>
        </div>
      ))}
    </div>
  )
}
