import { useState, type FormEvent } from 'react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Segmented } from '@/shared/ui/segmented'
import type { AuthPorts, LoginInput } from '../api/ports'
import {
  canRegister,
  deriveLoginMethods,
  isEmailValid,
  isPasswordValid,
  isVerificationCodeValid,
  noticeToneFor,
  scenarioForFailure,
} from '../model/rules'
import type {
  AuthFailure,
  AuthNoticeScenario,
  AuthSession,
  AuthSettings,
  AuthView,
  LoginMethod,
} from '../model/types'
import { useVerificationCountdown } from '../hooks/use-verification-countdown'
import { AuthAgreementDialog } from './auth-agreement-dialog'
import { AuthNotice } from './auth-notice'
import { noticeTitleKey } from './notice-copy'
import { VerificationFields } from './verification-fields'

export interface AuthLoginFormProps {
  ports: AuthPorts
  settings: AuthSettings
  /** 登录成功后的安全回跳路径；第三方 begin 透传。 */
  nextPath: string
  onSuccess?: (session?: AuthSession) => void
  onNavigate?: (view: AuthView) => void
}

const METHOD_LABEL_KEY: Record<LoginMethod, string> = {
  password: 'auth.login.method.password',
  sms: 'auth.login.method.sms',
  email: 'auth.login.method.email',
  dual: 'auth.login.method.dual',
}

/**
 * 极简登录表单（OpenCode 韵律）：
 * - OAuth 启用时置于顶部，细线「或」分隔；
 * - 密码/验证码登录不再渲染后端未消费的推广码输入框，也不再用勾选框阻塞已有账号登录；
 * - OAuth（可能触发首登建号）仍保留显式协议勾选以传递真实 accepted_terms。
 */
