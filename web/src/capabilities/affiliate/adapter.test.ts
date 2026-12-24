import { describe, expect, test } from 'bun:test'
import type { FetchLike } from '@/foundation/http'
import { createAffiliateAdapter, type AffiliateAdapter } from './adapter'

interface Call {
  input: string
  init: RequestInit
}

function fakeFetch(handler: (input: string, init: RequestInit) => Response) {
  const calls: Call[] = []
  const fetchImpl = (async (input: string, init: RequestInit) => {
    calls.push({ input, init })
    return handler(input, init)
  }) as unknown as FetchLike
  return { fetchImpl, calls }
}

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

function makeAdapter(fetchImpl: FetchLike, baseUrl = ''): AffiliateAdapter {
  return createAffiliateAdapter({ baseUrl, fetchImpl })
}

describe('capabilities/affiliate adapter', () => {
  test('overview 打 /affiliate/overview 并解码概览聚合', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, {
        code: 'promo',
        enabled: true,
        mode: 'all',
        rate_bps: 1000,
        bound_promoter: '',
        stats: {
          referred_count: 2,
          paid_invitee_count: 1,
          commission_count: 1,
          total_commission_microcredits: 75,
        },
      }),
    )
    const adapter = makeAdapter(fetchImpl)

    const overview = await adapter.overview()
    expect(overview.code).toBe('promo')
    expect(overview.stats.referred_count).toBe(2)
    expect(calls[0]?.input).toBe('/affiliate/overview')
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
  })

  test('invitees 编码分页参数并解码被邀请人页', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, {
        invitees: [
          { referred_user_id: 'u1', referred_name: 'a**', created_at: '2026-12-18T01:00:00Z',
            commission_count: 1, commission_microcredits: 75 },
        ],
        total: 1, page: 1, page_size: 10,
      }),
    )
    const adapter = makeAdapter(fetchImpl)

    const page = await adapter.invitees({ page: 1, page_size: 10 })
    expect(page.invitees?.[0]?.referred_user_id).toBe('u1')
    expect(calls[0]?.input).toBe('/affiliate/invitees?page=1&page_size=10')
  })

  test('adminPromoter 打 /affiliate/admin/promoters/:userId，userId 经 encodeURIComponent 编码', async () => {
    const body = {
      user_id: 'u/1?x=2&y=3',
      code: 'PROMO',
      rate_bps: 1500,
      enabled: true,
      mode: 'all',
      stats: {
        referred_count: 7,
        paid_invitee_count: 3,
        commission_count: 5,
        total_commission_microcredits: '123456',
        recharge_amount_cents: 32100,
      },
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, body))
    const adapter = makeAdapter(fetchImpl)

    const promoter = await adapter.adminPromoter('u/1?x=2&y=3')
    expect(promoter).toEqual(body)
    expect(calls[0]?.input).toBe('/affiliate/admin/promoters/u%2F1%3Fx%3D2%26y%3D3')
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
  })

  test('adminPromoter 失败走 wrap 归一化：403 forbidden 与 404 not_found 分类保留', async () => {
    const forbidden = fakeFetch(() =>
      jsonResponse(403, { code: 'affiliate.forbidden', message: 'denied' }),
    )
    await expect(makeAdapter(forbidden.fetchImpl).adminPromoter('u1')).rejects.toMatchObject({
      kind: 'forbidden',
      status: 403,
      code: 'affiliate.forbidden',
      message: 'denied',
    })

    const missing = fakeFetch(() =>
      jsonResponse(404, { code: 'affiliate.not_found', message: 'missing' }),
    )
    await expect(makeAdapter(missing.fetchImpl).adminPromoter('u1')).rejects.toMatchObject({
      kind: 'not_found',
      status: 404,
      code: 'affiliate.not_found',
    })
  })

  test('adminPromoter 网络失败 / abort 归一为 network / aborted', async () => {
    const network = fakeFetch(() => Promise.reject(new Error('socket closed')) as never)
    await expect(makeAdapter(network.fetchImpl).adminPromoter('u1')).rejects.toMatchObject({
      kind: 'network',
      status: 0,
      code: '',
    })

    const aborted = fakeFetch(() => {
      const err = new Error('cancelled')
      err.name = 'AbortError'
      return Promise.reject(err) as never
    })
    await expect(makeAdapter(aborted.fetchImpl).adminPromoter('u1')).rejects.toMatchObject({
      kind: 'aborted',
      status: 0,
      code: '',
    })
  })

  test('ownCommissions 打 /affiliate/commissions 解码本人返佣记录页', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, {
        commissions: [
          { id: 'c1', referrer_user_id: 'u1', referred_user_id: 'u2', referred_name: 'a**',
            order_id: 'o1', order_credits_microcredits: 100, rate_bps: 1000,
            amount_microcredits: 75, recharge_cents: 2000, reference_key: 'referral_commission:o1',
            created_at: '2026-12-18T03:00:00Z' },
        ],
        total: 1, page: 1, page_size: 10,
      }),
    )
    const adapter = makeAdapter(fetchImpl)

    const page = await adapter.ownCommissions({ page: 1, page_size: 10 })
    expect(page.commissions?.[0]?.id).toBe('c1')
    expect(page.commissions?.[0]?.referred_name).toBe('a**')
    expect(page.commissions?.[0]?.recharge_cents).toBe(2000)
    expect(calls[0]?.input).toBe('/affiliate/commissions?page=1&page_size=10')
  })

  test('bonusStatus 打 /affiliate/bonus 解码奖励状态', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, {
        signup_granted: true,
        checkin_claimed: false,
        checkin_today: false,
        signup_bonus_microcredits: 1000000,
        checkin_bonus_microcredits: 500000,
      }),
    )
    const adapter = makeAdapter(fetchImpl)

    const status = await adapter.bonusStatus()
    expect(status.signup_granted).toBe(true)
    expect(status.checkin_bonus_microcredits).toBe(500000)
    expect(calls[0]?.input).toBe('/affiliate/bonus')
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
  })

  test('checkin 发 POST /affiliate/checkin，同日幂等回执原样解码', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, {
        granted: true,
        already_claimed: false,
        amount_microcredits: 500000,
        checkin_date: '2026-12-24',
      }),
    )
    const adapter = makeAdapter(fetchImpl)

    const grant = await adapter.checkin()
    expect(grant.already_claimed).toBe(false)
    expect(grant.checkin_date).toBe('2026-12-24')
    expect(calls[0]?.input).toBe('/affiliate/checkin')
    expect(calls[0]?.init.method).toBe('POST')
    expect(calls[0]?.init.credentials).toBe('include')
  })

  test('eligibility 打 /affiliate/eligibility 解码资格判定', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, { available: true, enabled: true, mode: 'all', rate_bps: 1000 }),
    )
    const adapter = makeAdapter(fetchImpl)

    const view = await adapter.eligibility()
    expect(view.available).toBe(true)
    expect(view.mode).toBe('all')
    expect(calls[0]?.input).toBe('/affiliate/eligibility')
  })
})
