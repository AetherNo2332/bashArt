/**
 * affiliate 能力包对外合同（与后端 `capability/affiliate` HTTP 面逐条对齐）。
 *
 * 对齐口径（以后端源码为准，不凭想象改 wire）：
 * - 后端 DTO 使用 snake_case JSON 标签（`api/contract.go`）；
 * - 错误体为 `{"code":"affiliate.xxx","message":"..."}`；
 * - 会话由 HttpOnly session cookie 维持，前端调用必须带 `credentials: 'include'`；
 * - 本文件只放纯类型、错误分类常量与推广码纯规则，不含 IO / 浏览器 API。
 *
 * 推广码归一化 / 校验的单一真源：与后端 `binding/internal/logic.go` 的
 * `NormalizeCode = strings.ToLower(strings.TrimSpace(code))` 对齐（小写）。
 */

// ---------------------------------------------------------------------------
// 推广码纯规则（auth-scene 与 affiliate 域共用这一份，不再各写一套）
// ---------------------------------------------------------------------------

export const REFERRAL_CODE_MAX_LENGTH = 16

const CODE_PATTERN = /^[A-Za-z0-9_-]+$/

/** 归一化：去首尾空白、转小写；空串归一为 ""。 */
export function normalizeReferralCode(raw: string): string {
  return raw.trim().toLowerCase()
}

export function isReferralCodeValid(code: string): boolean {
  if (code.length === 0) return false
  if (code.length > REFERRAL_CODE_MAX_LENGTH) return false
  return CODE_PATTERN.test(code)
}

// ---------------------------------------------------------------------------
// 响应 / 请求 DTO（wire 形状，字段名与后端 JSON tag 一致）
// ---------------------------------------------------------------------------

/** POST `/affiliate/bind` 请求体；referred user 永远是会话调用者。 */
export interface AffiliateBindRequest {
  code: string
}

/** POST `/affiliate/bind` 200 回执。 */
export interface AffiliateBindResult {
  promoter_user_id: string
}

/** GET `/affiliate/settings` 200 回执（policysettings 快照）。 */
export interface AffiliateSettings {
  enabled: boolean
  mode: 'all' | 'assigned'
  rate_bps: number
}

/** 后台佣金列表的一行（后端 CommissionRecord DTO）。 */
export interface AffiliateCommissionRecord {
  id: string
  referrer_user_id: string
  referred_user_id: string
  order_id: string
  amount_microcredits: number | string
  reference_key: string
  created_at: string
}

/** GET `/affiliate/admin/commissions` 200 回执（后端 CommissionPage DTO）。 */
export interface AffiliateCommissionPage {
  commissions: AffiliateCommissionRecord[] | null
  total: number
  page: number
  page_size: number
}

export interface AffiliateCommissionQuery {
  page?: number
  page_size?: number
}

// ---------------------------------------------------------------------------
// 错误分类
// ---------------------------------------------------------------------------

export type AffiliateErrorCode =
  | 'invalid'
  | 'unauthenticated'
  | 'forbidden'
  | 'not_found'
  | 'unavailable'
  | 'route'
  | 'method'
  | 'aborted'
  | 'network'
  | 'unknown'

/** 能力包分类化失败：保留 HTTP 状态与后端原始 code，不解析 message 做分支。 */
export interface AffiliateError {
  kind: AffiliateErrorCode
  status: number
  code: string
  message: string
}