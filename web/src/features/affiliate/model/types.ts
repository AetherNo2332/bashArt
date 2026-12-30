/**
 * affiliate 域纯数据形状（DTO / 端口载荷）。
 *
 * 纪律：本文件不 import React / services / 兄弟层；字段是后端快照在前端的投影，
 * 后端协议 / 会话快照为唯一真源，前端不另存本地配置副本（见 AGENTS §7.4）。
 */

export interface ReferralStats {
  /** 邀请注册数。 */
  registered: number
  /** 已充值用户数。 */
  paidUsers: number
  /** 邀请充值金额（本金，单位：分；读时投影，前端不重算账本）。 */
  rechargeAmount: number
  /** 累计返佣积分（积分单位）。 */
  commissionCredits: number
}

/** 奖励状态（注册赠送 / 每日签到；金额已换算为积分，0 = 该赠送关闭）。 */
export interface ReferralBonus {
  signupGranted: boolean
  checkinClaimed: boolean
  checkinToday: boolean
  signupBonusCredits: number
  checkinBonusCredits: number
}

/** 签到回执；同日幂等，已领取态由 `alreadyClaimed` 表达。 */
export interface ReferralCheckinResult {
  granted: boolean
  alreadyClaimed: boolean
  /** 本次到账积分（积分单位；回放时为 0）。 */
  amountCredits: number
  checkinDate: string
}

export interface ReferralOverview {
  /** 入口不可见 / 403 时为 false，页面渲染不可用空态。 */
  available: boolean
  link: string
  code: string
  /** 返佣比例（百分比数值，0–100）。 */
  commissionRate: number
  stats: ReferralStats
}

export type ReferralRecordKind = 'invite' | 'commission'

export interface ReferralRecord {
  id: string
  kind: ReferralRecordKind
  description: string
  /** 被邀请人脱敏名称；空串时回退用户 ID（后端掩码结果，前端不造掩码）。 */
  referredName: string
  /** 返佣积分（积分单位）。 */
  amount: number
  /** 订单本金（分；仅佣金行有值，邀请行为行为 0）。 */
  rechargeCents: number
  /** 订单到账积分（积分单位；仅佣金行有值）。 */
  orderCredits: number
  /** 入账返佣比例（基点，10000 = 100%；仅佣金行有值）。 */
  rateBps: number
  createdAt: number
}

export interface ReferralRecordPage {
  records: ReferralRecord[]
  total: number
  page: number
}