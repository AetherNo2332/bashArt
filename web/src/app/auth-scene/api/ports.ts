import type {
  AuthFailure,
  AuthSession,
  AuthSettings,
  LoginMethod,
} from '../model/types'

/**
 * auth-scene 端口声明（端口边）：页面/弹窗不直接 fetch，
 * 由装配层把真实 wire 适配成这些接口注入；默认 unavailable 实现只返回
 * 明确的未接入结果，保证表单与空态可完整渲染。
 */

export interface LoginInput {
  account: string
  password: string
  method: LoginMethod
  verificationCode?: string
  email?: string
  referralCode?: string
  agreementAccepted: boolean
}

export interface RegisterInput {
  /** 账号名（登录名）。 */
  account: string
  email: string
  password: string
  /** 邮箱验证码；注册门禁不要求时为空串。 */
  emailCode?: string
  /** 推广码（已按 capabilities/affiliate 归一小写）；空串等价未填。 */
  referralCode?: string
  agreementAccepted: boolean
}

export type LoginOutcome = { ok: true; session: AuthSession } | { ok: false; failure: AuthFailure }

export interface VerificationTarget {
  channel: 'sms' | 'email'
  account: string
}

export type VerificationOutcome = { ok: true; retryAfter: number } | { ok: false; failure: AuthFailure }

export interface ResetPasswordInput {
  email: string
  code: string
  newPassword: string
  confirmPassword: string
}

export type ResetPasswordOutcome = { ok: true } | { ok: false; failure: AuthFailure }

export interface SharedCanvasSummary {
  token: string
  title: string
}

export type SharedCanvasOutcome = { ok: true; share: SharedCanvasSummary } | { ok: false; failure: AuthFailure }

export interface AuthPorts {
  /** 读取公开登录配置快照（策略 / 协议 / 第三方登录）。 */
  loadSettings(): Promise<AuthSettings>
  /** 提交登录。 */
  login(input: LoginInput): Promise<LoginOutcome>
  /** 注册（经 `/identity/register`；携带的推广码由后端 best-effort 绑定）。 */
  register(input: RegisterInput): Promise<LoginOutcome>
  /** 下发验证码（短信 / 邮箱 / 双通道目标）。 */
  startVerification(target: VerificationTarget): Promise<VerificationOutcome>
  /** 找回密码：向邮箱发送验证码。 */
  requestRecovery(email: string): Promise<VerificationOutcome>
  /** 找回密码：校验验证码并重置密码。 */
  resetPassword(input: ResetPasswordInput): Promise<ResetPasswordOutcome>
  /** 公开分享页：按 token 读取只读画布摘要。 */
  loadSharedCanvas(token: string): Promise<SharedCanvasOutcome>
}
