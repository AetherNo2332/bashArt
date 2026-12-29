import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import type { LoginMethod } from '../model/types'

export interface VerificationFieldsProps {
  method: LoginMethod
  target: string
  code: string
  onTargetChange: (value: string) => void
  onCodeChange: (value: string) => void
  onSendCode: () => void
  remaining: number
  disabled?: boolean
}

/**
 * 验证码字段：短信（+86 固定前缀手机号）/ 邮箱 / 双通道目标 + 6 位数字码。
 * 目标未填或倒计时中，重发按钮禁用；倒计时秒数由调用方传入。
 */
export function VerificationFields({
  method,
  target,
  code,
  onTargetChange,
  onCodeChange,
  onSendCode,
  remaining,
  disabled,
}: VerificationFieldsProps) {
  const t = useT()
  const isSms = method === 'sms'
  const targetEmpty = target.trim().length === 0
  const sendDisabled = disabled || targetEmpty || remaining > 0

  return (
    <div className="flex flex-col gap-3">
      <div className="flex items-stretch gap-2">
        {isSms ? (
          <span className="inline-flex h-10 shrink-0 items-center rounded-lg border border-line bg-surface px-3 text-ui text-muted">
            +86
          </span>
        ) : null}
        <Input
          value={target}
          disabled={disabled}
          onChange={(event) => onTargetChange(event.target.value)}
          placeholder={isSms ? t('auth.login.phonePlaceholder') : t('auth.login.emailPlaceholder')}
          inputMode={isSms ? 'tel' : 'email'}
          autoComplete={isSms ? 'tel' : 'email'}
          aria-label={isSms ? t('auth.login.phoneLabel') : t('auth.login.emailLabel')}
          className="h-10 rounded-lg bg-surface hover:bg-surface-hover focus:bg-raised"
        />
      </div>
      <div className="flex items-stretch gap-2">
        <Input
          value={code}
          disabled={disabled}
          onChange={(event) => onCodeChange(event.target.value)}
          placeholder={t('auth.login.verificationCodePlaceholder')}
          inputMode="numeric"
          autoComplete="one-time-code"
          aria-label={t('auth.login.verificationCodeLabel')}
          className="h-10 rounded-lg bg-surface hover:bg-surface-hover focus:bg-raised"
        />
        <Button
          type="button"
          variant="outline"
          size="md"
          disabled={sendDisabled}
          onClick={onSendCode}
          className="h-10 rounded-lg px-3.5"
        >
          {remaining > 0 ? t('auth.login.codeCountdown', { seconds: remaining }) : t('auth.login.sendCode')}
        </Button>
      </div>
    </div>
  )
}
