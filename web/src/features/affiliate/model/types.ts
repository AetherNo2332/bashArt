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
  /** 邀请充值金额。 */
  rechargeAmount: number
  /** 累计返佣积分。 */
  commissionCredits: number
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
  amount: number
  createdAt: number
}

export interface ReferralRecordPage {
  records: ReferralRecord[]
  total: number
  page: number
}