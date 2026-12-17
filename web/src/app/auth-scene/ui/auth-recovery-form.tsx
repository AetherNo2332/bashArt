import { useState } from 'react'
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
 * 邮箱渠道被策略关闭时，表单给 amber 禁用提示；错误/禁用态不外泄原始 reason。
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

  return (
    <div className="flex flex-col gap-4">
      {noticeScenario ? (
        <AuthNotice
          tone={noticeToneFor(noticeScenario)}
          title={t(noticeTitleKey(noticeScenario) as Parameters<typeof t>[0])}
          description={failure?.detail}
        />
      ) : null}

      <div className="flex flex-col gap-1.5">
        <label htmlFor="auth-recovery-email" className="text-ui text-muted">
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
        />
      </div>

      {phase === 'reset' ? (
        <>
          <div className="flex flex-col gap-1.5">
            <label htmlFor="auth-recovery-code" className="text-ui text-muted">
              {t('auth.recovery.codeLabel')}
            </label>
            <Input
              id="auth-recovery-code"
              value={code}
              onChange={(event) => setCode(event.target.value)}
              placeholder={t('auth.recovery.codePlaceholder')}
              inputMode="numeric"
              autoComplete="one-time-code"
            />
          </div>
          <div className="flex flex-col gap-1.5">
            <label htmlFor="auth-recovery-password" className="text-ui text-muted">
              {t('auth.recovery.newPasswordLabel')}
            </label>
            <Input
              id="auth-recovery-password"
              type="password"
              value={newPassword}
              onChange={(event) => setNewPassword(event.target.value)}
              placeholder={t('auth.recovery.newPasswordPlaceholder')}
              autoComplete="new-password"
            />
          </div>
          <div className="flex flex-col gap-1.5">
            <label htmlFor="auth-recovery-confirm" className="text-ui text-muted">
              {t('auth.recovery.confirmPasswordLabel')}
            </label>
            <Input
              id="auth-recovery-confirm"
              type="password"
              value={confirmPassword}
              onChange={(event) => setConfirmPassword(event.target.value)}
              placeholder={t('auth.recovery.confirmPasswordPlaceholder')}
              autoComplete="new-password"
            />
          </div>
        </>
      ) : null}

      {phase === 'reset' ? (
        <div className="flex items-center gap-2">
          <Button
            type="button"
            variant="default"
            size="lg"
            disabled={submitting || emailDisabled}
            onClick={submitReset}
          >
            {submitting ? t('auth.login.submitting') : t('auth.recovery.submit')}
          </Button>
          <Button
            type="button"
            variant="ghost"
            size="md"
            disabled={emailDisabled || countdown.active}
            onClick={sendCode}
          >
            {countdown.active
              ? t('auth.login.codeCountdown', { seconds: countdown.remaining })
              : t('auth.recovery.resendCode')}
          </Button>
        </div>
      ) : (
        <Button
          type="button"
          variant="default"
          size="lg"
          disabled={emailDisabled || email.trim().length === 0 || countdown.active}
          onClick={sendCode}
        >
          {countdown.active
            ? t('auth.login.codeCountdown', { seconds: countdown.remaining })
            : t('auth.recovery.sendCode')}
        </Button>
      )}

      <div className="flex items-center justify-between text-ui">
        <button type="button" className="text-muted hover:text-fg" onClick={() => onNavigate?.('login')}>
          {t('auth.login.backToLogin')}
        </button>
      </div>
    </div>
  )
}
