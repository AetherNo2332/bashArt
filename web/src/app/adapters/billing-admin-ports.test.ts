import { describe, expect, test } from 'bun:test'
import { createUnavailableAdminPorts } from '@/features/admin'
import type { Order, OrderMetrics, OrderPage } from '@/capabilities/billing'
import { createBillingAdminPorts, type BillingAdminCapability } from './billing-admin-ports'

/**
 * billing 能力包 → admin 域端口翻译窄测：
 * 账本 / 批次 / 单码 / 账单订单 query 透传（含 keyword、page/page_size），
 * 批次计数（available/expired）与订单 reserved/refunded 投影，调账 memo / 核对 note 转发。
 */

function makePorts(fake: Partial<BillingAdminCapability>) {
  return createBillingAdminPorts(
    fake as unknown as BillingAdminCapability,
    createUnavailableAdminPorts(),
  )
}

describe('billing → admin 账本流水 query 透传与行投影', () => {
  test('listCreditOperations 将域 query 映射为 LedgerQuery（snake_case）并投影流水行', async () => {
    const calls: unknown[] = []
    const ports = makePorts({
      async adminLedger(query) {
        calls.push(query)
        return {
          entries: [
            {
              id: 'e1',
              user_id: 'u1',
              entry_type: 'credit',
              amount_microcredits: 500_000,
              available_after_microcredits: 500_000,
              reserved_after_microcredits: 0,
              available_delta_microcredits: 500_000,
              reserved_delta_microcredits: 0,
              reference_key: 'ref-1',
              order_id: '',
              actor_user_id: 'admin',
              memo: 'bonus',
              created_at: '2026-12-18T00:00:00Z',
            },
          ],
          total: 1,
          page: 2,
          page_size: 10,
        }
      },
    })

    const page = await ports.listCreditOperations({
      user: 'u1',
      entryType: 'credit',
      from: '2026-12-01',
      to: '2026-12-18',
      page: 2,
      pageSize: 10,
    })

    expect(calls).toEqual([
      {
        user_id: 'u1',
        entry_type: 'credit',
        from: '2026-12-01',
        to: '2026-12-18',
        page: 2,
        page_size: 10,
      },
    ])
    expect(page.rows).toEqual([
      {
        user: 'u1',
        kind: 'credit',
        amount: 500_000,
        status: '',
        time: '2026-12-18T00:00:00Z',
        reference: 'ref-1',
        memo: 'bonus',
        orderId: '',
        actor: 'admin',
      },
    ])
    expect(page.total).toBe(1)
  })
})

describe('billing → admin 兑换码批次 query 与计数投影', () => {
  test('listRedemptionCodes 透传 keyword/status 并投影 AvailableCount/ExpiredCount', async () => {
    const calls: unknown[] = []
    const ports = makePorts({
      async redeemBatches(query) {
        calls.push(query)
        return {
          batches: [
            {
              id: 'b1',
              created_by: 'admin',
              count: 10,
              redeemed_count: 6,
              available_count: 3,
              expired_count: 1,
              status: 'active',
              microcredits: 500,
              note: 'campaign',
              created_at: '2026-12-18T00:00:00Z',
              disabled: false,
              disabled_at: '',
              disabled_by: '',
              expires_at: '0001-01-01T00:00:00Z',
              codes: [],
            },
          ],
          total: 1,
          page: 1,
          page_size: 20,
        }
      },
    })

    const page = await ports.listRedemptionCodes({ status: 'active', keyword: 'campaign', page: 1, pageSize: 20 })

    expect(calls).toEqual([{ status: 'active', keyword: 'campaign', page: 1, page_size: 20 }])
    expect(page.rows).toEqual([
      {
        code: 'b1',
        note: 'campaign',
        amount: 500,
        status: 'active',
        time: '2026-12-18T00:00:00Z',
        count: 10,
        redeemedCount: 6,
        availableCount: 3,
        expiredCount: 1,
        disabled: false,
        expiresAt: '',
      },
    ])
  })

  test('listRedeemCodes 透传单码 keyword/status', async () => {
    const calls: Array<{ batchId: string; query: unknown }> = []
    const ports = makePorts({
      async redeemCodes(batchId, query) {
        calls.push({ batchId, query })
        return { codes: [], total: 0, page: 1, page_size: 20 }
      },
    })

    await ports.listRedeemCodes('b1', { status: 'redeemed', keyword: 'suffix', page: 2, pageSize: 10 })

    expect(calls).toEqual([
      { batchId: 'b1', query: { status: 'redeemed', keyword: 'suffix', page: 2, page_size: 10 } },
    ])
  })
})

