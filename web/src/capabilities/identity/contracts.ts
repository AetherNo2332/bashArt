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
 * - 公开登录配置快照（`AuthSettings`）在 identity HTTP 面无对应端点；
 * - 共享画布摘要（按 token 只读快照）无对应端点；
 * - 偏好 / 模型默认 / 提示词模板 / Agent 记忆 / 反馈无对应合同。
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
