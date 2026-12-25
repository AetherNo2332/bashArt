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
 * 极简注册表单（OpenCode 韵律）：
 * 推广码默认收起（若 URL `?ref=` 已带入则自动展开）；第三方分隔线仅在有真实 provider 时渲染。
 */
export function AuthRegisterForm({ ports, settings, nextPath, onSuccess, onNavigate }: AuthRegisterFormProps) {
  const t = useT()
  const requirements = registrationRequirements(settings)
  const countdown = useVerificationCountdown()

  const [initialRef] = useState(() => readReferralCode())
  const [account, setAccount] = useState('')
  const [password, setPassword] = useState('')
  const [confirmPassword, setConfirmPassword] = useState('')
  const [email, setEmail] = useState('')
  const [code, setCode] = useState('')
  const [referralCode, setReferralCode] = useState(initialRef)
  const [showReferral, setShowReferral] = useState(() => initialRef.trim().length > 0)
  const [agreementAccepted, setAgreementAccepted] = useState(false)
  const [submitting, setSubmitting] = useState(false)
  const [failure, setFailure] = useState<AuthFailure | null>(null)
  const [agreementOpen, setAgreementOpen] = useState(false)

  const hasOAuth = settings.oidcProviders.length > 0 || settings.linuxDoEnabled
  const emailRequired = requirements.email
  const codeRequired = requirements.verificationCode && !settings.firstUser
  const blocked =
    countdown.remaining > 0 || !agreementAccepted || (codeRequired && !isVerificationCodeValid(code))

  const noticeScenario: AuthNoticeScenario | null = failure ? scenarioForFailure(failure.kind) : null
  const formDisabled = !settings.available
  const sendDisabled = formDisabled || email.trim().length === 0 || countdown.active
  const agreementTitle = settings.agreementTitle || t('auth.agreement.defaultTitle')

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

  const submit = () => {
    if (submitting || blocked || formDisabled) return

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

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    submit()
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

      {hasOAuth ? (
        <div className="flex flex-col gap-2.5">
          {settings.oidcProviders.map((provider) => (
            <Button
              key={provider.id}
              type="button"
              variant="outline"
              size="lg"
              disabled={formDisabled}
              onClick={() => beginOAuthFlow(provider.id)}
              className="h-10 w-full justify-center rounded-lg border-line bg-surface text-ui font-medium text-fg shadow-none hover:border-line-strong hover:bg-surface-hover"
            >
              {t('auth.login.oauthContinue', { provider: provider.label })}
            </Button>
          ))}
          {settings.linuxDoEnabled ? (
            <Button
              type="button"
              variant="outline"
              size="lg"
              disabled={formDisabled}
              onClick={() => beginOAuthFlow('linuxdo')}
              className="h-10 w-full justify-center rounded-lg border-line bg-surface text-ui font-medium text-fg shadow-none hover:border-line-strong hover:bg-surface-hover"
            >
              {t('auth.login.oauthContinue', { provider: 'Linux.do' })}
            </Button>
          ) : null}
          <div className="my-1 flex items-center gap-3">
            <span className="h-px flex-1 bg-line-subtle" />
            <span className="text-caption text-faint">{t('auth.login.orDivider')}</span>
            <span className="h-px flex-1 bg-line-subtle" />
          </div>
        </div>
      ) : null}

      <div className="flex flex-col gap-3">
        <div className="flex flex-col gap-1.5">
          <label htmlFor="auth-register-account" className="text-caption font-medium text-muted">
            {t('auth.login.accountLabel')}
          </label>
          <Input
            id="auth-register-account"
            value={account}
            disabled={formDisabled}
            onChange={(event) => setAccount(event.target.value)}
            placeholder={t('auth.login.accountPlaceholder')}
            autoComplete="username"
            className="h-10 rounded-lg bg-surface hover:bg-surface-hover focus:bg-raised"
          />
        </div>

        <div className="flex flex-col gap-1.5">
          <label htmlFor="auth-register-password" className="text-caption font-medium text-muted">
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
            className="h-10 rounded-lg bg-surface hover:bg-surface-hover focus:bg-raised"
          />
        </div>

        <div className="flex flex-col gap-1.5">
          <label htmlFor="auth-register-confirm" className="text-caption font-medium text-muted">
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
            className="h-10 rounded-lg bg-surface hover:bg-surface-hover focus:bg-raised"
          />
        </div>

        {emailRequired || requirements.verificationCode ? (
          <div className="flex flex-col gap-1.5">
            <label htmlFor="auth-register-email" className="text-caption font-medium text-muted">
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
              className="h-10 rounded-lg bg-surface hover:bg-surface-hover focus:bg-raised"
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
              className="h-10 rounded-lg bg-surface hover:bg-surface-hover focus:bg-raised"
            />
            <Button
              type="button"
              variant="outline"
              size="md"
              disabled={sendDisabled}
              onClick={sendCode}
              className="h-10 rounded-lg px-3.5"
            >
              {countdown.active
                ? t('auth.login.codeCountdown', { seconds: countdown.remaining })
                : t('auth.login.sendCode')}
            </Button>
          </div>
        ) : null}

        {showReferral ? (
          <div className="flex flex-col gap-1.5">
            <label htmlFor="auth-register-referral" className="text-caption font-medium text-muted">
              {t('auth.login.referralLabel')}
            </label>
            <Input
              id="auth-register-referral"
              value={referralCode}
              disabled={formDisabled}
              onChange={(event) => setReferralCode(event.target.value)}
              placeholder={t('auth.login.referralPlaceholder')}
              autoComplete="off"
              className="h-10 rounded-lg bg-surface hover:bg-surface-hover focus:bg-raised"
            />
          </div>
        ) : (
          <div className="flex justify-start">
            <button
              type="button"
              disabled={formDisabled}
              onClick={() => setShowReferral(true)}
              className="text-caption text-faint transition-colors hover:text-fg disabled:cursor-not-allowed"
            >
              + {t('auth.register.addReferral')}
            </button>
          </div>
        )}
      </div>

      <label className="mt-0.5 flex items-center gap-2 text-caption text-muted">
        <input
          type="checkbox"
          checked={agreementAccepted}
          disabled={formDisabled}
          onChange={(event) => setAgreementAccepted(event.target.checked)}
          className="size-3.5 shrink-0 rounded-xs border-line accent-accent"
        />
        <span>
          {t('auth.login.agreementPrefix')}
          <button
            type="button"
            onClick={() => setAgreementOpen(true)}
            className="text-fg underline underline-offset-2 transition-opacity hover:opacity-80"
          >
            {agreementTitle}
          </button>
        </span>
      </label>

      <Button
        type="submit"
        variant="default"
        size="lg"
        disabled={formDisabled || submitting || blocked}
        className="h-10 w-full justify-center rounded-lg text-ui font-medium"
      >
        {submitting ? t('auth.login.submitting') : t('auth.register.submit')}
      </Button>

      <p className="pt-1 text-center text-caption text-faint">
        {t('auth.login.hasAccount')}{' '}
        <button
          type="button"
          className="font-medium text-fg underline underline-offset-4 transition-opacity hover:opacity-80"
          onClick={() => onNavigate?.('login')}
        >
          {t('auth.login.backToLogin')}
        </button>
      </p>

      <AuthAgreementDialog
        open={agreementOpen}
        title={settings.agreementTitle}
        content={settings.agreementContent}
        onClose={() => setAgreementOpen(false)}
      />
    </form>
  )
}
