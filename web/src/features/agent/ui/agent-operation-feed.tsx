import { useId, useState } from 'react'
import { ChevronDown } from 'lucide-react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { CATEGORY_KEY, toolCategory } from '../model/tool-presentation'
import type { ToolCallEntry } from '../model/types'
import { AgentToolCard, CATEGORY_ICON } from './agent-tool-card'

/**
 * 操作记录聚合段：连续工具调用折成一行折叠记录；展开后逐条只读展示。
 * live 流光 / 失败段危险色 / 步骤错峰入场均在本组件内闭环。
 */

interface AgentOperationFeedProps {
  tools: readonly ToolCallEntry[]
  live: boolean
  onFocusNode?: (nodeId: string) => void
}

export function AgentOperationFeed({ tools, live, onFocusNode }: AgentOperationFeedProps) {
  const t = useT()
  const contentId = useId()
  const [expanded, setExpanded] = useState(false)

  if (tools.length === 0) return null

  const last = tools[tools.length - 1]
  if (!last) return null
  const category = toolCategory(last)
  const failed = tools.some((tool) => tool.status === 'failed' || tool.status === 'rejected')
  const latestSummary = last.summary ?? last.toolName
  const sheen = live && !failed
  const CategoryIcon = CATEGORY_ICON[category]

  return (
    <div className="flex min-w-0 flex-col gap-0.5">
      <button
        type="button"
        aria-expanded={expanded}
        aria-controls={contentId}
        onClick={() => setExpanded((value) => !value)}
        className={`inline-flex min-h-[30px] items-center gap-2 rounded-md px-1.5 py-1.5 text-caption text-muted transition-colors hover:text-fg ${
          failed ? 'bg-danger-soft/40' : ''
        }`}
      >
        <span className="grid size-5 shrink-0 place-items-center rounded-md border border-line-subtle bg-control-surface text-muted">
          <CategoryIcon className="size-3.5" />
        </span>
        <span className="whitespace-nowrap font-medium text-fg">{t(CATEGORY_KEY[category] as MessageKey)}</span>
        <span className={`min-w-0 flex-1 truncate ${failed ? 'text-danger' : ''} ${sheen ? 'animate-agent-sheen' : ''}`}>
          {latestSummary}
        </span>
        <span className="rounded-md bg-control-surface px-1.5 text-label leading-4 text-muted">
          {t('agent.message.feed.steps', { count: tools.length })}
        </span>
        <ChevronDown className={`size-3 shrink-0 text-faint transition-transform ${expanded ? 'rotate-90' : ''}`} />
      </button>
      {expanded ? (
        <div id={contentId} className="mt-0.5 flex flex-col gap-1">
          {tools.map((tool, index) => (
            <div
              key={tool.id}
              className="animate-agent-rise"
              style={{ animationDelay: `${Math.min(index, 3) * 30}ms` }}
            >
              <AgentToolCard call={tool} onFocusNode={onFocusNode} readOnly />
            </div>
          ))}
        </div>
      ) : null}
    </div>
  )
}
