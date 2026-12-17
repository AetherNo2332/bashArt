import { useId } from 'react'
import { Brain, ChevronDown } from 'lucide-react'
import { useT } from '@/i18n/react'
import { reasoningPreview } from '../model/reasoning-preview'
import type { ReasoningEntry } from '../model/types'

/**
 * 思考过程折叠组：折叠行（图标块 + 标题 + 预览 + 段数 + 箭头）与展开内容。
 * `aria-expanded` / `aria-controls` / region 语义透出；展开态不被新一轮流式重置。
 */

export interface AgentReasoningGroupProps {
  entry: ReasoningEntry
  expanded: boolean
  onToggle: () => void
  /** 段数徽标（可选；缺省不显式计数）。 */
  count?: number
}

export function AgentReasoningGroup({ entry, expanded, onToggle, count }: AgentReasoningGroupProps) {
  const t = useT()
  const contentId = useId()
  const live = entry.streaming === true
  const preview = reasoningPreview([entry])
  const emptyText = live ? t('agent.message.reasoningActive') : t('agent.message.reasoning.previewFallback')

  return (
    <div className="flex flex-col gap-1">
      <button
        type="button"
        aria-expanded={expanded}
        aria-controls={contentId}
        onClick={onToggle}
        className="inline-flex min-h-[30px] items-center gap-2 rounded-md px-1.5 py-1.5 text-caption text-muted transition-colors hover:text-fg"
      >
        <span
          className={`grid size-5 shrink-0 place-items-center rounded-md border border-line-subtle bg-control-surface text-muted ${
            live ? 'animate-agent-breathe' : ''
          }`}
        >
          <Brain className="size-3.5" />
        </span>
        <span className="whitespace-nowrap font-medium text-fg">{live ? t('agent.message.reasoning.live') : t('agent.message.reasoning')}</span>
        {!expanded && preview ? (
          <span className="min-w-0 flex-1 truncate text-faint">{preview}</span>
        ) : null}
        {count !== undefined && count > 1 ? (
          <span className="rounded-md bg-control-surface px-1.5 text-label leading-4 text-muted">
            {t('agent.message.reasoning.segments', { count })}
          </span>
        ) : null}
        <ChevronDown
          className={`size-3 shrink-0 text-faint transition-transform ${expanded ? 'rotate-90' : ''}`}
        />
      </button>
      {expanded ? (
        <div
          id={contentId}
          role="region"
          aria-label={t('agent.message.reasoning')}
          className="ml-7 max-h-[min(180px,24vh)] overflow-y-auto border-l border-line-subtle pl-2"
        >
          {entry.text ? (
            <div className="text-caption leading-[1.75] text-muted">{entry.text}</div>
          ) : (
            <div className="text-caption leading-[1.75] text-faint">{emptyText}</div>
          )}
        </div>
      ) : null}
    </div>
  )
}
