import { useMemo, useState } from 'react'
import { Archive, Check, History, MessageSquarePlus, Pencil, Pin, PinOff, Search, Trash2, X } from 'lucide-react'
import { formatDateTime } from '@/i18n'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { Input } from '@/shared/ui/input'
import { cn } from '@/shared/ui/cn'
import type { AgentSessionSummary } from '../model/types'

/**
 * 会话侧栏 / 抽屉列表：
 * - 工具条（标题 + 数量 + 新建 + 关闭），与主视图头部同高对齐；
 * - 实时关键词检索 + 置顶优先排序 + 简洁时间标记；
 * - 空态带快捷「新建对话」入口；悬停浮层操作条不遮压长标题。
 */

export interface AgentSessionSidebarProps {
  sessions: AgentSessionSummary[]
  activeSessionId?: string
  onSelect: (sessionId: string) => void
  onDelete: (sessionId: string) => void
  onRename?: (sessionId: string, title: string) => void
  onArchive?: (sessionId: string) => void
  onPin?: (sessionId: string) => void
  onNew?: () => void
  onClose?: () => void
}

function formatSessionTime(updatedAt: number): string {
  if (!Number.isFinite(updatedAt) || updatedAt <= 0) return ''
  try {
    return formatDateTime(new Date(updatedAt))
  } catch {
    return ''
  }
}

