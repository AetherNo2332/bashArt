import { describe, expect, test } from 'bun:test'
import type { FetchLike } from '@/foundation/http'
import { createBillingAdapter, type BillingAdapter } from './adapter'
import type { BillingError, BillingErrorCode } from './contracts'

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

function makeAdapter(fetchImpl: FetchLike, baseUrl = ''): BillingAdapter {
  return createBillingAdapter({ baseUrl, fetchImpl })
}

describe('capabilities/billing adapter', () => {
  test('adminLedger 编码筛选 / 分页参数并解码 PascalCase 流水页', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, {
        Entries: [
          {
            ID: 'e1',
            UserID: 'u1',
            EntryType: 'admin_grant',
            AmountMicrocredits: 500,
            AvailableAfterMicrocredits: 500,
            ReservedAfterMicrocredits: 0,
            AvailableDeltaMicrocredits: 500,
            ReservedDeltaMicrocredits: 0,
            ReferenceKey: 'admin_grant:e1',
            OrderID: '',
            ActorUserID: 'admin-1',
            Memo: 'top up',
            CreatedAt: '2026-12-18T00:00:00Z',
          },
        ],
        Total: 1,
        Page: 2,
        PageSize: 10,
      }),
    )
    const adapter = makeAdapter(fetchImpl)

    const page = await adapter.adminLedger({
      user_id: 'u1',
      entry_type: 'income',
      from: '2026-12-01',
      to: '2026-12-18',
      page: 2,
      page_size: 10,
    })

    expect(page.Total).toBe(1)
    expect(page.Page).toBe(2)
    expect(page.PageSize).toBe(10)
    expect(page.Entries?.[0]?.ID).toBe('e1')
    expect(calls[0]?.input).toBe(
      '/billing/admin/ledger?user_id=u1&entry_type=income&from=2026-12-01&to=2026-12-18&page=2&page_size=10',
    )
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
  })

  test('redeemBatches 打 /billing/admin/redeem-batches 并解码批次页', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, {
        Batches: [
          { ID: 'b1', CreatedBy: 'admin-1', Count: 2, RedeemedCount: 1, Status: 'active', Microcredits: 500, Note: 'campaign', CreatedAt: '2026-12-18T00:00:00Z', Codes: null },
        ],
        Total: 1,
        Page: 1,
        PageSize: 5,
      }),
    )
    const adapter = makeAdapter(fetchImpl)

    const page = await adapter.redeemBatches({ status: 'active', page: 1, page_size: 5 })

    expect(page.Batches?.[0]?.ID).toBe('b1')
    expect(page.Total).toBe(1)
    expect(calls[0]?.input).toBe('/billing/admin/redeem-batches?status=active&page=1&page_size=5')
  })

  test('redeemCodes 携带 batchId 路径段与 status 筛选', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, {
        Codes: [
          { ID: 'c1', BatchID: 'b1', Code: 'abc', AmountMicrocredits: 500, Status: 'unredeemed', RedeemedBy: '', RedeemedAt: '', CreatedAt: '2026-12-18T00:00:00Z' },
        ],
        Total: 1,
        Page: 1,
        PageSize: 5,
      }),
    )
    const adapter = makeAdapter(fetchImpl)

    const page = await adapter.redeemCodes('b1', { status: 'unredeemed', page: 1, page_size: 5 })

    expect(page.Codes?.[0]?.ID).toBe('c1')
    expect(calls[0]?.input).toBe('/billing/admin/redeem-batches/b1/codes?status=unredeemed&page=1&page_size=5')
  })

  test('AbortSignal 透传；baseUrl 拼接端点', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, { Entries: [], Total: 0, Page: 0, PageSize: 0 }),
    )
    const adapter = makeAdapter(fetchImpl, '/api')
    const controller = new AbortController()

    await adapter.adminLedger({}, controller.signal)
    expect(calls[0]?.input).toBe('/api/billing/admin/ledger')
    expect(calls[0]?.init.signal).toBe(controller.signal)
  })

  test('错误 code → 分类 kind 映射，保留 status 与原始 code', async () => {
    const cases: Array<[number, string, BillingErrorCode]> = [
      [400, 'billing.invalid_request', 'invalid'],
      [403, 'billing.forbidden', 'forbidden'],
      [404, 'billing.route', 'route'],
      [405, 'billing.method', 'method'],
      [409, 'billing.illegal_transition', 'conflict'],
      [429, 'billing.limit_exceeded', 'too_many_requests'],
      [402, 'billing.insufficient_credits', 'payment_required'],
      [503, 'billing.unavailable', 'unavailable'],
    ]
    for (const [status, code, kind] of cases) {
      const { fetchImpl } = fakeFetch(() => jsonResponse(status, { code, message: 'm' }))
      const adapter = makeAdapter(fetchImpl)
      await expect(adapter.adminLedger()).rejects.toMatchObject({
        kind,
        status,
        code,
      } satisfies Partial<BillingError>)
    }
  })

  test('未知错误码归 unknown，原始 code 保留', async () => {
    const { fetchImpl } = fakeFetch(() => jsonResponse(500, { code: 'billing.error', message: 'boom' }))
    const adapter = makeAdapter(fetchImpl)
    await expect(adapter.redeemBatches()).rejects.toMatchObject({
      kind: 'unknown',
      status: 500,
      code: 'billing.error',
    })
  })

  test('abort 与网络失败分别保留语义', async () => {
    const aborted = fakeFetch(() => {
      throw new DOMException('aborted', 'AbortError')
    })
    const abortedAdapter = makeAdapter(aborted.fetchImpl)
    await expect(abortedAdapter.adminLedger()).rejects.toMatchObject({
      kind: 'aborted',
      status: 0,
      code: '',
    })

    const offline = fakeFetch(() => {
      throw new Error('network down')
    })
    const offlineAdapter = makeAdapter(offline.fetchImpl)
    await expect(offlineAdapter.adminLedger()).rejects.toMatchObject({
      kind: 'network',
      status: 0,
      code: '',
    })
  })
})
