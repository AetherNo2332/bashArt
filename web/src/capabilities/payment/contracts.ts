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
 *   - `GET /payment/admin/reconciliations/export?day=YYYY-MM-DD`：admin 鉴权的 T+1 对账
 *     CSV 导出，响应体为 `text/csv; charset=utf-8` 字节流，不是 JSON。
 *   - `POST /payment/admin/reconciliations`：admin 手动执行某业务日对账，body
 *     `{"day":"YYYY-MM-DD"}`（未知字段 / 多余值 / 空 day 判 400 `payment.body`），
 *     回执为 `ReconcileReport`；
 *   - `POST /payment/admin/orders/{id}/query`：admin 查单，无请求体，回执为
 *     `PaymentOrder`（terminal 订单原样返回；渠道不可用 502 `payment.provider_unavailable`）；
 *   - `POST /payment/admin/orders/{id}/close`：admin 关单，无请求体，回执为
 *     `PaymentOrder`（先查渠道再按凭据关单；渠道不可用 502 拒绝关闭，未知订单 404）。
 * - 后端 handler 直接 `writeJSON` 编码 Go api struct（无 json tag），JSON key 是
 *   Go 导出字段名 PascalCase（如 `Orders` / `Total` / `Page` / `PageSize` / `ID` / `UserID`）；
 * - 错误体为 `{"code":"payment.xxx","message":"..."}`（`writeError` / `writeClassified`）；
 * - 会话由 HttpOnly session cookie 维持，前端调用必须带 `credentials: 'include'`；
 * - big.Int 金额字段按后端 `*big.Int` 序列化先例保留 `number | string` 兼容形状，
 *   本包不做金额换算、不判权限、不造资源 URL；
 * - 本文件只放纯类型 + 错误分类常量，不含 IO / 浏览器 API。
 */

// ---------------------------------------------------------------------------
// 错误分类
// ---------------------------------------------------------------------------

/**
 * 分类化失败的机器可读 kind。与后端 `writeClassified` / handler 直接写入的 code 对齐：
 *
 * | 后端 sentinel / 来源 | HTTP | wire code（handler 字面量或 errclass.Code） | kind |
 * | --- | --- | --- | --- |
 * | ErrInvalidRequest / ErrSignatureInvalid | 400 | payment.invalid_request / payment.body | invalid |
 * | 缺 day 参数 / 分页参数非整数 | 400 | payment.day / payment.query | invalid |
 * | 未认证 | 401 | payment.unauthenticated | unauthenticated |
 * | 越权 / 非 admin | 403 | payment.forbidden | forbidden |
 * | 未知路由 | 404 | payment.route | route |
 * | ErrNotFound | 404 | payment.not_found | not_found |
 * | ErrIllegalTransition | 409 | payment.illegal_transition | conflict |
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

/** 一条对账批次头（后端 `api.ReconciliationRun`）。 */
export interface ReconciliationRun {
  ID: string
  Day: string
  Status: string
  Checked: number
  Mismatched: number
  CreatedAt: string
}

/** 对账批次列表查询参数。 */
export interface ReconciliationQuery {
  status?: string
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
  Kind: string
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
  Items: string[] | null
}
