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
  registrationRequirements,
  scenarioForFailure,
} from '../model/rules'
import { normalizeReferralCode } from '../model/referral'
import { clearReferralCode, readReferralCode } from '../model/referral-session'
import type {
  AuthFailure,
  AuthNoticeScenario,
  AuthSession,
  AuthSettings,
  AuthView,
} from '../model/types'
import { useVerificationCountdown } from '../hooks/use-verification-countdown'
import { AuthAgreementDialog } from './auth-agreement-dialog'
import { AuthNotice } from './auth-notice'
import { noticeTitleKey } from './notice-copy'

export interface AuthRegisterFormProps {
  ports: AuthPorts
  settings: AuthSettings
  /** 登录成功后的安全回跳路径；第三方 begin 透传。 */
  nextPath: string
  onSuccess?: (session?: AuthSession) => void
  onNavigate?: (view: AuthView) => void
}

/**
 * 独立注册表单：username + 密码 + 确认密码 + 邮箱 + 邮箱验证码（后两项按策略显隐）。
 * 不渲染登录方式 Segmented；验证码用途固定 `verify_email`，6 位数字。
 * 首账号（`settings.firstUser`）走提示分支并免邮箱验证码；协议未勾不可提交。
 */
export function AuthRegisterForm({ ports, settings, nextPath, onSuccess, onNavigate }: AuthRegisterFormProps) {
  const t = useT()
  const requirements = registrationRequirements(settings)
  const countdown = useVerificationCountdown()

  const [account, setAccount] = useState('')
  const [password, setPassword] = useState('')
  const [confirmPassword, setConfirmPassword] = useState('')
  const [email, setEmail] = useState('')
  const [code, setCode] = useState('')
  const [referralCode, setReferralCode] = useState(() => readReferralCode())
  const [agreementAccepted, setAgreementAccepted] = useState(false)
  const [submitting, setSubmitting] = useState(false)
  const [failure, setFailure] = useState<AuthFailure | null>(null)
  const [agreementOpen, setAgreementOpen] = useState(false)

  const emailRequired = requirements.email
  // 首账号免邮箱验证码；其余策略开启时才要求填写。
  const codeRequired = requirements.verificationCode && !settings.firstUser
  const blocked =
    countdown.remaining > 0 || !agreementAccepted || (codeRequired && !isVerificationCodeValid(code))

  const noticeScenario: AuthNoticeScenario | null = failure ? scenarioForFailure(failure.kind) : null

  const sendCode = () => {
    const target = email.trim()
    ports
      .startVerification({ channel: 'email', account: target }, 'verify_email')
      .then((outcome) => {
        if (outcome.ok) {
          setFailure(null)
          countdown.start(outcome.retryAfter)
        } else {
          setFailure(outcome.failure)
        }
      })
      .catch((err: AuthFailure) => setFailure(err))
  }

  const beginOAuthFlow = (provider: string) => {
    ports
      .beginOAuth(provider, nextPath, agreementAccepted)
      .then((outcome) => {
        if (!outcome.ok) setFailure(outcome.failure)
      })
      .catch((err: AuthFailure) => setFailure(err))
  }

  const submitRegister = () => {
    if (submitting || blocked) return

    if (account.trim().length === 0) {
      setFailure({ kind: 'registrationInvalid', detail: t('auth.validation.accountRequired') })
      return
    }
    if (!isPasswordValid(password)) {
      setFailure({ kind: 'verificationInvalid', detail: t('auth.validation.passwordTooShort') })
      return
    }
    if (confirmPassword !== password) {
      setFailure({ kind: 'registrationInvalid', detail: t('auth.validation.passwordMismatch') })
      return
    }
    if (emailRequired && !isEmailValid(email)) {
      setFailure({ kind: 'emailInvalid', detail: t('auth.validation.emailInvalid') })
      return
    }
    if (codeRequired && !isVerificationCodeValid(code)) {
      setFailure({ kind: 'verificationInvalid', detail: t('auth.validation.codeInvalid') })
      return
    }

    setSubmitting(true)
    ports
      .register({
        account: account.trim(),
        email: email.trim(),
        password,
        emailCode: codeRequired ? code : '',
        referralCode: normalizeReferralCode(referralCode),
        agreementAccepted,
      })
      .then((outcome) => {
        if (outcome.ok) {
          clearReferralCode()
          setFailure(null)
          onSuccess?.(outcome.session)
        } else {
          setFailure(outcome.failure)
          if (outcome.failure.kind === 'rateLimited') countdown.start(outcome.failure.retryAfter ?? 0)
        }
      })
      .catch((err: AuthFailure) => setFailure(err))
      .finally(() => setSubmitting(false))
  }

  const formDisabled = !settings.available
  const sendDisabled = formDisabled || email.trim().length === 0 || countdown.active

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
        <label htmlFor="auth-register-account" className="text-ui text-fg">
          {t('auth.login.accountLabel')}
        </label>
        <Input
          id="auth-register-account"
          value={account}
          disabled={formDisabled}
          onChange={(event) => setAccount(event.target.value)}
          placeholder={t('auth.login.accountPlaceholder')}
          autoComplete="username"
        />
      </div>

      <div className="flex flex-col gap-1.5">
        <label htmlFor="auth-register-password" className="text-ui text-fg">
          {t('auth.login.passwordLabel')}
        </label>
        <Input
          id="auth-register-password"
          type="password"
          value={password}
          disabled={formDisabled}
          onChange={(event) => setPassword(event.target.value)}
          placeholder={t('auth.login.passwordPlaceholder')}
          autoComplete="new-password"
        />
      </div>

      <div className="flex flex-col gap-1.5">
        <label htmlFor="auth-register-confirm" className="text-ui text-fg">
          {t('auth.register.confirmPasswordLabel')}
        </label>
        <Input
          id="auth-register-confirm"
          type="password"
          value={confirmPassword}
          disabled={formDisabled}
          onChange={(event) => setConfirmPassword(event.target.value)}
          placeholder={t('auth.register.confirmPasswordPlaceholder')}
          autoComplete="new-password"
        />
      </div>

      {emailRequired || requirements.verificationCode ? (
        <div className="flex flex-col gap-1.5">
          <label htmlFor="auth-register-email" className="text-ui text-fg">
            {t('auth.register.emailLabel')}
          </label>
          <Input
            id="auth-register-email"
            type="email"
            value={email}
            disabled={formDisabled}
            onChange={(event) => setEmail(event.target.value)}
            placeholder={t('auth.register.emailPlaceholder')}
            autoComplete="email"
          />
        </div>
      ) : null}

      {requirements.verificationCode ? (
        <div className="flex items-stretch gap-2">
          <Input
            value={code}
            disabled={formDisabled}
            onChange={(event) => setCode(event.target.value)}
            placeholder={t('auth.login.verificationCodePlaceholder')}
            inputMode="numeric"
            autoComplete="one-time-code"
            aria-label={t('auth.login.verificationCodeLabel')}
          />
          <Button type="button" variant="outline" size="md" disabled={sendDisabled} onClick={sendCode}>
            {countdown.active
              ? t('auth.login.codeCountdown', { seconds: countdown.remaining })
              : t('auth.login.sendCode')}
          </Button>
        </div>
      ) : null}

      <div className="flex flex-col gap-1.5">
        <label htmlFor="auth-register-referral" className="text-ui text-fg">
          {t('auth.login.referralLabel')}
        </label>
        <Input
          id="auth-register-referral"
          value={referralCode}
          disabled={formDisabled}
          onChange={(event) => setReferralCode(event.target.value)}
          placeholder={t('auth.login.referralPlaceholder')}
          autoComplete="off"
        />
      </div>

      <label className="flex items-start gap-2 text-ui text-fg">
        <input
          type="checkbox"
          checked={agreementAccepted}
          disabled={formDisabled}
          onChange={(event) => setAgreementAccepted(event.target.checked)}
          className="mt-1 size-4"
        />
        <span>
          {t('auth.login.agreementPrefix')}
          <button
            type="button"
            onClick={() => setAgreementOpen(true)}
            className="font-medium text-fg underline-offset-2 hover:underline"
          >
            {settings.agreementTitle || t('auth.agreement.defaultTitle')}
          </button>
        </span>
      </label>

      <Button
        type="button"
        variant="default"
        size="lg"
        disabled={formDisabled || submitting || blocked}
        onClick={submitRegister}
      >
        {submitting ? t('auth.login.submitting') : t('auth.register.submit')}
      </Button>

      <div className="flex flex-col gap-2">
        <div className="flex items-center gap-3">
          <span className="h-px flex-1 bg-line-subtle" />
          <span className="text-caption text-muted">{t('auth.login.thirdPartyDivider')}</span>
          <span className="h-px flex-1 bg-line-subtle" />
        </div>
        <div className="grid grid-cols-2 gap-2">
          {settings.oidcProviders.map((provider) => (
            <Button
              key={provider.id}
              type="button"
              variant="outline"
              size="md"
              disabled={formDisabled}
              onClick={() => beginOAuthFlow(provider.id)}
            >
              {provider.label}
            </Button>
          ))}
          {settings.linuxDoEnabled ? (
            <Button
              type="button"
              variant="outline"
              size="md"
              disabled={formDisabled}
              onClick={() => beginOAuthFlow('linuxdo')}
            >
              {t('auth.login.linuxDoProvider')}
            </Button>
          ) : null}
        </div>
      </div>

      <div className="flex items-center justify-between text-ui">
        <button
          type="button"
          className="text-muted hover:text-fg"
          onClick={() => onNavigate?.('recovery')}
        >
          {t('auth.login.forgotPassword')}
        </button>
        <button
          type="button"
          className="text-muted hover:text-fg"
          onClick={() => onNavigate?.('login')}
        >
          {t('auth.login.backToLogin')}
        </button>
      </div>

      <AuthAgreementDialog
        open={agreementOpen}
        title={settings.agreementTitle}
        content={settings.agreementContent}
        onClose={() => setAgreementOpen(false)}
      />
    </div>
  )
}
