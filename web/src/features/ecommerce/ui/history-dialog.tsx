import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { EmptyState } from './empty-state'
import type { EcommerceProjectSummary } from '../model/types'

/** 草稿 / 历史项目弹窗：列表载入与删除；后端合同未接入时空态，动作 disabled。 */
export function HistoryDialog(props: {
  open: boolean
  projects: EcommerceProjectSummary[]
  loading: boolean
  unavailable: boolean
  onLoad: (projectId: string) => void
  onDelete: (projectId: string) => void
  onClose: () => void
}) {
  const t = useT()
  const { open, projects, loading, unavailable, onLoad, onDelete, onClose } = props

  return (
    <ConfirmDialog
      open={open}
      title={t('ecommerce.history.title')}
      confirmLabel={t('ecommerce.common.close')}
      cancelLabel={t('ecommerce.common.cancel')}
      onConfirm={onClose}
      onCancel={onClose}
    >
      <div className="flex max-h-[var(--modal-width-standard)] flex-col gap-2 px-4 py-2">
        {loading ? <p className="text-caption text-muted">{t('ecommerce.common.refresh')}</p> : null}
        {projects.length > 0 ? (
          projects.map((project) => (
            <div
              key={project.id}
              className="flex items-center justify-between gap-2 rounded-lg border border-line-subtle bg-surface px-3 py-2"
            >
              <div className="flex flex-col gap-0.5">
                <span className="text-ui font-semibold text-fg">{project.title}</span>
                <span className="text-label text-muted">{project.updatedAt}</span>
              </div>
              <div className="flex gap-1.5">
                <Button variant="subtle" size="sm" disabled={unavailable} onClick={() => onLoad(project.id)}>
                  {t('ecommerce.history.load')}
                </Button>
                <Button variant="ghost" size="sm" disabled={unavailable} onClick={() => onDelete(project.id)}>
                  {t('ecommerce.history.delete')}
                </Button>
              </div>
            </div>
          ))
        ) : (
          <EmptyState title={t('ecommerce.history.emptyTitle')} body={t('ecommerce.history.emptyBody')} />
        )}
      </div>
    </ConfirmDialog>
  )
}
