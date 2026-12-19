import { useT } from '@/i18n/react'
import { ConfirmDialog } from '@/shared/ui/dialog'
import type { UpstreamCandidateRow } from '../model/ports'

/**
 * 上游模型导入对话框（纯展示 + 回调）。
 * 不直接发 IO；候选、勾选集合与提交态由 `use-admin-action` 注入。
 */
export function UpstreamImportDialog(props: {
  candidates: UpstreamCandidateRow[]
  selected: string[]
  submitting: boolean
  error: string | null
  onToggle: (modelKey: string) => void
  onConfirm: () => void
  onCancel: () => void
}) {
  const t = useT()
  const noneSelected = props.selected.length === 0

  return (
    <ConfirmDialog
      open
      title={t('admin.upstreamImport.title')}
      description={t('admin.upstreamImport.description')}
      confirmLabel={t('admin.upstreamImport.confirm')}
      cancelLabel={t('admin.common.cancel')}
      onConfirm={props.onConfirm}
      onCancel={props.onCancel}
    >
      <div className="flex max-h-64 flex-col gap-1.5 overflow-y-auto px-4 pb-2">
        {props.candidates.map((candidate) => {
          const checked = props.selected.includes(candidate.modelKey)
          const inputId = `admin-upstream-${candidate.modelKey}`
          return (
            <label
              key={candidate.modelKey}
              htmlFor={inputId}
              className="flex items-center gap-2 rounded-md border border-line px-2.5 py-2 text-fg"
            >
              <input
                id={inputId}
                type="checkbox"
                checked={checked}
                onChange={() => props.onToggle(candidate.modelKey)}
              />
              <span className="min-w-0 flex-1 truncate">
                {candidate.displayName || candidate.modelKey}
              </span>
              <span className="text-caption text-muted">
                {candidate.capability}
                {candidate.protocol ? ` · ${candidate.protocol}` : ''}
              </span>
            </label>
          )
        })}
        {noneSelected ? (
          <p className="text-caption text-warning">{t('admin.upstreamImport.empty')}</p>
        ) : null}
        {props.error !== null ? (
          <p className="text-caption text-danger">{props.error}</p>
        ) : null}
        {props.submitting ? (
          <p className="text-caption text-muted">{t('admin.upstreamImport.submitting')}</p>
        ) : null}
      </div>
    </ConfirmDialog>
  )
}
