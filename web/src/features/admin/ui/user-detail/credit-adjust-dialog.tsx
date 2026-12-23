import * as Dialog from '@radix-ui/react-dialog'
import { useEffect, useState } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'
import { FieldRow } from '@/shared/ui/field-row'
import { Input } from '@/shared/ui/input'
import { Notice } from '@/shared/ui/notice'
import type { AdminPorts } from '../../model/ports'

const INTEGER_AMOUNT = /^-?\d+$/

type Step = 'input' | 'review'
type Failure = { kind: string; message: string }

function asFailure(err: unknown): Failure {
  if (typeof err === 'object' && err !== null) {
    const candidate = err as Partial<Failure>
    return {
      kind: typeof candidate.kind === 'string' ? candidate.kind : 'unknown',
      message: typeof candidate.message === 'string' ? candidate.message : '',
    }
  }
  return { kind: 'unknown', message: '' }
}

/**
 * 两步核对调额弹窗。
 *
 * 第 1 步输入整数微积分金额（禁止 0 / 非整数）与备注；第 2 步展示目标用户名、金额与备注供核对，
 * 两步均可返回修改。确认后经 `ports.grantCredits` 提交，成功提示并回调刷新，失败展示分类化后端 message。
 */
export function CreditAdjustDialog(props: {
  open: boolean
  userId: string
  userName?: string
  ports: AdminPorts
  onClose: () => void
  onSuccess?: () => void
}) {
  const t = useT()
  const { open, userId, userName, ports, onClose, onSuccess } = props
  const [step, setStep] = useState<Step>('input')
  const [amountText, setAmountText] = useState('')
  const [memo, setMemo] = useState('')
  const [inputError, setInputError] = useState<string | null>(null)
  const [submitError, setSubmitError] = useState<string | null>(null)
  const [submitting, setSubmitting] = useState(false)
  const [success, setSuccess] = useState(false)

  useEffect(() => {
    if (!open) return
    setStep('input')
    setAmountText('')
    setMemo('')
    setInputError(null)
    setSubmitError(null)
    setSubmitting(false)
    setSuccess(false)
  }, [open, userId])

  if (!open) return null

  const amountValid = INTEGER_AMOUNT.test(amountText.trim()) && Number(amountText.trim()) !== 0 && Number.isSafeInteger(Number(amountText.trim()))
  const amount = amountValid ? Number(amountText.trim()) : 0
  const targetLabel = userName?.trim() || userId

  const goReview = () => {
    if (!amountValid) {
      setInputError(t('admin.users.creditAdjust.error.invalidAmount'))
      return
    }
    setInputError(null)
    setSubmitError(null)
    setStep('review')
  }

  const failureText = (failure: Failure): string => {
    const fallbackByKind: Record<string, MessageKey> = {
      unavailable: 'admin.users.creditAdjust.error.unavailable',
      forbidden: 'admin.users.creditAdjust.error.forbidden',
      conflict: 'admin.users.creditAdjust.error.conflict',
    }
    if (failure.message) {
      return t('admin.users.creditAdjust.error.kind', { kind: failure.kind, detail: failure.message })
    }
    return t(fallbackByKind[failure.kind] ?? 'admin.users.creditAdjust.error.failed')
  }

  const confirm = async () => {
    if (!amountValid || submitting) return
    setSubmitting(true)
    setSubmitError(null)
    try {
      const result = await ports.grantCredits(userId, amount, memo.trim() || undefined)
      setSubmitting(false)
      if (result.ok) {
        setSuccess(true)
        onSuccess?.()
        return
      }
      setSubmitError(failureText({ kind: result.kind, message: result.message }))
    } catch (err) {
      setSubmitting(false)
      setSubmitError(failureText(asFailure(err)))
    }
  }

  return (
    <Dialog.Root open onOpenChange={(next) => (next ? undefined : onClose())}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-overlay bg-overlay" />
        <Dialog.Content className="fixed left-1/2 top-1/2 z-modal w-[min(var(--modal-width-compact),calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 bc-dialog rounded-2xl border border-line bg-raised">
          <Dialog.Title className="px-4 pt-3 text-heading font-semibold text-fg">
            {t('admin.users.creditAdjust.title')}
          </Dialog.Title>
          <div className="flex flex-col gap-3 px-4 pb-4 pt-3">
            {success ? (
              <>
                <Notice tone="info">{t('admin.users.creditAdjust.success')}</Notice>
                <div className="flex justify-end">
                  <Button variant="default" size="sm" onClick={onClose}>
                    {t('admin.users.creditAdjust.done')}
                  </Button>
                </div>
              </>
            ) : (
              <>
                <p className="text-caption text-muted">
                  {step === 'input'
                    ? t('admin.users.creditAdjust.step1')
                    : t('admin.users.creditAdjust.step2')}
                </p>

                {step === 'input' ? (
                  <div className="flex flex-col gap-3">
                    <FieldRow label={t('admin.users.creditAdjust.amountLabel')} htmlFor="credit-adjust-amount">
                      <Input
                        id="credit-adjust-amount"
                        value={amountText}
                        onChange={(event) => {
                          setAmountText(event.target.value)
                          setInputError(null)
                        }}
                        placeholder={t('admin.users.creditAdjust.amountPlaceholder')}
                        inputMode="numeric"
                      />
                    </FieldRow>
                    <FieldRow label={t('admin.users.creditAdjust.memoLabel')} htmlFor="credit-adjust-memo">
                      <Input
                        id="credit-adjust-memo"
                        value={memo}
                        onChange={(event) => setMemo(event.target.value)}
                        placeholder={t('admin.users.creditAdjust.memoPlaceholder')}
                      />
                    </FieldRow>
                    {inputError !== null ? <p className="text-caption text-danger">{inputError}</p> : null}
                  </div>
                ) : (
                  <div className="flex flex-col gap-2">
                    <p className="text-caption text-muted">{t('admin.users.creditAdjust.reviewHint')}</p>
                    <dl className="flex flex-col gap-2 rounded-md border border-line bg-surface px-3 py-2">
                      <div className="flex items-start justify-between gap-4">
                        <dt className="text-caption text-muted">{t('admin.users.creditAdjust.target')}</dt>
                        <dd className="text-ui text-fg">{targetLabel}</dd>
                      </div>
                      <div className="flex items-start justify-between gap-4">
                        <dt className="text-caption text-muted">{t('admin.users.creditAdjust.amountLabel')}</dt>
                        <dd className="text-ui text-fg">{amount}</dd>
                      </div>
                      <div className="flex items-start justify-between gap-4">
                        <dt className="text-caption text-muted">{t('admin.users.creditAdjust.memoLabel')}</dt>
                        <dd className="text-ui text-fg">{memo.trim() || '—'}</dd>
                      </div>
                    </dl>
                    {submitError !== null ? <Notice tone="danger">{submitError}</Notice> : null}
                    {submitting ? <p className="text-caption text-muted">{t('admin.users.creditAdjust.submitting')}</p> : null}
                  </div>
                )}

                <div className="flex justify-end gap-2 border-t border-line-subtle pt-3">
                  <Button variant="ghost" size="sm" onClick={onClose} disabled={submitting}>
                    {t('admin.common.cancel')}
                  </Button>
                  {step === 'review' ? (
                    <Button variant="outline" size="sm" onClick={() => setStep('input')} disabled={submitting}>
                      {t('admin.users.creditAdjust.back')}
                    </Button>
                  ) : null}
                  {step === 'input' ? (
                    <Button variant="default" size="sm" onClick={goReview}>
                      {t('admin.users.creditAdjust.confirmToReview')}
                    </Button>
                  ) : (
                    <Button variant="default" size="sm" onClick={() => void confirm()} disabled={!amountValid || submitting}>
                      {t('admin.users.creditAdjust.confirm')}
                    </Button>
                  )}
                </div>
              </>
            )}
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
