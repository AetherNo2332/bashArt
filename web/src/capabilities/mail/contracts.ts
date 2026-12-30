/**
 * mail 能力包对外合同（与后端 `capability/mail` HTTP 面逐条对齐）。
 *
 * 对齐口径（以后端源码为准，不凭想象改 wire）：
 * - wire DTO（`AdminConfig` / `AdminConfigRequest` / `EmailLog` / `EmailLogPage` /
 *   `EmailLogQuery`）由后端声明生成物提供，落点 `./generated/contracts.ts`
 *   （`// Code generated` 标记，真源 `backend/capability/mail/api/contract.go`）；
 *   本文件以 `*Wire` 别名转发生成物，不再手写 wire 接口；
 * - 本文件保留 camelCase 前端投影（`MailConfig` / `MailConfigDraft` / `EmailLog` /
 *   `EmailLogQuery` / `EmailLogPage`）与错误分类常量，不含 IO / 浏览器 API。
 *
 * 端点形状：
 * - GET `/admin/settings/email` 响应：`{enabled, host, port, username, encryption,
 *   from_email, from_name, has_password, updated_by, created_at, updated_at}`，密码永不回显；
 * - PATCH `/admin/settings/email` 请求体即配置草稿；响应与 GET 同形；
 * - POST `/admin/settings/email/test` 请求体 `{recipient}`，响应 `{sent: true}`；
 * - GET `/admin/email-logs` 响应 `{logs, total, page, page_size, last_24h}`；
 * - 错误体为 `{"code":"mail.xxx","message":"..."}`；
 * - 会话由 HttpOnly session cookie 维持，前端调用必须带 `credentials: 'include'`。
 */

// ---------------------------------------------------------------------------
// wire DTO（转发自生成物；字段名与后端 handler 写出的 snake_case 键一致）
// ---------------------------------------------------------------------------

export type {
  AdminConfig as MailConfigWire,
  AdminConfigRequest as MailConfigRequestWire,
  EmailLog as EmailLogWire,
  EmailLogPage as EmailLogPageWire,
  EmailLogQuery as EmailLogQueryWire,
  SendTestEmailInput as SendTestEmailInputWire,
  SendTestEmailResult as SendTestEmailResultWire,
} from './generated/contracts'

// ---------------------------------------------------------------------------
// 配置 DTO（camelCase 前端投影）
// ---------------------------------------------------------------------------

/** 后台配置的无凭证投影：`has_password` 只报告是否已存密码，密码本身不回传。 */
export interface MailConfig {
  enabled: boolean
  host: string
  port: number
  username: string
  encryption: string
  fromEmail: string
  fromName: string
  hasPassword: boolean
  updatedBy: string
  /** 服务端持久化版本：首次保存为 1，每次更新递增；用于写回执真实回读。 */
  revision: number
  createdAt: string
  updatedAt: string
}

/** 后台配置草稿（写路径）。`password` 留空表示保留已存凭证。 */
export interface MailConfigDraft {
  enabled: boolean
  host: string
  port: number
  username: string
  password: string
  encryption: string
  fromEmail: string
  fromName: string
}

// ---------------------------------------------------------------------------
// 投递日志 DTO（camelCase 前端投影）
// ---------------------------------------------------------------------------

/** 一条投递日志行。`status` 为 sent / failed / skipped。 */
export interface EmailLog {
  id: string
  userId: string
  toAddress: string
  template: string
  purpose: string
  subject: string
  status: string
  error: string
  stage: string
  reason: string
  durationMs: number
  smtpHost: string
  createdAt: string
}

/** 日志筛选条件；缺省段不下发。wire 形状对应生成物 `EmailLogQueryWire`（`page_size` 键）。 */
export interface EmailLogQuery {
  keyword?: string
  purpose?: string
  status?: string
  from?: string
  to?: string
  page?: number
  pageSize?: number
}

/** 一页投递日志 + 最近 24h 按状态计数。wire 形状对应生成物 `EmailLogPageWire`（`page_size` / `last_24h` 键）。 */
export interface EmailLogPage {
  logs: EmailLog[]
  total: number
  page: number
  pageSize: number
  last24h: Record<string, number>
}

// ---------------------------------------------------------------------------
// 错误分类
// ---------------------------------------------------------------------------

/**
 * 分类化失败的机器可读 kind。与后端 `surface/http/handler.go` 映射一一对应：
 *
 * | 后端 sentinel | HTTP | wire code | kind |
 * | --- | --- | --- | --- |
 * | ErrInvalid | 400 | mail.invalid | invalid |
 * | 鉴权拒绝 | 403 | mail.forbidden | forbidden |
 * | ErrUnavailable | 503 | mail.unavailable | unavailable |
 * | 方法不允许 | 405 | mail.method | method |
 * | 限流 | 429 | mail.rate_limited | unavailable |
 *
 * 另有网络失败 / 取消 / 未知兜底：`network` / `aborted` / `unknown`。
 */
export type MailErrorCode =
  | 'invalid'
  | 'unauthenticated'
  | 'forbidden'
  | 'not_found'
  | 'conflict'
  | 'unavailable'
  | 'method'
  | 'aborted'
  | 'network'
  | 'unknown'

/** 能力包分类化失败：保留 HTTP 状态与后端原始 code，不解析 message 做分支。 */
export interface MailError {
  kind: MailErrorCode
  status: number
  /** 后端原始 wire code（如 `mail.unavailable`）；网络失败时为空串。 */
  code: string
  message: string
}
