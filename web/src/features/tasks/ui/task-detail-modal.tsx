import * as Dialog from '@radix-ui/react-dialog'
import type { MessageKey } from '@/i18n/index'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Tag, type TagTone } from '@/shared/ui/tag'
import { useCopyText } from '../hooks/use-copy-text'
import { formatCredits, formatLogTime, formatTaskTime, progressPercent, showsProgress } from '../model/format'
import { isActive, isRetryBlocked } from '../model/status'
import type { TaskItem, TaskLogEntry, TaskLogLevel } from '../model/types'
import { KindIcon } from './kind-icon'
import { ProgressBar } from './progress-bar'
import { TaskStatusBadge } from './task-status-badge'
import { TASK_LABEL_KEYS } from './task-labels'

type DetailTab = 'gallery' | 'prompt' | 'logs' | 'parameters' | 'rawResult'

const TAB_LABEL_KEY: Record<DetailTab, MessageKey> = {
  gallery: 'tasks.detail.gallery',
  prompt: 'tasks.detail.prompt',
  logs: 'tasks.detail.logs',
  parameters: 'tasks.detail.parameters',
  rawResult: 'tasks.detail.rawResult',
}

const LOG_TONE: Record<TaskLogLevel, TagTone> = {
  info: 'default',
  warn: 'warning',
  error: 'danger',
}

export interface TaskDetailModalProps {
  task: TaskItem | null
  logs: TaskLogEntry[]
  loading: boolean
  available: boolean
  busy: boolean
  lastError: string | null
  onClose: () => void
  onRetry: (taskId: string) => void
  onCancel: (taskId: string) => void
  onRecoverMedia: (taskId: string) => void
  onQueryProvider: (taskId: string) => void
  onExportDiagnostics: (taskId: string) => void
  onOpenSync: (taskId: string) => void
}

