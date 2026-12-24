import { describe, expect, test } from 'bun:test'
import {
  createUnavailableAdminPorts,
  type AdminPaymentOrderQuery,
  type AdminPaymentReconciliationItemQuery,
  type AdminPaymentReconciliationQuery,
} from '@/features/admin'
import {
  createPaymentAdminPorts,
  type PaymentAdminCapability,
} from './payment-admin-ports'

/**
 * payment 能力包 → admin 域端口翻译窄测：
 * query 透传（含 page/page_size）、三条导出 CSVs 与真实错误分类透传、
 * 手动对账 / 查单 / 关单写路由映射、未接通 fallback 行为。
 */

const PAYMENT_ORDER = {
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

function makeCapability(overrides: Partial<PaymentAdminCapability> = {}): PaymentAdminCapability {
  const base: PaymentAdminCapability = {
    async exportCsv() {
      return new Blob(['csv'])
    },
    async exportOrdersCsv() {
      return new Blob(['csv'])
    },
    async exportReconciliationsCsv() {
      return new Blob(['csv'])
    },
    async exportItemsCsv() {
      return new Blob(['csv'])
    },
    async listOrders() {
      return { Orders: [], Total: 0, Page: 1, PageSize: 20 }
    },
    async listReconciliations() {
      return { Runs: [], Total: 0, Page: 1, PageSize: 20 }
    },
    async listReconciliationItems() {
      return { Items: [], Total: 0, Page: 1, PageSize: 20 }
    },
    async runReconciliation(day) {
      return { Day: day, RunID: 'run-1', Checked: 0, Mismatched: 0, Provider: 'testpay', Items: [] }
    },
    async queryOrder() {
      return PAYMENT_ORDER
    },
    async closeOrder() {
      return { ...PAYMENT_ORDER, Status: 'closed' }
    },
  }
  return { ...base, ...overrides }
}

function makePorts(capability: PaymentAdminCapability) {
  return createPaymentAdminPorts(capability, createUnavailableAdminPorts())
}

describe('payment → admin 端口读轴 query 透传', () => {
  test('listPayments 将域 query 映射为 OrderQuery（含 page/page_size）并映射订单行', async () => {
    const calls: Array<{ query: unknown; signal: AbortSignal | undefined }> = []
    const ports = makePorts(
      makeCapability({
        async listOrders(query, signal) {
          calls.push({ query, signal })
          return { Orders: [PAYMENT_ORDER], Total: 11, Page: 2, PageSize: 10 }
        },
      }),
    )
    const query: AdminPaymentOrderQuery = {
      status: 'paid',
      keyword: 'k1',
      provider: 'testpay',
      timeField: 'credited',
      from: '2026-12-01',
      to: '2026-12-18',
      page: 2,
      pageSize: 10,
    }

    const page = await ports.listPayments(query)

    expect(calls).toEqual([
      {
        query: {
          status: 'paid',
          keyword: 'k1',
          provider: 'testpay',
          time_field: 'credited',
          from: '2026-12-01',
          to: '2026-12-18',
          page: 2,
          page_size: 10,
        },
        signal: undefined,
      },
    ])
    expect(page).toEqual({
      rows: [
        {
          order: 'order-1',
          user: 'u1',
          productName: '100 积分',
          provider: 'testpay',
          amount: '1000 CNY',
          status: 'paid',
          time: '2026-12-18T00:00:00Z',
        },
      ],
      total: 11,
      page: 2,
    })
  })

  test('listPayments 空查询不伪造筛选字段', async () => {
    const queries: unknown[] = []
    const ports = makePorts(
      makeCapability({
        async listOrders(query) {
          queries.push(query)
          return { Orders: null, Total: 0, Page: 1, PageSize: 30 }
        },
      }),
    )

    await expect(ports.listPayments()).resolves.toEqual({ rows: [], total: 0, page: 1 })
    expect(queries).toEqual([{}])
  })

  test('listPaymentReconciliations 透传 status/from/to/page/pageSize 并映射批次行', async () => {
    const queries: unknown[] = []
    const ports = makePorts(
      makeCapability({
        async listReconciliations(query) {
          queries.push(query)
          return {
            Runs: [
              {
                ID: 'run-1',
                Day: '2026-12-17',
                Status: 'done',
                Checked: 3,
                Mismatched: 0,
                Provider: 'testpay',
                CreatedAt: '2026-12-18T00:00:00Z',
              },
            ],
            Total: 1,
            Page: 3,
            PageSize: 5,
          }
        },
      }),
    )
    const query: AdminPaymentReconciliationQuery = {
      status: 'done',
      from: '2026-12-01',
      to: '2026-12-18',
      page: 3,
      pageSize: 5,
    }

    const page = await ports.listPaymentReconciliations(query)

    expect(queries).toEqual([
      { status: 'done', from: '2026-12-01', to: '2026-12-18', page: 3, page_size: 5 },
    ])
    expect(page).toEqual({
      rows: [
        {
          id: 'run-1',
          day: '2026-12-17',
          checked: 3,
          mismatched: 0,
          provider: 'testpay',
          status: 'done',
          time: '2026-12-18T00:00:00Z',
        },
      ],
      total: 1,
      page: 3,
    })
  })

  test('listPaymentReconciliationItems 透传 runId/result/page/pageSize 并映射明细行', async () => {
    const calls: Array<{ runId: string; query: unknown }> = []
    const ports = makePorts(
      makeCapability({
        async listReconciliationItems(runId, query) {
          calls.push({ runId, query })
          return {
            Items: [
              {
                ID: 'item-1',
                RunID: 'run-1',
                PaymentOrderID: 'order-1',
                Kind: 'mismatched',
                Detail: 'amount diff',
                CreatedAt: '2026-12-18T00:00:00Z',
              },
            ],
            Total: 1,
            Page: 2,
            PageSize: 5,
          }
        },
      }),
    )
    const query: AdminPaymentReconciliationItemQuery = { result: 'mismatched', page: 2, pageSize: 5 }

    const page = await ports.listPaymentReconciliationItems('run-1', query)

    expect(calls).toEqual([
      { runId: 'run-1', query: { result: 'mismatched', page: 2, page_size: 5 } },
    ])
    expect(page).toEqual({
      rows: [
        {
          order: 'order-1',
          kind: 'mismatched',
          reference: 'item-1',
          time: '2026-12-18T00:00:00Z',
          memo: 'amount diff',
        },
      ],
      total: 1,
      page: 2,
    })
  })
})

describe('payment → admin 导出轴错误分类透传', () => {
  test('四条导出成功返回能力包 Blob 并透传 signal', async () => {
    const calls: Array<{ method: string; args: unknown[] }> = []
    const blob = new Blob(['a,b\n'], { type: 'text/csv' })
    const capability = makeCapability({
      async exportCsv(day, signal) {
        calls.push({ method: 'exportCsv', args: [day, signal] })
        return blob
      },
      async exportOrdersCsv(query, signal) {
        calls.push({ method: 'exportOrdersCsv', args: [query, signal] })
        return blob
      },
      async exportReconciliationsCsv(query, signal) {
        calls.push({ method: 'exportReconciliationsCsv', args: [query, signal] })
        return blob
      },
      async exportItemsCsv(runId, query, signal) {
        calls.push({ method: 'exportItemsCsv', args: [runId, query, signal] })
        return blob
      },
    })
    const ports = makePorts(capability)
    const controller = new AbortController()

    await expect(ports.exportPaymentReconciliationCsv('2026-12-18', controller.signal)).resolves.toBe(blob)
    await expect(ports.exportPaymentOrdersCsv(controller.signal)).resolves.toBe(blob)
    await expect(ports.exportPaymentRunsCsv(controller.signal)).resolves.toBe(blob)
    await expect(ports.exportPaymentItemsCsv('run-1', controller.signal)).resolves.toBe(blob)

    expect(calls).toEqual([
      { method: 'exportCsv', args: ['2026-12-18', controller.signal] },
      { method: 'exportOrdersCsv', args: [{}, controller.signal] },
      { method: 'exportReconciliationsCsv', args: [{}, controller.signal] },
      { method: 'exportItemsCsv', args: ['run-1', {}, controller.signal] },
    ])
  })

  test('四条导出失败保留分类化错误（forbidden / 校验 / 网络），不吞成 null', async () => {
    const failure = { kind: 'forbidden', status: 403, code: 'payment.forbidden', message: 'denied' }
    const capability = makeCapability({
      async exportCsv() {
        throw failure
      },
      async exportOrdersCsv() {
        throw failure
      },
      async exportReconciliationsCsv() {
        throw failure
      },
      async exportItemsCsv() {
        throw failure
      },
    })
    const ports = makePorts(capability)

    for (const call of [
      () => ports.exportPaymentReconciliationCsv('2026-12-18'),
      () => ports.exportPaymentOrdersCsv(),
      () => ports.exportPaymentRunsCsv(),
      () => ports.exportPaymentItemsCsv('run-1'),
    ]) {
      await expect(call()).rejects.toMatchObject(failure)
    }

    const invalid = { kind: 'invalid', status: 400, code: 'payment.day', message: 'day is required' }
    await expect(
      makePorts(
        makeCapability({
          async exportCsv() {
            throw invalid
          },
        }),
      ).exportPaymentReconciliationCsv(''),
    ).rejects.toMatchObject(invalid)

    const network = { kind: 'network', status: 0, code: '', message: 'network down' }
    await expect(
      makePorts(
        makeCapability({
          async exportOrdersCsv() {
            throw network
          },
        }),
      ).exportPaymentOrdersCsv(),
    ).rejects.toMatchObject(network)
  })
})

describe('payment → admin 写轴：手动对账 / 查单 / 关单', () => {
  test('runPaymentReconciliation 调真实能力包并对账回执映射为域摘要', async () => {
    const calls: Array<{ day: string; provider: string | undefined; signal: AbortSignal | undefined }> = []
    const ports = makePorts(
      makeCapability({
        async runReconciliation(day, provider, signal) {
          calls.push({ day, provider, signal })
          return {
            Day: '2026-12-18',
            RunID: 'run-1',
            Checked: 6,
            Mismatched: 1,
            Provider: 'testpay',
            Items: ['mismatched|order-1|amount diff'],
          }
        },
      }),
    )
    const controller = new AbortController()

    await expect(
      ports.runPaymentReconciliation('2026-12-18', undefined, controller.signal),
    ).resolves.toEqual({
      ok: true,
      report: {
        day: '2026-12-18',
        runId: 'run-1',
        checked: 6,
        mismatched: 1,
        provider: 'testpay',
        items: ['mismatched|order-1|amount diff'],
      },
    })
    expect(calls).toEqual([{ day: '2026-12-18', provider: undefined, signal: controller.signal }])
  })

  test('runPaymentReconciliation 非空 provider 透传给能力包', async () => {
    const calls: Array<{ day: string; provider: string | undefined }> = []
    const ports = makePorts(
      makeCapability({
        async runReconciliation(day, provider) {
          calls.push({ day, provider })
          return {
            Day: day,
            RunID: 'r-9',
            Checked: 0,
            Mismatched: 0,
            Provider: provider ?? '',
            Items: [],
          }
        },
      }),
    )

    await ports.runPaymentReconciliation('2026-12-18', 'stripe')

    expect(calls).toEqual([{ day: '2026-12-18', provider: 'stripe' }])
  })

  test('runPaymentReconciliation 空 Items（wire null）归一为空数组', async () => {
    const ports = makePorts(
      makeCapability({
        async runReconciliation(day) {
          return { Day: day, RunID: 'run-2', Checked: 0, Mismatched: 0, Provider: '', Items: null }
        },
      }),
    )

    await expect(ports.runPaymentReconciliation('2026-12-18')).resolves.toEqual({
      ok: true,
      report: { day: '2026-12-18', runId: 'run-2', checked: 0, mismatched: 0, provider: '', items: [] },
    })
  })

  test('queryOrder / closeOrder 透传订单 id 并将真实订单映射为域视图', async () => {
    const calls: Array<{ method: string; id: string; signal: AbortSignal | undefined }> = []
    const ports = makePorts(
      makeCapability({
        async queryOrder(id, signal) {
          calls.push({ method: 'queryOrder', id, signal })
          return PAYMENT_ORDER
        },
        async closeOrder(id, signal) {
          calls.push({ method: 'closeOrder', id, signal })
          return { ...PAYMENT_ORDER, ID: id, Status: 'closed', PaidCents: 0, StockReserved: false }
        },
      }),
    )
    const controller = new AbortController()

    const queried = await ports.queryPaymentOrder('order-1', controller.signal)
    expect(queried).toEqual({
      ok: true,
      order: {
        id: 'order-1',
        userId: 'u1',
        productId: 'credits-100',
        productName: '100 积分',
        provider: 'testpay',
        providerOrderId: 'po-1',
        tradeNo: 'trade-1',
        amountCents: 1000,
        paidCents: 1000,
        currency: 'CNY',
        status: 'paid',
        creditedMicrocredits: 100000000,
        stockReserved: false,
        idempotencyKey: 'idem-1',
        payUrl: '',
        createdAt: '2026-12-18T00:00:00Z',
        updatedAt: '2026-12-18T00:01:00Z',
        paidAt: '2026-12-18T00:01:00Z',
        creditedAt: '2026-12-18T00:02:00Z',
      },
    })

    const closed = await ports.closePaymentOrder('order-9')
    expect(closed.ok).toBe(true)
    if (closed.ok) {
      expect(closed.order.id).toBe('order-9')
      expect(closed.order.status).toBe('closed')
      expect(closed.order.paidCents).toBe(0)
      expect(closed.order.stockReserved).toBe(false)
    }
    expect(calls).toEqual([
      { method: 'queryOrder', id: 'order-1', signal: controller.signal },
      { method: 'closeOrder', id: 'order-9', signal: undefined },
    ])
  })

  test('写轴分类化失败（forbidden / conflict / not_found / unavailable / 网络）保留 kind/message/status/code', async () => {
    const cases = [
      {
        kind: 'forbidden',
        status: 403,
        code: 'payment.forbidden',
        message: 'administrator authorization is required',
      },
      {
        kind: 'conflict',
        status: 409,
        code: 'payment.illegal_transition',
        message: 'illegal order transition',
      },
      {
        kind: 'not_found',
        status: 404,
        code: 'payment.not_found',
        message: 'payment order not found',
      },
      {
        kind: 'unavailable',
        status: 502,
        code: 'payment.provider_unavailable',
        message: 'payment provider unavailable',
      },
      { kind: 'network', status: 0, code: '', message: 'network down' },
    ]
    for (const failure of cases) {
      const ports = makePorts(
        makeCapability({
          async runReconciliation() {
            throw failure
          },
          async queryOrder() {
            throw failure
          },
          async closeOrder() {
            throw failure
          },
        }),
      )
      await expect(ports.runPaymentReconciliation('2026-12-18')).resolves.toEqual({
        ok: false,
        ...failure,
      })
      await expect(ports.queryPaymentOrder('order-1')).resolves.toEqual({ ok: false, ...failure })
      await expect(ports.closePaymentOrder('order-1')).resolves.toEqual({ ok: false, ...failure })
    }
  })

  test('写轴未知异常归一为 unknown 分类回执，不伪造成功', async () => {
    const ports = makePorts(
      makeCapability({
        async closeOrder() {
          throw new Error('boom')
        },
      }),
    )

    await expect(ports.closePaymentOrder('order-1')).resolves.toEqual({
      ok: false,
      kind: 'unknown',
      message: 'boom',
      status: 0,
      code: '',
    })
  })
})

describe('payment → admin 商品目录读轴', () => {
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
  const STORAGE_PRODUCT = {
    ID: 'storage-10g',
    Name: '10GB 存储',
    Kind: 'storage',
    Microcredits: 0,
    PriceCents: 500,
    Currency: 'CNY',
    Stock: 0,
    Active: false,
    StorageBytes: 10 * 1024 ** 3,
    StorageDays: 30,
    DurationMode: 'days',
    PerUserLimit: 1,
  }

  test('listPaymentProducts 映射 page/pageSize/keyword/active 并投影商品行', async () => {
    const calls: unknown[] = []
    const ports = makePorts(
      makeCapability({
        async listProducts(query) {
          calls.push(query)
          return { Products: [PRODUCT, STORAGE_PRODUCT], Total: 2, Page: 3, PageSize: 20 }
        },
      }),
    )

    const page = await ports.listPaymentProducts({
      keyword: 'credits',
      active: true,
      page: 3,
      pageSize: 20,
    })

    expect(calls).toEqual([{ keyword: 'credits', active: true, page: 3, page_size: 20 }])
    expect(page).toEqual({
      rows: [
        {
          id: 'credits-100',
          name: '100 积分',
          kind: 'credits',
          price: '1000 CNY',
          priceCents: 1000,
          currency: 'CNY',
          stock: 100,
          microcredits: 100000000,
          storageBytes: 0,
          storageDays: 0,
          durationMode: 'days',
          perUserLimit: 0,
          active: true,
          status: 'active',
        },
        {
          id: 'storage-10g',
          name: '10GB 存储',
          kind: 'storage',
          price: '500 CNY',
          priceCents: 500,
          currency: 'CNY',
          stock: 0,
          microcredits: 0,
          storageBytes: 10 * 1024 ** 3,
          storageDays: 30,
          durationMode: 'days',
          perUserLimit: 1,
          active: false,
          status: 'disabled',
        },
      ],
      total: 2,
      page: 3,
    })
    // 后端无商品时间字段，行投影不得出现 time 列数据。
    expect(Object.keys((page as { rows: Array<Record<string, unknown>> }).rows[0]!)).not.toContain(
      'time',
    )
  })

  test('listPaymentProducts 保留 active=false 精确过滤；空查询不下发筛选；null Products 归一为空行', async () => {
    const queries: unknown[] = []
    const ports = makePorts(
      makeCapability({
        async listProducts(query) {
          queries.push(query)
          return { Products: null, Total: 0, Page: 1, PageSize: 30 }
        },
      }),
    )

    await expect(ports.listPaymentProducts({ active: false })).resolves.toEqual({
      rows: [],
      total: 0,
      page: 1,
    })
    expect(queries).toEqual([{ active: false }])

    await ports.listPaymentProducts()
    expect(queries).toEqual([{ active: false }, {}])
  })

  test('能力轴未注入时读轴返回 null（诚实缺口），不伪造空目录为成功页', async () => {
    const ports = makePorts(makeCapability())

    await expect(ports.listPaymentProducts()).resolves.toBeNull()
  })

  test('读轴分类化失败原样上抛（forbidden），不吞成 null', async () => {
    const failure = {
      kind: 'forbidden',
      status: 403,
      code: 'payment.forbidden',
      message: 'administrator authorization is required',
    }
    const ports = makePorts(
      makeCapability({
        async listProducts() {
          throw failure
        },
      }),
    )

    await expect(ports.listPaymentProducts()).rejects.toEqual(failure)
  })
})

describe('payment → admin 未接通 fallback', () => {
  test('未接通回退：导出抛 unavailable 分类失败，写轴返回 unavailable 回执，不造假文件 / 假订单', async () => {
    const ports = createUnavailableAdminPorts()
    const unavailable = { kind: 'unavailable', message: '', status: 0, code: '' }

    await expect(ports.exportPaymentReconciliationCsv('2026-12-18')).rejects.toMatchObject(unavailable)
    await expect(ports.exportPaymentOrdersCsv()).rejects.toMatchObject(unavailable)
    await expect(ports.exportPaymentRunsCsv()).rejects.toMatchObject(unavailable)
    await expect(ports.exportPaymentItemsCsv('run-1')).rejects.toMatchObject(unavailable)
    await expect(ports.runPaymentReconciliation('2026-12-18')).resolves.toEqual({
      ok: false,
      kind: 'unavailable',
      message: '',
      status: 0,
      code: '',
    })
    await expect(ports.queryPaymentOrder('order-1')).resolves.toEqual({
      ok: false,
      kind: 'unavailable',
      message: '',
      status: 0,
      code: '',
    })
    await expect(ports.closePaymentOrder('order-1')).resolves.toEqual({
      ok: false,
      kind: 'unavailable',
      message: '',
      status: 0,
      code: '',
    })
  })

  test('createPaymentAdminPorts 保留 fallback 的其它能力轴', async () => {
    const fallback = createUnavailableAdminPorts()
    const ports = createPaymentAdminPorts(makeCapability(), fallback)

    await expect(ports.listCreditOperations()).resolves.toEqual(await fallback.listCreditOperations())
    await expect(ports.listAffiliateCommissions()).resolves.toEqual(
      await fallback.listAffiliateCommissions(),
    )
  })
})
