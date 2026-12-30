/**
 * auth-scene 纯类型层：视图、策略快照、失败分类与会话形状。
 * 不 import React / hooks / api / services；校验规则放 rules.ts。
 */

/** 场景视图：登录 / 注册 / 找回密码。 */
export type AuthView = 'login' | 'register' | 'recovery'

/** 验证码下发渠道；`password` 表示密码登录。 */
export type LoginMethod = 'password' | 'sms' | 'email' | 'dual'

export interface OidcProvider {
  id: string
  label: string
}

/**
 * 公开登录配置快照（policysettings 下发语义）。
 * 后端未接入时，unavailable 端口返回 `available: false` 的默认快照，
 * 表单只渲染外壳与 disabled 占位，不造本地假提交链路。
 */
export interface AuthSettings {
  /** 后端配置是否已接入；false 时主操作与第三方登录仅占位。 */
  available: boolean
  /** 首用户：无任何账号时的引导分支。 */
  firstUser: boolean
  /** 是否开放注册。 */
  allowRegister: boolean
  /** 注册是否必填邮箱。 */
  requireEmailOnRegister: boolean
  /** 注册是否必填验证码。 */
  requireVerificationOnRegister: boolean
  /** 找回密码是否走邮箱渠道。 */
  emailRecoveryEnabled: boolean
  /** 认证呈现模式：独立页 / 登录弹窗；缺省或非法回落 `modal`。 */
  loginMode: 'modal' | 'page'
  /** 后台配置的登录方式（验证码优先）；password 恒可用。 */
  loginMethods: readonly LoginMethod[]
  agreementTitle: string
  agreementContent: string
  oidcProviders: readonly OidcProvider[]
  linuxDoEnabled: boolean
}

/** 失败分类：机器可读 reason 落到这些分支，前端兜底文案走 i18n。 */
export type AuthFailureKind =
  | 'unavailable'
  | 'invalidCredentials'
  | 'passwordRequired'
  | 'accountNotRegistered'
  | 'accountLocked'
  | 'accountExists'
  | 'registrationClosed'
  | 'registrationInvalid'
  | 'rateLimited'
  | 'verificationInvalid'
  | 'emailInvalid'
  | 'network'
  | 'unknown'

export interface AuthFailure {
  kind: AuthFailureKind
  /** 后端返回的原始错误文案（可选）。 */
  detail?: string
  /** 429 限流倒计时（秒）。 */
  retryAfter?: number
}

export interface AuthSession {
  principalId: string
  displayName: string
}

/** 通知语气：info 蓝 / warning 琥珀 / danger 红 / success 绿。 */
export type AuthNoticeTone = 'info' | 'warning' | 'danger' | 'success'

/** 通知场景：首用户 / 补注册 / 配置失败 / 无验证码方式 / 找回邮箱禁用 / 各类失败。 */
export type AuthNoticeScenario =
  | 'firstUser'
  | 'inlineRegistration'
  | 'configError'
  | 'noVerificationMethod'
  | 'recoveryEmailDisabled'
  | 'invalidCredentials'
  | 'passwordRequired'
  | 'accountLocked'
  | 'accountExists'
  | 'registrationClosed'
  | 'registrationInvalid'
  | 'rateLimited'
  | 'verificationInvalid'
  | 'unavailable'
