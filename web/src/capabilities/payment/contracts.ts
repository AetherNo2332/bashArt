/**
 * payment 能力包对外合同（与后端 `capability/payment` HTTP 面逐条对齐）。
 *
 * 对齐口径（以后端源码为准，不凭想象改 wire）：
 * - 后端 payment surface（`capability/payment/surface/http/handler.go`）当前路由：
 *   - `POST /payment/notify`：provider 签名回调 webhook，会话无关，由网关回调投递，
 *     浏览器 / admin 前端不调用它；
 *   - `GET /payment/admin/orders`：管理员分页订单列表；
 *   - `GET /payment/admin/reconciliations`：对账批次列表；
 *   - `GET /payment/admin/reconciliations/{run_id}/items`：单批次对账明细行；
 *   - `GET /payment/admin/reconciliations/export.csv`、
 *     `GET /payment/admin/reconciliations/{run_id}/items/export.csv`：已存批次 / 明细 CSV
 *     导出，响应体为 `text/csv; charset=utf-8` 字节流，不是 JSON。
 *   - `POST /payment/admin/reconciliations`：admin 手动执行某业务日对账，body
 *     `{"day":"YYYY-MM-DD"}`（未知字段 / 多余值 / 空 day 判 400 `payment.body`），
 *     回执为 `ReconcileReport`；
 *   - `POST /payment/admin/orders/{id}/query`：admin 查单，无请求体，回执为
 *     `PaymentOrder`（terminal 订单原样返回；渠道不可用 502 `payment.provider_unavailable`）；
 *   - `POST /payment/admin/orders/{id}/close`：admin 关单，无请求体，回执为
 *     `PaymentOrder`（先查渠道再按凭据关单；渠道不可用 502 拒绝关闭，未知订单 404）；
 *   - 管理面：`GET /payment/admin/channels/catalog`、`GET /payment/admin/channels`、
 *     `GET /payment/admin/channels/{id}`、`PUT /payment/admin/channels/{id}/config`、
 *     `POST /payment/admin/channels/{id}/enable`、`POST /payment/admin/channels/{id}/probe`、
 *     `GET|PUT /payment/admin/settings`、`GET /payment/admin/products`（分页 + `active` / `keyword`
 *     筛选）、`POST /payment/admin/products`、`PUT /payment/admin/products/{id}`、
 *     `POST /payment/admin/products/{id}/active`。
 * - 订单 / 对账 / 错误体为后端 `writeJSON` 直接编码 Go api struct（无 json tag），JSON key 是
 *   Go 导出字段名 PascalCase（如 `Orders` / `Total` / `Page` / `PageSize` / `ID` / `UserID`）；
 *   管理面 DTO 则带 snake_case json tag（`api/channel.go`），`Product` 沿用 PascalCase
 *   （`api/contract.go` 无 json tag）；管理面写请求经 `httpx.DecodeJSON` 严格拒绝未知字段；
 * - 错误体为 `{"code":"payment.xxx","message":"..."}`（`writeError` / `writeClassified`）；
 * - 会话由 HttpOnly session cookie 维持，前端调用必须带 `credentials: 'include'`；
 * - big.Int 金额字段按后端 `*big.Int` 序列化先例保留 `number | string` 兼容形状，
 *   本包不做金额换算、不判权限、不造资源 URL；
 * - 本文件只放纯类型 + 错误分类常量，不含 IO / 浏览器 API。
 */

import type { ResultKind } from './generated/contracts'

// ---------------------------------------------------------------------------
// 错误分类
// ---------------------------------------------------------------------------

/**
 * 分类化失败的机器可读 kind。与后端 `writeClassified` / handler 直接写入的 code 对齐：
 *
 * | 后端 sentinel / 来源 | HTTP | wire code（handler 字面量或 errclass.Code） | kind |
 * | --- | --- | --- | --- |
 * | ErrInvalidRequest / ErrSignatureInvalid | 400 | payment.invalid_request / payment.body / payment.signature_invalid | invalid |
 * | 缺 day 参数 / 分页参数非整数 | 400 | payment.day / payment.query | invalid |
 * | ErrConfigInvalid / ErrUnsupportedOperation | 400 | payment.config_invalid / payment.unsupported_operation | invalid |
 * | 未认证 | 401 | payment.unauthenticated | unauthenticated |
 * | 越权 / 非 admin | 403 | payment.forbidden | forbidden |
 * | 未知路由 | 404 | payment.route | route |
 * | ErrNotFound / ErrChannelNotFound | 404 | payment.not_found / payment.channel_not_found | not_found |
 * | ErrIllegalTransition / ErrVersionConflict | 409 | payment.illegal_transition / payment.version_conflict | conflict |
 * | ErrReconciliationRunning / ErrReconciliationFenced | 409 | payment.reconciliation_running / payment.reconciliation_fenced | conflict |
 * | ErrGatewayUnavailable | 502 | payment.provider_unavailable | unavailable |
 * | 方法不允许 | 405 | payment.method | method |
 * | ErrLimitExceeded | 429 | payment.limit_exceeded | too_many_requests |
 * | ErrStoreUnavailable | 503 | payment.unavailable | unavailable |
 */
