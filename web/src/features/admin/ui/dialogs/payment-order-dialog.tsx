import { useT } from '@/i18n/react'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { FieldRow } from '@/shared/ui/field-row'
import { Input } from '@/shared/ui/input'
import type { PaymentOrderDialogState } from '../../hooks/use-admin-action'

/**
 * 查单 / 关单 / 退款二次确认弹窗（订单行内动作）。
 *
 * - 查单：向渠道查询订单最新状态（可能按凭据补记入账），普通确认；
 * - 关单：敏感写操作，danger 二次确认，说明后端先查渠道再决定入账 / 关单，
 *   渠道不可用会拒绝关闭；
 * - 退款：敏感写操作，danger 二次确认，可填可选审计备注；整单退回，金额不可手填；
 * - 行内已携带的退款事实（时间 / 操作者 / 原因）按只读行展示；
 * - 纯展示 + 回调：提交态、分类化失败原因由 `use-admin-action` 注入，本组件不发 IO。
 */
export function PaymentOrderDialog(props: {
  state: PaymentOrderDialogState
  onConfirm: () => void
  onCancel: () => void
  onReasonChange: (reason: string) => void
}) {
  const t = useT()
  const { state } = props
  const intent = state.intent
  const isClose = intent === 'closePaymentOrder'
  const isRefund = intent === 'refundPaymentOrder'
  const orderId = String(state.row.order ?? '')
  const errorId = 'admin-payment-order-error'

  const refundedAt = String(state.row.refundedAt ?? '')
  const refundedBy = String(state.row.refundedBy ?? '')
  const refundReason = String(state.row.refundReason ?? '')
  const showRefundFacts = refundedAt !== '' || refundedBy !== '' || refundReason !== ''

  const titleKey = isClose
    ? 'admin.payment.close.confirmTitle'
    : isRefund
      ? 'admin.payment.refund.confirmTitle'
      : 'admin.payment.query.confirmTitle'
  const bodyKey = isClose
    ? 'admin.payment.close.confirmBody'
    : isRefund
      ? 'admin.payment.refund.confirmBody'
      : 'admin.payment.query.confirmBody'
  const confirmKey = isClose
    ? 'admin.payment.close.confirm'
    : isRefund
      ? 'admin.payment.refund.confirm'
      : 'admin.payment.query.confirm'

  return (
    <ConfirmDialog
      open
      danger={isClose || isRefund}
      title={t(titleKey)}
      description={t(bodyKey)}
      confirmLabel={t(confirmKey)}
      cancelLabel={t('admin.common.cancel')}
      onConfirm={props.onConfirm}
      onCancel={props.onCancel}
    >
      <div className="flex flex-col gap-3 px-4 pb-2">
        <FieldRow label={t('admin.payment.orderLabel')} htmlFor="admin-payment-order-id">
          <Input id="admin-payment-order-id" value={orderId} disabled readOnly />
        </FieldRow>
        {isRefund ? (
          <FieldRow
            label={t('admin.payment.refund.reasonLabel')}
            htmlFor="admin-payment-refund-reason"
          >
            <Input
              id="admin-payment-refund-reason"
              value={state.reason}
              onChange={(event) => props.onReasonChange(event.target.value)}
              placeholder={t('admin.payment.refund.reasonPlaceholder')}
            />
          </FieldRow>
        ) : null}
        {showRefundFacts ? (
          <>
            <FieldRow label={t('admin.payment.refund.refundedAtLabel')}>
              <Input value={refundedAt} disabled readOnly />
            </FieldRow>
            <FieldRow label={t('admin.payment.refund.refundedByLabel')}>
              <Input value={refundedBy} disabled readOnly />
            </FieldRow>
            {refundReason !== '' ? (
              <FieldRow label={t('admin.payment.refund.reasonLabel')}>
                <Input value={refundReason} disabled readOnly />
              </FieldRow>
            ) : null}
          </>
        ) : null}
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
