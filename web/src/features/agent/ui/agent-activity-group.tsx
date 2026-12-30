import { Task, TaskTrigger, TaskContent } from '@/shared/ui/ai-elements/task'
import { AgentMediaResult } from './agent-media-result'
import { useEffect, useRef, useState } from 'react'
import { Brain, ChevronDown } from 'lucide-react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { useElapsedMs } from '../hooks/use-elapsed-ms'
import {
  formatDurationParts,
  hasActivityFailure,
  latestToolSummary,
  resolveActivityExpanded,
  summarizeToolCategories,
} from '../model/activity-summary'
import { reasoningPreview } from '../model/reasoning-preview'
import { CATEGORY_KEY, hasToolPresentation, toolCategory } from '../model/tool-presentation'
import type { ReasoningEntry, SkillSummary, ToolCallEntry } from '../model/types'
import type { AgentMediaTaskPort } from '../api/ports'
import { AgentToolCard, CATEGORY_ICON } from './agent-tool-card'

/**
 * 统一活动折叠块（全应用唯一一份）：承载模型思考等待态、思维链段落与工具调用步骤。
 *
 * - 进行态（live）：标题动态跳动（思考中… / 已工作 12s），文字带 Shimmer 扫光，
 *   有详情时默认展开；用户本轮手动收起后保持收起。
 * - 完成态：扫光停止，标题定格为总耗时与/或工具类别聚合摘要；
 *   live -> completed 边沿自动折叠一次，用户点击箭头二次展开后不再自动收起。
 * - 历史已完成消息默认折叠，无详情时不渲染无用展开箭头。
 */

export interface AgentActivityGroupProps {
  reasoning: readonly ReasoningEntry[]
  tools: readonly ToolCallEntry[]
  live: boolean
  startedAt?: number
  completedAt?: number
  createdAt?: number
  onFocusNode?: (nodeId: string) => void
  skills?: readonly SkillSummary[]
  mediaTasks?: AgentMediaTaskPort
}

function formatDurationText(
  durationMs: number,
  t: ReturnType<typeof useT>,
): string {
  const parts = formatDurationParts(durationMs)
  if (parts.unit === 'seconds') {
    return t('agent.message.activity.durationSeconds', { seconds: parts.seconds })
  }
  return t('agent.message.activity.durationMinutes', {
    minutes: parts.minutes,
    seconds: String(parts.seconds).padStart(2, '0'),
  })
}

