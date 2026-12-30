/**
 * affiliate 能力包 wire 合同（推广绑定 / 策略快照 / 佣金列表 / 推广概览 / 奖励签到 /
 * 资格判定；与后端 `capability/affiliate` HTTP 面逐条对齐）。
 *
 * 对齐口径：
 * - wire DTO 由后端声明生成物提供，落点 `./generated/contracts.ts`（`// Code generated`
 *   标记，真源 `backend/capability/affiliate/api`）；本文件以 `*Wire` 别名转发，DTO
 *   投影派生自 wire 别名，不再手写 wire 字段清单；
 * - 本文件保留前端投影（可空 / 金额口径与既有包内形状一致）、非 wire 的请求 / 回执
 *   信封、推广码纯规则与错误分类常量；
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

/**
 * 推广链接（R3：纯前端派生，后端不下发 link）。
 *
 * 形状 `${origin}/register?ref=<code>`；code 先按 `normalizeReferralCode` 归一，
 * 再经 `encodeURIComponent` 编码，与注册页 `searchParams.get('ref')` 的解码口径对齐；
 * 空 / 归一后为空的 code 返回空串（无可展示链接）。origin 由调用方（app 适配器）
 * 注入，本函数不读浏览器环境，保持纯函数可伪造 / 可窄测。
 */
export function referralLink(code: string | null | undefined, origin: string): string {
  const normalized = normalizeReferralCode(code ?? '')
  if (!normalized) return ''
  return `${origin}/register?ref=${encodeURIComponent(normalized)}`
}

// ---------------------------------------------------------------------------
// wire DTO（转发自生成物；字段名与后端 Go json tag 一致）
// ---------------------------------------------------------------------------

import type {
  AdminPromoterSummary as AdminPromoterSummaryWire,
  BonusPolicy as BonusPolicyWire,
  BonusStatus as BonusStatusWire,
  CheckinGrant as CheckinGrantWire,
  CommissionPage as CommissionPageWire,
  CommissionQuery as CommissionQueryWire,
  CommissionRecord as CommissionRecordWire,
  EligibilityView as EligibilityViewWire,
  ReferralInvitee as ReferralInviteeWire,
  ReferralInviteePage as ReferralInviteePageWire,
  ReferralInviteeQuery as ReferralInviteeQueryWire,
  ReferralOverview as ReferralOverviewWire,
  ReferralStats as ReferralStatsWire,
  Settings as SettingsWire,
} from './generated/contracts'

export type {
  AdminPromoterSummaryWire,
  BonusPolicyWire,
  BonusStatusWire,
  CheckinGrantWire,
  CommissionPageWire,
  CommissionQueryWire,
  CommissionRecordWire,
  EligibilityViewWire,
  ReferralInviteeWire,
  ReferralInviteePageWire,
  ReferralInviteeQueryWire,
  ReferralOverviewWire,
  ReferralStatsWire,
  SettingsWire,
}

// ---------------------------------------------------------------------------
// 读面 DTO 投影（派生自 wire 别名；可空 / 金额口径与既有前端形状一致）
// ---------------------------------------------------------------------------

/** 推广聚合统计（后端 `ReferralStats`；微积分 / 分单位，前端不重算账本）。 */
export type AffiliateReferralStats = Omit<
  ReferralStatsWire,
  'total_commission_microcredits' | 'recharge_amount_cents'
> & {
  total_commission_microcredits: number | string
  recharge_amount_cents: number | string
}

/** GET `/affiliate/settings` 200 回执（policysettings 快照）。 */
export type AffiliateSettings = Omit<SettingsWire, 'mode'> & {
  mode: 'all' | 'assigned'
}

/**
 * 管理端推广者详情 wire（GET `/affiliate/admin/promoters/:user_id` 200）。
 * `stats` 复用用户侧同名聚合统计 `AffiliateReferralStats`，不另写镜像类型。
 */
export type AffiliateAdminPromoterWire = Omit<AdminPromoterSummaryWire, 'stats'> & {
  stats: AffiliateReferralStats
}

