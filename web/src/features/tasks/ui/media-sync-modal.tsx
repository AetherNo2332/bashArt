import * as Dialog from '@radix-ui/react-dialog'
import { useState } from 'react'
import type { MessageKey } from '@/i18n/index'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Tag } from '@/shared/ui/tag'
import { useTaskSync } from '../hooks/use-task-sync'
import type { TasksPorts } from '../model/ports'
import { canSaveSync, syncActions, syncAvailable } from '../model/sync-rules'
import type { MediaSyncMode } from '../model/types'

const MODE_LABEL_KEY: Record<MediaSyncMode, MessageKey> = {
  project: 'tasks.sync.mode.project',
  canvas: 'tasks.sync.mode.canvas',
  single: 'tasks.sync.mode.single',
}

const MODES: readonly MediaSyncMode[] = ['project', 'canvas', 'single']

export interface MediaSyncModalProps {
  ports: TasksPorts
  taskId: string | null
  onClose: () => void
}

/**
 * 媒体云同步弹窗：三级规则开关、本机缓存 / 云端副本状态、补传 / 删除副本入口。
 * 后端没有同步端点（`availability.sync=false`）时全部禁用并明确显示“同步能力不可用”，
 * 不把默认空态渲染成“已有云端副本”或本机成功。
 */
export function MediaSyncModal({ ports, taskId, onClose }: MediaSyncModalProps) {
  const t = useT()
  const sync = useTaskSync(ports, taskId)
  const [mode, setMode] = useState<MediaSyncMode | null>(sync.state.mode)

  const actions = syncActions(sync.state)
  const canSave = canSaveSync(sync.state, mode)
  const syncUsable = ports.available && ports.availability.sync

  const chooseMode = (next: MediaSyncMode) => {
    void sync.setMode(next).then((saved) => {
      if (saved) setMode(next)
    })
  }

  return (
    <Dialog.Root open={taskId !== null} onOpenChange={(next) => (next ? undefined : onClose())}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-overlay bg-overlay" />
        <Dialog.Content className="fixed left-1/2 top-1/2 z-modal w-[min(var(--modal-width-standard),calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 rounded-2xl border border-line bg-elevated shadow-xl">
          <Dialog.Title className="px-4 pt-3 text-heading font-semibold text-fg">
            {t('tasks.sync.title')}
          </Dialog.Title>
          <Dialog.Description className="px-4 pt-2 text-caption text-muted">
            {t('tasks.sync.description')}
          </Dialog.Description>

          <div className="flex flex-col gap-3 px-4 py-4">
            <div className="flex flex-wrap items-center gap-2">
              {!syncAvailable(sync.state) ? (
                <Tag tone="default">{t('tasks.sync.unavailable')}</Tag>
              ) : sync.state.localOnly ? (
                <Tag tone="warning">{t('tasks.sync.localOnly')}</Tag>
              ) : (
                <Tag tone="success">{t('tasks.sync.cloudCopy')}</Tag>
              )}
              <span className="text-caption text-muted">{t('tasks.sync.estimate')}</span>
            </div>

            <ul className="flex flex-col gap-2">
              {MODES.map((option) => (
                <li
                  key={option}
                  className="flex items-center justify-between gap-3 rounded-md bg-sunken px-3 py-2"
                >
                  <span className="text-caption text-fg">{t(MODE_LABEL_KEY[option])}</span>
                  <Button
                    variant={mode === option ? 'default' : 'outline'}
                    size="sm"
                    disabled={!syncUsable}
                    title={t('tasks.sync.gap')}
                    onClick={() => chooseMode(option)}
                  >
                    {mode === option ? t('tasks.common.confirm') : t('tasks.sync.enable')}
                  </Button>
                </li>
              ))}
            </ul>

            {!syncUsable ? (
              <p className="text-caption text-muted">{t('tasks.sync.gap')}</p>
            ) : null}
          </div>

          <div className="flex justify-end gap-2 px-4 pb-3">
            <Button
              variant="outline"
              size="sm"
              disabled={!actions.backfill}
              title={t('tasks.sync.gap')}
            >
              {t('tasks.sync.backfill')}
            </Button>
            <Button
              variant="outline"
              size="sm"
              disabled={!actions.deleteCopy}
              title={t('tasks.sync.gap')}
            >
              {t('tasks.sync.deleteCopy')}
            </Button>
            <Button variant="ghost" size="sm" onClick={onClose}>
              {t('tasks.common.close')}
            </Button>
            <Button
              variant="default"
              size="sm"
              disabled={!canSave}
              title={t('tasks.sync.gap')}
            >
              {t('tasks.sync.enable')}
            </Button>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
