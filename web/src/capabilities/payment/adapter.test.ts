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
  ProductName: '100 积分',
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
        Runs: [
          {
            ID: 'run-1',
            Day: '2026-12-17',
            Status: 'done',
            Checked: 3,
            Mismatched: 0,
            Provider: 'testpay',
            AttemptCount: 1,
            StartedAt: '2026-12-18T00:00:00Z',
            LeaseExpiresAt: '2026-12-18T00:10:00:00Z',
            FinishedAt: '2026-12-18T00:01:00Z',
            FailureCode: '',
            FailureSummary: '',
            CreatedAt: '2026-12-18T00:00:00Z',
          },
        ],
        Total: 1,
        Page: 1,
        PageSize: 5,
      }),
    )
    const adapter = makeAdapter(fetchImpl)

    const page = await adapter.listReconciliations({ status: 'done', page: 1, page_size: 5 })

    expect(page.Runs?.[0]?.ID).toBe('run-1')
    expect(page.Runs?.[0]?.AttemptCount).toBe(1)
    expect(page.Runs?.[0]?.StartedAt).toBe('2026-12-18T00:00:00Z')
    expect(page.Runs?.[0]?.LeaseExpiresAt).toBe('2026-12-18T00:10:00:00Z')
    expect(page.Runs?.[0]?.FinishedAt).toBe('2026-12-18T00:01:00Z')
    expect(page.Runs?.[0]?.FailureCode).toBe('')
    expect(page.Runs?.[0]?.FailureSummary).toBe('')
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

  test('AbortSignal 透传；baseUrl 拼接端点', async () => {
    const { fetchImpl, calls } = fakeFetch(() => csvResponse('a,b\n'))
    const adapter = makeAdapter(fetchImpl, '/api')
    const controller = new AbortController()

    await adapter.exportOrdersCsv({}, controller.signal)
    expect(calls[0]?.input).toBe('/api/payment/admin/orders/export.csv')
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
      [409, 'payment.version_conflict', 'conflict'],
      [409, 'payment.reconciliation_running', 'conflict'],
      [409, 'payment.reconciliation_fenced', 'conflict'],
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
    await expect(abortedAdapter.listOrders()).rejects.toMatchObject({
      kind: 'aborted',
      status: 0,
      code: '',
    })

    const offline = fakeFetch(() => {
      throw new Error('network down')
    })
    const offlineAdapter = makeAdapter(offline.fetchImpl)
    await expect(offlineAdapter.listOrders()).rejects.toMatchObject({
      kind: 'network',
      status: 0,
      code: '',
    })
  })

  test('runReconciliation POST JSON body {day} 到 /payment/admin/reconciliations 并解码回执', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, {
        Day: '2026-12-18',
        RunID: 'run-1',
        Checked: 5,
        Mismatched: 1,
        Provider: '',
        Items: ['mismatched|order-1|amount diff'],
      }),
    )
    const adapter = makeAdapter(fetchImpl, '/api')
    const controller = new AbortController()

    const report = await adapter.runReconciliation('2026-12-18', undefined, controller.signal)

    expect(report).toEqual({
      Day: '2026-12-18',
      RunID: 'run-1',
      Checked: 5,
      Mismatched: 1,
      Provider: '',
      Items: ['mismatched|order-1|amount diff'],
    })
    expect(calls[0]?.input).toBe('/api/payment/admin/reconciliations')
    expect(calls[0]?.init.method).toBe('POST')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.init.headers).toEqual({ 'Content-Type': 'application/json' })
    expect(calls[0]?.init.body).toBe('{"day":"2026-12-18"}')
    expect(calls[0]?.init.signal).toBe(controller.signal)
  })

  test('runReconciliation 空 Items 保留 wire null', async () => {
    const { fetchImpl } = fakeFetch(() =>
      jsonResponse(200, { Day: '2026-12-18', RunID: 'run-2', Checked: 0, Mismatched: 0, Provider: '', Items: null }),
    )
    const adapter = makeAdapter(fetchImpl)

    await expect(adapter.runReconciliation('2026-12-18')).resolves.toEqual({
      Day: '2026-12-18',
      RunID: 'run-2',
      Checked: 0,
      Mismatched: 0,
      Provider: '',
      Items: null,
    })
  })

  test('queryOrder POST 无 body 到 /orders/{id}/query，路径 id 编码并解码订单', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, ORDER_ROW))
    const adapter = makeAdapter(fetchImpl, '/api')
    const controller = new AbortController()

    const order = await adapter.queryOrder('order/1', controller.signal)

    expect(order.ID).toBe('order-1')
    expect(order.Status).toBe('paid')
    expect(calls[0]?.input).toBe('/api/payment/admin/orders/order%2F1/query')
    expect(calls[0]?.init.method).toBe('POST')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.init.body).toBeUndefined()
    expect(calls[0]?.init.signal).toBe(controller.signal)
  })

  test('closeOrder POST 无 body 到 /orders/{id}/close 并解码订单', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, { ...ORDER_ROW, Status: 'closed', PaidCents: 0, StockReserved: false }),
    )
    const adapter = makeAdapter(fetchImpl)

    const order = await adapter.closeOrder('order-1')

    expect(order.Status).toBe('closed')
    expect(order.StockReserved).toBe(false)
    expect(calls[0]?.input).toBe('/payment/admin/orders/order-1/close')
    expect(calls[0]?.init.method).toBe('POST')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.init.body).toBeUndefined()
  })

  test('管理写轴错误 code → 分类 kind，保留 status / code / message', async () => {
    const cases: Array<{
      call: (adapter: PaymentAdapter) => Promise<unknown>
      status: number
      code: string
      kind: PaymentErrorCode
    }> = [
      {
        call: (adapter) => adapter.runReconciliation('2026-12-18'),
        status: 400,
        code: 'payment.body',
        kind: 'invalid',
      },
      {
        call: (adapter) => adapter.runReconciliation('2026-12-18'),
        status: 403,
        code: 'payment.forbidden',
        kind: 'forbidden',
      },
      {
        call: (adapter) => adapter.runReconciliation('2026-12-18'),
        status: 409,
        code: 'payment.illegal_transition',
        kind: 'conflict',
      },
      {
        call: (adapter) => adapter.queryOrder('order-1'),
        status: 404,
        code: 'payment.not_found',
        kind: 'not_found',
      },
      {
        call: (adapter) => adapter.queryOrder('order-1'),
        status: 502,
        code: 'payment.provider_unavailable',
        kind: 'unavailable',
      },
      {
        call: (adapter) => adapter.closeOrder('order-1'),
        status: 409,
        code: 'payment.illegal_transition',
        kind: 'conflict',
      },
      {
        call: (adapter) => adapter.closeOrder('order-1'),
        status: 503,
        code: 'payment.unavailable',
        kind: 'unavailable',
      },
      {
        call: (adapter) => adapter.closeOrder('order-1'),
        status: 429,
        code: 'payment.limit_exceeded',
        kind: 'too_many_requests',
      },
    ]
    for (const entry of cases) {
      const { fetchImpl } = fakeFetch(() =>
        jsonResponse(entry.status, { code: entry.code, message: 'denied' }),
      )
      await expect(entry.call(makeAdapter(fetchImpl))).rejects.toMatchObject({
        kind: entry.kind,
        status: entry.status,
        code: entry.code,
        message: 'denied',
      } satisfies Partial<PaymentError>)
    }
  })

  test('管理写轴 abort / 网络失败保留分类语义', async () => {
    const aborted = fakeFetch(() => {
      throw new DOMException('aborted', 'AbortError')
    })
    await expect(makeAdapter(aborted.fetchImpl).runReconciliation('2026-12-18')).rejects.toMatchObject({
      kind: 'aborted',
      status: 0,
      code: '',
    })

    const offline = fakeFetch(() => {
      throw new Error('network down')
    })
    await expect(makeAdapter(offline.fetchImpl).queryOrder('order-1')).rejects.toMatchObject({
      kind: 'network',
      status: 0,
      code: '',
    })
  })
})