/** 任务详情弹窗：结果画廊 / 提示词 / 日志 / 参数 / 原始结果分区 + 动作底栏。 */
export function TaskDetailModal(props: TaskDetailModalProps) {
  const t = useT()
  const {
    task,
    logs,
    loading,
    available,
    busy,
    lastError,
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

  const retryBlocked = isRetryBlocked(task.status)
  const cancellable = isActive(task.status)
  const progress = progressPercent(task)
  const creditsText = task.credits !== null ? formatCredits(task.credits) : ''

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
                <span className="text-caption text-muted">{task.modelName}</span>
                <span className="text-caption text-muted">{task.canvasName}</span>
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

          {lastError !== null ? (
            <p className="px-4 text-caption text-danger">{lastError}</p>
          ) : null}

          <DetailBody task={task} logs={logs} loading={loading} />

          <footer className="flex flex-wrap items-center justify-end gap-2 px-4 pb-3">
            <Button
              variant="ghost"
              size="sm"
              disabled={!available}
              title={t('tasks.detail.gapAction')}
              onClick={() => copy.copy(task.id)}
            >
              {copy.copied ? t('tasks.common.copied') : t('tasks.detail.copyId')}
            </Button>
            <Button
              variant="outline"
              size="sm"
              disabled={!available || busy}
              title={t('tasks.detail.gapAction')}
              onClick={() => onExportDiagnostics(task.id)}
            >
              {t('tasks.detail.exportDiagnostics')}
            </Button>
            <Button
              variant="outline"
              size="sm"
              disabled={!available || busy}
              title={t('tasks.detail.gapAction')}
              onClick={() => onQueryProvider(task.id)}
            >
              {t('tasks.detail.queryProvider')}
            </Button>
            <Button
              variant="outline"
              size="sm"
              disabled={!available || busy}
              title={t('tasks.detail.gapAction')}
              onClick={() => onRecoverMedia(task.id)}
            >
              {t('tasks.detail.recoverMedia')}
            </Button>
            <Button
              variant="ghost"
              size="sm"
              disabled={!available || busy || !cancellable}
              onClick={() => onCancel(task.id)}
            >
              {t('tasks.common.cancel')}
            </Button>
            <Button
              variant="default"
              size="sm"
              disabled={!available || busy || retryBlocked}
              title={retryBlocked ? t('tasks.action.retryBlocked') : t('tasks.detail.gapAction')}
              onClick={() => onRetry(task.id)}
            >
              {t('tasks.common.retry')}
            </Button>
            <Button
              variant="subtle"
              size="sm"
              disabled={!available}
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

function DetailBody({ task, logs, loading }: { task: TaskItem; logs: TaskLogEntry[]; loading: boolean }) {
  const t = useT()
  if (loading) {
    return <p className="px-4 py-6 text-caption text-muted">{t('tasks.common.loading')}</p>
  }
  return (
    <div className="grid min-h-0 gap-3 overflow-y-auto px-4 md:grid-cols-[1fr_340px]">
      <section className="flex flex-col gap-3">
        <section className="flex flex-col gap-1">
          <p className="text-label uppercase tracking-[var(--ls-caps)] text-faint">{t(TAB_LABEL_KEY.prompt)}</p>
          <p className="rounded-lg bg-sunken p-3 text-ui leading-[var(--lh-body)] text-fg">
            {task.prompt.trim() !== '' ? task.prompt : t('tasks.detail.noPrompt')}
          </p>
        </section>

        <section className="flex flex-col gap-1">
          <p className="text-label uppercase tracking-[var(--ls-caps)] text-faint">{t(TAB_LABEL_KEY.gallery)}</p>
          {task.media.length === 0 ? (
            <p className="text-caption text-muted">{t('tasks.detail.noGallery')}</p>
          ) : (
            <div className="grid grid-cols-3 gap-2">
              {task.media.map((media) => (
                <div
                  key={media.mediaId}
                  className="flex aspect-video items-center justify-center rounded-md bg-sunken text-muted"
                >
                  <KindIcon kind={media.kind} className="size-6" />
                </div>
              ))}
            </div>
          )}
        </section>

        <section className="flex flex-col gap-1">
          <p className="text-label uppercase tracking-[var(--ls-caps)] text-faint">{t(TAB_LABEL_KEY.logs)}</p>
          {logs.length === 0 ? (
            <p className="text-caption text-muted">{t('tasks.detail.noLogs')}</p>
          ) : (
            <ul className="flex flex-col gap-1 rounded-md bg-sunken p-3">
              {logs.map((log, index) => (
                <li key={index} className="flex items-center gap-2 text-caption">
                  <span className="shrink-0 font-mono text-faint">{formatLogTime(log.at)}</span>
                  <Tag tone={LOG_TONE[log.level]}>{log.level}</Tag>
                  <span className="min-w-0 flex-1 truncate text-fg">{log.message}</span>
                </li>
              ))}
            </ul>
          )}
        </section>
      </section>

      <aside className="flex flex-col gap-3 border-l border-line bg-sunken">
        <section className="flex flex-col gap-1">
          <p className="text-label uppercase tracking-[var(--ls-caps)] text-faint">
            {t('tasks.detail.parameters')}
          </p>
          {Object.keys(task.parameters).length === 0 ? (
            <p className="text-caption text-muted">{t('tasks.detail.noParameters')}</p>
          ) : (
            <dl className="flex flex-col gap-1 rounded-md bg-sunken p-3">
              {Object.entries(task.parameters).map(([key, value]) => (
                <div key={key} className="flex items-start justify-between gap-2 text-caption">
                  <dt className="text-muted">{key}</dt>
                  <dd className="min-w-0 flex-1 truncate text-fg">{value}</dd>
                </div>
              ))}
            </dl>
          )}
        </section>

        <section className="flex flex-col gap-1">
          <p className="text-label uppercase tracking-[var(--ls-caps)] text-faint">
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

        <dl className="flex flex-col gap-1 rounded-md bg-sunken p-3 text-caption">
          <div className="flex justify-between gap-2">
            <dt className="text-muted">{t('tasks.detail.time')}</dt>
            <dd className="text-fg">{formatTaskTime(task.updatedAt)}</dd>
          </div>
          <div className="flex justify-between gap-2">
            <dt className="text-muted">{t('tasks.detail.id')}</dt>
            <dd className="font-mono text-fg">{task.id}</dd>
          </div>
        </dl>
      </aside>
    </div>
  )
}
