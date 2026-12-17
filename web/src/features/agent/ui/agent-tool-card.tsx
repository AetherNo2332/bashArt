import { Wrench } from 'lucide-react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Tag, type TagTone } from '@/shared/ui/tag'
import type { ToolCallEntry } from '../model/types'

/**
 * 工具调用卡：工具名 + 状态徽标 + 摘要。执行结果由后续批次接入。
 */

const STATUS_TONE: Record<ToolCallEntry['status'], TagTone> = {
  running: 'info',
  done: 'success',
  failed: 'danger',
}

const STATUS_KEY: Record<ToolCallEntry['status'], string> = {
  running: 'agent.message.tool.running',
  done: 'agent.message.tool.done',
  failed: 'agent.message.tool.failed',
}

export function AgentToolCard({ call }: { call: ToolCallEntry }) {
  const t = useT()
  return (
    <div className="flex items-center gap-2 rounded-md border border-line-subtle bg-surface px-3 py-2">
      <Wrench className="size-3.5 shrink-0 text-muted" />
      <span className="min-w-0 flex-1 truncate text-ui text-fg">{call.toolName}</span>
      {call.summary ? (
        <span className="hidden max-w-40 truncate text-caption text-muted sm:block">
          {call.summary}
        </span>
      ) : null}
      <Tag tone={STATUS_TONE[call.status]}>{t(STATUS_KEY[call.status] as MessageKey)}</Tag>
    </div>
  )
}
