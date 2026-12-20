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
          { referred_user_id: 'u1', created_at: '2026-12-18T01:00:00Z',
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

  test('ownCommissions 打 /affiliate/commissions 解码本人返佣记录页', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, {
        commissions: [
          { id: 'c1', referrer_user_id: 'u1', referred_user_id: 'u2', order_id: 'o1',
            amount_microcredits: 75, reference_key: 'referral_commission:o1',
            created_at: '2026-12-18T03:00:00Z' },
        ],
        total: 1, page: 1, page_size: 10,
      }),
    )
    const adapter = makeAdapter(fetchImpl)

    const page = await adapter.ownCommissions({ page: 1, page_size: 10 })
    expect(page.commissions?.[0]?.id).toBe('c1')
    expect(calls[0]?.input).toBe('/affiliate/commissions?page=1&page_size=10')
  })
})
