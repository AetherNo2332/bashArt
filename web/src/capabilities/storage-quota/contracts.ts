/**
 * storage-quota 能力包对外合同（与后端 `capability/storagequota` HTTP 面对齐）。
 *
 * 对齐口径（以后端 `surface/http/handler.go` 为准，不凭想象改 wire）：
 * - 响应 DTO 经 handler 投影为 snake_case wire：`status` / `overview` 裸体返回，
 *   `grants` 包一层 `{ grants: [...] }`；发放回执为单条 grant 裸体返回；
 * - 时间字段为 RFC3339 字符串；零值时间序列化为 `null`；
 * - 错误体为 `{"code":"storagequota.xxx","message":"..."}`；
 * - 会话由 HttpOnly session cookie 维持，前端调用必须带 `credentials: 'include'`；
 * - 本文件只放纯类型 + 错误分类常量，不含 IO / 浏览器 API。
 */

// ---------------------------------------------------------------------------
// wire DTO（字段名与后端 JSON tag 一致）
// ---------------------------------------------------------------------------

/** 一条额度账本行 wire（后端 `Grant`，经 `grantWire` 投影）。 */
export interface StorageQuotaGrantWire {
  id: string
  user_id: string
  source: string
  payment_order_id: string
  product_id: string
  product_name: string
  bytes: number
  duration_days: number
  starts_at: string | null
  expires_at: string | null
  revoked_at: string | null
  revoked_by: string
  revoke_reason: string
  reference_key: string
  note: string
  created_by: string
  created_at: string | null
}

/** `GET /storage-quota/status` 裸体响应 wire（后端 `QuotaStatus`，经 `statusWire` 投影）。 */
export interface StorageQuotaStatusWire {
  user_id: string
  used_bytes: number
  reserved_bytes: number
  effective_bytes: number
  base_bytes: number
  daily_used_bytes: number
  daily_budget_bytes: number
  over_limit_since: string | null
  over_limit: boolean
  grace_expired: boolean
  read_only: boolean
}

/** `GET /storage-quota/admin/users/{id}/storage` 裸体响应 wire（后端 `AdminStorageOverview`）。 */
export interface StorageQuotaOverviewWire {
  user_id: string
  used_bytes: number
  reserved_bytes: number
  effective_bytes: number
  base_bytes: number
  over_limit: boolean
  over_limit_since: string | null
  grace_expired: boolean
  read_only: boolean
  purchased_bytes: number
  next_expires_at: string | null
  grants: StorageQuotaGrantWire[]
}

/** 计划档位容量 wire（后端 `PlanCapacity`，经 `plansWire` 投影）。 */
export interface StorageQuotaPolicyPlanWire {
  plan_code: string
  base_bytes: number
}

/** 单用户容量覆盖 wire（后端 `UserCapacityOverride`；未设置的可选容量字段不下发）。 */
export interface StorageQuotaPolicyOverrideWire {
  user_id: string
  base_bytes?: number
  max_bytes?: number
}

/** 存储配额策略文档 wire（后端 `StorageQuotaPolicy`，经 `policyWire` 投影）。 */
export interface StorageQuotaPolicyWire {
  default_base_bytes: number
  grace_period_days: number
  daily_upload_bytes: number
  max_upload_bytes: number
  max_user_bytes: number
  plans: StorageQuotaPolicyPlanWire[]
  overrides: StorageQuotaPolicyOverrideWire[]
}

/** 策略读 / 写 / 重置响应 wire：`{ policy, revision }`（revision 为乐观并发版本）。 */
export interface StorageQuotaPolicyEnvelopeWire {
  policy: StorageQuotaPolicyWire
  revision: number
}

// ---------------------------------------------------------------------------
// 能力包投影 DTO（camelCase，供端口消费方使用）
// ---------------------------------------------------------------------------

/** 一条额度账本行在前端的投影；`null` 时间表示未设置。 */
export interface StorageQuotaGrant {
  id: string
  userId: string
  source: string
  paymentOrderId: string
  productId: string
  productName: string
  bytes: number
  durationDays: number
  startsAt: string | null
  expiresAt: string | null
  revokedAt: string | null
  revokedBy: string
  revokeReason: string
  referenceKey: string
  note: string
  createdBy: string
  createdAt: string | null
}

/** 配额读模型投影：用量 / 预留 / 有效 / 基础容量与宽限、只读判定。 */
export interface StorageQuotaStatus {
  userId: string
  usedBytes: number
  reservedBytes: number
  effectiveBytes: number
  baseBytes: number
  dailyUsedBytes: number
  dailyBudgetBytes: number
  overLimitSince: string | null
  overLimit: boolean
  graceExpired: boolean
  readOnly: boolean
}

