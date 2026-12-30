/**
 * identity 能力包对外合同（与后端 `capability/identity` HTTP 面逐条对齐）。
 *
 * 对齐口径（以后端源码为准，不凭想象改 wire）：
 * - wire DTO 由后端声明生成物提供，落点 `./generated/contracts.ts`（`// Code generated`
 *   标记，真源 `backend/capability/identity/api` DTO 与 `surface/http` 路由）；本文件以
 *   既有导出名转发 wire 别名，DTO 投影派生自 wire 别名，不再手写 wire 字段清单；
 * - 后端 DTO 使用 snake_case JSON 标签；错误体为 `{"code":"identity.xxx","message":"..."}`
 *   （`surface/http/handler.go:writeError`）；会话由 HttpOnly session cookie 维持，前端调用
 *   必须带 `credentials: 'include'`；
 * - 本文件只放纯类型 + 错误分类常量，不含 IO / 浏览器 API。
 *
 * 后端缺口（不在本包自造端点，见包说明与最终报告）：
 * - 共享画布摘要（按 token 只读快照）无对应端点；
 * - 偏好 / 模型默认 / 提示词模板 / Agent 记忆 / 反馈无对应合同。
 *
 * 已接通：公开登录配置快照 `GET /identity/settings`（wire `PublicAuthSettingsWire`
 * → 本包 DTO `PublicAuthSettings`），对应债务 FE713-03 已消除；协议文案当前由后端
 * 下发空串，展示侧 i18n 兜底（本包只做逐字段翻译，不改文案）。
 */

// ---------------------------------------------------------------------------
// wire DTO（转发自生成物；字段名与后端 Go json tag 一致）
// ---------------------------------------------------------------------------

import type {
  ActivityMetricPeriod as IdentityActivityPeriodWireGen,
  ActivityTrendDay as IdentityActivityTrendDayWireGen,
  AdminUserSummary as AdminUserSummaryWireGen,
  AuthURL as IdentityAuthURLGen,
  AvatarPreset as AvatarPresetWireGen,
  Challenge as IdentityChallengeGen,
  Identity as IdentityBindingWireGen,
  OidcProviderView as OidcProviderViewGen,
  Profile as ProfileWireGen,
  PublicAuthSettings as PublicAuthSettingsWireGen,
  UserActivityMetricsResult as IdentityActivityMetricsWireGen,
} from './generated/contracts'
import { AVATAR_PRESET_OPERATIONS as AVATAR_PRESET_OPERATIONS_GEN } from './generated/contracts'

type IdentityActivityPeriodWire = IdentityActivityPeriodWireGen
type IdentityActivityTrendDayWire = IdentityActivityTrendDayWireGen
type AdminUserSummaryWire = AdminUserSummaryWireGen
type IdentityAuthURL = IdentityAuthURLGen
type IdentityChallenge = IdentityChallengeGen
type IdentityBindingWire = IdentityBindingWireGen
type OidcProviderView = OidcProviderViewGen
type PublicAuthSettingsWire = PublicAuthSettingsWireGen
type IdentityActivityMetricsWire = IdentityActivityMetricsWireGen

/** 头像预设闭集（生成物唯一真源；前端不手写第二份清单）。 */
export type AvatarPreset = AvatarPresetWireGen
/** 头像预设闭集常量数组（生成物派生；顺序与后端 `AvatarPreset` 常量一致）。 */
export const AVATAR_PRESET_OPERATIONS = AVATAR_PRESET_OPERATIONS_GEN

export type {
  IdentityActivityPeriodWire,
  IdentityActivityTrendDayWire,
  AdminUserSummaryWire,
  IdentityAuthURL,
  IdentityChallenge,
  IdentityBindingWire,
  OidcProviderView,
  PublicAuthSettingsWire,
  IdentityActivityMetricsWire,
}

/**
 * 登录 / 注册 / 验证码登录成功后的会话回执（后端 `writeSession` 响应体）。
 * Cookie 由 HttpOnly 头下发，前端不读取 `Token`。
 */
export interface IdentitySession {
  user_id: string
  session_id: string
  expires_at: string
}

/**
 * GET `/identity/profile` 响应投影（后端 `Profile` DTO，snake_case wire）。
 *
 * 后端 `Profile` 还携带 `is_promoter`（推广者标识），前端会话画像当前不消费该字段，
 * 既有形状保留（Omit）；后续若在 self 视图展示推广者标识，再补字段并同步 app 夹具。
 */
export type IdentityProfile = Omit<ProfileWireGen, 'is_promoter'>

// ---------------------------------------------------------------------------
// 能力包前端投影（camelCase，非生成物线；翻译由适配器完成）
// ---------------------------------------------------------------------------

/** 登录方式词汇（能力包自有，与 auth-scene 的 `LoginMethod` 同形）。 */
export type LoginMethod = 'password' | 'sms' | 'email' | 'dual'

/** 登录入口形态：`modal` 全局弹窗（默认），`page` 跳转独立登录页。 */
export type LoginMode = 'modal' | 'page'

/** OIDC 提供商展示项（能力包自有，与 auth-scene 的 `OidcProvider` 同形）。 */
export interface OidcProvider {
  id: string
  label: string
}

/**
 * 公开登录配置快照：能力包前端 DTO（camelCase）。
 * loginMethods / oidcProviders 用可变数组便于构造与翻译；消费侧按 readonly 使用。
 */
export interface PublicAuthSettings {
  available: boolean
  firstUser: boolean
  allowRegister: boolean
  requireEmailOnRegister: boolean
  requireVerificationOnRegister: boolean
  emailRecoveryEnabled: boolean
  loginMethods: LoginMethod[]
  loginMode: LoginMode
  agreementTitle: string
  agreementContent: string
  oidcProviders: OidcProvider[]
  linuxDoEnabled: boolean
}