export type PaymentErrorCode =
  | 'invalid'
  | 'unauthenticated'
  | 'forbidden'
  | 'not_found'
  | 'route'
  | 'conflict'
  | 'method'
  | 'too_many_requests'
  | 'unavailable'
  | 'aborted'
  | 'network'
  | 'unknown'

/** 能力包分类化失败：保留 HTTP 状态与后端原始 code，不解析 message 做分支。 */
export interface PaymentError {
  kind: PaymentErrorCode
  status: number
  /** 后端原始 wire code（如 `payment.forbidden`）；网络失败时为空串。 */
  code: string
  message: string
}

// ---------------------------------------------------------------------------
// 生成物转发：对账明细 kind 闭包词表（真源 `./generated/contracts.ts`，
// 后端 `api.ResultKind`；本文件不手写第二份枚举清单）
// ---------------------------------------------------------------------------

export type { ResultKind }
export { RESULT_KIND_OPERATIONS } from './generated/contracts'

// ---------------------------------------------------------------------------
// 管理员读面 DTO（wire 形状，字段名与后端 api struct 导出字段逐字一致）
// ---------------------------------------------------------------------------

/**
 * 一条充值订单（后端 `api.PaymentOrder`）。
 * 金额保持后端字段语义：`AmountCents` / `PaidCents` 为分；`CreditedMicrocredits`
 * 为后端 big.Int（微积分），前端不在此换算。
 */
export interface PaymentOrder {
  ID: string
  UserID: string
  ProductID: string
  /** 下单时复制到订单行的商品名（后端 `PaymentOrder.ProductName`）。 */
  ProductName: string
  Provider: string
  ProviderOrderID: string
  TradeNo: string
  AmountCents: number
  PaidCents: number
  Currency: string
  Status: string
  CreditedMicrocredits: number | string
  StockReserved: boolean
  IdempotencyKey: string
  PayURL: string
  CreatedAt: string
  UpdatedAt: string
  PaidAt: string
  CreditedAt: string
}

/** 订单列表查询参数（wire query key 为 snake_case；空值由适配器省略）。 */
export interface OrderQuery {
  status?: string
  keyword?: string
  provider?: string
  time_field?: 'created' | 'paid' | 'credited'
  from?: string
  to?: string
  page?: number
  page_size?: number
}

/** 一页充值订单（后端 `api.OrderPage`）。 */
export interface OrderPage {
  Orders: PaymentOrder[] | null
  Total: number
  Page: number
  PageSize: number
}

/**
 * 一条对账批次头（后端 `api.ReconciliationRun`）。
 *
 * 生命周期字段描述当前 attempt：`AttemptCount` 为该行已吸收的认领次数；
 * `StartedAt` / `LeaseExpiresAt` / `FinishedAt` 为后端 `time.Time` 编码的
 * RFC3339 时间串（零值由后端原样编码）；`FailureCode` / `FailureSummary` 仅
 * 失败态非空，前端不解析 `FailureCode` 做分支。
 */
export interface ReconciliationRun {
  ID: string
  Day: string
  /** 对账所拉取结算的渠道（后端 `ReconciliationRun.Provider`）。 */
  Provider: string
  Status: string
  Checked: number
  Mismatched: number
  /** 该行已吸收的认领次数（后端 `AttemptCount` int64）。 */
  AttemptCount: number
  /** 当前 attempt 起始时刻（后端 `StartedAt`）。 */
  StartedAt: string
  /** 当前租约过期时刻（后端 `LeaseExpiresAt`）。 */
  LeaseExpiresAt: string
  /** 当前 attempt 结束时刻（后端 `FinishedAt`）；未终态为零值串。 */
  FinishedAt: string
  /** 失败分类码（后端 `ReconciliationFailureCode` 词表）；成功态为空串。 */
  FailureCode: string
  /** 截断后的失败摘要；不含敏感渠道值。 */
  FailureSummary: string
  CreatedAt: string
}

/** 对账批次列表查询参数。 */
export interface ReconciliationQuery {
  status?: string
  provider?: string
  from?: string
  to?: string
  page?: number
  page_size?: number
}

/** 一页对账批次（后端 `api.ReconciliationPage`）。 */
export interface ReconciliationPage {
  Runs: ReconciliationRun[] | null
  Total: number
  Page: number
  PageSize: number
}

/** 一条对账明细行（后端 `api.ReconciliationItem`）。 */
export interface ReconciliationItem {
  ID: string
  RunID: string
  PaymentOrderID: string
  /** 明细分类词表（后端 `api.ResultKind`，生成物闭包联合）。 */
  Kind: ResultKind
  Detail: string
  CreatedAt: string
}

/** 单批次对账明细查询参数；`RunID` 由路径段携带。 */
export interface ReconciliationItemQuery {
  result?: string
  page?: number
  page_size?: number
}

/** 一页对账明细（后端 `api.ReconciliationItemPage`）。 */
export interface ReconciliationItemPage {
  Items: ReconciliationItem[] | null
  Total: number
  Page: number
  PageSize: number
}

