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
  registrationRequirements,
  resolveSubmitBlock,
  scenarioForFailure,
} from '../model/rules'
import { normalizeReferralCode } from '../model/referral'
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
  /** 初始模式：登录页 login；注册页 / 补注册 register。 */
  initialMode: 'login' | 'register'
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
 * 登录 / 注册一体表单：密码 + 短信/邮箱/双通道验证码 Tab；
 * 账号不存在时原地补注册（账号锁定、确认密码 / 邮箱 / 验证码 / 协议）；
 * 429 限流倒计时期间禁止提交。页面与弹窗共用这一份，不复制表单。
 */
export function AuthLoginForm({ ports, settings, initialMode, onSuccess, onNavigate }: AuthLoginFormProps) {
  const t = useT()
  const methods = deriveLoginMethods(settings)
  const requirements = registrationRequirements(settings)
  const countdown = useVerificationCountdown()

  const [mode, setMode] = useState<'login' | 'register'>(initialMode)
  const [method, setMethod] = useState<LoginMethod>(methods[0] ?? 'password')
  const [account, setAccount] = useState('')
  const [password, setPassword] = useState('')
  const [confirmPassword, setConfirmPassword] = useState('')
  const [email, setEmail] = useState('')
  const [code, setCode] = useState('')
  const [referralCode, setReferralCode] = useState('')
  const [agreementAccepted, setAgreementAccepted] = useState(false)
  const [submitting, setSubmitting] = useState(false)
  const [failure, setFailure] = useState<AuthFailure | null>(null)
  const [agreementOpen, setAgreementOpen] = useState(false)

  const verificationMethod = method !== 'password'
  const blocked = resolveSubmitBlock({
    method,
    hasCode: code.trim().length > 0,
    agreementAccepted,
    locked: failure?.kind === 'accountLocked',
    retryAfter: countdown.remaining,
  })

  const noticeScenario: AuthNoticeScenario | null = failure ? scenarioForFailure(failure.kind) : null

  const handleSendCode = () => {
    const channel = method === 'sms' ? 'sms' : 'email'
    const targetAccount = method === 'sms' ? account : email
    ports
      .startVerification({ channel, account: targetAccount })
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

  const handleSubmit = () => {
    if (submitting || blocked !== 'none') return

    // 本地形状校验：失败给分类化提示，不提交。
    if (method === 'password' && !isPasswordValid(password)) {
      setFailure({ kind: 'verificationInvalid', detail: t('auth.validation.passwordTooShort') })
      return
    }
    if (verificationMethod && !isVerificationCodeValid(code)) {
      setFailure({ kind: 'verificationInvalid', detail: t('auth.validation.codeInvalid') })
      return
    }
    if (requirements.email && !isEmailValid(email)) {
      setFailure({ kind: 'emailInvalid', detail: t('auth.validation.emailInvalid') })
      return
    }
    if (mode === 'register' && confirmPassword !== password) {
      setFailure({ kind: 'invalidCredentials', detail: t('auth.validation.passwordMismatch') })
      return
    }

    const input: LoginInput = {
      account,
      password,
      method,
      verificationCode: verificationMethod ? code : undefined,
      email: requirements.email ? email : undefined,
      referralCode: normalizeReferralCode(referralCode),
      agreementAccepted,
    }

    setSubmitting(true)
    const submit =
      mode === 'register'
        ? ports.register({
            account,
            email: requirements.email ? email : '',
            password,
            emailCode: verificationMethod ? code : '',
            referralCode: normalizeReferralCode(referralCode),
            agreementAccepted,
          })
        : ports.login(input)
    submit
      .then((outcome) => {
        if (outcome.ok) {
          setFailure(null)
          onSuccess?.(outcome.session)
        } else {
          setFailure(outcome.failure)
          if (outcome.failure.kind === 'accountNotRegistered') setMode('register')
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
          disabled={formDisabled || mode === 'register'}
          onChange={(event) => setAccount(event.target.value)}
          placeholder={t('auth.login.accountPlaceholder')}
          autoComplete="username"
        />
        {mode === 'register' ? <p className="text-caption text-muted">{t('auth.register.accountLocked')}</p> : null}
      </div>

      <Segmented
        value={method}
        onValueChange={(next) => setMethod(next)}
        aria-label={t('auth.login.methodLabel')}
        options={methods.map((option) => ({
          value: option,
          label: t(METHOD_LABEL_KEY[option] as Parameters<typeof t>[0]),
        }))}
      />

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

      {mode === 'register' ? (
        <div className="flex flex-col gap-3 rounded-md border border-line-subtle bg-sunken p-3">
          <div className="flex flex-col gap-1.5">
            <label htmlFor="auth-confirm-password" className="text-ui text-fg">
              {t('auth.register.confirmPasswordLabel')}
            </label>
            <Input
              id="auth-confirm-password"
              type="password"
              value={confirmPassword}
              disabled={formDisabled}
              onChange={(event) => setConfirmPassword(event.target.value)}
              placeholder={t('auth.register.confirmPasswordPlaceholder')}
              autoComplete="new-password"
            />
          </div>
          {requirements.email ? (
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
        </div>
      ) : null}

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
        disabled={formDisabled || submitting || blocked !== 'none'}
        onClick={handleSubmit}
      >
        {submitting ? t('auth.login.submitting') : t(mode === 'register' ? 'auth.register.submit' : 'auth.login.submit')}
      </Button>

      <div className="flex flex-col gap-2">
        <div className="flex items-center gap-3">
          <span className="h-px flex-1 bg-line-subtle" />
          <span className="text-caption text-muted">{t('auth.login.thirdPartyDivider')}</span>
          <span className="h-px flex-1 bg-line-subtle" />
        </div>
        <div className="grid grid-cols-2 gap-2">
          {settings.oidcProviders.map((provider) => (
            <Button key={provider.id} type="button" variant="outline" size="md" disabled title={t('auth.login.thirdPartyUnavailable')}>
              {provider.label}
            </Button>
          ))}
          {settings.linuxDoEnabled ? (
            <Button type="button" variant="outline" size="md" disabled title={t('auth.login.thirdPartyUnavailable')}>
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
        {canRegister(settings) ? (
          <button
            type="button"
            className="text-muted hover:text-fg"
            onClick={() => onNavigate?.(mode === 'register' ? 'login' : 'register')}
          >
            {mode === 'register' ? t('auth.login.backToLogin') : t('auth.login.registerLink')}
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

