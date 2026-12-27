import { useState } from 'react'
import { TaskItem } from '@/shared/ui/ai-elements/task'
import {
  CheckCircle2,
  CircleAlert,
  CircleDot,
  Eye,
  FileText,
  ListTree,
  BookOpen,
  FolderOpen,
  PenLine,
  Plus,
  SlidersHorizontal,
  XCircle,
  Film,
  ImagePlus,
  Coins,
  ListChecks,
  type LucideIcon,
} from 'lucide-react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Tag } from '@/shared/ui/tag'
import {
  CATEGORY_KEY,
  hasToolPresentation,
  skillDetail,
  skillFailureKey,
  workbenchDetail,
  ERROR_DETAIL_LIMIT,
  STATUS_KEY,
  STATUS_TONE,
  toolCategory,
  type ToolStatus,
} from '../model/tool-presentation'
import type { SkillSummary, ToolCallEntry, ToolCategory, ToolNodeAction } from '../model/types'

/**
 * 工具调用卡：类别 chip + 摘要 + 状态徽标；节点定位链接、错误折叠、任务 ID 与自动纠正分组。
 * 定位端口由装配层注入；无注入时链接 disabled。
 */

const STATUS_ICON: Record<ToolStatus, LucideIcon> = {
  running: CircleDot,
  done: CheckCircle2,
  failed: XCircle,
  noop: CircleAlert,
  rejected: XCircle,
  pending: CircleDot,
}

const STATUS_ICON_TONE: Record<ToolStatus, 'text-success' | 'text-danger' | 'text-warning' | 'text-info' | 'text-muted'> = {
  running: 'text-info',
  done: 'text-success',
  failed: 'text-danger',
  noop: 'text-warning',
  rejected: 'text-danger',
  pending: 'text-muted',
}

const CATEGORY_ICON: Record<ToolCategory, LucideIcon> = {
  skillRead: BookOpen,
  skillList: FolderOpen,
  models: ListTree,
  quote: Coins,
  progress: ListChecks,
  imageGeneration: ImagePlus,
  videoGeneration: Film,
  read: ListTree,
  info: FileText,
  vision: Eye,
  create: Plus,
  operate: PenLine,
  other: SlidersHorizontal,
}

export { CATEGORY_ICON }

interface AgentToolCardProps {
  call: ToolCallEntry
  skills?: readonly SkillSummary[]
  onFocusNode?: (nodeId: string) => void
  /** 操作聚合段内的只读条目：隐藏状态列与状态徽标（与上游 operation-list 口径一致）。 */
  readOnly?: boolean
}

function ActionLink({ action, disabled, onFocus }: { action: ToolNodeAction; disabled: boolean; onFocus?: (nodeId: string) => void }) {
  const t = useT()
  return (
    <button
      type="button"
      disabled={disabled}
      aria-label={t('agent.message.tool.focusNode', { title: action.title })}
      onClick={() => onFocus?.(action.nodeId)}
      className="min-w-0 rounded-md bg-control-surface px-3 py-2 text-label leading-5 text-fg transition-colors hover:bg-control-surface-hover disabled:cursor-not-allowed disabled:bg-control-surface-disabled disabled:text-muted disabled:hover:bg-control-surface-disabled"
    >
      <span className="break-words">{action.title}</span>
    </button>
  )
}

