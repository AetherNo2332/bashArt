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

/**
 * 管理端推广者详情 wire（GET `/affiliate/admin/promoters/:user_id` 200）。
 * `stats` 复用用户侧同名聚合统计 `AffiliateReferralStats`，不另写镜像类型；
 * 策略快照（`enabled` / `mode` / `rate_bps`）复用既有 `AffiliateSettings` 字段口径。
 */
export interface AffiliateAdminPromoterWire {
  user_id: string
  code: string
  rate_bps: number
  enabled: boolean
  mode: string
  stats: AffiliateReferralStats
}

/** 后台佣金列表的一行（后端 CommissionRecord DTO）。 */
export interface AffiliateCommissionRecord {
  id: string
  referrer_user_id: string
  referred_user_id: string
  referrer_name: string | null | undefined
  referred_name: string | null | undefined
  order_id: string
  /** 到账积分快照（微积分）。 */
  order_credits_microcredits: number | string | null | undefined
  /** 入账时返佣比例快照（基点，10000 = 100%）。 */
  rate_bps: number | null | undefined
  amount_microcredits: number | string | null | undefined
  /** 订单本金投影（分，读时从支付只读端口取，不落 affiliate 列）。 */
  recharge_cents: number | null | undefined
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
// 用户侧推广读面 DTO（后端 ReferralOverview / Invitee / OwnCommissions）
// ---------------------------------------------------------------------------

/** 推广聚合统计（后端 `ReferralStats`；微积分 / 分单位，前端不重算账本）。 */
export interface AffiliateReferralStats {
  referred_count: number
  paid_invitee_count: number
  commission_count: number
  total_commission_microcredits: number | string
  /** 邀请订单本金聚合（分，读时投影；affiliate 不落本金账本列）。 */
  recharge_amount_cents: number | string
}

/** 推广概览：本人推广码、策略快照、聚合统计与邀请人（后端 `ReferralOverview`）。 */
export interface AffiliateReferralOverview {
  code: string
  enabled: boolean
  mode: 'all' | 'assigned'
  rate_bps: number
  bound_promoter: string
  stats: AffiliateReferralStats
}

/** 一条被邀请人及其佣金汇总（后端 `ReferralInvitee`）。 */
export interface AffiliateReferralInvitee {
  referred_user_id: string
  /** 后端脱敏后的被邀请人名称；空串时回退用户 ID，前端不造掩码。 */
  referred_name: string
  created_at: string
  commission_count: number
  commission_microcredits: number | string
}

/** 被邀请人列表查询参数。 */
export interface AffiliateReferralInviteeQuery {
  page?: number
  page_size?: number
}

/** 一页被邀请人（后端 `ReferralInviteePage`）。 */
export interface AffiliateReferralInviteePage {
  invitees: AffiliateReferralInvitee[] | null
  total: number
  page: number
  page_size: number
}

/** 奖励状态（后端 `BonusStatus`；金额单位微积分，0 = 该赠送关闭）。 */
export interface AffiliateBonusStatus {
  signup_granted: boolean
  checkin_claimed: boolean
  checkin_today: boolean
  signup_bonus_microcredits: number | string
  checkin_bonus_microcredits: number | string
}

/** 签到回执（后端 `CheckinGrant`；同日幂等，回放不重复入账）。 */
export interface AffiliateCheckinGrant {
  granted: boolean
  already_claimed: boolean
  amount_microcredits: number | string
  checkin_date: string
}

/** 资格判定（后端 `EligibilityView`；前端不二次判断资格，403 落 unavailable 空态）。 */
export interface AffiliateEligibilityView {
  available: boolean
  enabled: boolean
  mode: string
  rate_bps: number | string
}

/** 注册 / 签到赠送策略（后端 `BonusPolicy`；金额单位微积分，0 = 该赠送关闭）。 */
export interface AffiliateBonusPolicyWire {
  signup_bonus_microcredits: number | null | undefined
  checkin_bonus_microcredits: number | null | undefined
  revision?: number | null | undefined
}

/** GET `/affiliate/admin/policy` 回执：策略文档 + CAS 修订号。 */
export interface AffiliateBonusPolicySnapshotWire {
  policy: AffiliateBonusPolicyWire
  revision: number | null | undefined
}

/** PUT `/affiliate/admin/policy` 请求体：策略 + CAS 期望修订号。 */
export interface AffiliateBonusPolicySaveRequest {
  policy: AffiliateBonusPolicyWire
  expected_revision: number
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