// ---------------------------------------------------------------------------
// 请求体 DTO（wire 形状，字段名与后端 handler 解码标签一致）
// ---------------------------------------------------------------------------

/** POST `/identity/register` 请求体。 */
export interface RegisterRequest {
  username: string
  email: string
  password: string
  display_name: string
  email_code: string
  accepted_terms: boolean
  /** 注册携带的推广码（小写归一后）；空串等价未填。 */
  referral_code?: string
}

/** POST `/identity/login` 请求体。 */
export interface LoginRequest {
  login: string
  password: string
}

/** POST `/identity/password` 请求体（改密，返回新会话）。 */
export interface ChangePasswordRequest {
  current_password: string
  new_password: string
}

/** POST `/identity/email` 请求体（改邮箱，204）。 */
export interface ChangeEmailRequest {
  email: string
  code: string
  current_password: string
}

/** POST `/identity/email/verify` 请求体（204）。 */
export interface VerifyEmailRequest {
  code: string
}

// ── 管理面目录（/admin/users）──────────────────────────────────────────────

/** GET `/admin/users/:id` 详情 wire（后端 `AdminUserDetail`；生成物未含本地详情投影）。 */
export interface AdminUserDetailWire extends AdminUserSummaryWire {
  phone: string
  identities: IdentityBindingWire[]
}

/** 列表筛选条件（query 参数，空字段不下发）。 */
export interface AdminUserQuery {
  search?: string
  role?: string
  status?: string
  group?: string
  /** 推广者筛选；仅显式 true / false 下发 wire `promoter` 参数。 */
  promoter?: boolean
  page?: number
  pageSize?: number
}

/** GET `/admin/users` 分页 wire（后端 `AdminUserPage`；生成物未含本地分页信封）。 */
export interface AdminUserPageWire {
  items: AdminUserSummaryWire[]
  total: number
  page: number
  page_size: number
}

/** POST `/admin/users` 请求体。 */
export interface AdminUserCreateRequest {
  username: string
  email: string
  phone: string
  password: string
  display_name: string
  role: string
  status?: string
  user_group: string
  is_promoter: boolean
}

/**
 * PATCH `/admin/users/:id` 请求体。
 *
 * 所有字段可选：缺省（undefined）表示保持当前值，JSON 序列化时不下发；
 * `display_name` / `user_group` 显式 `""` 表示清空；`role` / `status` 出现时
 * 必须是合法非空值；`is_promoter` 只有显式 `true` / `false` 才更新。
 */
export interface AdminUserUpdateRequest {
  display_name?: string
  role?: string
  status?: string
  user_group?: string
  is_promoter?: boolean
}

/** POST `/admin/users/bulk-disable` 回执 wire（后端 `BulkDisableResult`；本地投影）。 */
export interface BulkDisableResultWire {
  disabled: string[]
  skipped: string[]
}

/** POST `/identity/reset` 请求体（找回密码，204）。 */
export interface ResetPasswordRequest {
  target: string
  code: string
  new_password: string
}

/** POST `/identity/codes` 请求体（下发验证码）。 */
export interface RequestCodeRequest {
  target: string
  channel: string
  purpose: string
  current_password: string
}

/** POST `/identity/codes/login` 请求体（验证码登录）。 */
export interface LoginWithCodeRequest {
  target: string
  channel: string
  code: string
}

/** POST `/identity/avatar/preset` 请求体；`preset` 必须命中生成物闭集。 */
export interface SelectAvatarPresetRequest {
  preset: AvatarPreset
}

/** POST `/identity/oauth/begin` 请求体。 */
export interface OAuthBeginRequest {
  provider: string
  next_path: string
  accepted_terms: boolean
}

/**
 * POST `/identity/oauth/complete` 请求体。
 *
 * `current_password` 是重绑分支 seam：已设密码账号挂接联邦身份时由前端在回调流程收集并下发；
 * 匿名登录 / 注册流程不下发。后端为内部 seam，不进 TS 生成物，形状在此与后端 handler 解码对齐。
 */
export interface OAuthCompleteRequest {
  provider: string
  code: string
  state: string
  /** 重绑当前账号所需当前密码；省略等价未填。 */
  current_password?: string
}

// ---------------------------------------------------------------------------
// 错误分类
// ---------------------------------------------------------------------------

/**
 * 分类化失败的机器可读 kind。与后端 `classifiedStatus` 映射一一对应：
 *
 * | 后端 sentinel | HTTP | wire code | kind |
 * | --- | --- | --- | --- |
 * | ErrInvalid | 400 | identity.invalid | invalid |
 * | ErrUnauthenticated | 401 | identity.unauthenticated | unauthenticated |
 * | ErrDenied | 403 | identity.denied | denied |
 * | ErrConflict | 409 | identity.conflict | conflict |
 * | ErrRateLimited | 429 | identity.rate_limited | rate_limited |
 * | ErrUnavailable | 503 | identity.unavailable | unavailable |
 *
 * 另有 handler 直接写入的专用 code：`identity.avatar_missing`（404）、
 * `identity.route`（404）、`identity.method`（405）。
 */
export type IdentityErrorCode =
  | 'invalid'
  | 'unauthenticated'
  | 'denied'
  | 'conflict'
  | 'rate_limited'
  | 'unavailable'
  | 'avatar_missing'
  | 'route'
  | 'method'
  | 'aborted'
  | 'network'
  | 'unknown'

/** 能力包分类化失败：保留 HTTP 状态与后端原始 code，不解析 message 做分支。 */
export interface IdentityError {
  kind: IdentityErrorCode
  status: number
  /** 后端原始 wire code（如 `identity.conflict`）；网络失败时为空串。 */
  code: string
  message: string
}
