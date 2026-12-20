import { describe, expect, test } from 'bun:test'
import type { FetchLike } from '@/foundation/http'
import { createPaymentAdapter, type PaymentAdapter } from './adapter'
import type { PaymentError, PaymentErrorCode } from './contracts'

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

function csvResponse(body: string): Response {
  return new Response(body, { headers: { 'Content-Type': 'text/csv; charset=utf-8' } })
}

function makeAdapter(fetchImpl: FetchLike, baseUrl = ''): PaymentAdapter {
  return createPaymentAdapter({ baseUrl, fetchImpl })
}

const ORDER_ROW = {
  ID: 'order-1',
  UserID: 'u1',
  ProductID: 'credits-100',
  Provider: 'testpay',
  ProviderOrderID: 'po-1',
  TradeNo: 'trade-1',
  AmountCents: 1000,
  PaidCents: 1000,
  Currency: 'CNY',
  Status: 'paid',
  CreditedMicrocredits: 100000000,
  StockReserved: false,
  IdempotencyKey: 'idem-1',
  PayURL: '',
  CreatedAt: '2026-12-18T00:00:00Z',
  UpdatedAt: '2026-12-18T00:01:00Z',
  PaidAt: '2026-12-18T00:01:00Z',
  CreditedAt: '2026-12-18T00:02:00Z',
}

