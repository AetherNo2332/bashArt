import type { IdentityAdapter, IdentityError } from '@/capabilities/identity'
import { normalizeReferralCode } from '@/capabilities/affiliate'
import type {
  AuthFailure,
  AuthPorts,
  AuthSession,
  AuthSettings,
  LoginInput,
  LoginOutcome,
  OAuthBeginOutcome,
  OAuthBeginResult,
  RegisterInput,
  ResetPasswordOutcome,
  VerificationOutcome,
} from '@/app/auth-scene'
import { clearOAuthPending, saveOAuthPending } from '@/app/auth-scene/model/oauth-pending'

/**
 * identity 能力包 → auth-scene 端口翻译（装配层）。
 *
 * 能力包只提供后端真实合同；本文件只做失败分类映射与界面端口形状翻译，不补造后端端点。
 *
 * 后端缺口（不伪造，登记于 FE713 台账）：
 * - 共享画布只读摘要无对应端点，`loadSharedCanvas` 仍由 fallback 提供（FE713-03 另一半，
 *   依赖画布分享合同，本批不做）；
 * - `register` 已接身份能力 `/identity/register`，并携带小写归一后的 `referral_code`
 *   （推广码归一化单一真源在 `capabilities/affiliate`）。
 *
 * 已接通：公开登录配置 `GET /identity/settings`（FE713-03）。`loadSettings` 走能力包
 * `getPublicSettings()` 真实读取，失败抛分类化 AuthFailure，不吞错冒充成功。
 */

export type IdentityAuthCapability = Pick<
  IdentityAdapter,
  | 'login'
  | 'loginWithCode'
  | 'register'
  | 'getProfile'
  | 'requestCode'
  | 'resetPassword'
  | 'getPublicSettings'
  | 'begin'
  | 'complete'
>

type AuthAction = 'login' | 'verification' | 'recovery' | 'reset' | 'register' | 'oauth'

function isIdentityError(value: unknown): value is IdentityError {
  return (
    typeof value === 'object' &&
    value !== null &&
    typeof (value as IdentityError).kind === 'string' &&
    typeof (value as IdentityError).status === 'number'
  )
}

function mapFailure(error: unknown, action: AuthAction): AuthFailure {
  if (!isIdentityError(error)) return { kind: 'unknown' }
  switch (error.kind) {
    case 'rate_limited':
      return { kind: 'rateLimited' }
    case 'unavailable':
      return { kind: 'unavailable' }
    case 'network':
      return { kind: 'network' }
    case 'unauthenticated':
      if (action === 'login') return { kind: 'invalidCredentials' }
      if (action === 'oauth') return { kind: 'passwordRequired' }
      return { kind: 'unknown' }
    case 'invalid':
      if (action === 'recovery') return { kind: 'emailInvalid' }
      if (action === 'verification' || action === 'reset') return { kind: 'verificationInvalid' }
      if (action === 'register') return { kind: 'registrationInvalid' }
      return { kind: 'unknown' }
    case 'conflict':
      return action === 'register' ? { kind: 'accountExists' } : { kind: 'unknown' }
    case 'denied':
      return action === 'register' ? { kind: 'registrationClosed' } : { kind: 'unknown' }
    default:
      return { kind: 'unknown' }
  }
}

function retryAfterSeconds(expiresAt: string, now: () => number): number {
  const expires = Date.parse(expiresAt)
  if (!Number.isFinite(expires)) return 0
  return Math.max(0, Math.ceil((expires - now()) / 1000))
}

function toSession(principalId: string, displayName: string): AuthSession {
  return { principalId, displayName }
}

export interface AuthAdapterRuntimeOptions {
  /** 时间源：仅用于从验证码 challenge 过期时间换算倒计时秒数，测试可伪造。 */
  now?: () => number
  /** 跳转原语：OAuth begin 成功后跳转；测试可伪造，不直读 window。 */
  redirect?: (url: string) => void
}

