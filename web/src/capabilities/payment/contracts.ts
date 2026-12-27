/**
 * payment 能力包对外合同（与后端 `capability/payment` HTTP 面逐条对齐）。
 *
 * 对齐口径（以后端源码 + tsdeclgen 生成物为准，不凭想象改 wire）：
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
 *     `{"day":"YYYY-MM-DD","provider"?:"..."}`（未知字段 / 多余值 / 空 day 判 400
 *     `payment.body`），回执为 `ReconcileReport`；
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
 * - DTO 字段清单的唯一真源是后端 manifest / api struct 经 tsdeclgen 派生出的
 *   `./generated/contracts.ts`（只读，禁改）；本文件只做类型转发，不手写第二份字段
 *   清单 / 词表闭包。wire JSON key 为 snake_case；`time_field` / `kind` / 渠道
 *   `type` / 配置 `status` 等后端以 plain string 下发，前端不另立窄联合词表
 *   （`ResultKind` 除外，生成物已给出闭包联合与常量数组）。
 * - 金额 / 数量 / 微积分为 int64 口径，wire 编码为 JSON number；本包不做金额换算、
 *   不判权限、不造资源 URL；
 * - 错误体为 `{"code":"payment.xxx","message":"..."}`（`writeError` / `writeClassified`）；
 * - 会话由 HttpOnly session cookie 维持，前端调用必须带 `credentials: 'include'`；
 * - 本文件只放纯类型 + 错误分类常量，不含 IO / 浏览器 API。
 */

// ---------------------------------------------------------------------------
// 生成物转发：wire DTO（真源 `./generated/contracts.ts`，后端 api struct；
// 本文件不手写第二份字段清单）
// ---------------------------------------------------------------------------

export type {
  ChannelCapabilities,
  ChannelExpiryPolicy,
  ChannelConfigField,
  ChannelCatalogView,
  ChannelConfigView,
  ChannelConfigWrite,
  ChannelProbeResult,
  PaymentSettings,
  PaymentSettingsWrite,
  PaymentOrderQuery as OrderQuery,
  PaymentOrder,
  PaymentOrderPage as OrderPage,
  ReconciliationQuery,
  ReconciliationRun,
  ReconciliationPage,
  ReconciliationItemQuery,
  ReconciliationItem,
  ReconciliationItemPage,
  Product,
  ProductQuery,
  ProductPage,
  ReconcileReport,
  ReconciliationRunRequest,
  ProductActiveRequest,
  RefundOrderRequest,
} from './generated/contracts'

// ---------------------------------------------------------------------------
// 生成物转发：对账明细 kind 闭包词表（真源 `./generated/contracts.ts`，
// 后端 `api.ResultKind`；本文件不手写第二份枚举清单）
// ---------------------------------------------------------------------------

export type { ResultKind } from './generated/contracts'
export { RESULT_KIND_OPERATIONS } from './generated/contracts'

// ---------------------------------------------------------------------------
// 错误分类（本包本地类型；后端 wire 分类映射见 `adapter.ts`）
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