describe('capabilities/payment adapter', () => {
  test('listOrders 编码筛选 / 分页参数并解码 PascalCase 订单页', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, { Orders: [ORDER_ROW], Total: 1, Page: 2, PageSize: 10 }),
    )
    const adapter = makeAdapter(fetchImpl)

    const page = await adapter.listOrders({
      status: 'paid',
      keyword: 'k1',
      provider: 'testpay',
      time_field: 'credited',
      from: '2026-12-01',
      to: '2026-12-18',
      page: 2,
      page_size: 10,
    })

    expect(page.Total).toBe(1)
    expect(page.Page).toBe(2)
    expect(page.PageSize).toBe(10)
    expect(page.Orders?.[0]?.ID).toBe('order-1')
    expect(calls[0]?.input).toBe(
      '/payment/admin/orders?status=paid&keyword=k1&provider=testpay&time_field=credited&from=2026-12-01&to=2026-12-18&page=2&page_size=10',
    )
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
  })

  test('listOrders 空查询省略参数；空值字段不下发', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, { Orders: [], Total: 0, Page: 0, PageSize: 0 }),
    )
    const adapter = makeAdapter(fetchImpl)

    await adapter.listOrders({ status: '', keyword: undefined, page: 1 })
    expect(calls[0]?.input).toBe('/payment/admin/orders?page=1')
  })

  test('listReconciliations 打 /payment/admin/reconciliations 并解码批次页', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, {
        Runs: [{ ID: 'run-1', Day: '2026-12-17', Status: 'done', Checked: 3, Mismatched: 0, CreatedAt: '2026-12-18T00:00:00Z' }],
        Total: 1,
        Page: 1,
        PageSize: 5,
      }),
    )
    const adapter = makeAdapter(fetchImpl)

    const page = await adapter.listReconciliations({ status: 'done', page: 1, page_size: 5 })

    expect(page.Runs?.[0]?.ID).toBe('run-1')
    expect(page.Total).toBe(1)
    expect(calls[0]?.input).toBe('/payment/admin/reconciliations?status=done&page=1&page_size=5')
  })

  test('listReconciliationItems 携带 runId 路径段与 result 筛选', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, {
        Items: [{ ID: 'item-1', RunID: 'run-1', PaymentOrderID: 'order-1', Kind: 'matched', Detail: '', CreatedAt: '2026-12-18T00:00:00Z' }],
        Total: 1,
        Page: 1,
        PageSize: 5,
      }),
    )
    const adapter = makeAdapter(fetchImpl)

    const page = await adapter.listReconciliationItems('run-1', { result: 'matched', page: 1, page_size: 5 })

    expect(page.Items?.[0]?.ID).toBe('item-1')
    expect(calls[0]?.input).toBe('/payment/admin/reconciliations/run-1/items?result=matched&page=1&page_size=5')
  })

  test('exportCsv 以 GET /payment/admin/reconciliations/export?day= 拉取 CSV，credentials include，回包封成 text/csv Blob', async () => {
    const { fetchImpl, calls } = fakeFetch(() => csvResponse('day,order,status\n2026-12-18,o1,paid\n'))
    const adapter = makeAdapter(fetchImpl)

    const blob = await adapter.exportCsv('2026-12-18')
    expect(blob.type).toBe('text/csv; charset=utf-8')
    expect(await blob.text()).toBe('day,order,status\n2026-12-18,o1,paid\n')

    expect(calls[0]?.input).toBe('/payment/admin/reconciliations/export?day=2026-12-18')
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
  })

  test('AbortSignal 透传；baseUrl 拼接端点', async () => {
    const { fetchImpl, calls } = fakeFetch(() => csvResponse('a,b\n'))
    const adapter = makeAdapter(fetchImpl, '/api')
    const controller = new AbortController()

    await adapter.exportCsv('2026-12-18', controller.signal)
    expect(calls[0]?.input).toBe('/api/payment/admin/reconciliations/export?day=2026-12-18')
    expect(calls[0]?.init.signal).toBe(controller.signal)
  })

  test('exportOrdersCsv 复用订单筛选并剔除分页，打 /payment/admin/orders/export.csv', async () => {
    const { fetchImpl, calls } = fakeFetch(() => csvResponse('id,user,status\norder-1,u1,paid\n'))
    const adapter = makeAdapter(fetchImpl)

    const blob = await adapter.exportOrdersCsv({ status: 'paid', page: 1, page_size: 20 })
    expect(blob.type).toBe('text/csv; charset=utf-8')
    expect(calls[0]?.input).toBe('/payment/admin/orders/export.csv?status=paid')
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
  })

  test('exportReconciliationsCsv 复用批次筛选并剔除分页，打 /payment/admin/reconciliations/export.csv', async () => {
    const { fetchImpl, calls } = fakeFetch(() => csvResponse('day,checked\n2026-12-18,3\n'))
    const adapter = makeAdapter(fetchImpl)

    await adapter.exportReconciliationsCsv({ status: 'done', from: '2026-12-01', page: 2 })
    expect(calls[0]?.input).toBe('/payment/admin/reconciliations/export.csv?status=done&from=2026-12-01')
  })

  test('exportItemsCsv 按路径传 run_id 与 result 筛选，打 /payment/admin/reconciliations/{run_id}/items/export.csv', async () => {
    const { fetchImpl, calls } = fakeFetch(() => csvResponse('kind,detail\nmatched,\n'))
    const adapter = makeAdapter(fetchImpl)

    await adapter.exportItemsCsv('run-1', { result: 'matched', page: 1 })
    expect(calls[0]?.input).toBe('/payment/admin/reconciliations/run-1/items/export.csv?result=matched')
  })

  test('错误 code → 分类 kind 映射，保留 status 与原始 code', async () => {
    const cases: Array<[number, string, PaymentErrorCode]> = [
      [400, 'payment.query', 'invalid'],
      [400, 'payment.day', 'invalid'],
      [403, 'payment.forbidden', 'forbidden'],
      [404, 'payment.route', 'route'],
      [405, 'payment.method', 'method'],
      [409, 'payment.illegal_transition', 'conflict'],
      [429, 'payment.limit_exceeded', 'too_many_requests'],
      [502, 'payment.provider_unavailable', 'unavailable'],
      [503, 'payment.unavailable', 'unavailable'],
    ]
    for (const [status, code, kind] of cases) {
      const { fetchImpl } = fakeFetch(() => jsonResponse(status, { code, message: 'm' }))
      const adapter = makeAdapter(fetchImpl)
      await expect(adapter.listOrders()).rejects.toMatchObject({
        kind,
        status,
        code,
      } satisfies Partial<PaymentError>)
    }
  })

  test('未知错误码归 unknown，原始 code 保留', async () => {
    const { fetchImpl } = fakeFetch(() => jsonResponse(500, { code: 'payment.error', message: 'boom' }))
    const adapter = makeAdapter(fetchImpl)
    await expect(adapter.listOrders()).rejects.toMatchObject({
      kind: 'unknown',
      status: 500,
      code: 'payment.error',
    })
  })

  test('abort 与网络失败分别保留语义', async () => {
    const aborted = fakeFetch(() => {
      throw new DOMException('aborted', 'AbortError')
    })
    const abortedAdapter = makeAdapter(aborted.fetchImpl)
    await expect(abortedAdapter.exportCsv('2026-12-18')).rejects.toMatchObject({
      kind: 'aborted',
      status: 0,
      code: '',
    })

    const offline = fakeFetch(() => {
      throw new Error('network down')
    })
    const offlineAdapter = makeAdapter(offline.fetchImpl)
    await expect(offlineAdapter.exportCsv('2026-12-18')).rejects.toMatchObject({
      kind: 'network',
      status: 0,
      code: '',
    })
  })
})
