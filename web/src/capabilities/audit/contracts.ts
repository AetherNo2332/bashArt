/**
 * audit 能力包对外合同（与后端 `capability/audit` HTTP 面对齐）。
 *
 * 对齐口径：
 * - 后端 DTO 使用 snake_case JSON 标签（`api/contract.go`）；
 * - 错误体为 `{"code":"audit.xxx","message":"..."}`（`surface/http/handler.go`）；
 * - 会话由 HttpOnly session cookie 维持，前端调用必须带 `credentials: 'include'`；
 * - 本文件只放纯类型 + 错误分类常量，不含 IO / 浏览器 API。
 *
 * 台账复用：identity 登录 / 登出 / 注册 / OAuth 事件与治理操作写同一张 `admin_audit_events`；
 * 登录日志视图经本包读轴按 action / result / IP / 时间区间筛选。
 */

// ---------------------------------------------------------------------------
// 响应 DTO（wire 形状，字段名与后端 JSON tag 一致）
// ---------------------------------------------------------------------------

/** 一条台账条目 wire（后端 `auditmodel.Entry`）。 */
export interface AuditEntryWire {
  id: string
  actor_user_id: string
  action: string
  target_type: string
  target_id: string
  summary: string
  reason: string
  request_id: string
  trace_id: string
  snapshot_username?: string
  snapshot_display_name?: string
  snapshot_account?: string
  metadata?: Record<string, string>
  created_at: string
}

/** GET `/admin/audit` 分页响应 wire（`{entries, total}`）。 */
export interface AuditListWire {
  entries: AuditEntryWire[]
  total: number
}

// ---------------------------------------------------------------------------
// 查询 DTO（前端 → query 参数）
// ---------------------------------------------------------------------------

/** 台账筛选条件；空字段不下发对应 query 参数。时间为 RFC3339 字符串。 */
export interface AuditLogQuery {
  actorUserId?: string
  action?: string
  targetType?: string
  targetId?: string
  reason?: string
  result?: string
  ip?: string
  userAgent?: string
  sessionRef?: string
  /** 登录方式（metadata.method 等值筛选）。 */
  method?: string
  /** 摘要 / 目标 / 快照关键字命中（后端在快照三列 + summary 上匹配）。 */
  keyword?: string
  from?: string
  to?: string
  limit?: number
  offset?: number
}

// ---------------------------------------------------------------------------
// 能力包 DTO（camelCase 投影）
// ---------------------------------------------------------------------------

/** 一条台账条目在前端的投影。`method` / `result` 取自 metadata。 */
export interface AuditEntry {
  id: string
  actorUserId: string
  action: string
  targetType: string
  targetId: string
  summary: string
  reason: string
  /** 追踪标识（后端 `request_id` / `trace_id`），未记录为空串。 */
  requestId: string
  traceId: string
  /** 事件发生时点冻结的用户快照三列（L5），未记录为空串。 */
  snapshotUsername: string
  snapshotDisplayName: string
  snapshotAccount: string
  metadata: Record<string, string>
  createdAt: string
  /** 登录方式（password / email / session / oauth），未记录为空串。 */
  method: string
  /** 结果（success / failure），未记录为空串。 */
  result: string
  /** 来源 IP（metadata.ip），未记录为空串。 */
  ip: string
  /** 客户端 UA（metadata.user_agent），未记录为空串。 */
  userAgent: string
  /** 会话引用（metadata.session_ref），未记录为空串。 */
  sessionRef: string
}

/** 分页台账结果。 */
export interface AuditListResult {
  entries: AuditEntry[]
  total: number
}

// ---------------------------------------------------------------------------
// 错误分类
// ---------------------------------------------------------------------------

/**
 * 分类化失败的机器可读 kind。与后端 `classifiedStatus` 映射一一对应：
 *
 * | 后端 sentinel | HTTP | wire code | kind |
 * | --- | --- | --- | --- |
 * | ErrInvalidEntry | 400 | audit.invalid_request | invalid |
 * | ErrLimitOutOfRange | 400 | audit.limit | invalid |
 * | ErrStoreUnavailable | 503 | audit.unavailable | unavailable |
 * | 鉴权拒绝 | 403 | audit.forbidden | forbidden |
 * | 方法不允许 | 405 | audit.method | method |
 */
export type AuditErrorCode =
  | 'invalid'
  | 'unauthenticated'
  | 'forbidden'
  | 'route'
  | 'method'
  | 'unavailable'
  | 'aborted'
  | 'network'
  | 'unknown'

/** 能力包分类化失败：保留 HTTP 状态与后端原始 code，不解析 message 做分支。 */
export interface AuditError {
  kind: AuditErrorCode
  status: number
  /** 后端原始 wire code（如 `audit.forbidden`）；网络失败时为空串。 */
  code: string
  message: string
}
