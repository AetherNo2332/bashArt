import { useState } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { Input } from '@/shared/ui/input'
import { InputNumber } from '@/shared/ui/input-number'
import { FieldRow } from '@/shared/ui/field-row'
import { toFiniteNumber } from '@/foundation/normalize'
import type { ResolveDialogState } from '../../hooks/use-admin-action'
import type { BillingResolveDraft } from '../../model/types'

/**
 * 单订单核对弹窗（行内结算 / 退款）。
 *
 * - `settle`：操作员声明结算金额（后端仍受 hold 与 charge-limit 上限约束，不补扣可用）；
 * - `refund`：整单剩余预授权（reserved − refunded）一次性退回，金额由订单行推导，不可手填；
 * - 纯展示 + 回调：提交态与端口调用由 hook 注入。
 */
export function ResolveDialog(props: {
  state: ResolveDialogState
  onSubmit: (draft: BillingResolveDraft) => void
  onCancel: () => void
}) {
  const t = useT()
  const { state } = props
  const { row, action } = state
  const isRefund = action === 'refund'

  const reserved = toFiniteNumber(String(row.reserved ?? ''))
  const refunded = toFiniteNumber(String(row.refunded ?? ''))
  const actual = toFiniteNumber(String(row.amount ?? ''))
  // 与后端 refund/logic.go 一致：remainder = Reserved − Actual − Refunded。
  const remainder = Math.max(0, reserved - actual - refunded)

  const [amount, setAmount] = useState<number | null>(isRefund ? remainder : actual)
  const [note, setNote] = useState('')
  const [error, setError] = useState<MessageKey | null>(null)

  const handleConfirm = () => {
    const amountMicrocredits = isRefund ? remainder : amount
    if (!isRefund && (amountMicrocredits === null || !Number.isFinite(amountMicrocredits) || amountMicrocredits <= 0)) {
      setError('admin.dialog.resolve.error.amount')
      return
    }
    const trimmedNote = note.trim()
    if (trimmedNote === '') {
      // 后端 AdminResolve 要求 note 非空（module.go:711）；前端先拦截，不发空备注请求。
      setError('admin.error.empty')
      return
    }
    setError(null)
    props.onSubmit({
      orderId: String(row.order ?? ''),
      action,
      amountMicrocredits: isRefund ? remainder : Number(amountMicrocredits),
      note: trimmedNote,
    })
  }

  return (
    <ConfirmDialog
      open
      title={isRefund ? t('admin.dialog.resolve.titleRefund') : t('admin.dialog.resolve.titleSettle')}
      description={isRefund ? t('admin.dialog.resolve.refundHint') : undefined}
      confirmLabel={isRefund ? t('admin.action.refund') : t('admin.action.settle')}
      cancelLabel={t('admin.common.cancel')}
      danger={isRefund}
      onConfirm={handleConfirm}
      onCancel={props.onCancel}
    >
      <div className="flex flex-col gap-3 px-4 pb-2">
        <FieldRow label={t('admin.dialog.resolve.orderLabel')}>
          <Input value={String(row.order ?? '')} disabled readOnly />
        </FieldRow>
        {isRefund ? (
          <FieldRow label={t('admin.dialog.resolve.amountLabel')}>
            <Input value={String(remainder)} disabled readOnly />
          </FieldRow>
        ) : (
          <FieldRow label={t('admin.dialog.resolve.amountLabel')} htmlFor="resolve-amount">
            <InputNumber
              id="resolve-amount"
              value={amount}
              min={1}
              onChange={setAmount}
            />
          </FieldRow>
        )}
        <FieldRow label={t('admin.dialog.resolve.noteLabel')} htmlFor="resolve-note">
          <Input
            id="resolve-note"
            value={note}
            onChange={(event) => setNote(event.target.value)}
            placeholder={t('admin.dialog.resolve.notePlaceholder')}
          />
        </FieldRow>
        {error !== null ? <p className="text-caption text-danger">{t(error)}</p> : null}
        {state.submitting ? (
          <p className="text-caption text-muted">{t('admin.dialog.submitting')}</p>
        ) : null}
      </div>
    </ConfirmDialog>
  )
}
