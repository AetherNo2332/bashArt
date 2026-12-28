import * as Dialog from '@radix-ui/react-dialog'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n/index'
import { Button } from '@/shared/ui/button'
import { Tag, type TagTone } from '@/shared/ui/tag'
import { useCopyText } from '../hooks/use-copy-text'
import type { TaskFailure } from '../model/errors'
import { formatCredits, formatLogTime, formatTaskTime, progressPercent, showsProgress } from '../model/format'
import { TASK_LABEL_KEYS, TAB_LABEL_KEY } from '../model/labels'
import type {
  TaskAssetResolveMode,
  TaskAxisAvailability,
  TaskCancelResult,
  TaskResolvedAssetURL,
  TaskRetryGateResult,
} from '../model/ports'
import {
  cancelGateAllowed,
  isRetryBlocked,
  rescueGateAvailability,
  retryGateAvailability,
} from '../model/status'
import type { TaskItem, TaskLogEntry, TaskLogLevel, TaskRescueResult } from '../model/types'
import { TaskActionFeedback } from './action-feedback'
import { TaskErrorBanner } from './error-banner'
import { KindIcon } from './kind-icon'
import { TaskMediaResource } from './media-resource'
import { ProgressBar } from './progress-bar'
import { TaskStatusBadge } from './task-status-badge'

const LOG_TONE: Record<TaskLogLevel, TagTone> = {
  info: 'default',
  warn: 'warning',
  error: 'danger',
}

/** 重存后端错误 code → 友好文案键；未命中回落通用分类文案。 */
const RESCUE_ERROR_KEY: Readonly<Record<string, MessageKey>> = {
  'task.insufficient_credits': 'tasks.error.insufficient_credits',
  'task.media_recovery_refunded': 'tasks.error.recovery_refunded',
  'task.recovery_state_conflict': 'tasks.error.recovery_conflict',
  'task.recovery_idempotency_conflict': 'tasks.error.recovery_conflict',
  'task.recovery_unavailable': 'tasks.error.recovery_unavailable',
}

function rescueErrorKey(code: string): MessageKey | null {
  return RESCUE_ERROR_KEY[code] ?? null
}

export interface TaskDetailModalProps {
  task: TaskItem | null
  logs: TaskLogEntry[]
  /** 日志读轴是否有后端端点（false → 显示缺口说明，不伪造日志）。 */
  logsAvailable: boolean
  /** 日志是否还有下一页；true → 展示“加载更多”追加按钮。 */
  logsHasNext: boolean
  logsLoadingMore: boolean
  onLoadMoreLogs: () => void
  loading: boolean
  availability: TaskAxisAvailability
  busy: boolean
  /** 详情快照读取失败（分类化）。 */
  error: TaskFailure | null
  /** 写动作失败（分类化）。 */
  lastError: TaskFailure | null
  /** 重试授权门禁结果（不是重跑成功）。 */
  lastRetry: TaskRetryGateResult | null
  lastCancel: TaskCancelResult | null
  /** 主人端重存回执（recovered / replayed + 产物资源）；null = 尚未执行。 */
  lastRescue: TaskRescueResult | null
  /** 最近一次只读上游事实查询结果；null = 尚未查询。 */
  lastProviderQuery: Record<string, string> | null
  /** 按资源 ID 签出产物读地址（预览 / 播放 / 下载）；未注入时诚实拒绝。 */
  resolveResource: (
    resourceId: string,
    mode: TaskAssetResolveMode,
  ) => Promise<TaskResolvedAssetURL>
  onClose: () => void
  onRetry: (taskId: string) => void
  onCancel: (taskId: string) => void
  onRecoverMedia: (taskId: string) => void
  onQueryProvider: (taskId: string) => void
  onExportDiagnostics: (taskId: string) => void
  onOpenSync: (taskId: string) => void
}

