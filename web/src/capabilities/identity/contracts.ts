/**
 * identity 能力包对外合同（与后端 `capability/identity` HTTP 面逐条对齐）。
 *
 * 对齐口径（以后端源码为准，不凭想象改 wire）：
 * - 后端 DTO 使用 snake_case JSON 标签（`api/contract.go`）；
 * - 错误体为 `{"code":"identity.xxx","message":"..."}`（`surface/http/handler.go:writeError`）；
 * - 会话由 HttpOnly session cookie 维持，前端调用必须带 `credentials: 'include'`；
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
// 响应 DTO（wire 形状，字段名与后端 JSON tag 一致）
// ---------------------------------------------------------------------------

/**
 * 登录 / 注册 / 验证码登录成功后的会话回执（后端 `writeSession` 响应体）。
 * Cookie 由 HttpOnly 头下发，前端不读取 `Token`。
 */
export interface IdentitySession {
  user_id: string
  session_id: string
  expires_at: string
}

/** GET `/identity/profile` 响应投影（后端 `Profile` DTO，snake_case wire）。 */
export interface IdentityProfile {
  user_id: string
  username: string
  email: string
  email_verified: boolean
  display_name: string
  role: string
  status: string
  avatar_mode: string
  avatar_preset: string
  avatar_version: number
  /** 绑定的联邦提供方；未绑定为 undefined。 */
  identity_provider?: string
  created_at: string
  /** 后端 omitempty，缺失时为 undefined。 */
  last_login_at?: string
}

/** POST `/identity/codes` 的 202 回执（后端 `Challenge` DTO，不含验证码明文）。 */
export interface IdentityChallenge {
  id: string
  target: string
  channel: string
  purpose: string
  expires_at: string
}

/** POST `/identity/oauth/begin` 的 200 回执（后端 `AuthURL` DTO）。 */
export interface IdentityAuthURL {
  url: string
  state: string
  expires_at: string
}

/**
 * 公开登录配置快照 wire（GET `/identity/settings` 200，无需会话）。
 * 后端 `PublicAuthSettings` / `OidcProviderView`，字段名与 JSON tag 逐字段对齐。
 */
export interface OidcProviderView {
  id: string
  label: string
}

/** GET `/identity/settings` 响应体（后端 `PublicAuthSettings`，snake_case wire）。 */
export interface PublicAuthSettingsWire {
  available: boolean
  first_user: boolean
  allow_register: boolean
  require_email_on_register: boolean
  require_verification_on_register: boolean
  email_recovery_enabled: boolean
  /** 后端下发字符串数组；非法值由适配器按白名单过滤。 */
  login_methods: string[]
  /** 登录入口形态；非法 / 缺失值由适配器白名单回落 `modal`。 */
  login_mode: string
  agreement_title: string
  agreement_content: string
  oidc_providers: OidcProviderView[]
  linux_do_enabled: boolean
}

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

/** GET `/admin/users` 列表行 wire（后端 `AdminUserSummary`）。 */
export interface AdminUserSummaryWire {
  user_id: string
  username: string
  email: string
  display_name: string
  role: string
  status: string
  user_group: string
  is_promoter: boolean
  email_verified: boolean
  created_at: string
  last_login_at?: string
}

/** 一条联邦绑定 wire（后端 `Identity`）。 */
export interface IdentityBindingWire {
  id: string
  user_id: string
  provider: string
  subject: string
  provider_username?: string
  avatar_url?: string
  created_at: string
  updated_at: string
}

/** GET `/admin/users/:id` 详情 wire（后端 `AdminUserDetail`）。 */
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

/** GET `/admin/users` 分页 wire（后端 `AdminUserPage`）。 */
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

/** POST `/admin/users/bulk-disable` 回执 wire（后端 `BulkDisableResult`）。 */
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

/** POST `/identity/oauth/begin` 请求体。 */
export interface OAuthBeginRequest {
  provider: string
  next_path: string
  accepted_terms: boolean
}

/** POST `/identity/oauth/complete` 请求体。 */
export interface OAuthCompleteRequest {
  provider: string
  code: string
  state: string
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

/**
 * `GET /identity/admin/activity` 单周期 wire（DAU / WAU / MAU 同形）。
 * `rate_bps` 为相对上期变化万分比（bps / 100 = %）；上期为 0 时后端下发 null，
 * 不造 0%。字段名与后端 `api.ActivityMetricPeriod` JSON 标签一致。
 */
export interface IdentityActivityPeriodWire {
  current: number
  previous: number
  delta: number
  rate_bps: number | null
}

/** 单日趋势桶 wire：当日去重登录活跃用户数 + 登录次数；无数据日后端显式补 0。 */
export interface IdentityActivityTrendDayWire {
  day: string
  active_users: number
  logins: number
}

/**
 * 概览活跃指标 wire（后端 `api.UserActivityMetricsResult`）。
 * `scope` 固定 `login_active`：登录成功 / 创建会话的独立用户，不含任务 / 画布 / Agent 业务活跃。
 */
export interface IdentityActivityMetricsWire {
  as_of: string
  scope: string
  window_days: number
  dau: IdentityActivityPeriodWire
  wau: IdentityActivityPeriodWire
  mau: IdentityActivityPeriodWire
  trend: IdentityActivityTrendDayWire[]
}