// ---------------------------------------------------------------------------
// 管理员写面 DTO（wire 形状，字段名与后端 api struct 导出字段逐字一致）
// ---------------------------------------------------------------------------

/**
 * 某业务日的手动对账结果（后端 `api.ReconcileReport`）。
 * `Items` 为后端 `[]string` 的 `kind|payment_order_id|detail` 明细行，空切片可能编码为 null。
 */
export interface ReconcileReport {
  Day: string
  RunID: string
  Checked: number
  Mismatched: number
  /** 本次对账所拉取结算的渠道（后端 `ReconcileReport.Provider`）。 */
  Provider: string
  Items: string[] | null
}

// ---------------------------------------------------------------------------
// 渠道配置管理面 DTO（wire snake_case，对齐后端 `api/channel.go` 的 json tag）
// ---------------------------------------------------------------------------
//
// 字段清单的唯一真源是后端 manifest 派生出的 `ChannelCatalogView.fields` 与
// `ChannelConfigView.fields`；前端不另写渠道字段清单或 key→控件映射表。
// secret 字段读回时 `Value` 恒为空，`Configured` 表示已存密封值；写回时空串
// 表示“保留旧值”，由后端按 (channel, field) 关联重新密封。

/** 后端 manifest 字段类型；前端按该声明动态渲染控件。 */
export type ChannelConfigFieldType =
  | 'text'
  | 'password'
  | 'textarea'
  | 'select'
  | 'tags-multiselect'

/** 一条字段声明 + 当前配置视图上的脱敏值。 */
export interface ChannelConfigField {
  name: string
  type: ChannelConfigFieldType
  secret: boolean
  required: boolean
  default?: string
  options?: string[]
  value?: string
  configured: boolean
}

/** 渠道订单操作能力声明。 */
export interface ChannelCapabilities {
  query_order: boolean
  close_order: boolean
  trade_bill: boolean
}

/** 渠道未支付订单自动关闭分钟数边界。 */
export interface ChannelExpiryPolicy {
  default_minutes: number
  min_minutes: number
  max_minutes: number
}

/** 一个渠道的 manifest 声明（catalog 接口逐条返回）。 */
export interface ChannelCatalogView {
  id: string
  label: string
  icon: string
  checkout_mode: string
  checkout_mode_options: string[]
  capabilities: ChannelCapabilities
  capabilities_by_version: Record<string, ChannelCapabilities>
  settlement_currencies: string[]
  identity_fields: string[]
  expiry_policy: ChannelExpiryPolicy
  fields: ChannelConfigField[]
  payment_methods: Record<string, string>
  methods_field: string
}

/** 一个渠道的脱敏当前配置（status: available | disabled | unconfigured）。 */
export interface ChannelConfigView {
  channel_id: string
  enabled: boolean
  version: number
  close_after_minutes: number
  fields: ChannelConfigField[]
  status: 'available' | 'disabled' | 'unconfigured'
  updated_at: string
  updated_by: string
}

/**
 * 渠道配置写入体。channel_id 由路径携带，后端严格拒绝未知字段，故 body 不含 channel_id；
 * `values` 为字段名 → 值，secret 字段空串表示保留既有密封值。
 */
export interface ChannelConfigWrite {
  enabled: boolean
  close_after_minutes: number
  values: Record<string, string>
}

/** 渠道连通性探测回执。 */
export interface ChannelProbeResult {
  ok: boolean
  message: string
}

/** 单币种 / 汇率设置；`usd_cny_rate_micros` 为定点微比率（1_000_000 = 1 USD 兑 1 CNY）。 */
export interface PaymentSettings {
  default_currency: string
  usd_cny_rate_micros: number
  updated_at: string
  updated_by: string
}

/** 设置写入体。 */
export interface PaymentSettingsWrite {
  default_currency: string
  usd_cny_rate_micros: number
}

/**
 * 充值商品（后端 `api.Product`，无 json tag，wire 为 PascalCase）。
 * `Microcredits` 为后端 big.Int，保留 `number | string` 兼容形状，前端不换算。
 * 后端没有商品时间字段（无 CreatedAt / UpdatedAt），列表列不得凭空造时间列。
 */
export interface Product {
  ID: string
  Name: string
  Kind: string
  Microcredits: number | string
  PriceCents: number
  Currency: string
  Stock: number
  Active: boolean
  StorageBytes: number
  StorageDays: number
  /** 有效期模式：`days` 按 StorageDays 计；`permanent` 永久有效（后端 `DurationMode`）。 */
  DurationMode: string
  PerUserLimit: number
}

/**
 * 商品列表查询参数（后端 `api.ProductQuery`；wire query key 为 snake_case，空值由适配器省略）。
 * `active` 为精确开关过滤，缺省表示上架与下架商品都返回。
 */
export interface ProductQuery {
  keyword?: string
  active?: boolean
  page?: number
  page_size?: number
}

/** 一页充值商品（后端 `api.ProductPage`）。 */
export interface ProductPage {
  Products: Product[] | null
  Total: number
  Page: number
  PageSize: number
}
