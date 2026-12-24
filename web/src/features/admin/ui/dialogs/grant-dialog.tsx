import { useState } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { Input } from '@/shared/ui/input'
import { InputNumber } from '@/shared/ui/input-number'
import { FieldRow } from '@/shared/ui/field-row'
import type { GrantDialogState } from '../../hooks/use-admin-action'

/**
 * 手工调额弹窗：按用户赠送 / 扣减额度。
 * 正数为赠送、负数为扣减；后端拒绝 0。纯展示 + 回调，端口调用由 hook 注入。
 */
export function GrantDialog(props: {
  state: GrantDialogState
  onSubmit: (draft: { userId: string; amountMicrocredits: number; memo?: string }) => void
  onCancel: () => void
}) {
  const t = useT()
  const { state } = props
  const [userId, setUserId] = useState('')
  const [amount, setAmount] = useState<number | null>(null)
  const [memo, setMemo] = useState('')
  const [error, setError] = useState<MessageKey | null>(null)

  const handleConfirm = () => {
    const trimmedUser = userId.trim()
    if (trimmedUser === '') {
      setError('admin.dialog.grant.error.user')
      return
    }
    if (amount === null || !Number.isFinite(amount) || amount === 0) {
      setError('admin.dialog.grant.error.amount')
      return
    }
    const trimmedMemo = memo.trim()
    if (trimmedMemo === '') {
      // 后端 AdminGrant 要求 memo 非空（module.go:850）；前端先拦截，不发空备注请求。
      setError('admin.error.empty')
      return
    }
    setError(null)
    props.onSubmit({ userId: trimmedUser, amountMicrocredits: amount, memo: trimmedMemo })
  }

  return (
    <ConfirmDialog
      open
      title={t('admin.dialog.grant.title')}
      confirmLabel={t('admin.common.save')}
      cancelLabel={t('admin.common.cancel')}
      onConfirm={handleConfirm}
      onCancel={props.onCancel}
    >
      <div className="flex flex-col gap-3 px-4 pb-2">
        <FieldRow label={t('admin.dialog.grant.userLabel')} htmlFor="grant-user">
          <Input
            id="grant-user"
            value={userId}
            onChange={(event) => setUserId(event.target.value)}
            placeholder={t('admin.dialog.grant.userPlaceholder')}
          />
        </FieldRow>
        <FieldRow label={t('admin.dialog.grant.amountLabel')} htmlFor="grant-amount">
          <InputNumber id="grant-amount" value={amount} onChange={setAmount} />
        </FieldRow>
        <FieldRow label={t('admin.dialog.grant.memoLabel')} htmlFor="grant-memo">
          <Input
            id="grant-memo"
            value={memo}
            onChange={(event) => setMemo(event.target.value)}
            placeholder={t('admin.dialog.grant.memoPlaceholder')}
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
