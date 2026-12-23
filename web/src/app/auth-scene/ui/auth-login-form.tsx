import { useState } from 'react'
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
import { normalizeReferralCode } from '../model/referral'
import { readReferralCode } from '../model/referral-session'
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
 * 登录表单：密码 + 短信/邮箱/双通道验证码 Tab；429 限流倒计时期间禁止提交。
 * 注册流程见 `AuthRegisterForm`；本表单不承载补注册分支。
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
  const [referralCode, setReferralCode] = useState(() => readReferralCode())
  const [agreementAccepted, setAgreementAccepted] = useState(false)
  const [submitting, setSubmitting] = useState(false)
  const [failure, setFailure] = useState<AuthFailure | null>(null)
  const [agreementOpen, setAgreementOpen] = useState(false)

  const verificationMethod = method !== 'password'
  const blocked =
    countdown.remaining > 0 ||
    !agreementAccepted ||
    (verificationMethod && code.trim().length === 0)

  const noticeScenario: AuthNoticeScenario | null = failure ? scenarioForFailure(failure.kind) : null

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

  const handleSubmit = () => {
    if (submitting || blocked) return

    // 本地形状校验：失败给分类化提示，不提交。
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
      account,
      password,
      method,
      verificationCode: verificationMethod ? code : undefined,
      email: method === 'email' ? email : undefined,
      referralCode: normalizeReferralCode(referralCode),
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

  const formDisabled = !settings.available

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
        <label htmlFor="auth-account" className="text-ui text-fg">
          {t('auth.login.accountLabel')}
        </label>
        <Input
          id="auth-account"
          value={account}
          disabled={formDisabled}
          onChange={(event) => setAccount(event.target.value)}
          placeholder={t('auth.login.accountPlaceholder')}
          autoComplete="username"
        />
      </div>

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

      {method === 'password' ? (
        <div className="flex flex-col gap-1.5">
          <label htmlFor="auth-password" className="text-ui text-fg">
            {t('auth.login.passwordLabel')}
          </label>
          <Input
            id="auth-password"
            type="password"
            value={password}
            disabled={formDisabled}
            onChange={(event) => setPassword(event.target.value)}
            placeholder={t('auth.login.passwordPlaceholder')}
            autoComplete="current-password"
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

      <div className="flex flex-col gap-1.5">
        <label htmlFor="auth-referral" className="text-ui text-fg">
          {t('auth.login.referralLabel')}
        </label>
        <Input
          id="auth-referral"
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
          className="mt-0.5 size-4 rounded-xs border-line accent-accent"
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
        onClick={handleSubmit}
      >
        {submitting ? t('auth.login.submitting') : t('auth.login.submit')}
      </Button>

      {settings.oidcProviders.length > 0 || settings.linuxDoEnabled ? (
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
      ) : null}

      <div className="flex items-center justify-between text-ui">
        <button
          type="button"
          className="text-muted hover:text-fg"
          onClick={() => onNavigate?.('recovery')}
        >
          {t('auth.login.forgotPassword')}
        </button>
        {canRegister(settings) ? (
          <button
            type="button"
            className="text-muted hover:text-fg"
            onClick={() => onNavigate?.('register')}
          >
            {t('auth.login.registerLink')}
          </button>
        ) : null}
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