export function createAuthCapabilityPorts(
  identity: IdentityAuthCapability,
  fallback: AuthPorts,
  options: AuthAdapterRuntimeOptions = {},
): AuthPorts {
  const now = options.now ?? (() => Date.now())
  const redirect = options.redirect ?? ((url: string) => window.location.assign(url))

  async function resolveSession(principalId: string, fallbackName: string): Promise<AuthSession> {
    try {
      const profile = await identity.getProfile()
      const displayName = profile.display_name.trim() || profile.username || fallbackName
      return toSession(principalId, displayName)
    } catch {
      return toSession(principalId, fallbackName)
    }
  }

  /** 公开登录配置：能力包 DTO 与 AuthSettings 同形，逐字段翻译；失败抛分类化 AuthFailure。 */
  async function loadSettings(): Promise<AuthSettings> {
    try {
      const raw = await identity.getPublicSettings()
      return {
        available: raw.available,
        firstUser: raw.firstUser,
        allowRegister: raw.allowRegister,
        requireEmailOnRegister: raw.requireEmailOnRegister,
        requireVerificationOnRegister: raw.requireVerificationOnRegister,
        emailRecoveryEnabled: raw.emailRecoveryEnabled,
        loginMode: raw.loginMode === 'page' ? 'page' : 'modal',
        loginMethods: raw.loginMethods,
        agreementTitle: raw.agreementTitle,
        agreementContent: raw.agreementContent,
        oidcProviders: raw.oidcProviders,
        linuxDoEnabled: raw.linuxDoEnabled,
      }
    } catch (error) {
      throw mapFailure(error, 'verification')
    }
  }

  async function login(input: LoginInput): Promise<LoginOutcome> {
    try {
      if (input.method === 'password') {
        const session = await identity.login({ login: input.account, password: input.password })
        return { ok: true, session: await resolveSession(session.user_id, input.account) }
      }
      const channel = input.method === 'sms' ? 'sms' : 'email'
      const target = input.method === 'sms' ? input.account : (input.email ?? input.account)
      const session = await identity.loginWithCode({
        target,
        channel,
        code: input.verificationCode ?? '',
      })
      return { ok: true, session: await resolveSession(session.user_id, target) }
    } catch (error) {
      return { ok: false, failure: mapFailure(error, 'login') }
    }
  }

  async function register(input: RegisterInput): Promise<LoginOutcome> {
    try {
      const session = await identity.register({
        username: input.account,
        email: input.email,
        password: input.password,
        display_name: input.account,
        email_code: input.emailCode ?? '',
        accepted_terms: input.agreementAccepted,
        referral_code: normalizeReferralCode(input.referralCode ?? ''),
      })
      return { ok: true, session: await resolveSession(session.user_id, input.account) }
    } catch (error) {
      return { ok: false, failure: mapFailure(error, 'register') }
    }
  }

  async function startVerification(
    target: { channel: 'sms' | 'email'; account: string },
    purpose: 'login' | 'verify_email',
  ): Promise<VerificationOutcome> {
    try {
      const challenge = await identity.requestCode({
        target: target.account,
        channel: target.channel,
        purpose,
        current_password: '',
      })
      return { ok: true, retryAfter: retryAfterSeconds(challenge.expires_at, now) }
    } catch (error) {
      return { ok: false, failure: mapFailure(error, 'verification') }
    }
  }

  async function requestRecovery(email: string): Promise<VerificationOutcome> {
    try {
      const challenge = await identity.requestCode({
        target: email,
        channel: 'email',
        purpose: 'reset_password',
        current_password: '',
      })
      return { ok: true, retryAfter: retryAfterSeconds(challenge.expires_at, now) }
    } catch (error) {
      return { ok: false, failure: mapFailure(error, 'recovery') }
    }
  }

  async function resetPassword(input: {
    email: string
    code: string
    newPassword: string
    confirmPassword: string
  }): Promise<ResetPasswordOutcome> {
    try {
      await identity.resetPassword({
        target: input.email,
        code: input.code,
        new_password: input.newPassword,
      })
      return { ok: true }
    } catch (error) {
      return { ok: false, failure: mapFailure(error, 'reset') }
    }
  }

  async function beginOAuth(
    provider: string,
    nextPath: string,
    acceptedTerms: boolean,
  ): Promise<OAuthBeginOutcome> {
    try {
      const authURL = await identity.begin({
        provider,
        next_path: nextPath,
        accepted_terms: acceptedTerms,
      })
      saveOAuthPending({ provider, state: authURL.state, next: nextPath })
      redirect(authURL.url)
      const result: OAuthBeginResult = { url: authURL.url, state: authURL.state, nextPath }
      return { ok: true, result }
    } catch (error) {
      clearOAuthPending()
      return { ok: false, failure: mapFailure(error, 'oauth') }
    }
  }

  async function completeOAuth(
    provider: string,
    code: string,
    state: string,
    currentPassword?: string,
  ): Promise<LoginOutcome> {
    try {
      const session = await identity.complete({
        provider,
        code,
        state,
        ...(currentPassword ? { current_password: currentPassword } : {}),
      })
      return { ok: true, session: await resolveSession(session.user_id, provider) }
    } catch (error) {
      return { ok: false, failure: mapFailure(error, 'oauth') }
    }
  }

  return {
    loadSettings,
    login,
    register,
    startVerification,
    requestRecovery,
    resetPassword,
    beginOAuth,
    completeOAuth,
    loadSharedCanvas: (token) => fallback.loadSharedCanvas(token),
  }
}