/** 推广概览：本人推广码、策略快照、聚合统计与邀请人（后端 `ReferralOverview`）。 */
export type AffiliateReferralOverview = Omit<ReferralOverviewWire, 'mode' | 'stats'> & {
  mode: 'all' | 'assigned'
  stats: AffiliateReferralStats
}

/** 一条被邀请人及其佣金汇总（后端 `ReferralInvitee`）。 */
export type AffiliateReferralInvitee = Omit<ReferralInviteeWire, 'commission_microcredits'> & {
  commission_microcredits: number | string
}

/** 一页被邀请人（后端 `ReferralInviteePage`）。 */
export type AffiliateReferralInviteePage = Omit<ReferralInviteePageWire, 'invitees'> & {
  invitees: AffiliateReferralInvitee[] | null
}

/** 后台佣金列表的一行（后端 `CommissionRecord` DTO）。 */
export type AffiliateCommissionRecord = Omit<
  CommissionRecordWire,
  | 'referrer_name'
  | 'referred_name'
  | 'order_credits_microcredits'
  | 'rate_bps'
  | 'amount_microcredits'
  | 'recharge_cents'
> & {
  referrer_name: string | null | undefined
  referred_name: string | null | undefined
  /** 到账积分快照（微积分）。 */
  order_credits_microcredits: number | string | null | undefined
  /** 入账时返佣比例快照（基点，10000 = 100%）。 */
  rate_bps: number | null | undefined
  amount_microcredits: number | string | null | undefined
  /** 订单本金投影（分，读时从支付只读端口取，不落 affiliate 列）。 */
  recharge_cents: number | null | undefined
}

/** GET `/affiliate/admin/commissions` 200 回执（后端 `CommissionPage` DTO）。 */
export type AffiliateCommissionPage = Omit<CommissionPageWire, 'commissions'> & {
  commissions: AffiliateCommissionRecord[] | null
}

/** 奖励状态（后端 `BonusStatus`；金额单位微积分，0 = 该赠送关闭）。 */
export type AffiliateBonusStatus = Omit<
  BonusStatusWire,
  'signup_bonus_microcredits' | 'checkin_bonus_microcredits'
> & {
  signup_bonus_microcredits: number | string
  checkin_bonus_microcredits: number | string
}

/** 签到回执（后端 `CheckinGrant`；同日幂等，回放不重复入账）。 */
export type AffiliateCheckinGrant = Omit<CheckinGrantWire, 'amount_microcredits'> & {
  amount_microcredits: number | string
}

/** 资格判定（后端 `EligibilityView`；前端不二次判断资格，403 落 unavailable 空态）。 */
export type AffiliateEligibilityView = Omit<EligibilityViewWire, 'rate_bps'> & {
  rate_bps: number | string
}

// ---------------------------------------------------------------------------
// 查询参数（生成物 wire 直转；空值由适配器省略不下发）
// ---------------------------------------------------------------------------

/** 后台佣金列表查询参数。 */
export type AffiliateCommissionQuery = CommissionQueryWire

/** 被邀请人列表查询参数。 */
export type AffiliateReferralInviteeQuery = ReferralInviteeQueryWire

// ---------------------------------------------------------------------------
// 策略写面 / 信封投影（非生成物：HTTP 面匿名信封，后端 api 不单独声明）
// ---------------------------------------------------------------------------

/** 注册 / 签到赠送策略（后端 `BonusPolicy`；金额单位微积分，0 = 该赠送关闭）。 */
export type AffiliateBonusPolicyWire = Omit<
  BonusPolicyWire,
  'signup_bonus_microcredits' | 'checkin_bonus_microcredits' | 'revision'
> & {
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
// 绑定轴请求 / 回执（seam：referred user 永远是会话调用者，不进请求体）
// ---------------------------------------------------------------------------

/** POST `/affiliate/bind` 请求体；referred user 永远是会话调用者。 */
export interface AffiliateBindRequest {
  code: string
}

/** POST `/affiliate/bind` 200 回执。 */
export interface AffiliateBindResult {
  promoter_user_id: string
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
