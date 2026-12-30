import { describe, expect, test } from 'bun:test'
import {
  adminPromoterWireToView,
  bonusPolicyWireToSnapshot,
  commissionRecordToRow,
  eligibilityWireToView,
  type AffiliateAdminPromoterWire,
  type AffiliateBonusPolicySnapshotWire,
  type AffiliateCommissionRecordWire,
  type AffiliateEligibilityWire,
} from './affiliate'

/**
 * 推广 / 返佣轴纯投影往返测试：wire 七列映射、名称兜底、数字 coercion、本金聚合与资格判定视图。
 * 不接真实后端；投影只做字段搬运与分类化换算，不重算单价 / 账本。
 *
 * wire 形状转发自 affiliate 能力包生成物派生类型；坏值 / 缺省 fixture 越过生成物的非空口径，
 * 以 `as unknown as` 标注，所守不变量为：投影对 null / undefined / 坏字符串 / 空名不抛错并按兜底落。
 */

const COMMISSION_WIRE: AffiliateCommissionRecordWire = {
  id: 'c1',
  referrer_user_id: 'u1',
  referred_user_id: 'u2',
  referrer_name: 'Alice',
  referred_name: 'Bob',
  order_id: 'o-9',
  order_credits_microcredits: '5000000',
  rate_bps: 300,
  amount_microcredits: '1500000',
  recharge_cents: 8800,
  reference_key: 'ref-9',
  created_at: '2026-12-24T10:00:00Z',
}

describe('commissionRecordToRow 佣金七列投影', () => {
  test('七列齐全：推广人 / 被邀请人 / 到账积分 / 比例 / 返佣积分 / 充值金额 / 入账时间', () => {
    const row = commissionRecordToRow(COMMISSION_WIRE)
    expect(row).toEqual({
      referrerName: 'Alice',
      referredName: 'Bob',
      orderCredits: 5_000_000,
      rate: 300,
      amount: 1_500_000,
      rechargeCents: 8_800,
      time: '2026-12-24T10:00:00Z',
    })
  })

  test('名称为空时回退用户 ID，不伪造空名；缺省 / 坏值数字按 0', () => {
    const row = commissionRecordToRow({
      ...COMMISSION_WIRE,
      referrer_name: '',
      referred_name: null,
      order_credits_microcredits: 'not-a-number',
      amount_microcredits: undefined,
      recharge_cents: null,
    })
    expect(row.referrerName).toBe('u1')
    expect(row.referredName).toBe('u2')
    expect(row.orderCredits).toBe(0)
    expect(row.amount).toBe(0)
    expect(row.rechargeCents).toBe(0)
  })

  test('order_id / reference_key 有意丢弃，不进后台七列', () => {
    const row = commissionRecordToRow(COMMISSION_WIRE)
    expect(Object.keys(row).sort()).toEqual(
      ['amount', 'orderCredits', 'rate', 'rechargeCents', 'referredName', 'referrerName', 'time'].sort(),
    )
  })
})

describe('adminPromoterWireToView 推广人投影', () => {
  test('本金聚合 recharge_amount_cents 透传到视图，其余统计原样搬运', () => {
    const wire: AffiliateAdminPromoterWire = {
      user_id: 'u1',
      code: 'PROMO-1',
      rate_bps: 250,
      enabled: true,
      mode: 'assigned',
      stats: {
        referred_count: 12,
        paid_invitee_count: 4,
        commission_count: 3,
        total_commission_microcredits: '900000',
        recharge_amount_cents: 12_600,
      },
    }
    const view = adminPromoterWireToView(wire)
    expect(view).toEqual({
      code: 'PROMO-1',
      rateBps: 250,
      enabled: true,
      mode: 'assigned',
      referredCount: 12,
      paidInviteeCount: 4,
      commissionCount: 3,
      totalCommissionMicrocredits: 900_000,
      rechargeAmountCents: 12_600,
    })
  })

  test('缺省布尔按 false，比例 / 统计坏值按 0 落，空模式原样保留', () => {
    const wire = {
      user_id: 'u2',
      code: 'PROMO-2',
      rate_bps: 'not-a-number',
      enabled: null,
      mode: '',
      stats: {
        referred_count: 'bad',
        paid_invitee_count: null,
        commission_count: undefined,
        total_commission_microcredits: null,
        recharge_amount_cents: 'oops',
      },
    } as unknown as AffiliateAdminPromoterWire
    expect(adminPromoterWireToView(wire)).toEqual({
      code: 'PROMO-2',
      rateBps: 0,
      enabled: false,
      mode: '',
      referredCount: 0,
      paidInviteeCount: 0,
      commissionCount: 0,
      totalCommissionMicrocredits: 0,
      rechargeAmountCents: 0,
    })
  })
})

describe('eligibilityWireToView 资格判定投影', () => {
  test('available / enabled 归一为布尔，mode 与 rateBps 原样保留', () => {
    const wire: AffiliateEligibilityWire = {
      available: true,
      enabled: false,
      mode: 'all',
      rate_bps: 200,
    }
    expect(eligibilityWireToView(wire)).toEqual({
      available: true,
      enabled: false,
      mode: 'all',
      rateBps: 200,
    })
  })

  test('缺省布尔按 false，非数字 / 空比例按 0', () => {
    const wire = {
      available: null,
      enabled: null,
      mode: '',
      rate_bps: 'not-a-number',
    } as unknown as AffiliateEligibilityWire
    expect(eligibilityWireToView(wire)).toEqual({
      available: false,
      enabled: false,
      mode: '',
      rateBps: 0,
    })
  })
})

describe('bonusPolicyWireToSnapshot 赠送策略投影', () => {
  test('策略两档微积分 + revision 搬运；缺字段按 0（关闭该赠送）', () => {
    const wire: AffiliateBonusPolicySnapshotWire = {
      policy: { signup_bonus_microcredits: 200_000, checkin_bonus_microcredits: 0 },
      revision: 7,
    }
    expect(bonusPolicyWireToSnapshot(wire)).toEqual({
      policy: { signupBonusMicrocredits: 200_000, checkinBonusMicrocredits: 0 },
      revision: 7,
    })
  })

  test('坏值 / 缺行不抛错，按 0 落', () => {
    const snapshot = bonusPolicyWireToSnapshot({
      policy: { signup_bonus_microcredits: null, checkin_bonus_microcredits: null },
      revision: null,
    })
    expect(snapshot).toEqual({
      policy: { signupBonusMicrocredits: 0, checkinBonusMicrocredits: 0 },
      revision: 0,
    })
  })
})
