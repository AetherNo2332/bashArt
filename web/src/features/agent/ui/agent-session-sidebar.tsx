import { History, Trash2 } from 'lucide-react'
import { formatDateTime } from '@/i18n'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Tag } from '@/shared/ui/tag'
import type { AgentSessionSummary } from '../model/types'

/**
 * 会话侧栏 / 抽屉列表：置顶标记、预览、时间、删除确认。
 * 历史数据缺口 B-06；空态展示占位文案。
 */

export interface AgentSessionSidebarProps {
  sessions: AgentSessionSummary[]
  onSelect: (sessionId: string) => void
  onDelete: (sessionId: string) => void
}

export function AgentSessionSidebar({ sessions, onSelect, onDelete }: AgentSessionSidebarProps) {
  const t = useT()

  if (sessions.length === 0) {
    return (
      <div className="flex h-full flex-col items-center justify-center gap-2 px-6 py-8 text-center">
        <History className="size-5 text-faint" />
        <span className="text-caption text-muted">{t('agent.history.empty')}</span>
      </div>
    )
  }

  return (
    <div className="flex h-full flex-col gap-1 overflow-y-auto p-2">
      {sessions.map((session) => (
        <div
          key={session.sessionId}
          role="button"
          tabIndex={0}
          onClick={() => onSelect(session.sessionId)}
          onKeyDown={(event) => {
            if (event.key === 'Enter') onSelect(session.sessionId)
          }}
          className="flex flex-col gap-1 rounded-md px-2 py-2 hover:bg-line-subtle"
        >
          <div className="flex items-center gap-2">
            <span className="min-w-0 flex-1 truncate text-ui text-fg">{session.title}</span>
            {session.pinned ? <Tag tone="info">{t('agent.history.pinned')}</Tag> : null}
            <Button
              variant="ghost"
              size="icon-sm"
              aria-label={t('agent.history.delete')}
              onClick={(event) => {
                event.stopPropagation()
                onDelete(session.sessionId)
              }}
            >
              <Trash2 className="size-3.5" />
            </Button>
          </div>
          <span className="line-clamp-2 text-caption text-muted">{session.preview}</span>
          <span className="text-caption text-faint">{formatDateTime(session.updatedAt)}</span>
        </div>
      ))}
    </div>
  )
}
