import type {
  AuthFailureKind,
  AuthNoticeScenario,
  AuthNoticeTone,
  AuthSettings,
  LoginMethod,
} from './types'

/** 失败分类 → 通知场景（语气 / 标题由场景派生）。 */
export function scenarioForFailure(kind: AuthFailureKind): AuthNoticeScenario {
  switch (kind) {
    case 'accountNotRegistered':
      return 'inlineRegistration'
    case 'accountLocked':
      return 'accountLocked'
    case 'accountExists':
      return 'accountExists'
    case 'registrationClosed':
      return 'registrationClosed'
    case 'registrationInvalid':
      return 'registrationInvalid'
    case 'rateLimited':
      return 'rateLimited'
    case 'verificationInvalid':
      return 'verificationInvalid'
    case 'invalidCredentials':
      return 'invalidCredentials'
    case 'passwordRequired':
      return 'passwordRequired'
    default:
      return 'unavailable'
  }
}

/** 密码最小长度（老项目找回密码口径：≥8）。 */
export const PASSWORD_MIN_LENGTH = 8
/** 验证码固定 6 位数字。 */
export const VERIFICATION_CODE_LENGTH = 6
/** 验证码重发默认倒计时（秒）。 */
export const DEFAULT_VERIFICATION_COUNTDOWN = 60

const EMAIL_PATTERN = /^[^\s@]+@[^\s@]+\.[^\s@]+$/
const PHONE_PATTERN = /^1[3-9]\d{9}$/
const CODE_PATTERN = /^\d{6}$/

export function isEmailValid(email: string): boolean {
  return EMAIL_PATTERN.test(email.trim())
}

export function isPhoneValid(phone: string): boolean {
  return PHONE_PATTERN.test(phone.trim())
}

export function isPasswordValid(password: string): boolean {
  return password.length >= PASSWORD_MIN_LENGTH
}

export function isVerificationCodeValid(code: string): boolean {
  return CODE_PATTERN.test(code.trim())
}

/**
 * 登录方式派生：password 恒在最前；其后按后台配置顺序追加验证码方式。
 * 验证码方式在配置里缺省为空时，只留密码登录。
 */
export function deriveLoginMethods(settings: AuthSettings): LoginMethod[] {
  const methods: LoginMethod[] = ['password']
  for (const method of settings.loginMethods) {
    if (method !== 'password' && !methods.includes(method)) methods.push(method)
  }
  return methods
}

/** 注册场景必填字段（由策略分支派生；邮箱 / 验证码可被后台策略关闭）。 */
export interface RegistrationRequirements {
  email: boolean
  verificationCode: boolean
}

export function registrationRequirements(settings: AuthSettings): RegistrationRequirements {
  return {
    email: settings.requireEmailOnRegister,
    verificationCode: settings.requireVerificationOnRegister,
  }
}

/** 首用户或开放注册时才允许进入注册流程。 */
export function canRegister(settings: AuthSettings): boolean {
  return settings.allowRegister || settings.firstUser
}

/** 提交阻塞原因：锁定 → 限流 → 协议 → 验证码 → 放行。 */
export type SubmitBlock =
  | 'accountLocked'
  | 'rateLimited'
  | 'agreementRequired'
  | 'verificationRequired'
  | 'none'

export interface SubmitBlockArgs {
  method: LoginMethod
  hasCode: boolean
  agreementAccepted: boolean
  locked: boolean
  retryAfter: number
}

export function resolveSubmitBlock(args: SubmitBlockArgs): SubmitBlock {
  if (args.locked) return 'accountLocked'
  if (args.retryAfter > 0) return 'rateLimited'
  if (!args.agreementAccepted) return 'agreementRequired'
  if (args.method !== 'password' && !args.hasCode) return 'verificationRequired'
  return 'none'
}

/** 通知场景 → 语气。 */
const NOTICE_TONES: Record<AuthNoticeScenario, AuthNoticeTone> = {
  firstUser: 'info',
  inlineRegistration: 'info',
  configError: 'warning',
  noVerificationMethod: 'warning',
  recoveryEmailDisabled: 'warning',
  invalidCredentials: 'danger',
  passwordRequired: 'danger',
  accountLocked: 'danger',
  accountExists: 'warning',
  registrationClosed: 'warning',
  registrationInvalid: 'danger',
  rateLimited: 'warning',
  verificationInvalid: 'danger',
  unavailable: 'warning',
}

export function noticeToneFor(scenario: AuthNoticeScenario): AuthNoticeTone {
  return NOTICE_TONES[scenario] ?? 'info'
}

/** 倒计时纯规则：剩余秒数递减，下限 0。 */
export function nextRemaining(remaining: number): number {
  return Math.max(0, remaining - 1)
}

/** 后端 reason 枚举 → 失败分类；未识别走 fallback。 */
const REASON_MAP: Readonly<Record<string, AuthFailureKind>> = {
  unavailable: 'unavailable',
  invalid_credentials: 'invalidCredentials',
  account_not_registered: 'accountNotRegistered',
  account_locked: 'accountLocked',
  locked: 'accountLocked',
  rate_limited: 'rateLimited',
  too_many_requests: 'rateLimited',
  verification_invalid: 'verificationInvalid',
  code_invalid: 'verificationInvalid',
  email_invalid: 'emailInvalid',
  network: 'network',
}

export function classifyFailure(reason: string | undefined, fallback: AuthFailureKind): AuthFailureKind {
  if (!reason) return fallback
  return REASON_MAP[reason] ?? fallback
}