export function AgentToolCard({ call, skills, onFocusNode, readOnly = false }: AgentToolCardProps) {
  const t = useT()
  const [expanded, setExpanded] = useState(false)
  const category = toolCategory(call)
  const CategoryIcon = CATEGORY_ICON[category]
  const StatusIcon = STATUS_ICON[call.status]
  const actions = call.actions ?? []
  const listed = call.listed === true
  const visibleActions = listed ? actions.slice(0, 1) : actions
  const restActions = listed ? actions.slice(1) : []
  const longError = Boolean(call.error && call.error.length > ERROR_DETAIL_LIMIT)
  if (hasToolPresentation(call)) {
    const submitting = (category === 'imageGeneration' || category === 'videoGeneration') && call.status === 'running'
    const isSkill = category === 'skillRead' || category === 'skillList'
    const skill = isSkill ? skillDetail(call, skills) : undefined
    const detail = isSkill ? undefined : workbenchDetail(call)
    const failureKey = isSkill ? skillFailureKey(call) : undefined
    return (
      <TaskItem className="flex flex-wrap items-center gap-2 py-1 text-caption">
        <CategoryIcon className="size-4" />
        <span className="text-fg">{t(skill?.continuation ? 'agent.activity.skillContinue' : CATEGORY_KEY[category] as MessageKey)}</span>
        {skill?.target && <span className="min-w-0 truncate" title={skill.target}>{skill.target}</span>}
        {skill?.count !== undefined && <span>{t('agent.activity.skillFiles', { n: skill.count })}</span>}
        {detail?.kind === 'count' && <span>{t('agent.activity.matches', { n: detail.value })}</span>}
        {detail?.kind === 'price' && <span>{t('agent.approval.generation.microcredits', { n: detail.value.toLocaleString() })}</span>}
        {detail?.kind === 'progress' && <span>{detail.value}%</span>}
        {(!isSkill || call.status !== 'done') && (
          <span className="ml-auto inline-flex items-center gap-1">
            <StatusIcon className={`size-3.5 ${STATUS_ICON_TONE[call.status]}`} />
            {t(failureKey ?? (submitting ? 'agent.message.tool.status.pending' : call.status === 'rejected' ? 'agent.activity.skip' : STATUS_KEY[call.status] as MessageKey))}
          </span>
        )}
      </TaskItem>
    )
  }
  const done = call.status === 'done'
  return (
    <div className="flex min-w-0 items-start gap-2.5 py-[5px] text-caption">
      {!readOnly ? (
        <StatusIcon className={`mt-[1px] grid size-5 shrink-0 place-items-center ${STATUS_ICON_TONE[call.status]}`} />
      ) : null}
      <div className="flex min-w-0 flex-1 flex-col gap-1">
        <div className="flex flex-wrap items-center gap-1.5 leading-5">
          <span className="inline-flex shrink-0 items-center gap-1 rounded-md bg-control-surface px-1.5 py-px text-label font-semibold leading-4 text-muted">
            <CategoryIcon className="size-3" />
            {t(CATEGORY_KEY[category] as MessageKey)}
          </span>
          {call.summary && !call.mediaTask ? (
            <span className="min-w-0 flex-1 truncate text-muted">{call.summary}</span>
          ) : null}
          {!readOnly && !done ? (
            <Tag tone={STATUS_TONE[call.status]}>{t(STATUS_KEY[call.status] as MessageKey)}</Tag>
          ) : null}
        </div>

        {visibleActions.length > 0 ? (
          <div className="mt-2 flex flex-wrap gap-1">
            {visibleActions.map((action) => (
              <ActionLink
                key={action.nodeId}
                action={action}
                disabled={!onFocusNode}
                onFocus={onFocusNode}
              />
            ))}
            {restActions.length > 0 ? (
              <button
                type="button"
                onClick={() => setExpanded((value) => !value)}
                className="text-label text-muted transition-colors hover:text-fg hover:underline hover:underline-dotted hover:underline-offset-2"
              >
                {expanded
                  ? t('agent.message.tool.moreCollapsed', { count: restActions.length })
                  : t('agent.message.tool.more', { count: restActions.length })}
              </button>
            ) : null}
          </div>
        ) : null}
        {listed && expanded && restActions.length > 0 ? (
          <div className="flex flex-wrap gap-1">
            {restActions.map((action) => (
              <ActionLink
                key={action.nodeId}
                action={action}
                disabled={!onFocusNode}
                onFocus={onFocusNode}
              />
            ))}
          </div>
        ) : null}

        {call.error ? (
          longError ? (
            <details className="text-muted">
              <summary className="cursor-pointer text-label text-faint">
                {t('agent.message.tool.fullError')}
              </summary>
              <p className="mt-1 whitespace-pre-wrap text-muted">{call.error}</p>
            </details>
          ) : (
            <p className="whitespace-pre-wrap text-danger">{call.error}</p>
          )
        ) : null}

        {call.taskId ? (
          <div className="break-all text-label text-faint">
            {t('agent.message.tool.taskId', { taskId: call.taskId })}
          </div>
        ) : null}

        {call.retries && call.retries.length > 0 ? (
          <details className="text-muted">
            <summary className="cursor-pointer text-label text-faint">
              {call.retries.some((retry) => retry.total > retry.attempt)
                ? t('agent.message.tool.recover')
                : t('agent.message.tool.retryAttempt', {
                    label: call.toolName,
                    attempt: call.retries[call.retries.length - 1]?.attempt ?? 0,
                    total: call.retries[call.retries.length - 1]?.total ?? 0,
                  })}
            </summary>
            <ol className="mt-1 flex flex-col gap-0.5">
              {call.retries.map((retry) => (
                <li key={retry.attempt}>
                  {t('agent.message.tool.retryAttempt', {
                    label: retry.label,
                    attempt: retry.attempt,
                    total: retry.total,
                  })}
                </li>
              ))}
            </ol>
          </details>
        ) : null}
      </div>
    </div>
  )
}
