import { useEffect, useState } from 'react'
import {
  CheckCircle2,
  CircleAlert,
  CircleDot,
  Eye,
  FileText,
  ListTree,
  PenLine,
  Plus,
  SlidersHorizontal,
  XCircle,
  Film,
  ImagePlus,
  LoaderCircle,
  type LucideIcon,
} from 'lucide-react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Tag } from '@/shared/ui/tag'
import {
  CATEGORY_KEY,
  ERROR_DETAIL_LIMIT,
  STATUS_KEY,
  STATUS_TONE,
  toolCategory,
  type ToolStatus,
} from '../model/tool-presentation'
import type { AgentMediaTaskRef, ToolCallEntry, ToolCategory, ToolNodeAction } from '../model/types'
import type { AgentMediaTaskPort } from '../api/ports'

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

const MEDIA_TASK_STATUS_KEY: Record<AgentMediaTaskRef['status'], MessageKey> = {
  queued: 'agent.mediaTask.status.queued',
  running: 'agent.mediaTask.status.running',
  succeeded: 'agent.mediaTask.status.succeeded',
  failed: 'agent.mediaTask.status.failed',
  cancelled: 'agent.mediaTask.status.cancelled',
}

interface AgentToolCardProps {
  call: ToolCallEntry
  mediaTasks?: AgentMediaTaskPort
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

export function AgentToolCard({ call, mediaTasks, onFocusNode, readOnly = false }: AgentToolCardProps) {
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
  const done = call.status === 'done'
  const [media, setMedia] = useState<readonly { resourceId: string; kind: 'image' | 'video'; label: string; url: string }[]>([])
  const [taskStatus, setTaskStatus] = useState<AgentMediaTaskRef['status']>(call.mediaTask?.status ?? 'queued')
  const [refreshKey, setRefreshKey] = useState(0)
  const [taskError, setTaskError] = useState('')
  const [cancelling, setCancelling] = useState(false)

  useEffect(() => {
    const taskId = call.mediaTask?.taskId
    if (!taskId || !mediaTasks) return
    let stopped = false
    let timer: ReturnType<typeof setTimeout> | undefined
    const refresh = async () => {
      try {
        const snapshot = await mediaTasks.get(taskId)
        if (stopped) return
        setTaskStatus(snapshot.status)
        setTaskError('')
        const resolved = await Promise.all(snapshot.media.map(async (item) => ({
          ...item,
          url: await mediaTasks.resolve(item.resourceId),
        })))
        if (stopped) return
        if (snapshot.status === 'succeeded' && !resolved.some((item) => item.url)) {
          setTaskError(t('agent.mediaTask.loadFailed'))
        }
        setMedia(resolved.filter((item) => item.url !== ''))
        if (snapshot.status === 'queued' || snapshot.status === 'running') timer = setTimeout(() => void refresh(), 2500)
      } catch {
        if (!stopped) setTaskError(t('agent.mediaTask.loadFailed'))
      }
    }
    void refresh()
    return () => {
      stopped = true
      if (timer) clearTimeout(timer)
    }
  }, [call.mediaTask?.taskId, mediaTasks, t, refreshKey])

  const cancelMediaTask = async () => {
    const taskId = call.mediaTask?.taskId
    if (!taskId || !mediaTasks || cancelling) return
    setCancelling(true)
    try {
      await mediaTasks.cancel(taskId)
      setRefreshKey((value) => value + 1)
    } catch {
      setTaskError(t('agent.mediaTask.cancelFailed'))
    } finally {
      setCancelling(false)
    }
  }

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

        {call.mediaTask ? (
          <section className="mt-2 flex min-w-0 flex-col gap-2 rounded-lg border border-line-subtle bg-surface p-3" data-agent-media-task={call.mediaTask.taskId}>
            <div className="flex items-center gap-2 text-caption">
              {taskStatus === 'queued' || taskStatus === 'running' ? <LoaderCircle className="size-3.5 animate-spin text-info" /> : null}
              <span className="font-medium text-fg">{t('agent.mediaTask.title', { kind: call.mediaTask.kind === 'image' ? t('agent.mediaTask.image') : t('agent.mediaTask.video') })}</span>
              <Tag tone={taskStatus === 'failed' ? 'danger' : taskStatus === 'succeeded' ? 'success' : 'info'}>{t(MEDIA_TASK_STATUS_KEY[taskStatus])}</Tag>
              {(taskStatus === 'queued' || taskStatus === 'running') && mediaTasks ? (
                <button type="button" disabled={cancelling} onClick={() => void cancelMediaTask()} className="ml-auto rounded-md px-2 py-1 text-label text-muted hover:text-danger disabled:cursor-not-allowed disabled:bg-control-surface-disabled disabled:text-muted">
                  {cancelling ? t('agent.mediaTask.cancelling') : t('agent.mediaTask.cancel')}
                </button>
              ) : null}
            </div>
            {taskError ? (
              <div role="alert" className="flex gap-2 text-label text-danger">
                {taskError}
                <button type="button" className="text-info" onClick={() => setRefreshKey((value) => value + 1)}>
                  {t('agent.message.error.retry')}
                </button>
              </div>
            ) : null}
            {media.length > 0 ? (
              <div className="flex flex-wrap gap-2">
                {media.map((item) => (
                  <div key={item.resourceId} className="flex min-w-0 flex-col gap-1">
                    {item.kind === 'video' ? (
                      <video controls preload="metadata" src={item.url} className="max-h-64 max-w-full rounded-md bg-sunken" />
                    ) : (
                      <a href={item.url} target="_blank" rel="noreferrer" aria-label={t('agent.mediaTask.preview', { label: item.label })}>
                        <img src={item.url} alt={item.label} className="max-h-64 max-w-full rounded-md object-contain" />
                      </a>
                    )}
                    <a href={item.url} download className="w-fit text-label text-info hover:underline">{t('agent.mediaTask.download', { label: item.label })}</a>
                  </div>
                ))}
              </div>
            ) : null}
          </section>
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
