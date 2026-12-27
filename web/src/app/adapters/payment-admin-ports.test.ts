import { describe, expect, test } from 'bun:test'
import type {
  OrderPage,
  ProductPage,
  ReconcileReport,
} from '@/capabilities/payment'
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
  id: 'order-1',
  user_id: 'u1',
  product_id: 'credits-100',
  product_name: '100 积分',
  provider: 'testpay',
  provider_order_id: 'po-1',
  trade_no: 'trade-1',
  amount_cents: 1000,
  paid_cents: 1000,
  currency: 'CNY',
  status: 'paid',
  credited_microcredits: 100000000,
  stock_reserved: false,
  idempotency_key: 'idem-1',
  pay_url: '',
  created_at: '2026-12-18T00:00:00Z',
  updated_at: '2026-12-18T00:01:00Z',
  paid_at: '2026-12-18T00:01:00Z',
  credited_at: '2026-12-18T00:02:00Z',
  refunded_at: '',
  refunded_by: '',
  refund_reason: '',
}

const REFUNDED_ORDER = {
  ...PAYMENT_ORDER,
  status: 'refunded',
  refunded_at: '2026-12-18T00:05:00Z',
  refunded_by: 'admin-1',
  refund_reason: '用户重复支付',
}

function makeCapability(overrides: Partial<PaymentAdminCapability> = {}): PaymentAdminCapability {
  const base: PaymentAdminCapability = {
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
      return { orders: [], total: 0, page: 1, page_size: 20 }
    },
    async listReconciliations() {
      return { runs: [], total: 0, page: 1, page_size: 20 }
    },
    async listReconciliationItems() {
      return { items: [], total: 0, page: 1, page_size: 20 }
    },
    async runReconciliation(day) {
      return { day, run_id: 'run-1', checked: 0, mismatched: 0, provider: 'testpay', items: [] }
    },
    async queryOrder() {
      return PAYMENT_ORDER
    },
    async closeOrder() {
      return { ...PAYMENT_ORDER, status: 'closed' }
    },
    async refundOrder() {
      return REFUNDED_ORDER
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
          return { orders: [PAYMENT_ORDER], total: 11, page: 2, page_size: 10 }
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
          refundedAt: '',
          refundedBy: '',
          refundReason: '',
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
          return { orders: null, total: 0, page: 1, page_size: 30 } as unknown as OrderPage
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
            runs: [
              {
                id: 'run-1',
                day: '2026-12-17',
                status: 'done',
                checked: 3,
                mismatched: 0,
                provider: 'testpay',
                attempt_count: 1,
                started_at: '2026-12-18T00:00:00Z',
                lease_expires_at: '2026-12-18T00:10:00:00Z',
                finished_at: '2026-12-18T00:01:00:00Z',
                failure_code: '',
                failure_summary: '',
                created_at: '2026-12-18T00:00:00Z',
              },
            ],
            total: 1,
            page: 3,
            page_size: 5,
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
            items: [
              {
                id: 'item-1',
                run_id: 'run-1',
                payment_order_id: 'order-1',
                kind: 'amount_mismatch',
                detail: 'amount diff',
                created_at: '2026-12-18T00:00:00Z',
              },
            ],
            total: 1,
            page: 2,
            page_size: 5,
          }
        },
      }),
    )
    const query: AdminPaymentReconciliationItemQuery = { result: 'amount_mismatch', page: 2, pageSize: 5 }

    const page = await ports.listPaymentReconciliationItems('run-1', query)

    expect(calls).toEqual([
      { runId: 'run-1', query: { result: 'amount_mismatch', page: 2, page_size: 5 } },
    ])
    expect(page).toEqual({
      rows: [
        {
          order: 'order-1',
          kind: 'amount_mismatch',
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
  test('三条导出成功返回能力包 Blob 并透传 signal', async () => {
    const calls: Array<{ method: string; args: unknown[] }> = []
    const blob = new Blob(['a,b\n'], { type: 'text/csv' })
    const capability = makeCapability({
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

    await expect(ports.exportPaymentOrdersCsv(controller.signal)).resolves.toBe(blob)
    await expect(ports.exportPaymentRunsCsv(controller.signal)).resolves.toBe(blob)
    await expect(ports.exportPaymentItemsCsv('run-1', controller.signal)).resolves.toBe(blob)

    expect(calls).toEqual([
      { method: 'exportOrdersCsv', args: [{}, controller.signal] },
      { method: 'exportReconciliationsCsv', args: [{}, controller.signal] },
      { method: 'exportItemsCsv', args: ['run-1', {}, controller.signal] },
    ])
  })

  test('三条导出失败保留分类化错误（forbidden / 网络），不吞成 null', async () => {
    const failure = { kind: 'forbidden', status: 403, code: 'payment.forbidden', message: 'denied' }
    const capability = makeCapability({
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
      () => ports.exportPaymentOrdersCsv(),
      () => ports.exportPaymentRunsCsv(),
      () => ports.exportPaymentItemsCsv('run-1'),
    ]) {
      await expect(call()).rejects.toMatchObject(failure)
    }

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
            day: '2026-12-18',
            run_id: 'run-1',
            checked: 6,
            mismatched: 1,
            provider: 'testpay',
            items: ['mismatched|order-1|amount diff'],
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
            day,
            run_id: 'r-9',
            checked: 0,
            mismatched: 0,
            provider: provider ?? '',
            items: [],
          }
        },
      }),
    )

    await ports.runPaymentReconciliation('2026-12-18', 'stripe')

    expect(calls).toEqual([{ day: '2026-12-18', provider: 'stripe' }])
  })

  test('runPaymentReconciliation 空 items（wire null）归一为空数组', async () => {
    const ports = makePorts(
      makeCapability({
        async runReconciliation(day) {
          return {
            day,
            run_id: 'run-2',
            checked: 0,
            mismatched: 0,
            provider: '',
            items: null,
          } as unknown as ReconcileReport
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
          return { ...PAYMENT_ORDER, id, status: 'closed', paid_cents: 0, stock_reserved: false }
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
        refundedAt: '',
        refundedBy: '',
        refundReason: '',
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

  test('refundPaymentOrder 透传订单 id 与裁剪后的备注，回执订单映射退款事实', async () => {
    const calls: Array<{ id: string; req: { reason?: string }; signal: AbortSignal | undefined }> = []
    const ports = makePorts(
      makeCapability({
        async refundOrder(id, req, signal) {
          calls.push({ id, req, signal })
          return REFUNDED_ORDER
        },
      }),
    )
    const controller = new AbortController()

    const result = await ports.refundPaymentOrder('order-1', '  用户重复支付 ', controller.signal)

    expect(result).toEqual({
      ok: true,
      order: expect.objectContaining({
        id: 'order-1',
        status: 'refunded',
        refundedAt: '2026-12-18T00:05:00Z',
        refundedBy: 'admin-1',
        refundReason: '用户重复支付',
      }),
    })
    expect(calls).toEqual([
      { id: 'order-1', req: { reason: '用户重复支付' }, signal: controller.signal },
    ])
  })

  test('refundPaymentOrder 空备注不下发 reason 字段', async () => {
    const calls: Array<{ id: string; req: { reason?: string } }> = []
    const ports = makePorts(
      makeCapability({
        async refundOrder(id, req) {
          calls.push({ id, req })
          return REFUNDED_ORDER
        },
      }),
    )

    const result = await ports.refundPaymentOrder('order-1', '   ')

    expect(result.ok).toBe(true)
    expect(calls).toEqual([{ id: 'order-1', req: {} }])
  })

  test('listPayments 行携带退款事实（时间 / 操作者 / 原因）', async () => {
    const ports = makePorts(
      makeCapability({
        async listOrders() {
          return { orders: [REFUNDED_ORDER], total: 1, page: 1, page_size: 20 }
        },
      }),
    )

    const page = await ports.listPayments()

    expect(page.rows[0]).toEqual(
      expect.objectContaining({
        status: 'refunded',
        refundedAt: '2026-12-18T00:05:00Z',
        refundedBy: 'admin-1',
        refundReason: '用户重复支付',
      }),
    )
  })

  test('refundPaymentOrder 分类化失败保留 kind/message/status/code，不伪造成功', async () => {
    const ports = makePorts(
      makeCapability({
        async refundOrder() {
          throw { kind: 'conflict', status: 409, code: 'payment.illegal_transition', message: 'illegal transition' }
        },
      }),
    )

    await expect(ports.refundPaymentOrder('order-1')).resolves.toEqual({
      ok: false,
      kind: 'conflict',
      message: 'illegal transition',
      status: 409,
      code: 'payment.illegal_transition',
    })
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
    id: 'credits-100',
    name: '100 积分',
    kind: 'credits',
    microcredits: 100000000,
    price_cents: 1000,
    currency: 'CNY',
    stock: 100,
    active: true,
    storage_bytes: 0,
    storage_days: 0,
    duration_mode: 'days',
    per_user_limit: 0,
  }
  const STORAGE_PRODUCT = {
    id: 'storage-10g',
    name: '10GB 存储',
    kind: 'storage',
    microcredits: 0,
    price_cents: 500,
    currency: 'CNY',
    stock: 0,
    active: false,
    storage_bytes: 10 * 1024 ** 3,
    storage_days: 30,
    duration_mode: 'days',
    per_user_limit: 1,
  }

  test('listPaymentProducts 映射 page/pageSize/keyword/active 并投影商品行', async () => {
    const calls: unknown[] = []
    const ports = makePorts(
      makeCapability({
        async listProducts(query) {
          calls.push(query)
          return { products: [PRODUCT, STORAGE_PRODUCT], total: 2, page: 3, page_size: 20 }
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

  test('listPaymentProducts 保留 active=false 精确过滤；空查询不下发筛选；null products 归一为空行', async () => {
    const queries: unknown[] = []
    const ports = makePorts(
      makeCapability({
        async listProducts(query) {
          queries.push(query)
          return { products: null, total: 0, page: 1, page_size: 30 } as unknown as ProductPage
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
