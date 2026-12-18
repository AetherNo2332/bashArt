/**
 * payment 能力包对外合同（与后端 `capability/payment` HTTP 面逐条对齐）。
 *
 * 对齐口径（以后端源码为准，不凭想象改 wire）：
 * - 后端 payment surface（`capability/payment/surface/http/handler.go`）当前只挂两条路由：
 *   - `POST /billing/pay/notify`：provider 签名回调 webhook，会话无关，由网关回调投递，
 *     浏览器 / admin 前端不调用它；
 *   - `GET /billing/recon/export?day=YYYY-MM-DD`：admin 鉴权的 T+1 对账 CSV 导出，
 *     响应体为 `text/csv; charset=utf-8` 字节流，不是 JSON。
 * - 错误体为 `{"code":"payment.xxx","message":"..."}`（`writeError` / `writeClassified`）；
 * - 会话由 HttpOnly session cookie 维持，前端调用必须带 `credentials: 'include'`；
 * - 本文件只放纯类型 + 错误分类常量，不含 IO / 浏览器 API。
 *
 * 后端缺口（不在本包自造端点，见包说明与最终报告）：
 * - 充值下单 `CreateOrder` 与订单 / 账本 / 兑换码列表在本切片没有浏览器消费的 HTTP 路由；
 *   admin `listPayments` / `listCreditOperations` / `listRedemptionCodes` 目前无真实后端读端点，
 *   对应端口在装配层沿用未接入回退，不伪造成功；
 * - `ReconcileReport` JSON 只在后端 `Reconcile` 用例内存在，未经任何 web 路由序列化，
 *   本包不镜像该 DTO；导出链路只回 CSV 字节。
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
 * | 缺 day 参数 | 400 | payment.day | invalid |
 * | 未认证 | 401 | payment.unauthenticated | unauthenticated |
 * | 越权 / 非 admin | 403 | payment.forbidden | forbidden |
 * | 未知路由 | 404 | payment.route | route |
 * | ErrNotFound | 404 | payment.not_found | not_found |
 * | ErrIllegalTransition | 409 | payment.illegal_transition | conflict |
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
