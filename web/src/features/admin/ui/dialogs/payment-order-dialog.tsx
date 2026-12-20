import { useT } from '@/i18n/react'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { FieldRow } from '@/shared/ui/field-row'
import { Input } from '@/shared/ui/input'
import type { PaymentOrderDialogState } from '../../hooks/use-admin-action'

/**
 * 查单 / 关单二次确认弹窗（订单行内动作）。
 *
 * - 查单：向渠道查询订单最新状态（可能按凭据补记入账），普通确认；
 * - 关单：敏感写操作，danger 二次确认，说明后端先查渠道再决定入账 / 关单，
 *   渠道不可用会拒绝关闭；
 * - 纯展示 + 回调：提交态、分类化失败原因由 `use-admin-action` 注入，本组件不发 IO。
 */
export function PaymentOrderDialog(props: {
  state: PaymentOrderDialogState
  onConfirm: () => void
  onCancel: () => void
}) {
  const t = useT()
  const { state } = props
  const isClose = state.intent === 'closePaymentOrder'
  const orderId = String(state.row.order ?? '')
  const errorId = 'admin-payment-order-error'

  return (
    <ConfirmDialog
      open
      danger={isClose}
      title={t(isClose ? 'admin.payment.close.confirmTitle' : 'admin.payment.query.confirmTitle')}
      description={t(isClose ? 'admin.payment.close.confirmBody' : 'admin.payment.query.confirmBody')}
      confirmLabel={t(isClose ? 'admin.payment.close.confirm' : 'admin.payment.query.confirm')}
      cancelLabel={t('admin.common.cancel')}
      onConfirm={props.onConfirm}
      onCancel={props.onCancel}
    >
      <div className="flex flex-col gap-3 px-4 pb-2">
        <FieldRow label={t('admin.payment.orderLabel')} htmlFor="admin-payment-order-id">
          <Input id="admin-payment-order-id" value={orderId} disabled readOnly />
        </FieldRow>
        {state.error !== null ? (
          <p id={errorId} role="alert" className="text-caption text-danger">
            {state.error}
          </p>
        ) : null}
        {state.submitting ? (
          <p className="text-caption text-muted">{t('admin.payment.submitting')}</p>
        ) : null}
      </div>
    </ConfirmDialog>
  )
}
