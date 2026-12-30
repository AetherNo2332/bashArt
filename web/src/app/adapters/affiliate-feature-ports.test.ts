import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type {
  AffiliateBonusPort,
  AffiliateOverviewReaderPort,
} from '@/capabilities/affiliate'
import { createAffiliateFeaturePorts } from './affiliate-feature-ports'

// 适配器经 window.location.origin 派生推广链接；测试进程内装配一个确定源的 happy-dom 窗口。
const dom = new Window({ url: 'http://localhost:5274/' })
const globalScope = globalThis as unknown as Record<string, unknown>
globalScope.window = dom

type Reader = AffiliateOverviewReaderPort & AffiliateBonusPort

const overviewWire = {
  code: 'promo',
  enabled: true,
  mode: 'all',
  rate_bps: 1000,
  bound_promoter: '',
  stats: {
    referred_count: 2,
    paid_invitee_count: 1,
    commission_count: 1,
    total_commission_microcredits: '1000000',
    recharge_amount_cents: 2000,
  },
}

const inviteesWire = {
  invitees: [
    {
      referred_user_id: 'u2',
      referred_name: 'a**',
      created_at: '2026-12-18T01:00:00Z',
      commission_count: 1,
      commission_microcredits: '500000',
    },
    {
      referred_user_id: 'u3',
      referred_name: '',
      created_at: '2026-12-18T02:00:00Z',
      commission_count: 0,
      commission_microcredits: 0,
    },
  ],
  total: 2,
  page: 1,
  page_size: 10,
}

const commissionsWire = {
  commissions: [
    {
      id: 'c1',
      referrer_user_id: 'u1',
      referred_user_id: 'u2',
      referred_name: 'b**',
      order_id: 'o1',
      order_credits_microcredits: '2000000',
      rate_bps: 1000,
      amount_microcredits: '100000',
      recharge_cents: 2000,
      reference_key: 'rk1',
      created_at: '2026-12-18T03:00:00Z',
    },
  ],
  total: 1,
  page: 1,
  page_size: 10,
}

const bonusWire = {
  signup_granted: true,
  checkin_claimed: false,
  checkin_today: false,
  signup_bonus_microcredits: '1000000',
  checkin_bonus_microcredits: '500000',
}

const grantWire = {
  granted: true,
  already_claimed: false,
  amount_microcredits: '500000',
  checkin_date: '2026-12-24',
}

function makePorts(reader: unknown) {
  return createAffiliateFeaturePorts(reader as Reader)
}

describe('affiliate 能力包 → 推广中心域端口翻译', () => {
  test('概览投影：link 按当前源派生为注册路由，微积分→积分、本金保留分、比例按基点换算', async () => {
    const ports = makePorts({ overview: async () => overviewWire })
    const overview = await ports.getReferralOverview()
    expect(overview).not.toBeNull()
    expect(overview?.code).toBe('promo')
    expect(overview?.link).toBe('http://localhost:5274/register?ref=promo')
    expect(overview?.commissionRate).toBe(10)
    expect(overview?.stats).toEqual({
      registered: 2,
      paidUsers: 1,
      rechargeAmount: 2000,
      commissionCredits: 1,
    })
  })

  test('概览推广码为空：link 回落空串，不拼出空 ref 链接', async () => {
    const emptyCodeWire = { ...overviewWire, code: '' }
    const ports = makePorts({ overview: async () => emptyCodeWire })
    const overview = await ports.getReferralOverview()
    expect(overview).not.toBeNull()
    expect(overview?.code).toBe('')
    expect(overview?.link).toBe('')
  })

  test('邀请记录：掩码名透传，空名回退用户 ID，本金 / 订单积分 / 比例归零', async () => {
    const ports = makePorts({ invitees: async () => inviteesWire })
    const page = await ports.getReferralRecords('invite', 1)
    expect(page.records).toEqual([
      {
        id: 'u2',
        kind: 'invite',
        description: 'u2',
        referredName: 'a**',
        amount: 0.5,
        rechargeCents: 0,
        orderCredits: 0,
        rateBps: 0,
        createdAt: Date.parse('2026-12-18T01:00:00Z'),
      },
      {
        id: 'u3',
        kind: 'invite',
        description: 'u3',
        referredName: 'u3',
        amount: 0,
        rechargeCents: 0,
        orderCredits: 0,
        rateBps: 0,
        createdAt: Date.parse('2026-12-18T02:00:00Z'),
      },
    ])
  })

  test('佣金记录：掩码名 / 本金分 / 订单积分 / 比例基点原样投影，描述取 reference_key', async () => {
    const ports = makePorts({ ownCommissions: async () => commissionsWire })
    const page = await ports.getReferralRecords('commission', 1)
    expect(page.records[0]).toEqual({
      id: 'c1',
      kind: 'commission',
      description: 'rk1',
      referredName: 'b**',
      amount: 0.1,
      rechargeCents: 2000,
      orderCredits: 2,
      rateBps: 1000,
      createdAt: Date.parse('2026-12-18T03:00:00Z'),
    })
  })

  test('奖励状态：赠送微积分换算为积分，布尔标志原样透传', async () => {
    const ports = makePorts({ bonusStatus: async () => bonusWire })
    const bonus = await ports.getBonusStatus()
    expect(bonus).toEqual({
      signupGranted: true,
      checkinClaimed: false,
      checkinToday: false,
      signupBonusCredits: 1,
      checkinBonusCredits: 0.5,
    })
  })

  test('签到成功：回执幂等标志与到账积分投影', async () => {
    const ports = makePorts({ checkin: async () => grantWire })
    const result = await ports.checkin()
    expect(result).toEqual({
      ok: true,
      result: { granted: true, alreadyClaimed: false, amountCredits: 0.5, checkinDate: '2026-12-24' },
    })
  })

  test('签到失败：分类化 kind 与 message 归一，不伪造成功回执', async () => {
    const ports = makePorts({
      checkin: async () => {
        throw { kind: 'forbidden', message: 'denied' }
      },
    })
    const result = await ports.checkin()
    expect(result).toEqual({ ok: false, kind: 'forbidden', message: 'denied' })
  })

  test('读轴抛错：概览落 null、记录落空页、奖励落 null，不造假数据', async () => {
    const failing = {
      overview: async () => {
        throw new Error('boom')
      },
      invitees: async () => {
        throw new Error('boom')
      },
      ownCommissions: async () => {
        throw new Error('boom')
      },
      bonusStatus: async () => {
        throw new Error('boom')
      },
    } as unknown as Reader
    const ports = createAffiliateFeaturePorts(failing)
    await expect(ports.getReferralOverview()).resolves.toBeNull()
    await expect(ports.getReferralRecords('invite', 1)).resolves.toEqual({
      records: [],
      total: 0,
      page: 1,
    })
    await expect(ports.getBonusStatus()).resolves.toBeNull()
  })
})
