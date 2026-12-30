/**
 * 推广 / 返佣轴的纯投影（wire DTO ↔ admin 域视图，无 IO、无 React、无译文本体）。
 *
 * 口径对齐后端 `capability/affiliate/api`：
 * - 佣金行：`order_credits_microcredits` / `rate_bps` 为写入时快照，`recharge_cents` 为读时本金投影（不落 affiliate 账本列）；
 * - 名称由后端 identity 目录端口脱敏后下发，前端不造掩码；缺省回退用户 ID，不伪造空名；
 * - 金额单位微积分 / 分，视图层只做展示换算，不在此重算单价或账本。
 *
 * wire 形状唯一真源在 affiliate 能力包（后端声明生成物派生）：本文件只以 type 别名转发，
 * 不再手写字段清单（G31：feature 侧只 type 引用能力包，不 import 实现值）。
 */

import type {
  AffiliateAdminPromoterWire as CapabilityAdminPromoterWire,
  AffiliateBonusPolicySnapshotWire as CapabilityBonusPolicySnapshotWire,
  AffiliateBonusPolicyWire as CapabilityBonusPolicyWire,
  AffiliateCommissionRecord as CapabilityCommissionRecord,
  AffiliateEligibilityView as CapabilityEligibilityView,
  AffiliateReferralStats as CapabilityReferralStats,
} from '@/capabilities/affiliate'
import type {
  AdminAffiliateBonusPolicy,
  AdminAffiliateBonusPolicySnapshot,
  AdminAffiliateEligibility,
  AdminPromoterView,
  AdminRow,
} from './types'

/** 后端佣金行 wire（转发自能力包 `AffiliateCommissionRecord`）。 */
export type AffiliateCommissionRecordWire = CapabilityCommissionRecord

/** 后端推广人聚合统计 wire（转发自能力包 `AffiliateReferralStats`）。 */
export type AffiliateReferralStatsWire = CapabilityReferralStats

/** 后端管理端推广人投影 wire（转发自能力包 `AffiliateAdminPromoterWire`）。 */
export type AffiliateAdminPromoterWire = CapabilityAdminPromoterWire

/** 后端资格判定 wire（转发自能力包 `AffiliateEligibilityView`）。 */
export type AffiliateEligibilityWire = CapabilityEligibilityView

/** 后端赠送策略 wire（转发自能力包 `AffiliateBonusPolicyWire`）。 */
export type AffiliateBonusPolicyWire = CapabilityBonusPolicyWire

/** GET `/affiliate/admin/policy` 回执：策略文档 + CAS 修订号（转发自能力包 `AffiliateBonusPolicySnapshotWire`）。 */
export type AffiliateBonusPolicySnapshotWire = CapabilityBonusPolicySnapshotWire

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