// ---------------------------------------------------------------------------
// P1a 管理面四轴窄测：目录 / 渠道写 / 设置 / 商品写
// ---------------------------------------------------------------------------

const CATALOG_ENTRY = {
  id: 'alipay',
  label: '支付宝',
  icon: 'alipay',
  checkout_mode: 'redirect',
  checkout_mode_options: ['redirect', 'qrcode'],
  capabilities: { query_order: true, close_order: true, trade_bill: true },
  capabilities_by_version: { v1: { query_order: true, close_order: true, trade_bill: false } },
  settlement_currencies: ['CNY'],
  identity_fields: ['app_id'],
  expiry_policy: { default_minutes: 30, min_minutes: 5, max_minutes: 120 },
  fields: [
    { name: 'app_id', type: 'text', secret: false, required: true, configured: false },
    { name: 'private_key', type: 'password', secret: true, required: true, configured: false },
    { name: 'methods', type: 'tags-multiselect', secret: false, required: false, options: ['web', 'wap'], configured: false },
  ],
  payment_methods: { web: '网站支付', wap: '手机网站支付' },
  methods_field: 'methods',
}

const CONFIG_VIEW = {
  channel_id: 'alipay',
  enabled: true,
  version: 3,
  close_after_minutes: 30,
  fields: CATALOG_ENTRY.fields.map((field) => ({
    ...field,
    value: field.secret ? '' : 'demo',
    configured: field.secret,
  })),
  status: 'available',
  updated_at: '2026-12-22T00:00:00Z',
  updated_by: 'admin-1',
}

