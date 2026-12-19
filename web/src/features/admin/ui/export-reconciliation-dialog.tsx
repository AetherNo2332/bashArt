import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { Input } from '@/shared/ui/input'
import type { ExportDayError } from '../model/action'

/**
 * 导出对账 CSV 的日期对话框（纯展示 + 回调）。
 * 不直接发 IO、不碰下载 API；校验结果与提交态由 `use-admin-action` 注入。
 */

const ERROR_LABEL_KEYS: Record<ExportDayError, MessageKey> = {
  empty: 'admin.exportReconciliation.error.empty',
  invalid: 'admin.exportReconciliation.error.invalid',
}

export function ExportReconciliationDialog(props: {
  day: string
  dayError: ExportDayError | null
  submitting: boolean
  onDayChange: (day: string) => void
  onConfirm: () => void
  onCancel: () => void
}) {
  const t = useT()
  const inputId = 'admin-export-reconciliation-day'
  const hintId = 'admin-export-reconciliation-hint'
  const errorId = 'admin-export-reconciliation-error'
  const describedBy =
    props.dayError !== null
      ? errorId
      : props.submitting
        ? hintId
        : undefined

  return (
    <ConfirmDialog
      open
      title={t('admin.exportReconciliation.title')}
      description={t('admin.exportReconciliation.description')}
      confirmLabel={t('admin.exportReconciliation.confirm')}
      cancelLabel={t('admin.common.cancel')}
      onConfirm={props.onConfirm}
      onCancel={props.onCancel}
    >
      <div className="flex flex-col gap-1.5 px-4 pb-2">
        <label htmlFor={inputId} className="text-caption font-medium text-muted">
          {t('admin.exportReconciliation.dayLabel')}
        </label>
        <Input
          id={inputId}
          value={props.day}
          placeholder={t('admin.exportReconciliation.dayPlaceholder')}
          aria-invalid={props.dayError !== null}
          aria-describedby={describedBy}
          onChange={(event) => props.onDayChange(event.target.value)}
        />
        {props.dayError !== null ? (
          <p id={errorId} className="text-caption text-danger">
            {t(ERROR_LABEL_KEYS[props.dayError])}
          </p>
        ) : null}
        {props.submitting ? (
          <p id={hintId} className="text-caption text-muted">
            {t('admin.exportReconciliation.submitting')}
          </p>
        ) : null}
      </div>
    </ConfirmDialog>
  )
}