/** 从真实任务投影派生详情“任务事实”列表；只展示读面存在的字段，不补造参数。 */
function taskFacts(task: TaskItem): Array<[string, string]> {
  const facts: Array<[string, string]> = []
  const push = (label: string, value: string | null | undefined): void => {
    if (value !== null && value !== undefined && value.trim() !== '') facts.push([label, value])
  }
  push('status', task.status)
  push('type', task.type)
  push('capability', task.capability)
  push('operation', task.operation)
  push('consumer_kind', task.consumerKind)
  push(
    'target',
    task.targetKind !== '' || task.targetId !== '' ? `${task.targetKind}:${task.targetId}` : '',
  )
  push('business_ref', task.businessRef)
  push('logical_model_id', task.modelId)
  push('model', task.modelKey)
  push('stage', task.stage)
  push('attempts', String(task.attempts))
  push('provider_request_id', task.providerRequestId)
  if (task.cancelRequested) push('cancel_requested', 'true')
  push('cancel_reason', task.cancelReason)
  push('provider_cancel_status', task.providerCancelStatus)
  if (task.unbilled) push('unbilled', 'true')
  if (task.billing !== null) {
    push('billing.order_id', task.billing.orderId)
    push('billing.status', task.billing.status)
    push('billing.amount_microcredits', String(task.billing.amountMicrocredits))
    push('billing.charged_microcredits', String(task.billing.chargedMicrocredits))
    push('billing.refunded_microcredits', String(task.billing.refundedMicrocredits))
  }
  push('created_at', formatTaskTime(task.createdAt))
  push('updated_at', formatTaskTime(task.updatedAt))
  push('completed_at', task.completedAt !== null ? formatTaskTime(task.completedAt) : '')
  return facts
}