describe('billing → admin 账单订单 query 与金额投影', () => {
  test('listBillingOrders 透传 keyword/user/capability/status/from/to 并投影 reserved/refunded', async () => {
    const calls: unknown[] = []
    const ports = makePorts({
      async listOrders(query) {
        calls.push(query)
        return {
          orders: [
            {
              id: 'o1',
              user_id: 'u1',
              capability: 'image',
              status: 'settled',
              billing_mode: 'per_second',
              reserved_microcredits: 1_000_000,
              actual_microcredits: 600_000,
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
          page_size: 20,
        } as unknown as OrderPage
      },
    })

    const page = await ports.listBillingOrders({
      user: 'u1',
      capability: 'image',
      status: 'settled',
      keyword: 'o1',
      from: '2026-12-01',
      to: '2026-12-18',
      page: 1,
      pageSize: 20,
    })

    expect(calls).toEqual([
      {
        user_id: 'u1',
        capability: 'image',
        status: 'settled',
        keyword: 'o1',
        from: '2026-12-01',
        to: '2026-12-18',
        page: 1,
        page_size: 20,
      },
    ])
    expect(page.rows).toEqual([
      {
        order: 'o1',
        user: 'u1',
        kind: 'image',
        amount: 600_000,
        reserved: 1_000_000,
        refunded: 0,
        status: 'settled',
        time: '2026-12-18T00:00:00Z',
        reference: 'idem-1',
        modelKey: 'gpt-image-1',
        modelCode: 'gpt-image',
        modelName: 'GPT Image',
        model: 'GPT Image',
      },
    ])
  })

  test('listBillingOrders 模型列回退：名称→编码→标识键，三者皆缺显式短横', async () => {
    const partial = makePorts({
      async listOrders() {
        return {
          orders: [
            {
              id: 'o2',
              user_id: 'u2',
              capability: 'video',
              status: 'settled',
              billing_mode: 'per_second',
              reserved_microcredits: 0,
              actual_microcredits: 0,
              refunded_microcredits: 0,
              provider_req_id: '',
              idempotency_key: 'idem-2',
              uncertain_reason: '',
              model_code: 'seedance',
              created_at: '2026-12-18T00:00:00Z',
              updated_at: '2026-12-18T00:01:00Z',
            },
          ],
          total: 1,
          page: 1,
          page_size: 20,
        } as unknown as OrderPage
      },
    })
    const partialPage = await partial.listBillingOrders()
    expect(partialPage.rows[0]).toMatchObject({
      modelKey: '',
      modelCode: 'seedance',
      modelName: '',
      model: 'seedance',
    })

    const none = makePorts({
      async listOrders() {
        return {
          orders: [
            {
              id: 'o3',
              user_id: 'u3',
              capability: 'audio',
              status: 'refunded',
              billing_mode: 'per_second',
              reserved_microcredits: 0,
              actual_microcredits: 0,
              refunded_microcredits: 0,
              provider_req_id: '',
              idempotency_key: 'idem-3',
              uncertain_reason: '',
              created_at: '2026-12-18T00:00:00Z',
              updated_at: '2026-12-18T00:01:00Z',
            },
          ],
          total: 1,
          page: 1,
          page_size: 20,
        } as unknown as OrderPage
      },
    })
    const nonePage = await none.listBillingOrders()
    expect(nonePage.rows[0]).toMatchObject({
      modelKey: '',
      modelCode: '',
      modelName: '',
      model: '—',
    })
  })

  test('getOrderMetrics 投影 total/分组桶，未知成本订单原样保留；失败归一 null 不造假', async () => {
    const calls: unknown[] = []
    const ports = makePorts({
      async getOrderMetrics(query) {
        calls.push(query)
        return {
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
        } as unknown as OrderMetrics
      },
    })

    const metrics = await ports.getOrderMetrics({ capability: 'image', from: '2026-12-01', to: '2026-12-18' })

    expect(calls).toEqual([{ capability: 'image', from: '2026-12-01', to: '2026-12-18' }])
    expect(metrics).toEqual({
      total: {
        orders: 10,
        settledOrders: 8,
        revenueMicrocredits: 6_000_000,
        knownCostOrders: 7,
        unknownCostOrders: 3,
        costMicrocredits: 2_000_000,
        profitMicrocredits: 4_000_000,
        profitMarginBps: 6_667,
        costCoverageBps: 8_750,
      },
      groups: [
        {
          capability: 'image',
          bucket: {
            orders: 6,
            settledOrders: 5,
            revenueMicrocredits: 4_000_000,
            knownCostOrders: 4,
            unknownCostOrders: 2,
            costMicrocredits: 1_500_000,
            profitMicrocredits: 2_500_000,
            profitMarginBps: 6_250,
            costCoverageBps: 8_000,
          },
        },
      ],
    })

    const failing = makePorts({
      async getOrderMetrics() {
        throw new Error('boom')
      },
    })
    await expect(failing.getOrderMetrics()).resolves.toBeNull()
  })
})

describe('billing → admin 写轴备注转发', () => {
  test('grantCredits 转发 memo 并返回账户快照版本', async () => {
    const calls: Array<{ userId: string; amountMicrocredits: number; memo?: string }> = []
    const ports = makePorts({
      async grantCredits(input) {
        calls.push(input)
        return { user_id: 'u1', version: 7, available_microcredits: 500_000, reserved_microcredits: 0 }
      },
    })

    const result = await ports.grantCredits('u1', 500_000, 'bonus grant')

    expect(calls).toEqual([{ userId: 'u1', amountMicrocredits: 500_000, memo: 'bonus grant' }])
    expect(result).toEqual({ ok: true, key: 'u1', revision: 7 })
  })

  test('resolveBillingOrder 转发 note 到核对写轴', async () => {
    const calls: Array<{ orderId: string; action: string; amountMicrocredits: number; note?: string }> = []
    const ports = makePorts({
      async resolveOrder(input) {
        calls.push(input)
        return {
          id: 'o1',
          user_id: 'u1',
          capability: 'image',
          status: 'refunded',
          billing_mode: 'per_second',
          reserved_microcredits: 0,
          actual_microcredits: 0,
          refunded_microcredits: 1_000_000,
          provider_req_id: '',
          idempotency_key: 'idem-1',
          uncertain_reason: '',
          created_at: '2026-12-18T00:00:00Z',
          updated_at: '2026-12-18T00:01:00Z',
        } as unknown as Order
      },
    })

    const result = await ports.resolveBillingOrder({
      orderId: 'o1',
      action: 'refund',
      amountMicrocredits: 1_000_000,
      note: 'manual resolve',
    })

    expect(calls).toEqual([
      { orderId: 'o1', action: 'refund', amountMicrocredits: 1_000_000, note: 'manual resolve' },
    ])
    expect(result).toEqual({ ok: true, key: 'o1', revision: null })
  })

  test('disableRedemptionBatch 转发批次 id 与备注，回执 revision 显式 null', async () => {
    const calls: Array<{ batchId: string; note?: string }> = []
    const ports = makePorts({
      async disableBatch(batchId, note) {
        calls.push({ batchId, note })
        return {
          id: 'b1',
          created_by: 'admin',
          count: 10,
          redeemed_count: 6,
          available_count: 3,
          expired_count: 1,
          status: 'active',
          microcredits: 500,
          note: 'campaign',
          created_at: '2026-12-18T00:00:00Z',
          disabled: true,
          disabled_at: '',
          disabled_by: '',
          expires_at: '',
          codes: [],
        }
      },
    })

    const result = await ports.disableRedemptionBatch('b1', '过期停用')

    expect(calls).toEqual([{ batchId: 'b1', note: '过期停用' }])
    expect(result).toEqual({ ok: true, key: 'b1', revision: null })
  })

  test('disableRedemptionCode 转发单码 id 与备注，回执 revision 显式 null', async () => {
    const calls: Array<{ codeId: string; note?: string }> = []
    const ports = makePorts({
      async disableCode(codeId, note) {
        calls.push({ codeId, note })
        return {
          id: 'c1',
          batch_id: 'b1',
          code_suffix: '****',
          amount_microcredits: 500,
          status: 'active',
          disabled: true,
          redeemed_by: '',
          redeemed_at: '',
          disabled_at: '',
          disabled_by: '',
          created_at: '2026-12-18T00:00:00Z',
          expires_at: '',
        }
      },
    })

    const result = await ports.disableRedemptionCode('c1')

    expect(calls).toEqual([{ codeId: 'c1', note: undefined }])
    expect(result).toEqual({ ok: true, key: 'c1', revision: null })
  })
})
