import { useState } from 'react'
import { History, MessageSquarePlus, Pin, PinOff, Trash2, X } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { cn } from '@/shared/ui/cn'
import type { AgentSessionSummary } from '../model/types'

/**
 * 会话侧栏 / 抽屉列表：工具条（标题 + 新建 + 关闭）、条目（标题 + 预览）、
 * 置顶切换、删除二次确认。历史数据缺口 B-06；空态展示占位文案。
 * 结构对齐老 `AgentSessionList`：条目无图标圆底，动作钮 size-7 圆形。
 */

export interface AgentSessionSidebarProps {
  sessions: AgentSessionSummary[]
  activeSessionId?: string
  onSelect: (sessionId: string) => void
  onDelete: (sessionId: string) => void
  onPin?: (sessionId: string) => void
  onNew?: () => void
  onClose?: () => void
}

export function AgentSessionSidebar({ sessions, activeSessionId, onSelect, onDelete, onPin, onNew, onClose }: AgentSessionSidebarProps) {
  const t = useT()
  const [pendingDelete, setPendingDelete] = useState<string | null>(null)

  const pending = sessions.find((session) => session.sessionId === pendingDelete) ?? null

  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="flex shrink-0 items-center gap-1 border-b border-line-subtle p-1.5">
        <span className="min-w-0 flex-1 truncate text-body font-semibold text-fg">{t('agent.session.title')}</span>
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
        <div className="thin-scrollbar min-h-0 min-w-0 flex-1 space-y-1 overflow-y-auto px-1 py-2">
          {sessions.map((session) => {
            const active = session.sessionId === activeSessionId
            return (
              <div
                key={session.sessionId}
                className={cn(
                  'flex w-full items-center rounded-lg px-1.5 py-2 text-left transition-colors',
                  active ? 'bg-line-subtle' : 'bg-transparent hover:bg-line-subtle',
                )}
              >
                <button
                  type="button"
                  className="flex w-full min-w-0 items-center text-left"
                  aria-current={active ? 'page' : undefined}
                  onClick={() => onSelect(session.sessionId)}
                >
                  <span className="min-w-0 flex-1">
                    <span className="block truncate text-ui font-medium text-fg">{session.title}</span>
                    <span className="mt-0.5 block truncate text-label text-muted" title={session.preview}>
                      {session.preview}
                    </span>
                  </span>
                </button>
                <div className="flex shrink-0 items-center gap-0.5">
                  {onPin ? (
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      className="h-7 w-7 rounded-full"
                      aria-pressed={session.pinned}
                      aria-label={session.pinned ? t('agent.session.unpin', { title: session.title }) : t('agent.session.pin', { title: session.title })}
                      onClick={(event) => {
                        event.stopPropagation()
                        onPin(session.sessionId)
                      }}
                    >
                      {session.pinned ? <PinOff className="size-3.5" /> : <Pin className="size-3.5" />}
                    </Button>
                  ) : null}
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    className="h-7 w-7 rounded-full text-danger opacity-80"
                    aria-label={t('agent.history.delete')}
                    onClick={(event) => {
                      event.stopPropagation()
                      setPendingDelete(session.sessionId)
                    }}
                  >
                    <Trash2 className="size-3.5" />
                  </Button>
                </div>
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
