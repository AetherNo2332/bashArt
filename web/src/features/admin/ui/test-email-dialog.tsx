import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { Input } from '@/shared/ui/input'
import type { TestRecipientError } from '../model/action'

/**
 * 测试邮件收件人对话框（纯展示 + 回调）。
 * 不直接发 IO、不碰后端 API；校验结果与提交态由 `use-admin-action` 注入。
 */

const ERROR_LABEL_KEYS: Record<TestRecipientError, MessageKey> = {
  empty: 'admin.mail.testDialog.recipientEmpty',
}

export function TestEmailDialog(props: {
  recipient: string
  recipientError: TestRecipientError | null
  submitting: boolean
  onRecipientChange: (recipient: string) => void
  onConfirm: () => void
  onCancel: () => void
}) {
  const t = useT()
  const inputId = 'admin-test-email-recipient'
  const hintId = 'admin-test-email-hint'
  const errorId = 'admin-test-email-error'
  const describedBy =
    props.recipientError !== null
      ? errorId
      : props.submitting
        ? hintId
        : undefined

  return (
    <ConfirmDialog
      open
      title={t('admin.mail.testDialog.title')}
      description={t('admin.mail.testDialog.description')}
      confirmLabel={t('admin.mail.testDialog.confirm')}
      cancelLabel={t('admin.common.cancel')}
      onConfirm={props.onConfirm}
      onCancel={props.onCancel}
    >
      <div className="flex flex-col gap-1.5 px-4 pb-2">
        <label htmlFor={inputId} className="text-caption font-medium text-muted">
          {t('admin.mail.testDialog.recipientLabel')}
        </label>
        <Input
          id={inputId}
          value={props.recipient}
          placeholder={t('admin.mail.testDialog.recipientPlaceholder')}
          aria-invalid={props.recipientError !== null}
          aria-describedby={describedBy}
          onChange={(event) => props.onRecipientChange(event.target.value)}
        />
        {props.recipientError !== null ? (
          <p id={errorId} className="text-caption text-danger">
            {t(ERROR_LABEL_KEYS[props.recipientError])}
          </p>
        ) : null}
        {props.submitting ? (
          <p id={hintId} className="text-caption text-muted">
            {t('admin.mail.testDialog.submitting')}
          </p>
        ) : null}
      </div>
    </ConfirmDialog>
  )
}
