/**
 * 推广 / 返佣轴的纯投影（wire DTO ↔ admin 域视图，无 IO、无 React、无译文本体）。
 *
 * 口径对齐后端 `capability/affiliate/api`：
 * - 佣金行：`order_credits_microcredits` / `rate_bps` 为写入时快照，`recharge_cents` 为读时本金投影（不落 affiliate 账本列）；
 * - 名称由后端 identity 目录端口脱敏后下发，前端不造掩码；缺省回退用户 ID，不伪造空名；
 * - 金额单位微积分 / 分，视图层只做展示换算，不在此重算单价或账本。
 */

import type {
  AdminAffiliateBonusPolicy,
  AdminAffiliateBonusPolicySnapshot,
  AdminAffiliateEligibility,
  AdminPromoterView,
  AdminRow,
} from './types'

/** 后端佣金行 wire（`api.CommissionRecord`，snake_case JSON 标签）。 */
export interface AffiliateCommissionRecordWire {
  id: string
  referrer_user_id: string
  referred_user_id: string
  referrer_name: string | null | undefined
  referred_name: string | null | undefined
  order_id: string
  order_credits_microcredits: number | string | null | undefined
  rate_bps: number | null | undefined
  amount_microcredits: number | string | null | undefined
  recharge_cents: number | null | undefined
  reference_key: string
  created_at: string
}

/** 后端推广人聚合统计 wire（`api.ReferralStats`）。 */
export interface AffiliateReferralStatsWire {
  referred_count: number | null | undefined
  paid_invitee_count: number | null | undefined
  commission_count: number | null | undefined
  total_commission_microcredits: number | string | null | undefined
  recharge_amount_cents: number | null | undefined
}

/** 后端管理端推广人投影 wire（`api.AdminPromoterSummary`）。 */
export interface AffiliateAdminPromoterWire {
  user_id: string
  code: string
  rate_bps: number | null | undefined
  enabled: boolean | null | undefined
  mode: string
  stats: AffiliateReferralStatsWire
}

/** 后端资格判定 wire（`api.EligibilityView`）。 */
export interface AffiliateEligibilityWire {
  available: boolean | null | undefined
  enabled: boolean | null | undefined
  mode: string
  rate_bps: number | null | undefined
}

/** 后端赠送策略 wire（`api.BonusPolicy`）。 */
export interface AffiliateBonusPolicyWire {
  signup_bonus_microcredits: number | null | undefined
  checkin_bonus_microcredits: number | null | undefined
}

/** GET `/affiliate/admin/policy` 回执：策略文档 + CAS 修订号。 */
export interface AffiliateBonusPolicySnapshotWire {
  policy: AffiliateBonusPolicyWire
  revision: number | null | undefined
}

function toFiniteNumber(value: number | string | null | undefined): number {
  if (typeof value === 'number') return Number.isFinite(value) ? value : 0
  if (typeof value === 'string') {
    const parsed = Number(value)
    return Number.isFinite(parsed) ? parsed : 0
  }
  return 0
}

function displayName(name: string | null | undefined, fallbackId: string): string {
  return typeof name === 'string' && name.trim() !== '' ? name : fallbackId
}

/**
 * 佣金行 → 列表行（七列：推广人 / 被邀请人 / 到账积分 / 比例 / 返佣积分 / 充值金额 / 入账时间）。
 * 丢弃 `order_id` / `reference_key`：不进后台七列展示（有意丢弃，非投影遗漏）。
 */
export function commissionRecordToRow(record: AffiliateCommissionRecordWire): AdminRow {
  return {
    referrerName: displayName(record.referrer_name, record.referrer_user_id),
    referredName: displayName(record.referred_name, record.referred_user_id),
    orderCredits: toFiniteNumber(record.order_credits_microcredits),
    rate: toFiniteNumber(record.rate_bps),
    amount: toFiniteNumber(record.amount_microcredits),
    rechargeCents: toFiniteNumber(record.recharge_cents),
    time: record.created_at,
  }
}

/** 管理端推广人投影 → 后台详情视图（含读时本金聚合 `rechargeAmountCents`）。 */
export function adminPromoterWireToView(wire: AffiliateAdminPromoterWire): AdminPromoterView {
  const stats = wire.stats
  return {
    code: wire.code,
    rateBps: toFiniteNumber(wire.rate_bps),
    enabled: wire.enabled === true,
    mode: wire.mode,
    referredCount: toFiniteNumber(stats.referred_count),
    paidInviteeCount: toFiniteNumber(stats.paid_invitee_count),
    commissionCount: toFiniteNumber(stats.commission_count),
    totalCommissionMicrocredits: toFiniteNumber(stats.total_commission_microcredits),
    rechargeAmountCents: toFiniteNumber(stats.recharge_amount_cents),
  }
}

/** 资格判定 wire → 视图；布尔 / 模式 / 比例原样保留，不在前端二次判断资格。 */
export function eligibilityWireToView(wire: AffiliateEligibilityWire): AdminAffiliateEligibility {
  return {
    available: wire.available === true,
    enabled: wire.enabled === true,
    mode: wire.mode,
    rateBps: toFiniteNumber(wire.rate_bps),
  }
}

/** 赠送策略 wire → 域视图；缺行 / 坏值按 0 落（后端 fail-closed 口径，0 = 关闭该赠送）。 */
export function bonusPolicyWireToSnapshot(
  wire: AffiliateBonusPolicySnapshotWire,
): AdminAffiliateBonusPolicySnapshot {
  const policy: AdminAffiliateBonusPolicy = {
    signupBonusMicrocredits: toFiniteNumber(wire.policy?.signup_bonus_microcredits),
    checkinBonusMicrocredits: toFiniteNumber(wire.policy?.checkin_bonus_microcredits),
  }
  return { policy, revision: toFiniteNumber(wire.revision) }
}
