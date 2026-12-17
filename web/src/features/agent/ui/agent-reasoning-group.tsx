import { Brain } from 'lucide-react'
import { useT } from '@/i18n/react'
import type { ReasoningEntry } from '../model/types'

/**
 * 思考过程折叠组：`aria-expanded` 透出展开态；展开内容不受新一轮流式影响。
 */

export interface AgentReasoningGroupProps {
  entry: ReasoningEntry
  expanded: boolean
  onToggle: () => void
}

export function AgentReasoningGroup({ entry, expanded, onToggle }: AgentReasoningGroupProps) {
  const t = useT()
  return (
    <div className="flex flex-col gap-1 rounded-md bg-sunken px-3 py-2">
      <button
        type="button"
        aria-expanded={expanded}
        onClick={onToggle}
        className="inline-flex items-center gap-2 text-caption text-muted transition-colors hover:text-fg"
      >
        <Brain className="size-3.5" />
        <span>{t('agent.message.reasoning')}</span>
      </button>
      {expanded ? (
        <div className="text-caption leading-[var(--lh-body)] text-muted">{entry.text}</div>
      ) : null}
    </div>
  )
}