const SETTINGS = {
  default_currency: 'CNY',
  usd_cny_rate_micros: 7000000,
  updated_at: '2026-12-22T00:00:00Z',
  updated_by: 'admin-1',
}

const PRODUCT = {
  ID: 'credits-100',
  Name: '100 积分',
  Kind: 'credits',
  Microcredits: 100000000,
  PriceCents: 1000,
  Currency: 'CNY',
  Stock: 100,
  Active: true,
  StorageBytes: 0,
  StorageDays: 0,
  DurationMode: 'days',
  PerUserLimit: 0,
}

describe('capabilities/payment 管理面四轴', () => {
  test('PaymentChannelCatalogPort 三条读路由与 wire 解码', async () => {
    const calls: Call[] = []
    const { fetchImpl } = fakeFetch((input, init) => {
      calls.push({ input, init })
      if (input.endsWith('/catalog')) return jsonResponse(200, [CATALOG_ENTRY])
      if (input.endsWith('/channels')) return jsonResponse(200, [CONFIG_VIEW])
      return jsonResponse(200, CONFIG_VIEW)
    })
    const adapter = makeAdapter(fetchImpl, '/api')

    const catalog = await adapter.listChannelCatalog()
    expect(catalog[0]?.fields.map((field) => field.name)).toEqual(['app_id', 'private_key', 'methods'])
    expect(catalog[0]?.payment_methods).toEqual({ web: '网站支付', wap: '手机网站支付' })
    const configs = await adapter.listChannelConfigs()
    expect(configs[0]?.version).toBe(3)
    const one = await adapter.getChannelConfig('alipay')
    expect(one.status).toBe('available')
    expect(calls.map((call) => call.input)).toEqual([
      '/api/payment/admin/channels/catalog',
      '/api/payment/admin/channels',
      '/api/payment/admin/channels/alipay',
    ])
    expect(calls.every((call) => call.init.credentials === 'include')).toBe(true)
  })

  test('PaymentChannelWritePort 保存 / 启停 / 探测的 method/path/body 精确对齐', async () => {
    const { fetchImpl, calls } = fakeFetch((input) => {
      if (input.endsWith('/probe')) return jsonResponse(200, { ok: true, message: 'reachable' })
      return jsonResponse(200, CONFIG_VIEW)
    })
    const adapter = makeAdapter(fetchImpl)

    const saved = await adapter.saveChannelConfig('alipay', {
      enabled: true,
      close_after_minutes: 30,
      values: { app_id: 'demo', private_key: '' },
    })
    expect(saved.version).toBe(3)
    const enabled = await adapter.enableChannel('alipay', false)
    expect(enabled.enabled).toBe(true)
    const probe = await adapter.probeChannel('alipay')
    expect(probe).toEqual({ ok: true, message: 'reachable' })

    expect(calls[0]?.input).toBe('/payment/admin/channels/alipay/config')
    expect(calls[0]?.init.method).toBe('PUT')
    expect(JSON.parse(String(calls[0]?.init.body))).toEqual({
      enabled: true,
      close_after_minutes: 30,
      values: { app_id: 'demo', private_key: '' },
    })
    expect(calls[1]?.input).toBe('/payment/admin/channels/alipay/enable')
    expect(calls[1]?.init.method).toBe('POST')
    expect(JSON.parse(String(calls[1]?.init.body))).toEqual({ enabled: false })
    expect(calls[2]?.input).toBe('/payment/admin/channels/alipay/probe')
    expect(calls[2]?.init.method).toBe('POST')
    expect(calls[2]?.init.body).toBeUndefined()
  })

  test('PaymentSettingsPort 读取与更新设置', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, SETTINGS))
    const adapter = makeAdapter(fetchImpl)

    expect((await adapter.getSettings()).usd_cny_rate_micros).toBe(7000000)
    expect(
      (await adapter.updateSettings({ default_currency: 'CNY', usd_cny_rate_micros: 7000000 }))
        .default_currency,
    ).toBe('CNY')
    expect(calls[0]?.input).toBe('/payment/admin/settings')
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[1]?.input).toBe('/payment/admin/settings')
    expect(calls[1]?.init.method).toBe('PUT')
    expect(JSON.parse(String(calls[1]?.init.body))).toEqual({
      default_currency: 'CNY',
      usd_cny_rate_micros: 7000000,
    })
  })

  test('PaymentProductAdminPort 分页读取商品目录：GET /payment/admin/products 解码 PascalCase 商品页', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, { Products: [PRODUCT], Total: 7, Page: 2, PageSize: 5 }),
    )
    const adapter = makeAdapter(fetchImpl, '/api')

    const page = await adapter.listProducts({ keyword: 'credits', active: true, page: 2, page_size: 5 })

    expect(page.Total).toBe(7)
    expect(page.Page).toBe(2)
    expect(page.PageSize).toBe(5)
    expect(page.Products?.[0]?.ID).toBe('credits-100')
    expect(page.Products?.[0]?.Active).toBe(true)
    expect(calls[0]?.input).toBe(
      '/api/payment/admin/products?keyword=credits&active=true&page=2&page_size=5',
    )
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
  })

  test('listProducts 保留 active=false 精确过滤，空查询不下发任何参数', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, { Products: [], Total: 0, Page: 1, PageSize: 30 }),
    )
    const adapter = makeAdapter(fetchImpl)

    await adapter.listProducts({ active: false })
    expect(calls[0]?.input).toBe('/payment/admin/products?active=false')

    await adapter.listProducts()
    expect(calls[1]?.input).toBe('/payment/admin/products')
  })

  test('listProducts 空 Products（wire null）原样保留，不伪造空目录为成功页', async () => {
    const { fetchImpl } = fakeFetch(() =>
      jsonResponse(200, { Products: null, Total: 0, Page: 1, PageSize: 30 }),
    )
    const adapter = makeAdapter(fetchImpl)

    await expect(adapter.listProducts()).resolves.toEqual({
      Products: null,
      Total: 0,
      Page: 1,
      PageSize: 30,
    })
  })

  test('listProducts 失败分类化：非法查询 400 invalid、越权 403、未接线 503 unavailable', async () => {
    const cases: Array<{ status: number; code: string; kind: PaymentErrorCode }> = [
      { status: 400, code: 'payment.query', kind: 'invalid' },
      { status: 403, code: 'payment.forbidden', kind: 'forbidden' },
      { status: 503, code: 'payment.unavailable', kind: 'unavailable' },
    ]
    for (const entry of cases) {
      const { fetchImpl } = fakeFetch(() =>
        jsonResponse(entry.status, { code: entry.code, message: 'denied' }),
      )
      await expect(makeAdapter(fetchImpl).listProducts({ page: 1 })).rejects.toMatchObject({
        kind: entry.kind,
        status: entry.status,
        code: entry.code,
        message: 'denied',
      } satisfies Partial<PaymentError>)
    }
  })

  test('PaymentProductWritePort 新建 / 更新 / 启停的 PascalCase body 与路径', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, PRODUCT))
    const adapter = makeAdapter(fetchImpl)

    expect((await adapter.createProduct(PRODUCT)).ID).toBe('credits-100')
    expect((await adapter.updateProduct('credits-100', PRODUCT)).Name).toBe('100 积分')
    expect((await adapter.activateProduct('credits-100', false)).Active).toBe(true)

    expect(calls[0]?.input).toBe('/payment/admin/products')
    expect(calls[0]?.init.method).toBe('POST')
    expect(JSON.parse(String(calls[0]?.init.body))).toEqual(PRODUCT)
    expect(calls[1]?.input).toBe('/payment/admin/products/credits-100')
    expect(calls[1]?.init.method).toBe('PUT')
    expect(calls[2]?.input).toBe('/payment/admin/products/credits-100/active')
    expect(calls[2]?.init.method).toBe('POST')
    expect(JSON.parse(String(calls[2]?.init.body))).toEqual({ active: false })
  })

  test('管理面四轴失败码分类化，保留 status / code / message', async () => {
    const cases: Array<{
      call: (adapter: PaymentAdapter) => Promise<unknown>
      status: number
      code: string
      kind: PaymentErrorCode
    }> = [
      {
        call: (adapter) => adapter.listChannelCatalog(),
        status: 403,
        code: 'payment.forbidden',
        kind: 'forbidden',
      },
      {
        call: (adapter) => adapter.getChannelConfig('unknown'),
        status: 404,
        code: 'payment.channel_not_found',
        kind: 'not_found',
      },
      {
        call: (adapter) =>
          adapter.saveChannelConfig('alipay', { enabled: true, close_after_minutes: 0, values: {} }),
        status: 400,
        code: 'payment.config_invalid',
        kind: 'invalid',
      },
      {
        call: (adapter) => adapter.enableChannel('alipay', true),
        status: 409,
        code: 'payment.version_conflict',
        kind: 'conflict',
      },
      {
        call: (adapter) => adapter.probeChannel('alipay'),
        status: 502,
        code: 'payment.provider_unavailable',
        kind: 'unavailable',
      },
      {
        call: (adapter) => adapter.getSettings(),
        status: 503,
        code: 'payment.unavailable',
        kind: 'unavailable',
      },
      {
        call: (adapter) =>
          adapter.updateSettings({ default_currency: 'CNY', usd_cny_rate_micros: 1 }),
        status: 400,
        code: 'payment.body',
        kind: 'invalid',
      },
      {
        call: (adapter) => adapter.createProduct(PRODUCT),
        status: 429,
        code: 'payment.limit_exceeded',
        kind: 'too_many_requests',
      },
      {
        call: (adapter) => adapter.updateProduct('credits-100', PRODUCT),
        status: 404,
        code: 'payment.not_found',
        kind: 'not_found',
      },
      {
        call: (adapter) => adapter.activateProduct('credits-100', true),
        status: 400,
        code: 'payment.unsupported_operation',
        kind: 'invalid',
      },
    ]
    for (const entry of cases) {
      const { fetchImpl } = fakeFetch(() =>
        jsonResponse(entry.status, { code: entry.code, message: 'denied' }),
      )
      await expect(entry.call(makeAdapter(fetchImpl))).rejects.toMatchObject({
        kind: entry.kind,
        status: entry.status,
        code: entry.code,
        message: 'denied',
      } satisfies Partial<PaymentError>)
    }
  })

  test('管理面四轴 abort / 网络失败保留分类语义', async () => {
    const aborted = fakeFetch(() => {
      throw new DOMException('aborted', 'AbortError')
    })
    await expect(makeAdapter(aborted.fetchImpl).listChannelConfigs()).rejects.toMatchObject({
      kind: 'aborted',
      status: 0,
      code: '',
    })

    const offline = fakeFetch(() => {
      throw new Error('network down')
    })
    await expect(makeAdapter(offline.fetchImpl).probeChannel('alipay')).rejects.toMatchObject({
      kind: 'network',
      status: 0,
      code: '',
    })
  })
})
