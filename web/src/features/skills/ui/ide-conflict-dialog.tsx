import * as Dialog from '@radix-ui/react-dialog'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import type { ConflictState } from '../model/conflict'

export interface IdeConflictDialogProps {
  conflict: ConflictState
  onAdoptServer: () => void
  onKeepDraft: () => void
  onExportDraft: () => void
  onConfirm: () => void
  onCancel: () => void
}

/**
 * 保存冲突弹窗：三项动作（采用服务端 / 保留草稿 / 导出草稿）+ 二次确认 + flight ref 防重复提交。
 * 状态机来自 model/conflict；弹窗只负责展示与接线。
 */
export function IdeConflictDialog(props: IdeConflictDialogProps) {
  const t = useT()
  const { conflict, onAdoptServer, onKeepDraft, onExportDraft, onConfirm, onCancel } = props

  if (conflict.status === 'idle' || (conflict.status === 'submitting' && conflict.reason === null)) {
    return null
  }
  const submitting = conflict.status === 'submitting'
  const confirming = conflict.status === 'confirming'

  return (
    <Dialog.Root open onOpenChange={(next) => (next ? undefined : onCancel())}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-overlay bg-overlay" />
        <Dialog.Content className="fixed left-1/2 top-1/2 z-modal w-[min(var(--modal-width-compact),calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 rounded-2xl border border-line bg-elevated shadow-xl">
          <Dialog.Title className="px-4 pt-3 text-heading font-semibold text-fg">
            {t('skills.ide.conflict.title')}
          </Dialog.Title>
          <Dialog.Description className="px-4 pb-2 pt-2 text-caption leading-[var(--lh-body)] text-muted">
            {t('skills.ide.conflict.description')}
          </Dialog.Description>

          {confirming || submitting ? (
            <p className="px-4 pb-2 text-caption text-warning">{t('skills.ide.conflict.confirmBody')}</p>
          ) : null}

          <div className="flex flex-col gap-2 px-4 py-3">
            {conflict.status === 'detected' ? (
              <>
                <Button variant="outline" size="sm" onClick={onAdoptServer}>
                  {t('skills.ide.conflict.adoptServer')}
                </Button>
                <Button variant="outline" size="sm" onClick={onKeepDraft}>
                  {t('skills.ide.conflict.keepDraft')}
                </Button>
                <Button variant="outline" size="sm" onClick={onExportDraft}>
                  {t('skills.ide.conflict.exportDraft')}
                </Button>
              </>
            ) : (
              <div className="flex justify-end gap-2">
                <Button variant="ghost" size="sm" disabled={submitting} onClick={onCancel}>
                  {t('skills.common.cancel')}
                </Button>
                <Button variant="default" size="sm" disabled={submitting} onClick={onConfirm}>
                  {t('skills.common.confirm')}
                </Button>
              </div>
            )}
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
