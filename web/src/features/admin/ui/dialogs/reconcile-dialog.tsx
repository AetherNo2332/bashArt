import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { Input } from '@/shared/ui/input'
import type { ExportDayError } from '../../model/action'
import type { ReconcileDialogState } from '../../hooks/use-admin-action'

/**
 * 手动对账弹窗（`POST /payment/admin/reconciliations`）：选择业务日并二次确认。
 * 与 legacy「导出对账 CSV」对话框分开文案与状态：这里执行真实写入并展示后端
 * ReconcileReport 摘要，不下载文件。纯展示 + 回调，端口调用与错误分类由 hook 注入。
 */

const ERROR_LABEL_KEYS: Record<ExportDayError, MessageKey> = {
  empty: 'admin.reconcile.error.empty',
  invalid: 'admin.reconcile.error.invalid',
}

export function ReconcileDialog(props: {
  state: ReconcileDialogState
  onDayChange: (day: string) => void
  onProviderChange?: (provider: string) => void
  onConfirm: () => void
  onCancel: () => void
}) {
  const t = useT()
  const { state } = props
  const inputId = 'admin-reconcile-day'
  const hintId = 'admin-reconcile-hint'
  const errorId = 'admin-reconcile-error'
  const describedBy =
    state.dayError !== null ? errorId : state.submitting ? hintId : undefined

  return (
    <ConfirmDialog
      open
      title={t('admin.reconcile.title')}
      description={t('admin.reconcile.description')}
      confirmLabel={t('admin.reconcile.confirm')}
      cancelLabel={t('admin.common.cancel')}
      onConfirm={props.onConfirm}
      onCancel={props.onCancel}
    >
      <div className="flex flex-col gap-1.5 px-4 pb-2">
        <label htmlFor={inputId} className="text-caption font-medium text-muted">
          {t('admin.reconcile.dayLabel')}
        </label>
        <Input
          id={inputId}
          value={state.day}
          placeholder={t('admin.reconcile.dayPlaceholder')}
          aria-invalid={state.dayError !== null}
          aria-describedby={describedBy}
          onChange={(event) => props.onDayChange(event.target.value)}
        />
        {state.dayError !== null ? (
          <p id={errorId} className="text-caption text-danger">
            {t(ERROR_LABEL_KEYS[state.dayError])}
          </p>
        ) : null}
        <label htmlFor="admin-reconcile-provider" className="text-caption font-medium text-muted">
          {t('admin.column.provider')}
        </label>
        <Input
          id="admin-reconcile-provider"
          value={state.provider}
          onChange={(event) => props.onProviderChange?.(event.target.value)}
        />
        {state.error !== null ? (
          <p role="alert" className="text-caption text-danger">
            {state.error}
          </p>
        ) : null}
        {state.submitting ? (
          <p id={hintId} className="text-caption text-muted">
            {t('admin.reconcile.submitting')}
          </p>
        ) : null}
      </div>
    </ConfirmDialog>
  )
}
