/**
 * billing 能力包对外合同（与后端 `capability/billing` HTTP 面逐条对齐）。
 *
 * 对齐口径：
 * - wire DTO 由后端声明生成物提供，落点 `./generated/contracts.ts`（`// Code
 *   generated` 标记，真源 `backend/capability/billing/api/contract.go`）；本文件以
 *   `*Wire` 别名转发，DTO 投影派生自 wire 别名，不再手写 wire 字段清单；
 * - 错误体为 `{"code":"billing.xxx","message":"..."}`；
 * - 会话由 HttpOnly session cookie 维持，前端调用必须带 `credentials: 'include'`；
 * - 本包只放纯类型 + 错误分类常量，不含 IO；字段名沿用后端 snake_case wire，
 *   适配器在端口边界做翻译。本包不算钱、不判权限、不生成兑换码、不重写账本规则。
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
// wire DTO（转发自生成物；字段名与后端 Go json tag 一致）
// ---------------------------------------------------------------------------

import type {
  Account as AccountWire,
  LedgerEntry as LedgerEntryWire,
  LedgerPage as LedgerPageWire,
  LedgerQuery as LedgerQueryWire,
  Order as OrderWire,
  OrderMetricsBucket as OrderMetricsBucketWire,
  OrderMetricsGroup as OrderMetricsGroupWire,
  OrderMetricsQuery as OrderMetricsQueryWire,
  OrderMetricsResult as OrderMetricsResultWire,
  BillingOrderPage as OrderPageWire,
  BillingOrderQuery as OrderQueryWire,
  RedeemBatch as RedeemBatchWire,
  RedeemBatchPage as RedeemBatchPageWire,
  RedeemBatchQuery as RedeemBatchQueryWire,
  RedeemCode as RedeemCodeWire,
  RedeemCodePage as RedeemCodePageWire,
  RedeemCodeQuery as RedeemCodeQueryWire,
  ResolveBatchResult as ResolveBatchResultWire,
  ResolveItem as ResolveItemWire,
  ResolveOutcome as ResolveOutcomeWire,
} from './generated/contracts'

export type {
  AccountWire,
  LedgerEntryWire,
  LedgerPageWire,
  LedgerQueryWire,
  OrderMetricsBucketWire,
  OrderMetricsGroupWire,
  OrderMetricsQueryWire,
  OrderMetricsResultWire,
  OrderPageWire,
  OrderQueryWire,
  RedeemBatchWire,
  RedeemBatchPageWire,
  RedeemBatchQueryWire,
  RedeemCodeWire,
  RedeemCodePageWire,
  RedeemCodeQueryWire,
  ResolveBatchResultWire,
  ResolveItemWire,
  ResolveOutcomeWire,
}

// ---------------------------------------------------------------------------
// 管理员读面 DTO（投影派生自 wire 别名）
// ---------------------------------------------------------------------------

/** 一条账本流水（后端 `api.LedgerEntry`）。金额单位微积分，前端不换算。 */
export type LedgerEntry = LedgerEntryWire

/** 跨用户账本流水查询参数（wire query key 为 snake_case；空值由适配器省略）。 */
export type LedgerQuery = LedgerQueryWire

/** 一页账本流水（后端 `api.LedgerPage`）。 */
export type LedgerPage = LedgerPageWire

/**
 * `GET /billing/admin/accounts?user_ids=a,b,c` 响应信封。
 * 账户值复用 `WalletAccount`（后端 `api.Account`）；缺失账户由后端省略键，
 * 前端不补零、不伪造余额。
 */
export interface AdminAccountsWire {
  accounts: Record<string, AccountWire>
}

/** 一个兑换码批次（后端 `api.RedeemBatch`）。 */
export type RedeemBatch = RedeemBatchWire

/** 兑换码批次列表查询参数。 */
export type RedeemBatchQuery = RedeemBatchQueryWire

/** 一页兑换码批次（后端 `api.RedeemBatchPage`）。 */
export type RedeemBatchPage = RedeemBatchPageWire

/**
 * 一条兑换码（后端 `api.RedeemCode`）。
 * 明文全码只在创建响应 `RedeemBatch.codes` 返回一次；本投影只带展示用后缀。
 */
export type RedeemCode = RedeemCodeWire

/** 单批次兑换码查询参数；批次 id 由路径段携带。 */
export type RedeemCodeQuery = RedeemCodeQueryWire

/** 一页兑换码（后端 `api.RedeemCodePage`）。 */
export type RedeemCodePage = RedeemCodePageWire

/** 账单订单列表查询参数（wire query key 为 snake_case；空值由适配器省略）。 */
export type OrderQuery = OrderQueryWire

/**
 * 一条账单订单快照（后端 `api.Order`；只投影管理面常用字段，不做金额换算）。
 * 模型标识键 / 编码 / 展示名为只读投影，缺失缺省，未命中不造值。
 */
export type Order = Omit<OrderWire, 'model_key' | 'model_code' | 'model_name'> & {
  model_key?: string
  model_code?: string
  model_name?: string
}

/** 一页账单订单（后端 `api.BillingOrderPage`）。 */
export type OrderPage = OrderPageWire

/** 成本/利润概览查询参数（wire query key 为 snake_case；空值由适配器省略）。 */
export type OrderMetricsQuery = OrderMetricsQueryWire

/**
 * 一个成本/利润聚合桶（total 或某 capability 分组）。金额单位微积分；
 * BPS 为万分比（bps / 10000 = 占比）。未知成本订单不计入成本 / 利润合计。
 */
export type OrderMetricsBucket = OrderMetricsBucketWire

/** 按 capability 分组的聚合桶；capability 名与桶字段平铺在同一 wire 对象。 */
export type OrderMetricsGroup = OrderMetricsGroupWire

/**
 * 成本/利润概览：total 桶 + 按 capability 分组明细（后端 `api.OrderMetricsResult`）。
 * 模型分组明细不在本读面投影内。
 */
export type OrderMetrics = Omit<OrderMetricsResultWire, 'model_groups'> & {
  groups: OrderMetricsGroup[]
}

/** 批量核对中的一条订单（后端 `api.ResolveItem`；金额单位微积分）。 */
export type ResolveItem = Omit<ResolveItemWire, 'note'> & {
  note?: string
}

/** 批量核对中一条订单的结果（后端 `api.ResolveOutcome`）。 */
export type ResolveOutcome = Omit<ResolveOutcomeWire, 'status'> & {
  status: 'settled' | 'refunded' | 'skipped' | 'failed'
}

/** 批量核对汇总：逐条结果 + 分类计数（后端 `api.ResolveBatchResult`）。 */
export type ResolveBatchResult = ResolveBatchResultWire

// ---------------------------------------------------------------------------
// 写轴输入投影（本地表单形状；body 字段在适配器边界翻译为 wire）
// ---------------------------------------------------------------------------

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
export type WalletAccount = AccountWire

/** 本人账本流水查询（`limit` / `offset`；wire query key 为 snake_case）。 */
export interface SelfLedgerQuery {
  entry_type?: string
  limit?: number
  offset?: number
}

/** 一页本人账本流水（后端 `/billing/ledger` 信封 `{ entries, total }`，key 为小写）。 */
export type SelfLedgerPage = Omit<LedgerPageWire, 'page' | 'page_size'> & {
  entries: LedgerEntry[] | null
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