export function AgentActivityGroup({
  reasoning,
  tools,
  live,
  startedAt,
  completedAt,
  createdAt,
  onFocusNode,
  skills,
  mediaTasks,
}: AgentActivityGroupProps) {
  const t = useT()
  const [manualExpanded, setManualExpanded] = useState<boolean | null>(null)
  const prevLiveRef = useRef(live)

  useEffect(() => {
    if (prevLiveRef.current && !live) {
      // 进行态 -> 完成态边沿自动折叠一次；之后用户二次展开保持展开。
      setManualExpanded(null)
    }
    prevLiveRef.current = live
  }, [live])

  const elapsedMs = useElapsedMs({ live, startedAt, completedAt, createdAt })
  const hasDetails = reasoning.length > 0 || tools.length > 0
  const expanded = resolveActivityExpanded(live, hasDetails, manualExpanded)
  const failed = hasActivityFailure(tools)
  const sheen = live && !failed

  const lastTool = tools.length > 0 ? tools[tools.length - 1] : undefined
  const HeaderIcon = lastTool ? CATEGORY_ICON[toolCategory(lastTool)] : Brain

  const durationText =
    elapsedMs !== null ? formatDurationText(elapsedMs, t) : null

  let title: string
  if (live) {
    title =
      elapsedMs === null || elapsedMs < 1000
        ? t('agent.message.activity.thinking')
        : t('agent.message.activity.working', { duration: durationText! })
  } else if (durationText !== null) {
    title = t('agent.message.activity.worked', { duration: durationText })
  } else if (failed) {
    title = t('agent.message.activity.failed')
  } else if (reasoning.length > 0) {
    title = t('agent.message.reasoning')
  } else {
    title = t('agent.message.activity.done')
  }

  const categorySummary = summarizeToolCategories(tools)
    .map((category) => t(CATEGORY_KEY[category] as MessageKey))
    .join(t('agent.message.activity.listSeparator'))

  const preview = reasoningPreview(reasoning)
  const liveToolLine = lastTool && hasToolPresentation(lastTool)
    ? t(CATEGORY_KEY[toolCategory(lastTool)] as MessageKey)
    : latestToolSummary(tools)

  const summary = live
    ? liveToolLine || (!expanded ? preview : '')
    : categorySummary || (!expanded ? preview : '')

  const badge =
    tools.length > 0
      ? t('agent.message.feed.steps', { count: tools.length })
      : reasoning.length > 1
        ? t('agent.message.reasoning.segments', { count: reasoning.length })
        : null

  const headerContent = (
    <>
      <span
        className={`grid size-5 shrink-0 place-items-center rounded-md border border-line-subtle bg-control-surface text-muted ${
          sheen ? 'animate-agent-breathe' : ''
        }`}
      >
        <HeaderIcon className="size-3.5" />
      </span>
      <span
        className={`whitespace-nowrap font-medium ${
          failed ? 'text-danger' : sheen ? 'animate-agent-sheen' : 'text-fg'
        }`}
      >
        {title}
      </span>
      {summary ? (
        <span
          className={`min-w-0 truncate ${
            failed
              ? 'text-danger'
              : sheen && liveToolLine
                ? 'animate-agent-sheen'
                : 'text-faint'
          }`}
        >
          {!live || !liveToolLine ? `· ${summary}` : summary}
        </span>
      ) : null}
      {badge ? (
        <span className="shrink-0 rounded-md bg-control-surface px-1.5 text-label leading-4 text-muted">
          {badge}
        </span>
      ) : null}
      {hasDetails ? (
        <ChevronDown
          className={`size-3 shrink-0 text-faint transition-transform ${
            expanded ? 'rotate-0' : '-rotate-90'
          }`}
        />
      ) : null}
    </>
  )

  return (
    <div
      className="flex min-w-0 flex-col gap-1"
      data-agent-activity=""
      data-state={live ? 'live' : failed ? 'failed' : 'completed'}
    >
      <Task open={expanded} onOpenChange={setManualExpanded}>
        {hasDetails ? (
          <TaskTrigger title={title}>
            <button
              type="button"
              className={`inline-flex min-h-[30px] w-fit max-w-full items-center gap-2 rounded-md px-1.5 py-1.5 text-left text-caption text-muted transition-colors hover:text-fg ${
                failed ? 'bg-danger-soft/40' : ''
              }`}
            >
              {headerContent}
            </button>
          </TaskTrigger>
        ) : (
          <div
            className={`inline-flex min-h-[28px] w-fit max-w-full items-center gap-2 rounded-md px-1.5 py-1 text-caption text-muted ${
              failed ? 'bg-danger-soft/40' : ''
            }`}
          >
            {headerContent}
          </div>
        )}

        {expanded && hasDetails ? (
          <TaskContent role="region" aria-label={t('agent.message.activity.aria')}>
            {reasoning.length > 0 ? (
              <div className="flex max-h-[min(200px,26vh)] flex-col gap-1.5 overflow-y-auto">
                {reasoning.map((entry) => {
                  const entryLive = entry.streaming === true || (live && !entry.text)
                  const emptyText = entryLive
                    ? t('agent.message.reasoningActive')
                    : t('agent.message.reasoning.previewFallback')
                  return entry.text ? (
                    <div
                      key={entry.id}
                      className="whitespace-pre-wrap text-caption leading-[1.7] text-muted"
                    >
                      {entry.text}
                    </div>
                  ) : (
                    <div
                      key={entry.id}
                      className="text-caption leading-[1.7] text-faint"
                    >
                      {emptyText}
                    </div>
                  )
                })}
              </div>
            ) : null}

            {tools.length > 0 ? (
              <div className="flex min-w-0 flex-col gap-1">
                {tools.map((tool, index) => (
                  <div
                    key={tool.id}
                    className="animate-agent-rise"
                    style={{ animationDelay: `${Math.min(index, 3) * 30}ms` }}
                  >
                    <AgentToolCard call={tool} skills={skills} onFocusNode={onFocusNode} readOnly />
                  </div>
                ))}
              </div>
            ) : null}
          </TaskContent>
        ) : null}
      </Task>
      {tools.map((tool) => tool.mediaTask ? (
        <AgentMediaResult key={tool.mediaTask.taskId} task={tool.mediaTask} mediaTasks={mediaTasks} />
      ) : null)}
    </div>
  )
}
