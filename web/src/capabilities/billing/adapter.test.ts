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
  test('adminLedger 编码筛选 / 分页参数并解码 snake_case 流水页', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, {
        entries: [
          {
            id: 'e1',
            user_id: 'u1',
            entry_type: 'admin_grant',
            amount_microcredits: 500,
            available_after_microcredits: 500,
            reserved_after_microcredits: 0,
            available_delta_microcredits: 500,
            reserved_delta_microcredits: 0,
            reference_key: 'admin_grant:e1',
            order_id: '',
            actor_user_id: 'admin-1',
            memo: 'top up',
            created_at: '2026-12-18T00:00:00Z',
          },
        ],
        total: 1,
        page: 2,
        page_size: 10,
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

    expect(page.total).toBe(1)
    expect(page.page).toBe(2)
    expect(page.page_size).toBe(10)
    expect(page.entries?.[0]?.id).toBe('e1')
    expect(calls[0]?.input).toBe(
      '/billing/admin/ledger?user_id=u1&entry_type=income&from=2026-12-01&to=2026-12-18&page=2&page_size=10',
    )
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
  })

  test('adminAccounts 逐个编码 user id 并解包 {accounts} 信封', async () => {
    const signal = new AbortController().signal
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, {
        accounts: {
          'u 1': { user_id: 'u 1', available_microcredits: 1200, reserved_microcredits: 30, version: 2 },
          'u/2': { user_id: 'u/2', available_microcredits: 900, reserved_microcredits: 0, version: 1 },
        },
      }),
    )
    const adapter = makeAdapter(fetchImpl, '/api')

    const accounts = await adapter.adminAccounts(['u 1', 'u/2'], signal)

    expect(calls).toHaveLength(1)
    expect(calls[0]?.input).toBe('/api/billing/admin/accounts?user_ids=u%201,u%2F2')
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.init.signal).toBe(signal)
    expect(accounts['u 1']).toEqual({
      user_id: 'u 1',
      available_microcredits: 1200,
      reserved_microcredits: 30,
      version: 2,
    })
    expect(accounts['u/2']?.available_microcredits).toBe(900)
  })

  test('adminAccounts 空数组不发请求并直接返回空表', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, { accounts: {} }))
    const adapter = makeAdapter(fetchImpl)

    await expect(adapter.adminAccounts([])).resolves.toEqual({})
    expect(calls).toHaveLength(0)
  })

  test('adminAccounts 把 403 / 缺少 accounts 信封归一为分类错误', async () => {
    const forbidden = fakeFetch(() => jsonResponse(403, { code: 'billing.forbidden', message: 'denied' }))
    await expect(makeAdapter(forbidden.fetchImpl).adminAccounts(['u1'])).rejects.toMatchObject({
      kind: 'forbidden',
      status: 403,
      code: 'billing.forbidden',
    })

    const broken = fakeFetch(() => jsonResponse(200, {}))
    await expect(makeAdapter(broken.fetchImpl).adminAccounts(['u1'])).rejects.toMatchObject({
      kind: 'network',
      status: 0,
    })
  })

  test('redeemBatches 打 /billing/admin/redeem-batches 并解码批次页', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, {
        batches: [
          {
            id: 'b1',
            created_by: 'admin-1',
            count: 2,
            redeemed_count: 1,
            available_count: 1,
            expired_count: 0,
            status: 'active',
            microcredits: 500,
            note: 'campaign',
            created_at: '2026-12-18T00:00:00Z',
            disabled: false,
            disabled_at: '',
            disabled_by: '',
            expires_at: '2027-01-01T00:00:00Z',
            codes: null,
          },
        ],
        total: 1,
        page: 1,
        page_size: 5,
      }),
    )
    const adapter = makeAdapter(fetchImpl)

    const page = await adapter.redeemBatches({ status: 'active', page: 1, page_size: 5 })

    expect(page.batches?.[0]?.id).toBe('b1')
    expect(page.total).toBe(1)
    expect(calls[0]?.input).toBe('/billing/admin/redeem-batches?status=active&page=1&page_size=5')
  })

  test('redeemCodes 携带 batchId 路径段与 status 筛选', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, {
        codes: [
          {
            id: 'c1',
            batch_id: 'b1',
            code_suffix: '000abc',
            amount_microcredits: 500,
            status: 'unredeemed',
            disabled: false,
            redeemed_by: '',
            redeemed_at: '',
            disabled_at: '',
            disabled_by: '',
            created_at: '2026-12-18T00:00:00Z',
            expires_at: '2027-01-01T00:00:00Z',
          },
        ],
        total: 1,
        page: 1,
        page_size: 5,
      }),
    )
    const adapter = makeAdapter(fetchImpl)

    const page = await adapter.redeemCodes('b1', { status: 'unredeemed', page: 1, page_size: 5 })

    expect(page.codes?.[0]?.id).toBe('c1')
    expect(calls[0]?.input).toBe('/billing/admin/redeem-batches/b1/codes?status=unredeemed&page=1&page_size=5')
  })

  test('listOrders 编码订单筛选并解码订单页（模型标识字段原样透传）', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, {
        orders: [
          {
            id: 'o1',
            user_id: 'u1',
            capability: 'text',
            status: 'settled',
            billing_mode: 'token',
            reserved_microcredits: 1000,
            actual_microcredits: 800,
            refunded_microcredits: 0,
            provider_req_id: '',
            idempotency_key: 'idem-1',
            uncertain_reason: '',
            model_key: 'gpt-image-1',
            model_code: 'gpt-image',
            model_name: 'GPT Image',
            created_at: '2026-12-18T00:00:00Z',
            updated_at: '2026-12-18T00:01:00Z',
          },
        ],
        total: 1,
        page: 1,
        page_size: 10,
      }),
    )
    const adapter = makeAdapter(fetchImpl)

    const page = await adapter.listOrders({ status: 'settled', keyword: 'o1' })
    expect(page.orders?.[0]?.id).toBe('o1')
    expect(page.orders?.[0]?.model_key).toBe('gpt-image-1')
    expect(page.orders?.[0]?.model_code).toBe('gpt-image')
    expect(page.orders?.[0]?.model_name).toBe('GPT Image')
    expect(calls[0]?.input).toBe('/billing/admin/orders?status=settled&keyword=o1')
  })

  test('getOrderMetrics 编码 capability/from/to 并解码 total 与分组桶', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, {
        total: {
          orders: 10,
          settled_orders: 8,
          revenue_microcredits: 6_000_000,
          known_cost_orders: 7,
          unknown_cost_orders: 3,
          cost_microcredits: 2_000_000,
          profit_microcredits: 4_000_000,
          profit_margin_bps: 6_667,
          cost_coverage_bps: 8_750,
        },
        groups: [
          {
            capability: 'image',
            orders: 6,
            settled_orders: 5,
            revenue_microcredits: 4_000_000,
            known_cost_orders: 4,
            unknown_cost_orders: 2,
            cost_microcredits: 1_500_000,
            profit_microcredits: 2_500_000,
            profit_margin_bps: 6_250,
            cost_coverage_bps: 8_000,
          },
        ],
      }),
    )
    const adapter = makeAdapter(fetchImpl)

    const metrics = await adapter.getOrderMetrics({ capability: 'image', from: '2026-12-01', to: '2026-12-18' })

    expect(metrics.total.orders).toBe(10)
    expect(metrics.total.unknown_cost_orders).toBe(3)
    expect(metrics.groups[0]?.capability).toBe('image')
    expect(calls[0]?.input).toBe(
      '/billing/admin/orders/metrics?capability=image&from=2026-12-01&to=2026-12-18',
    )
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
  })

  test('getOrderMetrics 非法日期 400 / 未接通 503 归一为分类错误', async () => {
    const { fetchImpl: f400 } = fakeFetch(() =>
      jsonResponse(400, { code: 'billing.invalid_request', message: 'bad date' }),
    )
    const adapter400 = makeAdapter(f400)
    await expect(adapter400.getOrderMetrics()).rejects.toMatchObject({ kind: 'invalid', status: 400 })

    const { fetchImpl: f503 } = fakeFetch(() =>
      jsonResponse(503, { code: 'billing.unavailable', message: 'down' }),
    )
    const adapter503 = makeAdapter(f503)
    await expect(adapter503.getOrderMetrics()).rejects.toMatchObject({ kind: 'unavailable', status: 503 })
  })

  test('getRedeemCode 解包 {code} 信封', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, {
        code: {
          id: 'c1',
          batch_id: 'b1',
          code_suffix: '000abc',
          amount_microcredits: 500,
          status: 'unredeemed',
          disabled: false,
          redeemed_by: '',
          redeemed_at: '',
          disabled_at: '',
          disabled_by: '',
          created_at: '2026-12-18T00:00:00Z',
          expires_at: '2027-01-01T00:00:00Z',
        },
      }),
    )
    const adapter = makeAdapter(fetchImpl)

    const code = await adapter.getRedeemCode('c1')
    expect(code.id).toBe('c1')
    expect(code.code_suffix).toBe('000abc')
    expect(calls[0]?.input).toBe('/billing/admin/redeem-codes/c1')
  })

  test('disableBatch POST 备注并解包 {batch} 信封', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, {
        batch: {
          id: 'b1',
          created_by: 'admin-1',
          count: 2,
          redeemed_count: 0,
          available_count: 0,
          expired_count: 0,
          status: 'active',
          microcredits: 500,
          note: 'campaign',
          created_at: '2026-12-18T00:00:00Z',
          disabled: true,
          disabled_at: '2026-12-18T01:00:00Z',
          disabled_by: 'admin-1',
          expires_at: '',
          codes: null,
        },
      }),
    )
    const adapter = makeAdapter(fetchImpl)

    const batch = await adapter.disableBatch('b1', 'revoke')
    expect(batch.disabled).toBe(true)
    expect(calls[0]?.input).toBe('/billing/admin/redeem-batches/b1/disable')
    expect(calls[0]?.init.method).toBe('POST')
    expect(calls[0]?.init.body).toBe(JSON.stringify({ note: 'revoke' }))
  })

  test('disableCode POST 备注并解包 {code} 信封', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, {
        code: {
          id: 'c1',
          batch_id: 'b1',
          code_suffix: '000abc',
          amount_microcredits: 500,
          status: 'unredeemed',
          disabled: true,
          redeemed_by: '',
          redeemed_at: '',
          disabled_at: '2026-12-18T01:00:00Z',
          disabled_by: 'admin-1',
          created_at: '2026-12-18T00:00:00Z',
          expires_at: '',
        },
      }),
    )
    const adapter = makeAdapter(fetchImpl)

    const code = await adapter.disableCode('c1', 'revoke')
    expect(code.disabled).toBe(true)
    expect(calls[0]?.input).toBe('/billing/admin/redeem-codes/c1/disable')
    expect(calls[0]?.init.body).toBe(JSON.stringify({ note: 'revoke' }))
  })

  test('createRedeemBatch POST 额度 / 数量 / 备注并解包一次性明文码清单', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, {
        batch: {
          id: 'b1',
          created_by: 'admin-1',
          count: 2,
          redeemed_count: 0,
          available_count: 2,
          expired_count: 0,
          status: 'active',
          microcredits: 500,
          note: 'campaign',
          created_at: '2026-12-18T00:00:00Z',
          disabled: false,
          disabled_at: '',
          disabled_by: '',
          expires_at: '',
          codes: ['CODE-1', 'CODE-2'],
        },
      }),
    )
    const adapter = makeAdapter(fetchImpl)

    const batch = await adapter.createRedeemBatch({ microcredits: 500, count: 2, note: 'campaign' })
    expect(batch.codes).toEqual(['CODE-1', 'CODE-2'])
    expect(calls[0]?.input).toBe('/billing/admin/redeem-batches')
    expect(calls[0]?.init.method).toBe('POST')
    expect(calls[0]?.init.body).toBe(
      JSON.stringify({ microcredits: 500, count: 2, note: 'campaign' }),
    )
  })

  test('createRedeemBatch 可选 expiresAt 映射为 wire 字段 expires_at', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, {
        batch: {
          id: 'b1',
          created_by: 'admin-1',
          count: 2,
          redeemed_count: 0,
          available_count: 2,
          expired_count: 0,
          status: 'active',
          microcredits: 500,
          note: 'campaign',
          created_at: '2026-12-18T00:00:00Z',
          disabled: false,
          disabled_at: '',
          disabled_by: '',
          expires_at: '2027-01-01T00:00:00Z',
          codes: ['CODE-1', 'CODE-2'],
        },
      }),
    )
    const adapter = makeAdapter(fetchImpl)

    const batch = await adapter.createRedeemBatch({
      microcredits: 500,
      count: 2,
      note: 'campaign',
      expiresAt: '2027-01-01T00:00:00.000Z',
    })
    expect(batch.expires_at).toBe('2027-01-01T00:00:00Z')
    expect(calls[0]?.init.body).toBe(
      JSON.stringify({
        microcredits: 500,
        count: 2,
        note: 'campaign',
        expires_at: '2027-01-01T00:00:00.000Z',
      }),
    )
  })

  test('resolveOrder POST resolve 动作并回传订单快照', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, {
        id: 'o1',
        user_id: 'u1',
        capability: 'text',
        status: 'settled',
        billing_mode: 'token',
        reserved_microcredits: 1000,
        actual_microcredits: 800,
        refunded_microcredits: 0,
        provider_req_id: '',
        idempotency_key: 'idem-1',
        uncertain_reason: '',
        created_at: '2026-12-18T00:00:00Z',
        updated_at: '2026-12-18T00:01:00Z',
      }),
    )
    const adapter = makeAdapter(fetchImpl)

    const order = await adapter.resolveOrder({
      orderId: 'o1',
      action: 'settle',
      amountMicrocredits: 800,
      note: 'operator review',
    })
    expect(order.id).toBe('o1')
    expect(calls[0]?.input).toBe('/billing/orders')
    expect(calls[0]?.init.method).toBe('POST')
    expect(calls[0]?.init.body).toBe(
      JSON.stringify({
        action: 'resolve',
        order_id: 'o1',
        admin_action: 'settle',
        microcredits: 800,
        note: 'operator review',
      }),
    )
  })

  test('resolveOrdersBatch POST 条目并回传逐条结果汇总', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, {
        outcomes: [
          { order_id: 'o1', action: 'settle', status: 'settled', amount_microcredits: 800, message: '' },
          { order_id: 'o2', action: 'refund', status: 'failed', amount_microcredits: 0, message: 'illegal transition' },
        ],
        settled: 1,
        refunded: 0,
        failed: 1,
        skipped: 0,
      }),
    )
    const adapter = makeAdapter(fetchImpl)

    const result = await adapter.resolveOrdersBatch([
      { order_id: 'o1', action: 'settle', amount_microcredits: 800 },
      { order_id: 'o2', action: 'refund', amount_microcredits: 0 },
    ])
    expect(result.settled).toBe(1)
    expect(result.failed).toBe(1)
    expect(calls[0]?.init.method).toBe('POST')
    expect(calls[0]?.init.body).toBe(
      JSON.stringify({ items: [
        { order_id: 'o1', action: 'settle', amount_microcredits: 800 },
        { order_id: 'o2', action: 'refund', amount_microcredits: 0 },
      ] }),
    )
  })

  test('grantCredits POST 用户 / 金额 / 备注并解包账户快照（含真实版本）', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, {
        account: {
          user_id: 'u1',
          available_microcredits: 2_500_000,
          reserved_microcredits: 500_000,
          version: 7,
        },
      }),
    )
    const adapter = makeAdapter(fetchImpl)

    const account = await adapter.grantCredits({ userId: 'u1', amountMicrocredits: 500_000, memo: 'bonus' })
    expect(account.version).toBe(7)
    expect(calls[0]?.input).toBe('/billing/admin/grant')
    expect(calls[0]?.init.method).toBe('POST')
    expect(calls[0]?.init.body).toBe(
      JSON.stringify({ user_id: 'u1', microcredits: 500_000, memo: 'bonus' }),
    )
  })

  test('account 解包 {account} 信封，映射本人余额快照', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, {
        account: {
          user_id: 'u1',
          available_microcredits: 2_000_000,
          reserved_microcredits: 500_000,
          version: 3,
        },
      }),
    )
    const adapter = makeAdapter(fetchImpl)

    const account = await adapter.account()
    expect(account.user_id).toBe('u1')
    expect(account.available_microcredits).toBe(2_000_000)
    expect(account.reserved_microcredits).toBe(500_000)
    expect(account.version).toBe(3)
    expect(calls[0]?.input).toBe('/billing/account')
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
  })

  test('ledger 编码 limit/offset 并解码小写 {entries,total} 信封', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, {
        entries: [
          {
            id: 'e1',
            user_id: 'u1',
            entry_type: 'income',
            amount_microcredits: 1_000_000,
            available_after_microcredits: 2_000_000,
            reserved_after_microcredits: 0,
            available_delta_microcredits: 1_000_000,
            reserved_delta_microcredits: 0,
            reference_key: 'redeem:e1',
            order_id: '',
            actor_user_id: 'u1',
            memo: 'top up',
            created_at: '2026-12-18T00:00:00Z',
          },
        ],
        total: 1,
      }),
    )
    const adapter = makeAdapter(fetchImpl)

    const page = await adapter.ledger({ entry_type: 'income', limit: 20, offset: 0 })
    expect(page.total).toBe(1)
    expect(page.entries?.[0]?.id).toBe('e1')
    expect(calls[0]?.input).toBe('/billing/ledger?entry_type=income&limit=20&offset=0')
  })

  test('redeem POST 明文码并解包核销后账户快照', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, {
        account: {
          user_id: 'u1',
          available_microcredits: 2_500_000,
          reserved_microcredits: 500_000,
          version: 4,
        },
      }),
    )
    const adapter = makeAdapter(fetchImpl)

    const account = await adapter.redeem('CODE-123')

    expect(account.version).toBe(4)
    expect(calls[0]?.input).toBe('/billing/redeem')
    expect(calls[0]?.init.method).toBe('POST')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.init.body).toBe(JSON.stringify({ code: 'CODE-123' }))
  })

  test('redeem 已过期码归一为 code_expired 分类错误', async () => {
    const { fetchImpl } = fakeFetch(() =>
      jsonResponse(409, { code: 'billing.redeem_code_expired', message: 'expired' }),
    )
    await expect(makeAdapter(fetchImpl).redeem('CODE-123')).rejects.toMatchObject({
      kind: 'code_expired',
      status: 409,
      code: 'billing.redeem_code_expired',
    })
  })

  test('AbortSignal 透传；baseUrl 拼接端点', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, { entries: [], total: 0, page: 0, page_size: 0 }),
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
      [409, 'billing.redeem_code_expired', 'code_expired'],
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

  test('getCreditPolicy GET /billing/admin/credit-policy 并解码 policy + revision', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, {
        policy: {
          signup_bonus_microcredits: 1_500_000,
          checkin_bonus_microcredits: 200_000,
          enabled: true,
          daily_checkin_enabled: false,
        },
        revision: 4,
      }),
    )
    const adapter = makeAdapter(fetchImpl, '/api')
    const controller = new AbortController()

    const snapshot = await adapter.getCreditPolicy(controller.signal)

    expect(snapshot).toEqual({
      policy: {
        signupBonusMicrocredits: 1_500_000,
        checkinBonusMicrocredits: 200_000,
        enabled: true,
        dailyCheckinEnabled: false,
      },
      revision: 4,
    })
    expect(calls[0]?.input).toBe('/api/billing/admin/credit-policy')
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.init.signal).toBe(controller.signal)
  })

  test('saveCreditPolicy PUT snake_case policy + expected_revision 并返回最新快照', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, {
        policy: {
          signup_bonus_microcredits: 2_000_000,
          checkin_bonus_microcredits: 100_000,
          enabled: true,
          daily_checkin_enabled: true,
        },
        revision: 5,
      }),
    )
    const adapter = makeAdapter(fetchImpl)

    const snapshot = await adapter.saveCreditPolicy(
      {
        signupBonusMicrocredits: 2_000_000,
        checkinBonusMicrocredits: 100_000,
        enabled: true,
        dailyCheckinEnabled: true,
      },
      4,
    )

    expect(snapshot.revision).toBe(5)
    expect(snapshot.policy).toEqual({
      signupBonusMicrocredits: 2_000_000,
      checkinBonusMicrocredits: 100_000,
      enabled: true,
      dailyCheckinEnabled: true,
    })
    expect(calls[0]?.input).toBe('/billing/admin/credit-policy')
    expect(calls[0]?.init.method).toBe('PUT')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.init.body).toBe(
      JSON.stringify({
        policy: {
          signup_bonus_microcredits: 2_000_000,
          checkin_bonus_microcredits: 100_000,
          enabled: true,
          daily_checkin_enabled: true,
        },
        expected_revision: 4,
      }),
    )
  })

  test('resetCreditPolicy POST expected_revision 并解码重置后快照', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, {
        policy: {
          signup_bonus_microcredits: 0,
          checkin_bonus_microcredits: 0,
          enabled: true,
          daily_checkin_enabled: false,
        },
        revision: 6,
      }),
    )
    const adapter = makeAdapter(fetchImpl)

    const snapshot = await adapter.resetCreditPolicy(5)

    expect(snapshot).toEqual({
      policy: {
        signupBonusMicrocredits: 0,
        checkinBonusMicrocredits: 0,
        enabled: true,
        dailyCheckinEnabled: false,
      },
      revision: 6,
    })
    expect(calls[0]?.input).toBe('/billing/admin/credit-policy/reset')
    expect(calls[0]?.init.method).toBe('POST')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.init.body).toBe(JSON.stringify({ expected_revision: 5 }))
  })

  test('creditPolicy 信封缺失或 503/409 错误正确归一', async () => {
    const missing = fakeFetch(() => jsonResponse(200, { policy: null, revision: 1 }))
    await expect(makeAdapter(missing.fetchImpl).getCreditPolicy()).rejects.toMatchObject({
      kind: 'network',
      status: 0,
      code: '',
    })

    const missingRev = fakeFetch(() =>
      jsonResponse(200, {
        policy: {
          signup_bonus_microcredits: 0,
          checkin_bonus_microcredits: 0,
          enabled: true,
          daily_checkin_enabled: false,
        },
      }),
    )
    await expect(makeAdapter(missingRev.fetchImpl).getCreditPolicy()).rejects.toMatchObject({
      kind: 'network',
      status: 0,
      code: '',
    })

    const unavailable = fakeFetch(() =>
      jsonResponse(503, { code: 'billing.unavailable', message: 'credit policy service unavailable' }),
    )
    await expect(makeAdapter(unavailable.fetchImpl).getCreditPolicy()).rejects.toMatchObject({
      kind: 'unavailable',
      status: 503,
      code: 'billing.unavailable',
    })

    const conflict = fakeFetch(() =>
      jsonResponse(409, { code: 'billing.illegal_transition', message: 'stale revision' }),
    )
    await expect(makeAdapter(conflict.fetchImpl).resetCreditPolicy(1)).rejects.toMatchObject({
      kind: 'conflict',
      status: 409,
      code: 'billing.illegal_transition',
    })
  })
})
