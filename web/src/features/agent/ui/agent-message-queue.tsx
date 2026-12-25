import { useState } from 'react'
import {
  ArrowUpToLine,
  Check,
  ChevronDown,
  ChevronUp,
  ListOrdered,
  Pause,
  Pencil,
  Play,
  Trash2,
  X,
} from 'lucide-react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'
import { cn } from '@/shared/ui/cn'
import { canPromoteQueueEntry, queueEntryBusy, queueShowsHeader } from '../model/queue'
import type { AgentQueueEntry } from '../model/types'

/**
 * 待发队列：头部展开 / 收起、行内编辑、插队、移除、暂停续发、失败提示。
 * 队列提交链路缺口 B-04/B-06；本组件只维护前端本地态。
 * 外观对齐老 agent-message-queue：落在 composer 外壳内、输入卡片之上，无独立边框与外边距。
 */

export interface AgentMessageQueueProps {
  queue: readonly AgentQueueEntry[]
  paused: boolean
  onEdit: (id: string, text: string) => void
  onPromote: (id: string) => void
  onRemove: (id: string) => void
  onRetry: (id: string) => void
  onTogglePause: () => void
  /** 全局提交忙碌：条目操作钮禁用。 */
  busy?: boolean
}

export function AgentMessageQueue(props: AgentMessageQueueProps) {
  const t = useT()
  const [expanded, setExpanded] = useState(false)
  const [editingId, setEditingId] = useState<string | null>(null)
  const [editingText, setEditingText] = useState('')

  if (props.queue.length === 0) return null

  const showsHeader = queueShowsHeader(props.queue, props.paused)
  const visibleEntries = expanded ? props.queue : props.queue.slice(0, 1)

  const startEdit = (entry: AgentQueueEntry) => {
    setEditingId(entry.id)
    setEditingText(entry.text)
  }

  const saveEdit = () => {
    const text = editingText.trim()
    if (!editingId || !text) return
    props.onEdit(editingId, text)
    setEditingId(null)
  }

  const stopPointer = (event: React.SyntheticEvent) => event.stopPropagation()

  return (
    <section aria-label={t('agent.queue.title')} data-expanded={expanded || undefined} className="flex flex-col text-caption text-muted">
      {showsHeader ? (
        <div className="flex items-center gap-2">
          <button
            type="button"
            aria-expanded={expanded}
            aria-label={expanded ? t('agent.queue.collapse') : t('agent.queue.expand')}
            onClick={() => setExpanded((value) => !value)}
            className="flex min-w-0 flex-1 items-center gap-2 rounded-md px-1 py-1 text-caption text-fg transition-colors duration-[var(--motion-dur-fast)] hover:bg-control-surface-hover"
          >
            <ListOrdered aria-hidden="true" className="size-3.5 shrink-0 text-muted" />
            <span className="truncate">
              {t('agent.queue.title')} {props.queue.length}
            </span>
            {expanded ? <ChevronUp className="size-3.5 shrink-0 text-faint" /> : <ChevronDown className="size-3.5 shrink-0 text-faint" />}
          </button>

          {props.queue.some((entry) => entry.awaitingQuestion) ? (
            <span className="shrink-0 text-caption text-muted">{t('agent.queue.awaitingQuestion')}</span>
          ) : null}

          {props.paused ? (
            <>
              <span className="shrink-0 text-caption text-muted">{t('agent.queue.paused')}</span>
              <Button
                variant="ghost"
                size="icon-sm"
                className="size-7! rounded-md p-0 [&_svg]:size-3.5!"
                disabled={props.busy}
                onClick={props.onTogglePause}
                aria-label={t('agent.queue.resume')}
                title={t('agent.queue.resume')}
              >
                <Play className="size-3.5" />
              </Button>
            </>
          ) : (
            <Button
              variant="ghost"
              size="icon-sm"
              className="size-7! rounded-md p-0 [&_svg]:size-3.5!"
              disabled={props.busy}
              onClick={props.onTogglePause}
              aria-label={t('agent.queue.pause')}
              title={t('agent.queue.pause')}
            >
              <Pause className="size-3.5" />
            </Button>
          )}
        </div>
      ) : null}

      <ol className="flex max-h-[min(240px,30dvh)] flex-col overflow-y-auto overscroll-contain">
        {visibleEntries.map((entry, index) => {
          const busy = props.busy || queueEntryBusy(entry)
          const editing = editingId === entry.id
          return (
            <li
              key={entry.id}
              className="flex items-center gap-2 border-t border-line-subtle py-1 first:border-t-0"
            >
              <span className="flex w-5 shrink-0 items-center tabular-nums opacity-50">
                {props.queue.length > 1 ? index + 1 : <ListOrdered className="size-3.5" />}
              </span>

              {editing ? (
                <div className="grid w-full min-w-0 grid-cols-1 gap-1">
                  <textarea
                    aria-label={t('agent.queue.edit')}
                    value={editingText}
                    onChange={(event) => setEditingText(event.target.value)}
                    disabled={busy}
                    className="min-h-20 w-full resize-y rounded-md border border-line bg-surface p-2 text-caption leading-5 text-fg placeholder:text-faint focus:shadow-none focus-visible:outline-none!"
                  />
                  <div className="flex items-center justify-end gap-1">
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      className="size-7! rounded-md p-0 [&_svg]:size-3.5!"
                      disabled={busy || !editingText.trim()}
                      onClick={saveEdit}
                      aria-label={t('agent.queue.editing.save')}
                    >
                      <Check className="size-3.5" />
                    </Button>
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      className="size-7! rounded-md p-0 [&_svg]:size-3.5!"
                      disabled={busy}
                      onClick={() => setEditingId(null)}
                      aria-label={t('agent.queue.editing.cancel')}
                    >
                      <X className="size-3.5" />
                    </Button>
                  </div>
                </div>
              ) : (
                <div className="grid min-w-0 flex-1 grid-cols-[minmax(0,1fr)_auto] items-center gap-2">
                  <p
                    title={entry.text}
                    className={cn('min-w-0 whitespace-pre-wrap text-caption leading-5 text-fg [overflow-wrap:anywhere]', expanded ? 'line-clamp-2' : 'line-clamp-1')}
                  >
                    {entry.text}
                  </p>

                  {entry.dispatching || entry.status === 'sending' ? (
                    <span className="shrink-0 text-caption text-muted">{t('agent.queue.dispatching')}</span>
                  ) : entry.status === 'failed' ? (
                    <div className="flex items-center gap-1">
                      <span className="shrink-0 text-caption text-danger">{t('agent.queue.status.failed')}</span>
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        className="size-7! rounded-md p-0 [&_svg]:size-3.5!"
                        disabled={busy}
                        onClick={() => props.onRemove(entry.id)}
                        aria-label={t('agent.queue.remove')}
                        title={t('agent.queue.remove')}
                        onMouseDown={stopPointer}
                        onPointerDown={stopPointer}
                      >
                        <Trash2 className="size-3.5" />
                      </Button>
                    </div>
                  ) : (
                    <div className="flex items-center gap-0.5">
                      {!showsHeader ? (
                        <span className="mr-1 shrink-0 text-caption text-muted">{t('agent.queue.status.pending')}</span>
                      ) : null}
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        className="size-7! rounded-md p-0 [&_svg]:size-3.5!"
                        disabled={busy}
                        onClick={() => startEdit(entry)}
                        aria-label={t('agent.queue.edit')}
                        title={t('agent.queue.edit')}
                        onMouseDown={stopPointer}
                        onPointerDown={stopPointer}
                      >
                        <Pencil className="size-3.5" />
                      </Button>
                      {canPromoteQueueEntry(props.queue, entry, index, props.paused) ? (
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          className="size-7! rounded-md p-0 [&_svg]:size-3.5!"
                          disabled={busy}
                          onClick={() => props.onPromote(entry.id)}
                          aria-label={t('agent.queue.promote')}
                          title={t('agent.queue.promote')}
                          onMouseDown={stopPointer}
                          onPointerDown={stopPointer}
                        >
                          <ArrowUpToLine className="size-3.5" />
                        </Button>
                      ) : null}
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        className="size-7! rounded-md p-0 [&_svg]:size-3.5!"
                        disabled={busy}
                        onClick={() => props.onRemove(entry.id)}
                        aria-label={t('agent.queue.remove')}
                        title={t('agent.queue.remove')}
                        onMouseDown={stopPointer}
                        onPointerDown={stopPointer}
                      >
                        <Trash2 className="size-3.5" />
                      </Button>
                    </div>
                  )}

                  {entry.error ? (
                    <span role="status" className="col-span-full text-caption text-danger" title={entry.error}>
                      {entry.error}
                    </span>
                  ) : null}
                </div>
              )}
            </li>
          )
        })}
      </ol>
    </section>
  )
}
