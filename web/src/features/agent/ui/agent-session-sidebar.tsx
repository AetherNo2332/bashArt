import { useState } from 'react'
import { Archive, Check, History, MessageSquarePlus, Pencil, Pin, PinOff, Trash2, X } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { Input } from '@/shared/ui/input'
import { cn } from '@/shared/ui/cn'
import type { AgentSessionSummary } from '../model/types'

/**
 * 会话侧栏 / 抽屉列表：工具条（标题 + 新建 + 关闭）、条目（标题 + 预览）、
 * 可选重命名 / 归档 / 置顶切换、删除二次确认。
 * 结构对齐老 `AgentSessionList`：条目无图标圆底，动作钮 size-7 圆形。
 * 置顶钮仅在传入 onPin 时渲染，避免无后端接口的假控件。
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

  const pending = sessions.find((session) => session.sessionId === pendingDelete) ?? null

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
    <div className="flex h-full min-h-0 flex-col">
      <div className="flex h-14 shrink-0 items-center gap-1 border-b border-line-subtle px-3.5">
        <span className="min-w-0 flex-1 truncate text-ui font-semibold text-fg">{t('agent.session.title')}</span>
        {onNew ? (
          <Button variant="ghost" size="icon-sm" className="rounded-full" onClick={onNew} aria-label={t('agent.header.new')}>
            <MessageSquarePlus className="size-4" />
          </Button>
        ) : null}
        {onClose ? (
          <Button variant="ghost" size="icon-sm" className="rounded-full" onClick={onClose} aria-label={t('agent.session.close')}>
            <X className="size-4" />
          </Button>
        ) : null}
      </div>

      {sessions.length === 0 ? (
        <div className="flex h-full min-h-60 flex-col items-center justify-center px-6 py-8 text-center">
          <History className="size-5 opacity-30" />
          <div className="mt-3 text-body font-medium text-fg">{t('agent.history.empty')}</div>
          <div className="mt-1 text-caption text-muted">{t('agent.history.emptyHint')}</div>
        </div>
      ) : (
        <div className="thin-scrollbar min-h-0 min-w-0 flex-1 space-y-0.5 overflow-y-auto px-2 py-2.5">
          {sessions.map((session) => {
            const active = session.sessionId === activeSessionId
            const editing = editingId === session.sessionId
            return (
              <div
                key={session.sessionId}
                className={cn(
                  'group/session relative flex w-full items-center gap-1 rounded-lg px-2.5 py-2 text-left transition-colors',
                  active ? 'bg-line-subtle text-fg' : 'bg-transparent text-muted hover:bg-line-subtle/60 hover:text-fg',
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
                      className="flex w-full min-w-0 items-center text-left"
                      aria-current={active ? 'page' : undefined}
                      onClick={() => onSelect(session.sessionId)}
                    >
                      <span className="min-w-0 flex-1">
                        <span className="block truncate text-caption font-medium text-fg">
                          {session.title || t('agent.session.untitled')}
                        </span>
                        {session.preview ? (
                          <span className="mt-0.5 block truncate text-label text-muted" title={session.preview}>
                            {session.preview}
                          </span>
                        ) : null}
                      </span>
                    </button>
                    <div className="pointer-events-none absolute right-1.5 top-1/2 flex -translate-y-1/2 items-center gap-0.5 rounded-full bg-sunken/95 p-0.5 opacity-0 backdrop-blur-sm transition-opacity duration-[var(--motion-dur-fast)] group-hover/session:pointer-events-auto group-hover/session:opacity-100 group-focus-within/session:pointer-events-auto group-focus-within/session:opacity-100">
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
                          aria-label={session.pinned ? t('agent.session.unpin', { title: session.title }) : t('agent.session.pin', { title: session.title })}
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
          })}
        </div>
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
