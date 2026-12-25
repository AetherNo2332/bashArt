import { useState, type FormEvent } from 'react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import type { AuthPorts } from '../api/ports'
import {
  isEmailValid,
  isPasswordValid,
  isVerificationCodeValid,
  noticeToneFor,
  scenarioForFailure,
} from '../model/rules'
import type { AuthFailure, AuthNoticeScenario, AuthSession, AuthSettings, AuthView } from '../model/types'
import { useVerificationCountdown } from '../hooks/use-verification-countdown'
import { AuthNotice } from './auth-notice'
import { noticeTitleKey } from './notice-copy'

export interface AuthRecoveryFormProps {
  ports: AuthPorts
  settings: AuthSettings
  onSuccess?: (session?: AuthSession) => void
  onNavigate?: (view: AuthView) => void
}

/**
 * 忘记密码两阶段：request（邮箱发码，60s 倒计时）/ reset（邮箱码 + 两次新密码 ≥8 + 重发）。
 * 邮箱渠道被策略关闭时，表单给克制的禁用提示；错误/禁用态不外泄原始 reason。
 */
export function AuthRecoveryForm({ ports, settings, onSuccess, onNavigate }: AuthRecoveryFormProps) {
  const t = useT()
  const countdown = useVerificationCountdown()
  const [phase, setPhase] = useState<'request' | 'reset'>('request')
  const [email, setEmail] = useState('')
  const [code, setCode] = useState('')
  const [newPassword, setNewPassword] = useState('')
  const [confirmPassword, setConfirmPassword] = useState('')
  const [failure, setFailure] = useState<AuthFailure | null>(null)
  const [submitting, setSubmitting] = useState(false)

  const emailDisabled = !settings.emailRecoveryEnabled
  const noticeScenario: AuthNoticeScenario | null = failure
    ? scenarioForFailure(failure.kind)
    : emailDisabled
      ? 'recoveryEmailDisabled'
      : null

  const sendCode = () => {
    ports
      .requestRecovery(email)
      .then((outcome) => {
        if (outcome.ok) {
          setFailure(null)
          countdown.start(outcome.retryAfter)
          setPhase('reset')
        } else {
          setFailure(outcome.failure)
        }
      })
      .catch((err: AuthFailure) => setFailure(err))
  }

  const submitReset = () => {
    if (submitting) return
    if (!isEmailValid(email)) {
      setFailure({ kind: 'emailInvalid', detail: t('auth.validation.emailInvalid') })
      return
    }
    if (!isVerificationCodeValid(code)) {
      setFailure({ kind: 'verificationInvalid', detail: t('auth.validation.codeInvalid') })
      return
    }
    if (!isPasswordValid(newPassword)) {
      setFailure({ kind: 'verificationInvalid', detail: t('auth.validation.passwordTooShort') })
      return
    }
    if (confirmPassword !== newPassword) {
      setFailure({ kind: 'invalidCredentials', detail: t('auth.validation.passwordMismatch') })
      return
    }

    setSubmitting(true)
    ports
      .resetPassword({ email, code, newPassword, confirmPassword })
      .then((outcome) => {
        if (outcome.ok) onSuccess?.()
        else setFailure(outcome.failure)
      })
      .catch((err: AuthFailure) => setFailure(err))
      .finally(() => setSubmitting(false))
  }

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (phase === 'reset') {
      submitReset()
    } else if (!emailDisabled && email.trim().length > 0 && !countdown.active) {
      sendCode()
    }
  }

  return (
    <form onSubmit={handleSubmit} noValidate className="flex flex-col gap-4">
      {noticeScenario ? (
        <AuthNotice
          tone={noticeToneFor(noticeScenario)}
          title={t(noticeTitleKey(noticeScenario) as Parameters<typeof t>[0])}
          description={failure?.detail}
        />
      ) : null}

      <div className="flex flex-col gap-3">
        <div className="flex flex-col gap-1.5">
          <label htmlFor="auth-recovery-email" className="text-caption font-medium text-muted">
            {t('auth.recovery.emailLabel')}
          </label>
          <Input
            id="auth-recovery-email"
            type="email"
            value={email}
            disabled={emailDisabled || phase === 'reset'}
            onChange={(event) => setEmail(event.target.value)}
            placeholder={t('auth.recovery.emailPlaceholder')}
            autoComplete="email"
            className="h-10 rounded-lg bg-surface hover:bg-surface-hover focus:bg-raised"
          />
        </div>

        {phase === 'reset' ? (
          <>
            <div className="flex flex-col gap-1.5">
              <div className="flex items-center justify-between gap-2">
                <label htmlFor="auth-recovery-code" className="text-caption font-medium text-muted">
                  {t('auth.recovery.codeLabel')}
                </label>
                <button
                  type="button"
                  disabled={emailDisabled || countdown.active}
                  onClick={sendCode}
                  className="text-caption text-faint transition-colors hover:text-fg disabled:cursor-not-allowed disabled:text-muted"
                >
                  {countdown.active
                    ? t('auth.login.codeCountdown', { seconds: countdown.remaining })
                    : t('auth.recovery.resendCode')}
                </button>
              </div>
              <Input
                id="auth-recovery-code"
                value={code}
                onChange={(event) => setCode(event.target.value)}
                placeholder={t('auth.recovery.codePlaceholder')}
                inputMode="numeric"
                autoComplete="one-time-code"
                className="h-10 rounded-lg bg-surface hover:bg-surface-hover focus:bg-raised"
              />
            </div>
            <div className="flex flex-col gap-1.5">
              <label htmlFor="auth-recovery-password" className="text-caption font-medium text-muted">
                {t('auth.recovery.newPasswordLabel')}
              </label>
              <Input
                id="auth-recovery-password"
                type="password"
                value={newPassword}
                onChange={(event) => setNewPassword(event.target.value)}
                placeholder={t('auth.recovery.newPasswordPlaceholder')}
                autoComplete="new-password"
                className="h-10 rounded-lg bg-surface hover:bg-surface-hover focus:bg-raised"
              />
            </div>
            <div className="flex flex-col gap-1.5">
              <label htmlFor="auth-recovery-confirm" className="text-caption font-medium text-muted">
                {t('auth.recovery.confirmPasswordLabel')}
              </label>
              <Input
                id="auth-recovery-confirm"
                type="password"
                value={confirmPassword}
                onChange={(event) => setConfirmPassword(event.target.value)}
                placeholder={t('auth.recovery.confirmPasswordPlaceholder')}
                autoComplete="new-password"
                className="h-10 rounded-lg bg-surface hover:bg-surface-hover focus:bg-raised"
              />
            </div>
          </>
        ) : null}
      </div>

      {phase === 'reset' ? (
        <Button
          type="submit"
          variant="default"
          size="lg"
          disabled={submitting || emailDisabled}
          className="mt-1 h-10 w-full justify-center rounded-lg text-ui font-medium"
        >
          {submitting ? t('auth.login.submitting') : t('auth.recovery.submit')}
        </Button>
      ) : (
        <Button
          type="submit"
          variant="default"
          size="lg"
          disabled={emailDisabled || email.trim().length === 0 || countdown.active}
          className="mt-1 h-10 w-full justify-center rounded-lg text-ui font-medium"
        >
          {countdown.active
            ? t('auth.login.codeCountdown', { seconds: countdown.remaining })
            : t('auth.recovery.sendCode')}
        </Button>
      )}

      <p className="pt-1 text-center text-caption">
        <button
          type="button"
          className="font-medium text-muted underline underline-offset-4 transition-colors hover:text-fg"
          onClick={() => onNavigate?.('login')}
        >
          {t('auth.login.backToLogin')}
        </button>
      </p>
    </form>
  )
}