export function AuthLoginForm({ ports, settings, nextPath, onSuccess, onNavigate }: AuthLoginFormProps) {
  const t = useT()
  const methods = deriveLoginMethods(settings)
  const countdown = useVerificationCountdown()

  const [method, setMethod] = useState<LoginMethod>(methods[0] ?? 'password')
  const [account, setAccount] = useState('')
  const [password, setPassword] = useState('')
  const [email, setEmail] = useState('')
  const [code, setCode] = useState('')
  const [agreementAccepted, setAgreementAccepted] = useState(false)
  const [submitting, setSubmitting] = useState(false)
  const [failure, setFailure] = useState<AuthFailure | null>(null)
  const [agreementOpen, setAgreementOpen] = useState(false)

  const hasOAuth = settings.oidcProviders.length > 0 || settings.linuxDoEnabled
  const verificationMethod = method !== 'password'
  const blocked =
    countdown.remaining > 0 ||
    (verificationMethod && code.trim().length === 0)

  const noticeScenario: AuthNoticeScenario | null = failure ? scenarioForFailure(failure.kind) : null
  const formDisabled = !settings.available
  const agreementTitle = settings.agreementTitle || t('auth.agreement.defaultTitle')

  const handleSendCode = () => {
    const channel = method === 'sms' ? 'sms' : 'email'
    const targetAccount = method === 'sms' ? account : email
    ports
      .startVerification({ channel, account: targetAccount }, 'login')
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

    if (method === 'password' && account.trim().length === 0) {
      setFailure({ kind: 'invalidCredentials', detail: t('auth.validation.accountRequired') })
      return
    }
    if (method === 'password' && !isPasswordValid(password)) {
      setFailure({ kind: 'verificationInvalid', detail: t('auth.validation.passwordTooShort') })
      return
    }
    if (verificationMethod && !isVerificationCodeValid(code)) {
      setFailure({ kind: 'verificationInvalid', detail: t('auth.validation.codeInvalid') })
      return
    }
    if (verificationMethod && method === 'email' && !isEmailValid(email)) {
      setFailure({ kind: 'emailInvalid', detail: t('auth.validation.emailInvalid') })
      return
    }

    const input: LoginInput = {
      account: account.trim(),
      password,
      method,
      verificationCode: verificationMethod ? code : undefined,
      email: method === 'email' ? email : undefined,
      agreementAccepted,
    }

    setSubmitting(true)
    ports
      .login(input)
      .then((outcome) => {
        if (outcome.ok) {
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

          <label className="mt-0.5 flex items-center justify-center gap-2 text-caption text-faint">
            <input
              type="checkbox"
              checked={agreementAccepted}
              disabled={formDisabled}
              onChange={(event) => setAgreementAccepted(event.target.checked)}
              className="size-3.5 rounded-xs border-line accent-accent"
            />
            <span>
              {t('auth.login.agreementPrefix')}
              <button
                type="button"
                onClick={() => setAgreementOpen(true)}
                className="text-muted underline underline-offset-2 transition-colors hover:text-fg"
              >
                {agreementTitle}
              </button>
            </span>
          </label>

          <div className="my-1 flex items-center gap-3">
            <span className="h-px flex-1 bg-line-subtle" />
            <span className="text-caption text-faint">{t('auth.login.orDivider')}</span>
            <span className="h-px flex-1 bg-line-subtle" />
          </div>
        </div>
      ) : null}

      <div className="flex flex-col gap-3">
        {methods.length > 1 ? (
          <Segmented
            value={method}
            onValueChange={(next) => setMethod(next)}
            aria-label={t('auth.login.methodLabel')}
            options={methods.map((option) => ({
              value: option,
              label: t(METHOD_LABEL_KEY[option] as Parameters<typeof t>[0]),
            }))}
          />
        ) : null}

        <div className="flex flex-col gap-1.5">
          <label htmlFor="auth-account" className="text-caption font-medium text-muted">
            {t('auth.login.accountLabel')}
          </label>
          <Input
            id="auth-account"
            value={account}
            disabled={formDisabled}
            onChange={(event) => setAccount(event.target.value)}
            placeholder={t('auth.login.accountPlaceholder')}
            autoComplete="username"
            className="h-10 rounded-lg bg-surface hover:bg-surface-hover focus:bg-raised"
          />
        </div>

        {method === 'password' ? (
          <div className="flex flex-col gap-1.5">
            <div className="flex items-center justify-between gap-2">
              <label htmlFor="auth-password" className="text-caption font-medium text-muted">
                {t('auth.login.passwordLabel')}
              </label>
              <button
                type="button"
                className="text-caption text-faint transition-colors hover:text-fg"
                onClick={() => onNavigate?.('recovery')}
              >
                {t('auth.login.forgotPassword')}
              </button>
            </div>
            <Input
              id="auth-password"
              type="password"
              value={password}
              disabled={formDisabled}
              onChange={(event) => setPassword(event.target.value)}
              placeholder={t('auth.login.passwordPlaceholder')}
              autoComplete="current-password"
              className="h-10 rounded-lg bg-surface hover:bg-surface-hover focus:bg-raised"
            />
          </div>
        ) : (
          <VerificationFields
            method={method}
            target={method === 'sms' ? account : email}
            code={code}
            onTargetChange={(value) => (method === 'sms' ? setAccount(value) : setEmail(value))}
            onCodeChange={setCode}
            onSendCode={handleSendCode}
            remaining={countdown.remaining}
            disabled={formDisabled}
          />
        )}
      </div>

      <Button
        type="submit"
        variant="default"
        size="lg"
        disabled={formDisabled || submitting || blocked}
        className="mt-1 h-10 w-full justify-center rounded-lg text-ui font-medium"
      >
        {submitting ? t('auth.login.submitting') : t('auth.login.submit')}
      </Button>

      <div className="flex flex-col items-center gap-3 pt-1 text-center">
        {canRegister(settings) ? (
          <p className="text-caption text-faint">
            {t('auth.login.noAccount')}{' '}
            <button
              type="button"
              className="font-medium text-fg underline underline-offset-4 transition-opacity hover:opacity-80"
              onClick={() => onNavigate?.('register')}
            >
              {settings.firstUser ? t('auth.login.firstUserAction') : t('auth.login.registerLink')}
            </button>
          </p>
        ) : null}

        {!hasOAuth ? (
          <p className="text-caption text-faint">
            {t('auth.login.legalPrefix')}
            <button
              type="button"
              onClick={() => setAgreementOpen(true)}
              className="text-muted underline underline-offset-2 transition-colors hover:text-fg"
            >
              {agreementTitle}
            </button>
          </p>
        ) : null}
      </div>

      <AuthAgreementDialog
        open={agreementOpen}
        title={settings.agreementTitle}
        content={settings.agreementContent}
        onClose={() => setAgreementOpen(false)}
      />
    </form>
  )
}