export function AgentSessionSidebar({
  sessions,
  activeSessionId,
  onSelect,
  onDelete,
  onRename,
  onArchive,
  onPin,
  onNew,
  onClose,
}: AgentSessionSidebarProps) {
  const t = useT()
  const [pendingDelete, setPendingDelete] = useState<string | null>(null)
  const [editingId, setEditingId] = useState<string | null>(null)
  const [editingTitle, setEditingTitle] = useState('')
  const [query, setQuery] = useState('')

  const pending = sessions.find((session) => session.sessionId === pendingDelete) ?? null

  const filteredSessions = useMemo(() => {
    const normalized = query.trim().toLowerCase()
    const list = normalized === ''
      ? sessions
      : sessions.filter((session) =>
          `${session.title} ${session.preview}`.toLowerCase().includes(normalized),
        )
    return [...list].sort((a, b) => {
      if (a.pinned !== b.pinned) return a.pinned ? -1 : 1
      return (b.updatedAt || 0) - (a.updatedAt || 0)
    })
  }, [sessions, query])

  const startRename = (session: AgentSessionSummary) => {
    setEditingId(session.sessionId)
    setEditingTitle(session.title)
  }

  const cancelRename = () => {
    setEditingId(null)
    setEditingTitle('')
  }

  const commitRename = (sessionId: string) => {
    const trimmed = editingTitle.trim()
    if (trimmed !== '' && onRename) onRename(sessionId, trimmed)
    cancelRename()
  }

  return (
    <div className="flex h-full min-h-0 flex-col bg-surface">
      <div className="flex h-14 shrink-0 items-center gap-2 px-4">
        <span className="text-ui font-semibold text-fg">{t('agent.session.title')}</span>
        {sessions.length > 0 ? (
          <span className="rounded-full bg-control-surface px-2 py-0.5 text-label tabular-nums text-faint">
            {sessions.length}
          </span>
        ) : null}
        <div className="ml-auto flex items-center gap-0.5">
          {onNew ? (
            <Button
              variant="ghost"
              size="icon-sm"
              className="rounded-full text-muted hover:text-fg"
              onClick={onNew}
              aria-label={t('agent.header.new')}
            >
              <MessageSquarePlus className="size-4" />
            </Button>
          ) : null}
          {onClose ? (
            <Button
              variant="ghost"
              size="icon-sm"
              className="rounded-full text-muted hover:text-fg"
              onClick={onClose}
              aria-label={t('agent.session.close')}
            >
              <X className="size-4" />
            </Button>
          ) : null}
        </div>
      </div>

      {sessions.length === 0 ? (
        <div className="flex min-h-0 flex-1 flex-col items-center justify-center px-6 py-10 text-center">
          <div className="inline-flex size-10 items-center justify-center rounded-full border border-line-subtle bg-raised text-faint">
            <History className="size-4" aria-hidden="true" />
          </div>
          <div className="mt-3 text-ui font-medium text-fg">{t('agent.history.empty')}</div>
          <div className="mt-1 max-w-[14rem] text-caption leading-[var(--lh-body)] text-faint">
            {t('agent.history.emptyHint')}
          </div>
          {onNew ? (
            <Button
              variant="outline"
              size="sm"
              onClick={onNew}
              className="mt-4 rounded-lg"
            >
              <MessageSquarePlus className="size-3.5" aria-hidden="true" />
              {t('agent.session.newAction')}
            </Button>
          ) : null}
        </div>
      ) : (
        <>
          <div className="shrink-0 px-3 pt-3">
            <div className="relative">
              <Search
                aria-hidden="true"
                className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-faint"
              />
              <Input
                value={query}
                onChange={(event) => setQuery(event.target.value)}
                placeholder={t('agent.session.searchPlaceholder')}
                aria-label={t('agent.session.searchPlaceholder')}
                className="h-8 rounded-lg bg-app pl-8 pr-7 text-caption hover:bg-raised focus:bg-raised"
              />
              {query ? (
                <button
                  type="button"
                  aria-label={t('agent.session.renameCancel')}
                  onClick={() => setQuery('')}
                  className="absolute right-1.5 top-1/2 inline-flex size-5 -translate-y-1/2 items-center justify-center rounded-full text-faint transition-colors hover:bg-line-subtle hover:text-fg"
                >
                  <X className="size-3" />
                </button>
              ) : null}
            </div>
          </div>

          <div className="thin-scrollbar min-h-0 min-w-0 flex-1 space-y-1 overflow-y-auto px-2.5 py-2.5">
            {filteredSessions.length === 0 ? (
              <div className="px-3 py-8 text-center text-caption text-faint">
                {t('agent.session.searchEmpty')}
              </div>
            ) : (
              filteredSessions.map((session) => {
                const active = session.sessionId === activeSessionId
                const editing = editingId === session.sessionId
                const timeLabel = formatSessionTime(session.updatedAt)
                return (
                  <div
                    key={session.sessionId}
                    className={cn(
                      'group/session relative flex w-full items-center gap-1 rounded-lg px-3 py-2.5 text-left transition-colors duration-[var(--motion-dur-fast)]',
                      active
                        ? 'bg-control-selected-bg text-fg'
                        : 'bg-transparent text-muted hover:bg-line-subtle/70 hover:text-fg',
                    )}
                  >
                    {editing ? (
                      <div className="flex min-w-0 flex-1 items-center gap-1">
                        <Input
                          autoFocus
                          value={editingTitle}
                          aria-label={t('agent.session.renameLabel', { title: session.title })}
                          onChange={(event) => setEditingTitle(event.target.value)}
                          onKeyDown={(event) => {
                            if (event.key === 'Enter') {
                              event.preventDefault()
                              commitRename(session.sessionId)
                            } else if (event.key === 'Escape') {
                              event.preventDefault()
                              cancelRename()
                            }
                          }}
                          className="h-7 min-w-0 flex-1 px-2 text-caption"
                        />
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          className="h-6 w-6 shrink-0 rounded-full"
                          aria-label={t('agent.session.renameSave')}
                          onClick={(event) => {
                            event.stopPropagation()
                            commitRename(session.sessionId)
                          }}
                        >
                          <Check className="size-3.5" />
                        </Button>
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          className="h-6 w-6 shrink-0 rounded-full"
                          aria-label={t('agent.session.renameCancel')}
                          onClick={(event) => {
                            event.stopPropagation()
                            cancelRename()
                          }}
                        >
                          <X className="size-3.5" />
                        </Button>
                      </div>
                    ) : (
                      <>
                        <button
                          type="button"
                          className="flex w-full min-w-0 items-start text-left"
                          aria-current={active ? 'page' : undefined}
                          onClick={() => onSelect(session.sessionId)}
                        >
                          <span className="min-w-0 flex-1">
                            <span className="flex items-center gap-1.5">
                              {session.pinned ? (
                                <Pin className="size-3 shrink-0 text-faint" aria-hidden="true" />
                              ) : null}
                              <span className="min-w-0 flex-1 truncate text-caption font-medium text-fg">
                                {session.title || t('agent.session.untitled')}
                              </span>
                            </span>
                            {session.preview ? (
                              <span
                                className="mt-0.5 block truncate text-label text-muted"
                                title={session.preview}
                              >
                                {session.preview}
                              </span>
                            ) : timeLabel ? (
                              <span className="mt-0.5 block truncate text-label tabular-nums text-faint">
                                {timeLabel}
                              </span>
                            ) : null}
                          </span>
                        </button>
                        <div className="pointer-events-none absolute right-1.5 top-1/2 flex -translate-y-1/2 items-center gap-0.5 rounded-full border border-line-subtle bg-raised p-0.5 opacity-0 shadow-xs transition-opacity duration-[var(--motion-dur-fast)] group-hover/session:pointer-events-auto group-hover/session:opacity-100 group-focus-within/session:pointer-events-auto group-focus-within/session:opacity-100">
                          {onRename ? (
                            <Button
                              variant="ghost"
                              size="icon-sm"
                              className="h-6 w-6 rounded-full text-muted hover:text-fg"
                              aria-label={t('agent.session.renameLabel', { title: session.title })}
                              onClick={(event) => {
                                event.stopPropagation()
                                startRename(session)
                              }}
                            >
                              <Pencil className="size-3" />
                            </Button>
                          ) : null}
                          {onArchive ? (
                            <Button
                              variant="ghost"
                              size="icon-sm"
                              className="h-6 w-6 rounded-full text-muted hover:text-fg"
                              aria-label={t('agent.session.archiveLabel', { title: session.title })}
                              onClick={(event) => {
                                event.stopPropagation()
                                onArchive(session.sessionId)
                              }}
                            >
                              <Archive className="size-3" />
                            </Button>
                          ) : null}
                          {onPin ? (
                            <Button
                              variant="ghost"
                              size="icon-sm"
                              className="h-6 w-6 rounded-full text-muted hover:text-fg"
                              aria-pressed={session.pinned}
                              aria-label={
                                session.pinned
                                  ? t('agent.session.unpin', { title: session.title })
                                  : t('agent.session.pin', { title: session.title })
                              }
                              onClick={(event) => {
                                event.stopPropagation()
                                onPin(session.sessionId)
                              }}
                            >
                              {session.pinned ? <PinOff className="size-3" /> : <Pin className="size-3" />}
                            </Button>
                          ) : null}
                          <Button
                            variant="ghost"
                            size="icon-sm"
                            className="h-6 w-6 rounded-full text-muted hover:text-danger"
                            aria-label={t('agent.history.delete')}
                            onClick={(event) => {
                              event.stopPropagation()
                              setPendingDelete(session.sessionId)
                            }}
                          >
                            <Trash2 className="size-3" />
                          </Button>
                        </div>
                      </>
                    )}
                  </div>
                )
              })
            )}
          </div>
        </>
      )}

      <ConfirmDialog
        open={pending !== null}
        title={t('agent.history.deleteConfirm')}
        description={t('agent.session.deleteConfirmDesc')}
        confirmLabel={t('agent.history.delete')}
        cancelLabel={t('agent.session.cancel')}
        danger
        onConfirm={() => {
          if (pending) onDelete(pending.sessionId)
          setPendingDelete(null)
        }}
        onCancel={() => setPendingDelete(null)}
      />
    </div>
  )
}
