/**
 * billing 能力包对外合同（对齐 `backend/capability/billing/surface/http`）。
 *
 * 注意后端 wire 特征：
 * - 挂在根路径 `/billing/*`；
 * - 响应结构体无 `json` tag，字段名为精确 **PascalCase**；
 * - `*big.Int` 金额字段在 JSON 中为 **十进制字符串**（如 `"1000000"`）；
 * - 请求体字段为 snake_case，金额为整数 `microcredits`。
 */

export interface BillingAccount {
  UserID: string
  AvailableMicrocredits: string
  ReservedMicrocredits: string
  Version: number
}

export interface BillingLedgerEntry {
  ID: string
  UserID: string
  EntryType: string
  AmountMicrocredits: string
  AvailableAfterMicrocredits: string
  ReservedAfterMicrocredits: string
  AvailableDeltaMicrocredits: string
  ReservedDeltaMicrocredits: string
  ReferenceKey: string
  OrderID: string
  ActorUserID: string
  Memo: string
  CreatedAt: string
}

export interface BillingRedeemBatch {
  ID: string
  CreatedBy: string
  Count: number
  Microcredits: string
  Note: string
  CreatedAt: string
  Codes: string[]
}

export interface BillingOrder {
  ID: string
  UserID: string
  Capability: string
  Status: string
  BillingMode: string
  UsageAvailable: boolean
  ReservedMicrocredits: string
  ActualMicrocredits: string
  RefundedMicrocredits: string
  ChargeLimitSet: boolean
  ChargeLimitMicrocredits: string
  MultiplierBPS: number
  ProviderReqID: string
  IdempotencyKey: string
  UncertainReason: string
  RefundIdempotencyKey: string
  PriceTierID: string
  PriceTierVersion: number
  UserGroup: string
  PriceCurrency: string
  CurrencyRateMicrocredits: string
  VideoFormulaTokens: number
  ReferenceVideoDurationMillis: number
  ReferenceVideoPixels: number
  InputTokenPriceMicrocredits: string
  OutputTokenPriceMicrocredits: string
  CachedTokenPriceMicrocredits: string
  CacheWriteTokenPriceMicrocredits: string
  UnitPriceMicrocredits: string
  InputTokens: number
  OutputTokens: number
  CachedTokens: number
  CacheWriteTokens: number
  ActualDurationMillis: number
  StartedAt: string
  SettledAt: string
  RefundedAt: string
  CreatedAt: string
  UpdatedAt: string
}

export interface BillingLedgerQuery {
  user_id?: string
  entry_type?: string
  limit?: number
  offset?: number
}

export interface BillingLedgerResponse {
  entries: BillingLedgerEntry[]
  total: number
}

export interface BillingGrantRequest {
  user_id: string
  microcredits: number
  memo?: string
  note?: string
}

export interface BillingRedeemBatchRequest {
  microcredits: number
  count: number
  note?: string
}

export type BillingOrderAction =
  | 'reserve'
  | 'running'
  | 'settle'
  | 'usage_settle'
  | 'restore'
  | 'refund'
  | 'uncertain'
  | 'resolve'

export interface BillingOrderRequest {
  action: BillingOrderAction
  order_id?: string
  user_id?: string
  capability?: string
  idempotency_key?: string
  microcredits?: number
  provider_req_id?: string
  reason?: string
  admin_action?: string
  note?: string
  billing_mode?: string
  charge_limit_set?: boolean
  charge_limit_microcredits?: number
  multiplier_bps?: number
  price_tier_id?: string
  price_tier_version?: number
  user_group?: string
  price_currency?: string
  currency_rate_microcredits?: number
  video_formula_tokens?: number
  reference_video_duration_ms?: number
  reference_video_pixels?: number
  input_token_price_microcredits?: number
  output_token_price_microcredits?: number
  cached_token_price_microcredits?: number
  cache_write_token_price_microcredits?: number
  unit_price_microcredits?: number
  input_tokens?: number
  output_tokens?: number
  cached_tokens?: number
  cache_write_tokens?: number
  actual_duration_ms?: number
}

export type BillingErrorCode =
  | 'unauthenticated'
  | 'forbidden'
  | 'invalid'
  | 'not_found'
  | 'conflict'
  | 'unavailable'
  | 'aborted'
  | 'network'
  | 'unknown'

export interface BillingError {
  kind: BillingErrorCode
  status: number
  code: string
  message: string
}
