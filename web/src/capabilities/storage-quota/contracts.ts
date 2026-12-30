/**
 * storage-quota 能力包对外合同（与后端 `capability/storagequota` HTTP 面对齐）。
 *
 * 对齐口径（以后端源码为准，不凭想象改 wire）：
 * - wire DTO 由后端声明生成物提供，落点 `./generated/contracts.ts`（`// Code generated`
 *   标记，真源 `backend/capability/storagequota/api` DTO 与 `surface/http` 路由）；本文件以
 *   既有导出名转发 wire 别名，DTO 投影派生自 wire 别名，不再手写 wire 字段清单；
 * - 后端 DTO 使用 snake_case JSON 标签；错误体为 `{"code":"storagequota.xxx","message":"..."}`；
 *   会话由 HttpOnly session cookie 维持，前端调用必须带 `credentials: 'include'`；
 * - 时间字段为 RFC3339 字符串；零值时间由 handler 投影为 `null`；
 * - 本文件只放纯类型 + 错误分类常量，不含 IO / 浏览器 API。
 */

// ---------------------------------------------------------------------------
// wire DTO（转发自生成物；字段名与后端 Go json tag 一致）
// ---------------------------------------------------------------------------

import type {
  AdminStorageOverview as StorageQuotaOverviewWireGen,
  StorageGrant as StorageQuotaGrantWireGen,
  QuotaStatus as StorageQuotaStatusWireGen,
} from './generated/contracts'

type StorageQuotaGrantWire = StorageQuotaGrantWireGen
type StorageQuotaStatusWire = StorageQuotaStatusWireGen
type StorageQuotaOverviewWire = StorageQuotaOverviewWireGen

export type {
  StorageQuotaGrantWire,
  StorageQuotaStatusWire,
  StorageQuotaOverviewWire,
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
