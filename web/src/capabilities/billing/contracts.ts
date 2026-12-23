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
 * | ErrRedeemCodeExpired | 409 | billing.redeem_code_expired | code_expired |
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
  | 'code_expired'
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

/**
 * `GET /billing/admin/accounts?user_ids=a,b,c` 响应信封。
 * 账户值复用 `WalletAccount`（后端 `api.Account`），不在前端复制字段形状；
 * 缺失账户由后端省略键，前端不补零、不伪造余额。
 */
export interface AdminAccountsWire {
  accounts: Record<string, WalletAccount>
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
  Disabled: boolean
  DisabledAt: string
  DisabledBy: string
  /** 可选批次有效期（RFC3339 UTC）；零值时间表示永不过期。 */
  ExpiresAt: string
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

/**
 * 一条兑换码（后端 `api.RedeemCode`）。
 * 明文全码只在创建响应 `RedeemBatch.Codes` 返回一次；本投影只带展示用后缀。
 */
export interface RedeemCode {
  ID: string
  BatchID: string
  CodeSuffix: string
  AmountMicrocredits: number | string
  Status: string
  Disabled: boolean
  RedeemedBy: string
  RedeemedAt: string
  DisabledAt: string
  DisabledBy: string
  CreatedAt: string
  /** 所属批次的有效期（RFC3339 UTC）；零值时间表示永不过期。 */
  ExpiresAt: string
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

// ---------------------------------------------------------------------------
// 管理员账单订单读面 + 批量核对写面 DTO
// ---------------------------------------------------------------------------

/** 账单订单列表查询参数（wire query key 为 snake_case；空值由适配器省略）。 */
export interface OrderQuery {
  user_id?: string
  capability?: string
  status?: string
  keyword?: string
  from?: string
  to?: string
  page?: number
  page_size?: number
}

/** 一条账单订单快照（后端 `api.Order`；只投影管理面常用字段，不做金额换算）。 */
export interface Order {
  ID: string
  UserID: string
  Capability: string
  Status: string
  BillingMode: string
  ReservedMicrocredits: number | string
  ActualMicrocredits: number | string
  RefundedMicrocredits: number | string
  ProviderReqID: string
  IdempotencyKey: string
  UncertainReason: string
  CreatedAt: string
  UpdatedAt: string
}

/** 一页账单订单（后端 `api.OrderPage`）。 */
export interface OrderPage {
  Orders: Order[] | null
  Total: number
  Page: number
  PageSize: number
}

/** 批量核对中的一条订单（后端 `api.ResolveItem`；金额单位微积分）。 */
export interface ResolveItem {
  order_id: string
  action: string
  amount_microcredits: number
  note?: string
}

/** 批量核对中一条订单的结果（后端 `api.ResolveOutcome`）。 */
export interface ResolveOutcome {
  OrderID: string
  Action: string
  Status: 'settled' | 'refunded' | 'skipped' | 'failed'
  AmountMicrocredits: number | string
  Message: string
}

/** 批量核对汇总：逐条结果 + 分类计数（后端 `api.ResolveBatchResult`）。 */
export interface ResolveBatchResult {
  Outcomes: ResolveOutcome[]
  Settled: number
  Refunded: number
  Failed: number
  Skipped: number
}

/** 新建兑换码批次输入（管理员写轴；金额单位微积分，前端不换算）。 */
export interface CreateRedeemBatchInput {
  microcredits: number
  count: number
  note?: string
  /** 可选有效期（RFC3339 UTC，ISO 字符串）；缺省表示不过期。 */
  expiresAt?: string
}

/**
 * 单订单核对输入（管理员写轴）。
 * `settle`：操作员声明金额（仍受 hold 与 charge-limit 上限约束，不补扣可用）；
 * `refund`：整单剩余预授权一次性退回（金额须等于 remainder，不等被拒）。
 */
export interface ResolveOrderInput {
  orderId: string
  action: 'settle' | 'refund'
  amountMicrocredits: number
  note?: string
}

/** 手工调额输入（管理员写轴；正数赠送、负数扣减，后端拒绝 0）。 */
export interface GrantCreditsInput {
  userId: string
  amountMicrocredits: number
  memo?: string
}

// ---------------------------------------------------------------------------
// 本人读面 DTO（`/billing/account`、`/billing/ledger`；调用者来自会话，不传 user_id）
// ---------------------------------------------------------------------------

/** 本人账户余额快照（后端 `api.Account`；金额单位微积分，前端不换算）。 */
export interface WalletAccount {
  UserID: string
  AvailableMicrocredits: number | string
  ReservedMicrocredits: number | string
  Version: number
}

/** 本人账本流水查询（`limit` / `offset`；wire query key 为 snake_case）。 */
export interface SelfLedgerQuery {
  entry_type?: string
  limit?: number
  offset?: number
}

/** 一页本人账本流水（后端 `/billing/ledger` 信封 `{ entries, total }`，key 为小写）。 */
export interface SelfLedgerPage {
  entries: LedgerEntry[] | null
  total: number
}

// ---------------------------------------------------------------------------
// 管理员积分策略 DTO（`/billing/admin/credit-policy`、`/billing/admin/credit-policy/reset`）
// ---------------------------------------------------------------------------

/** 积分发放策略 wire 形状（后端 `api.CreditPolicy`，snake_case JSON）。 */
export interface CreditPolicyWire {
  signup_bonus_microcredits: number
  checkin_bonus_microcredits: number
  enabled: boolean
  daily_checkin_enabled: boolean
}

/** 积分发放策略 camelCase DTO（微积分整数，前端不换算）。 */
export interface CreditPolicyDTO {
  signupBonusMicrocredits: number
  checkinBonusMicrocredits: number
  enabled: boolean
  dailyCheckinEnabled: boolean
}

/** 积分发放策略快照：策略正文 + 后端 CAS 版本号。 */
export interface CreditPolicySnapshot {
  policy: CreditPolicyDTO
  revision: number
}
