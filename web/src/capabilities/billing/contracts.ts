/**
 * billing 能力包对外合同（与后端 `capability/billing` HTTP 面逐条对齐）。
 *
 * 对齐口径（以后端源码为准，不凭想象改 wire）：
 * - 管理员读轴路由（`capability/billing/surface/http/handler.go`）：
 *   - `GET /billing/admin/ledger`：跨用户账本流水分页；
 *   - `GET /billing/admin/redeem-batches`：兑换码批次列表（GET 与 POST 同路径按方法分派）；
 *   - `GET /billing/admin/redeem-batches/{id}/codes`：单批次兑换码明细分页；
 * - 后端 handler 直接 `writeJSON` 编码 Go api struct（无 json tag），JSON key 是
 *   Go 导出字段名 PascalCase（如 `Entries` / `Total` / `Page` / `PageSize` / `ID` / `UserID`）；
 * - 错误体为 `{"code":"billing.xxx","message":"..."}`；
 * - 会话由 HttpOnly session cookie 维持，前端调用必须带 `credentials: 'include'`；
 * - big.Int 金额字段按后端 `*big.Int` 序列化先例保留 `number | string` 兼容形状；
 *   本包不算钱、不判权限、不生成兑换码、不重写账本规则；
 * - 本文件只放纯类型 + 错误分类常量，不含 IO / 浏览器 API。
 */

// ---------------------------------------------------------------------------
// 错误分类
// ---------------------------------------------------------------------------

/**
 * 分类化失败的机器可读 kind。与后端 `writeClassified` / handler 直接写入的 code 对齐：
 *
 * | 后端 sentinel / 来源 | HTTP | wire code | kind |
 * | --- | --- | --- | --- |
 * | ErrInvalidRequest / 非法 body / 未知 action | 400 | billing.invalid_request / billing.body / billing.action | invalid |
 * | 未认证 | 401 | billing.unauthenticated | unauthenticated |
 * | 越权 / 非 admin | 403 | billing.forbidden | forbidden |
 * | ErrNotFound | 404 | billing.not_found | not_found |
 * | 未知路由 | 404 | billing.route | route |
 * | ErrIllegalTransition / ErrRefundExceeds | 409 | billing.illegal_transition / billing.refund_exceeds | conflict |
 * | 方法不允许 | 405 | billing.method | method |
 * | ErrLimitExceeded | 429 | billing.limit_exceeded | too_many_requests |
 * | ErrInsufficientCredits | 402 | billing.insufficient_credits | payment_required |
 * | ErrStoreUnavailable | 503 | billing.unavailable | unavailable |
 */
export type BillingErrorCode =
  | 'invalid'
  | 'unauthenticated'
  | 'forbidden'
  | 'not_found'
  | 'route'
  | 'conflict'
  | 'method'
  | 'too_many_requests'
  | 'payment_required'
  | 'unavailable'
  | 'aborted'
  | 'network'
  | 'unknown'

/** 能力包分类化失败：保留 HTTP 状态与后端原始 code，不解析 message 做分支。 */
export interface BillingError {
  kind: BillingErrorCode
  status: number
  /** 后端原始 wire code（如 `billing.forbidden`）；网络失败时为空串。 */
  code: string
  message: string
}

// ---------------------------------------------------------------------------
// 管理员读面 DTO（wire 形状，字段名与后端 api struct 导出字段逐字一致）
// ---------------------------------------------------------------------------

/** 一条账本流水（后端 `api.LedgerEntry`）。金额保持后端字段语义，前端不换算。 */
export interface LedgerEntry {
  ID: string
  UserID: string
  EntryType: string
  AmountMicrocredits: number | string
  AvailableAfterMicrocredits: number | string
  ReservedAfterMicrocredits: number | string
  AvailableDeltaMicrocredits: number | string
  ReservedDeltaMicrocredits: number | string
  ReferenceKey: string
  OrderID: string
  ActorUserID: string
  Memo: string
  CreatedAt: string
}

/** 跨用户账本流水查询参数（wire query key 为 snake_case；空值由适配器省略）。 */
export interface LedgerQuery {
  user_id?: string
  entry_type?: string
  from?: string
  to?: string
  page?: number
  page_size?: number
}

/** 一页账本流水（后端 `api.LedgerPage`）。 */
export interface LedgerPage {
  Entries: LedgerEntry[] | null
  Total: number
  Page: number
  PageSize: number
}

/** 一个兑换码批次（后端 `api.RedeemBatch`）。 */
export interface RedeemBatch {
  ID: string
  CreatedBy: string
  Count: number
  RedeemedCount: number
  Status: string
  Microcredits: number | string
  Note: string
  CreatedAt: string
  Codes: string[] | null
}

/** 兑换码批次列表查询参数。 */
export interface RedeemBatchQuery {
  status?: string
  page?: number
  page_size?: number
}

/** 一页兑换码批次（后端 `api.RedeemBatchPage`）。 */
export interface RedeemBatchPage {
  Batches: RedeemBatch[] | null
  Total: number
  Page: number
  PageSize: number
}

/** 一条兑换码（后端 `api.RedeemCode`）。 */
export interface RedeemCode {
  ID: string
  BatchID: string
  Code: string
  AmountMicrocredits: number | string
  Status: string
  RedeemedBy: string
  RedeemedAt: string
  CreatedAt: string
}

/** 单批次兑换码查询参数；`BatchID` 由路径段携带。 */
export interface RedeemCodeQuery {
  status?: string
  page?: number
  page_size?: number
}

/** 一页兑换码（后端 `api.RedeemCodePage`）。 */
export interface RedeemCodePage {
  Codes: RedeemCode[] | null
  Total: number
  Page: number
  PageSize: number
}