/** 单用户管理概览投影：用量 / 预留 / 有效 / 基础容量、配额状态与完整账本。 */
export interface StorageQuotaOverview {
  userId: string
  usedBytes: number
  reservedBytes: number
  effectiveBytes: number
  baseBytes: number
  overLimit: boolean
  overLimitSince: string | null
  graceExpired: boolean
  readOnly: boolean
  purchasedBytes: number
  nextExpiresAt: string | null
  grants: StorageQuotaGrant[]
}

/** 计划档位容量投影：计划代码 → 基础容量（字节）。 */
export interface StorageQuotaPolicyPlan {
  planCode: string
  baseBytes: number
}

/** 单用户容量覆盖投影：可选容量字段为 null 表示不覆盖。 */
export interface StorageQuotaPolicyOverride {
  userId: string
  baseBytes: number | null
  maxBytes: number | null
}

/** 存储配额策略文档投影（字段与后端 `StorageQuotaPolicy` 对齐，字节口径原样保留）。 */
export interface StorageQuotaPolicy {
  defaultBaseBytes: number
  gracePeriodDays: number
  dailyUploadBytes: number
  maxUploadBytes: number
  maxUserBytes: number
  plans: StorageQuotaPolicyPlan[]
  overrides: StorageQuotaPolicyOverride[]
}

/** 策略快照：文档 + 乐观并发版本 revision（保存 / 重置按 expected_revision 做 CAS）。 */
export interface StorageQuotaPolicySnapshot {
  policy: StorageQuotaPolicy
  revision: number
}

// ---------------------------------------------------------------------------
// 请求体 DTO（前端 → wire snake_case）
// ---------------------------------------------------------------------------

/**
 * 发放额度请求（`POST /storage-quota/admin/users/{id}/storage-grants`）。
 * `source` 缺省由后端按管理员发放处理；`paymentOrderId / productId / productName`
 * 仅支付渠道发放携带，管理员发放留空。
 */
export interface IssueGrantRequest {
  source?: string
  paymentOrderId?: string
  productId?: string
  productName?: string
  /** 字节数，必须 > 0。 */
  bytes: number
  /** 有效期天数 0..3650；0 表示永久。 */
  durationDays: number
  note: string
  /** 可选幂等键；留空不下发，冲突由后端分类为重复发放。 */
  referenceKey?: string
}

// ---------------------------------------------------------------------------
// 常量：账本行来源词汇（对齐后端 `GrantSourceAdmin` / `GrantSourcePayment`）
// ---------------------------------------------------------------------------

/** 管理员手动发放。 */
export const STORAGE_QUOTA_GRANT_SOURCE_ADMIN = 'admin'
/** 完成支付订单发放。 */
export const STORAGE_QUOTA_GRANT_SOURCE_PAYMENT = 'payment'

// ---------------------------------------------------------------------------
// 错误分类
// ---------------------------------------------------------------------------

/**
 * 分类化失败的机器可读 kind。与后端 `errclass` / handler 直接写入的 code 对齐：
 *
 * | 后端 sentinel / 来源 | HTTP | wire code | kind |
 * | --- | --- | --- | --- |
 * | ErrInvalidInput | 400 | storagequota.invalid_input | invalid |
 * | JSON 解码失败 / 理由缺失 | 400 | storagequota.json / storagequota.reason_required | invalid |
 * | 未认证 | 401 | storagequota.unauthenticated | unauthenticated |
 * | 越权 / 非管理员 | 403 | storagequota.forbidden | forbidden |
 * | 缺失账本行 / 未知路由 | 404 | storagequota.not_found | not_found |
 * | 幂等键重复发放 | 409 | storagequota.grant_reference_key_taken | conflict |
 * | 策略版本冲突 | 409 | storagequota.revision_conflict | conflict |
 * | 策略文档越界 / 非法 | 400 | storagequota.invalid_policy | invalid |
 * | 超额 / 日预算耗尽 / 宽限过期 | 402 | storagequota.quota_exceeded / daily_budget_exceeded / over_limit | over_limit |
 * | 持久化不可用 | 503 | storagequota.unavailable | unavailable |
 * | 请求体过大 | 413 | storagequota.body | invalid |
 * | 方法不允许 | 405 | storagequota.method | method |
 */
export type StorageQuotaErrorCode =
  | 'invalid'
  | 'invalid_request'
  | 'unauthenticated'
  | 'forbidden'
  | 'not_found'
  | 'route'
  | 'conflict'
  | 'over_limit'
  | 'unavailable'
  | 'method'
  | 'aborted'
  | 'network'
  | 'unknown'

/** 能力包分类化失败：保留 HTTP 状态与后端原始 code，不解析 message 做分支。 */
export interface StorageQuotaError {
  kind: StorageQuotaErrorCode
  status: number
  /** 后端原始 wire code（如 `storagequota.forbidden`）；网络失败时为空串。 */
  code: string
  message: string
}