/** 任务详情弹窗：真实快照 / 资源 / 运行日志 / 任务事实 / 上游事实 / 原始结果 + 按轴启用的动作底栏。 */
export function TaskDetailModal(props: TaskDetailModalProps) {
  const t = useT()
  const {
    task,
    logs,
    logsAvailable,
    logsHasNext,
    logsLoadingMore,
    onLoadMoreLogs,
    loading,
    availability,
    busy,
    error,
    lastError,
    lastRetry,
    lastCancel,
    lastRescue,
    lastProviderQuery,
    resolveResource,
    onClose,
    onRetry,
    onCancel,
    onRecoverMedia,
    onQueryProvider,
    onExportDiagnostics,
    onOpenSync,
  } = props
  const copy = useCopyText()

  if (task === null) return null

  const retryGate = retryGateAvailability(task)
  const retryDisabled = !availability.retryGate || busy || loading || !retryGate.allowed
  const retryTitle = !availability.retryGate
    ? t('tasks.detail.gapAction')
    : retryGate.allowed
      ? t('tasks.action.retryHint')
      : (retryGate.reason ?? (isRetryBlocked(task.status) ? t('tasks.action.retryBlocked') : t('tasks.detail.gapAction')))

  const cancelDisabled =
    !availability.cancel || busy || loading || task.cancelRequested || !cancelGateAllowed(task)
  const cancelTitle = !availability.cancel
    ? t('tasks.detail.gapAction')
    : task.cancelRequested
      ? t('tasks.action.cancelAlreadyRequested')
      : cancelGateAllowed(task)
        ? t('tasks.action.cancelHint')
        : t('tasks.action.cancelBlocked')

  const rescueGate = rescueGateAvailability(task)
  const rescueDisabled = !availability.recoverMedia || busy || loading || !rescueGate.allowed
  const rescueTitle = !availability.recoverMedia
    ? t('tasks.detail.gapAction')
    : rescueGate.allowed
      ? t('tasks.action.recoverMediaHint')
      : t('tasks.action.recoverMediaBlocked')

  const progress = progressPercent(task)
  const creditsText = task.credits !== null ? formatCredits(task.credits) : ''
  const rescueFallbackKey = lastError !== null ? rescueErrorKey(lastError.code) : null
  const hasFeedback =
    error !== null || lastError !== null || lastRetry !== null || lastCancel !== null || lastRescue !== null

  return (
    <Dialog.Root open onOpenChange={(next) => (next ? undefined : onClose())}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-overlay bg-overlay" />
        <Dialog.Content className="fixed left-1/2 top-1/2 z-modal flex w-[min(var(--modal-width-wide),calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 flex-col gap-3 rounded-2xl border border-line bg-elevated shadow-xl">
          <header className="flex items-start justify-between gap-3 px-4 pt-3">
            <div className="flex min-w-0 flex-col gap-1">
              <Dialog.Title className="text-heading font-semibold text-fg">{task.title}</Dialog.Title>
              <div className="flex flex-wrap items-center gap-2">
                <TaskStatusBadge status={task.status} />
                <span className="text-caption text-muted">{t(TASK_LABEL_KEYS.kind[task.kind])}</span>
                {task.modelName.trim() !== '' ? (
                  <span className="text-caption text-muted">{task.modelName}</span>
                ) : null}
                {task.canvasName.trim() !== '' ? (
                  <span className="text-caption text-muted">{task.canvasName}</span>
                ) : null}
              </div>
            </div>
            <Button variant="ghost" size="sm" onClick={onClose}>
              {t('tasks.common.close')}
            </Button>
          </header>

          {showsProgress(task) && progress !== null ? (
            <div className="px-4">
              <ProgressBar value={progress} />
            </div>
          ) : null}

          {hasFeedback ? (
            <div className="flex flex-col gap-2 px-4">
              <TaskActionFeedback
                lastError={lastError}
                lastRetry={lastRetry}
                lastCancel={lastCancel}
              />
              {lastRescue !== null ? (
                <p className="text-caption text-fg">
                  {lastRescue.status === 'replayed'
                    ? t('tasks.action.rescueReplayed')
                    : t('tasks.action.rescueRecovered')}
                </p>
              ) : null}
              {rescueFallbackKey !== null ? (
                <p className="text-caption text-danger">{t(rescueFallbackKey)}</p>
              ) : null}
              {error !== null ? <TaskErrorBanner failure={error} /> : null}
            </div>
          ) : null}

          <DetailBody
            task={task}
            logs={logs}
            loading={loading}
            logsAvailable={logsAvailable}
            logsHasNext={logsHasNext}
            logsLoadingMore={logsLoadingMore}
            onLoadMoreLogs={onLoadMoreLogs}
            providerFacts={lastProviderQuery}
            resolveResource={resolveResource}
          />

          <footer className="flex flex-wrap items-center justify-end gap-2 px-4 pb-3">
            <Button
              variant="ghost"
              size="sm"
              title={t('tasks.detail.copyId')}
              onClick={() => void copy.copy(task.id)}
            >
              {copy.copied ? t('tasks.common.copied') : t('tasks.detail.copyId')}
            </Button>
            <Button
              variant="outline"
              size="sm"
              disabled={!availability.exportDiagnostics || busy || loading}
              title={t('tasks.detail.gapAction')}
              onClick={() => onExportDiagnostics(task.id)}
            >
              {t('tasks.detail.exportDiagnostics')}
            </Button>
            <Button
              variant="outline"
              size="sm"
              disabled={!availability.queryProvider || busy || loading}
              title={
                availability.queryProvider
                  ? t('tasks.detail.queryProviderHint')
                  : t('tasks.detail.gapAction')
              }
              onClick={() => onQueryProvider(task.id)}
            >
              {t('tasks.detail.queryProvider')}
            </Button>
            <Button
              variant="outline"
              size="sm"
              disabled={rescueDisabled}
              title={rescueTitle}
              onClick={() => onRecoverMedia(task.id)}
            >
              {t('tasks.detail.recoverMedia')}
            </Button>
            <Button
              variant="ghost"
              size="sm"
              disabled={cancelDisabled}
              title={cancelTitle}
              onClick={() => onCancel(task.id)}
            >
              {t('tasks.common.cancel')}
            </Button>
            <Button
              variant="default"
              size="sm"
              disabled={retryDisabled}
              title={retryTitle}
              onClick={() => onRetry(task.id)}
            >
              {t('tasks.common.retry')}
            </Button>
            <Button
              variant="subtle"
              size="sm"
              disabled={!availability.sync || busy || loading}
              title={t('tasks.sync.gap')}
              onClick={() => onOpenSync(task.id)}
            >
              {t('tasks.sync.title')}
            </Button>
          </footer>

          {creditsText !== '' ? (
            <p className="px-4 pb-2 text-caption text-muted">
              {t('tasks.row.credits', { credits: creditsText })}
            </p>
          ) : null}
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}

function DetailBody({
  task,
  logs,
  loading,
  logsAvailable,
  providerFacts,
  logsHasNext,
  logsLoadingMore,
  onLoadMoreLogs,
  resolveResource,
}: {
  task: TaskItem
  logs: TaskLogEntry[]
  loading: boolean
  logsAvailable: boolean
  providerFacts: Record<string, string> | null
  logsHasNext: boolean
  logsLoadingMore: boolean
  onLoadMoreLogs: () => void
  resolveResource: (
    resourceId: string,
    mode: TaskAssetResolveMode,
  ) => Promise<TaskResolvedAssetURL>
}) {
  const t = useT()
  if (loading) {
    return <p className="px-4 py-6 text-caption text-muted">{t('tasks.common.loading')}</p>
  }
  const facts = taskFacts(task)
  return (
    <div className="grid min-h-0 gap-3 overflow-y-auto px-4 md:grid-cols-[1fr_340px]">
      <section className="flex flex-col gap-3">
        {task.error !== null ? (
          <section className="flex flex-col gap-1 rounded-md border border-line bg-sunken p-3">
            <p className="text-ui font-medium text-danger">{t('tasks.detail.errorTitle')}</p>
            <p className="break-words text-caption text-fg">{task.error}</p>
          </section>
        ) : null}

        <section className="flex flex-col gap-1">
          <p className="text-label uppercase tracking-[var(--ls-caps)] text-muted">
            {t(TAB_LABEL_KEY.prompt)}
          </p>
          <p className="rounded-lg bg-sunken p-3 text-ui leading-[var(--lh-body)] text-fg">
            {task.prompt.trim() !== '' ? task.prompt : t('tasks.detail.promptUnavailable')}
          </p>
        </section>

        <section className="flex flex-col gap-1">
          <p className="text-label uppercase tracking-[var(--ls-caps)] text-muted">
            {t(TAB_LABEL_KEY.gallery)}
          </p>
          {task.media.length === 0 ? (
            <p className="text-caption text-muted">{t('tasks.detail.noGallery')}</p>
          ) : (
            <ul className="grid grid-cols-1 gap-2 sm:grid-cols-2">
              {task.media.map((media) => (
                <li
                  key={media.mediaId}
                  className="flex min-w-0 items-center gap-2 rounded-md bg-sunken p-2"
                >
                  <KindIcon kind={media.kind} className="size-5 shrink-0 text-muted" />
                  <div className="flex min-w-0 flex-1 flex-col gap-1">
                    <p className="truncate text-caption text-fg">{media.label}</p>
                    <p className="truncate text-caption text-muted">
                      {[media.mediaId, media.role ?? ''].filter((part) => part !== '').join(' · ')}
                    </p>
                    <TaskMediaResource media={media} resolve={resolveResource} />
                  </div>
                </li>
              ))}
            </ul>
          )}
        </section>

        <section className="flex flex-col gap-1">
          <p className="text-label uppercase tracking-[var(--ls-caps)] text-muted">
            {t(TAB_LABEL_KEY.logs)}
          </p>
          {logs.length === 0 ? (
            <p className="text-caption text-muted">
              {t(logsAvailable ? 'tasks.detail.noLogs' : 'tasks.detail.logsUnavailable')}
            </p>
          ) : (
            <div className="flex flex-col gap-2">
              <ul className="flex flex-col gap-1 rounded-md bg-sunken p-3">
                {logs.map((log, index) => (
                  <li key={index} className="flex items-center gap-2 text-caption">
                    <span className="shrink-0 font-mono text-muted">{formatLogTime(log.at)}</span>
                    <Tag tone={LOG_TONE[log.level]}>{log.level}</Tag>
                    <span className="min-w-0 flex-1 truncate text-fg">{log.message}</span>
                  </li>
                ))}
              </ul>
              {logsHasNext ? (
                <Button
                  variant="outline"
                  size="sm"
                  disabled={loading || logsLoadingMore}
                  onClick={onLoadMoreLogs}
                >
                  {logsLoadingMore ? t('tasks.common.loading') : t('tasks.detail.loadMoreLogs')}
                </Button>
              ) : null}
            </div>
          )}
        </section>
      </section>

      <aside className="flex flex-col gap-3 border-l border-line bg-sunken">
        <section className="flex flex-col gap-1">
          <p className="text-label uppercase tracking-[var(--ls-caps)] text-muted">
            {t(TAB_LABEL_KEY.facts)}
          </p>
          <dl className="flex flex-col gap-1 rounded-md bg-sunken p-3">
            {facts.map(([key, value]) => (
              <div key={key} className="flex items-start justify-between gap-2 text-caption">
                <dt className="shrink-0 font-mono text-muted">{key}</dt>
                <dd className="min-w-0 flex-1 break-words text-right text-fg">{value}</dd>
              </div>
            ))}
          </dl>
        </section>

        <section className="flex flex-col gap-1">
          <p className="text-label uppercase tracking-[var(--ls-caps)] text-muted">
            {t(TAB_LABEL_KEY.rawResult)}
          </p>
          {task.rawResult.trim() === '' ? (
            <p className="text-caption text-muted">{t('tasks.detail.noRawResult')}</p>
          ) : (
            <pre className="max-h-40 overflow-auto rounded-md bg-sunken p-3 text-caption text-fg">
              {task.rawResult}
            </pre>
          )}
        </section>

        {providerFacts !== null && Object.keys(providerFacts).length > 0 ? (
          <section className="flex flex-col gap-1">
            <p className="text-label uppercase tracking-[var(--ls-caps)] text-muted">
              {t('tasks.detail.providerFacts')}
            </p>
            <dl className="flex flex-col gap-1 rounded-md bg-sunken p-3">
              {Object.entries(providerFacts).map(([key, value]) => (
                <div key={key} className="flex items-start justify-between gap-2 text-caption">
                  <dt className="shrink-0 font-mono text-muted">{key}</dt>
                  <dd className="min-w-0 flex-1 break-words text-right text-fg">{value}</dd>
                </div>
              ))}
            </dl>
          </section>
        ) : null}
      </aside>
    </div>
  )
}
