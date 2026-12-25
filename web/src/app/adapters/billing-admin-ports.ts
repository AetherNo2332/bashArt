import type {
  BillingAdminMetricsPort,
  BillingAdminOrderReadPort,
  BillingAdminReadPort,
  BillingAdminWritePort,
  LedgerQuery,
  OrderMetricsBucket,
  OrderMetricsQuery,
  OrderQuery,
  RedeemBatchQuery,
  RedeemCodeQuery,
} from '@/capabilities/billing'
import { toFiniteNumber } from '@/foundation/normalize'
import type {
  AdminBillingOrderQuery,
  AdminLedgerQuery,
  AdminListPage,
  AdminOrderMetrics,
  AdminOrderMetricsBucket,
  AdminOrderMetricsQuery,
  AdminPorts,
  AdminRedeemBatchQuery,
  AdminRedeemCodeQuery,
  AdminRow,
  AdminWriteResult,
  BillingBulkResolveResult,
  BillingResolveDraft,
  RedeemBatchCreateResult,
  RedeemBatchDraft,
} from '@/features/admin'

/**
 * billing 能力包 → admin 域端口翻译（装配层薄转发）。
 *
 * 映射后端真实存在且可被浏览器消费的轴：
 * - `listCreditOperations` ← `GET /billing/admin/ledger`（跨用户账本流水）；
 * - `listRedemptionCodes` ← `GET /billing/admin/redeem-batches`（一行一批次）；
 * - `listBillingOrders` ← `GET /billing/admin/orders`（账单订单列表）；
 * - `createRedeemBatch` ← `POST /billing/admin/redeem-batches`（一次性明文码回执）；
 * - `resolveBillingOrder` / `resolveBillingOrdersBatch` ← 单订单 / 批量核对；
 * - `grantCredits` ← `POST /billing/admin/grant`（手工调额，回执带真实 CAS 版本）；
 * - `disableRedemptionBatch` / `disableRedemptionCode` ← 批次 / 单码禁用写轴。
 *
 * 适配器只做字段改名 / 展示拼接，不重算账本规则：不算金额、不判权限、不判归属；
 * 流水无状态概念，`status` 留空，参考键 / 备注 / 订单号 / 操作者作为附加行字段透传。
 */
export type BillingAdminCapability = Pick<
  BillingAdminReadPort,
  'adminLedger' | 'redeemBatches' | 'redeemCodes'
> &
  Pick<BillingAdminOrderReadPort, 'listOrders'> &
  BillingAdminMetricsPort &
  BillingAdminWritePort

/** 分类化错误归一为机器可读 kind + 后端 message；未识别归 unknown。 */
function classifyError(err: unknown): { kind: string; message: string } {
  const classified = err as { kind?: string; message?: string }
  return {
    kind: typeof classified.kind === 'string' ? classified.kind : 'unknown',
    message: typeof classified.message === 'string' ? classified.message : '',
  }
}

/** 域账本筛选 → 能力包 LedgerQuery（只搬运已声明字段，空值不下发）。 */
function toLedgerQuery(query: AdminLedgerQuery = {}): LedgerQuery {
  const mapped: LedgerQuery = {}
  if (query.user !== undefined) mapped.user_id = query.user
  if (query.entryType !== undefined) mapped.entry_type = query.entryType
  if (query.from !== undefined) mapped.from = query.from
  if (query.to !== undefined) mapped.to = query.to
  if (query.page !== undefined) mapped.page = query.page
  if (query.pageSize !== undefined) mapped.page_size = query.pageSize
  return mapped
}

/** 域批次筛选 → 能力包 RedeemBatchQuery。 */
function toBatchQuery(query: AdminRedeemBatchQuery = {}): RedeemBatchQuery {
  const mapped: RedeemBatchQuery = {}
  if (query.status !== undefined) mapped.status = query.status
  if (query.keyword !== undefined) mapped.keyword = query.keyword
  if (query.page !== undefined) mapped.page = query.page
  if (query.pageSize !== undefined) mapped.page_size = query.pageSize
  return mapped
}

/** 域单码筛选 → 能力包 RedeemCodeQuery。 */
function toCodeQuery(query: AdminRedeemCodeQuery = {}): RedeemCodeQuery {
  const mapped: RedeemCodeQuery = {}
  if (query.status !== undefined) mapped.status = query.status
  if (query.keyword !== undefined) mapped.keyword = query.keyword
  if (query.page !== undefined) mapped.page = query.page
  if (query.pageSize !== undefined) mapped.page_size = query.pageSize
  return mapped
}

/** 成本/利润聚合桶 wire → 域视图；金额单位微积分，BPS 原样透传，不换算。 */
function metricsBucketFromWire(bucket: OrderMetricsBucket): AdminOrderMetricsBucket {
  return {
    orders: bucket.orders,
    settledOrders: bucket.settled_orders,
    revenueMicrocredits: bucket.revenue_microcredits,
    knownCostOrders: bucket.known_cost_orders,
    unknownCostOrders: bucket.unknown_cost_orders,
    costMicrocredits: bucket.cost_microcredits,
    profitMicrocredits: bucket.profit_microcredits,
    profitMarginBps: bucket.profit_margin_bps,
    costCoverageBps: bucket.cost_coverage_bps,
  }
}

/** 域成本/利润筛选 → 能力包 OrderMetricsQuery；空值不下发。 */
function toMetricsQuery(query?: AdminOrderMetricsQuery): OrderMetricsQuery {
  const mapped: OrderMetricsQuery = {}
  if (query?.capability !== undefined) mapped.capability = query.capability
  if (query?.from !== undefined) mapped.from = query.from
  if (query?.to !== undefined) mapped.to = query.to
  return mapped
}

/** 域账单订单筛选 → 能力包 OrderQuery。 */
function toOrderQuery(query: AdminBillingOrderQuery = {}): OrderQuery {
  const mapped: OrderQuery = {}
  if (query.user !== undefined) mapped.user_id = query.user
  if (query.capability !== undefined) mapped.capability = query.capability
  if (query.status !== undefined) mapped.status = query.status
  if (query.keyword !== undefined) mapped.keyword = query.keyword
  if (query.from !== undefined) mapped.from = query.from
  if (query.to !== undefined) mapped.to = query.to
  if (query.page !== undefined) mapped.page = query.page
  if (query.pageSize !== undefined) mapped.page_size = query.pageSize
  return mapped
}

/**
 * 成功回执：revision 只来自后端真实版本字段。
 * billing 域仅 `Account`（手工调额回执）携带 CAS 版本；订单 / 批次 / 单码实体均无版本列，
 * 显式返回 `null`，不伪造 0。
 */
function writeSuccess(id: string, revision: number | null): AdminWriteResult {
  return { ok: true, key: id, revision }
}

function writeFailure(kind: string, message: string): AdminWriteResult {
  return { ok: false, kind, message }
}

/**
 * 后端 `time.Time` 零值序列化为 `0001-01-01T00:00:00Z`（无有效期）；
 * 展示层把它归一为''（表格显示为空），非零有效期原样保留 RFC3339 UTC。
 */
function displayExpiresAt(raw: string | undefined): string {
  if (!raw || raw.startsWith('0001-01-01')) return ''
  return raw
}

export function createBillingAdminPorts(
  billing: BillingAdminCapability,
  fallback: AdminPorts,
): AdminPorts {
  return {
    ...fallback,

    async listCreditOperations(
      query?: AdminLedgerQuery,
    ): Promise<AdminListPage<AdminRow>> {
      const page = await billing.adminLedger(toLedgerQuery(query))
      const entries = page.Entries ?? []
      const rows: AdminRow[] = entries.map((entry) => ({
        user: entry.UserID,
        kind: entry.EntryType,
        amount: toFiniteNumber(entry.AmountMicrocredits),
        status: '',
        time: entry.CreatedAt,
        reference: entry.ReferenceKey,
        memo: entry.Memo,
        orderId: entry.OrderID,
        actor: entry.ActorUserID,
      }))
      return { rows, total: page.Total, page: page.Page }
    },

    async listRedemptionCodes(
      query?: AdminRedeemBatchQuery,
    ): Promise<AdminListPage<AdminRow>> {
      const page = await billing.redeemBatches(toBatchQuery(query))
      const batches = page.Batches ?? []
      const rows: AdminRow[] = batches.map((batch) => ({
        code: batch.ID,
        note: batch.Note,
        amount: toFiniteNumber(batch.Microcredits),
        status: batch.Status,
        time: batch.CreatedAt,
        count: batch.Count,
        redeemedCount: batch.RedeemedCount,
        availableCount: batch.AvailableCount ?? 0,
        expiredCount: batch.ExpiredCount ?? 0,
        disabled: batch.Disabled,
        expiresAt: displayExpiresAt(batch.ExpiresAt),
      }))
      return { rows, total: page.Total, page: page.Page }
    },

    async listRedeemCodes(
      batchId: string,
      query?: AdminRedeemCodeQuery,
    ): Promise<AdminListPage<AdminRow>> {
      const page = await billing.redeemCodes(batchId, toCodeQuery(query))
      const codes = page.Codes ?? []
      const rows: AdminRow[] = codes.map((code) => ({
        id: code.ID,
        batchId: code.BatchID,
        codeSuffix: code.CodeSuffix,
        amount: toFiniteNumber(code.AmountMicrocredits),
        status: code.Status,
        disabled: code.Disabled,
        redeemedBy: code.RedeemedBy,
        redeemedAt: code.RedeemedAt,
        createdAt: code.CreatedAt,
        expiresAt: displayExpiresAt(code.ExpiresAt),
      }))
      return { rows, total: page.Total, page: page.Page }
    },

    async listBillingOrders(
      query?: AdminBillingOrderQuery,
    ): Promise<AdminListPage<AdminRow>> {
      const page = await billing.listOrders(toOrderQuery(query))
      const orders = page.Orders ?? []
      const rows: AdminRow[] = orders.map((order) => ({
        order: order.ID,
        user: order.UserID,
        kind: order.Capability,
        amount: toFiniteNumber(order.ActualMicrocredits),
        reserved: toFiniteNumber(order.ReservedMicrocredits),
        refunded: toFiniteNumber(order.RefundedMicrocredits),
        status: order.Status,
        time: order.CreatedAt,
        reference: order.IdempotencyKey,
        modelKey: order.model_key ?? '',
        modelCode: order.model_code ?? '',
        modelName: order.model_name ?? '',
        // 模型列回退：展示名 → 编码 → 标识键；三者皆缺显式短横，不隐藏列、不造值。
        model: order.model_name || order.model_code || order.model_key || '—',
      }))
      return { rows, total: page.Total, page: page.Page }
    },

    async getOrderMetrics(query?: AdminOrderMetricsQuery): Promise<AdminOrderMetrics | null> {
      try {
        const wire = await billing.getOrderMetrics(toMetricsQuery(query))
        return {
          total: metricsBucketFromWire(wire.total),
          groups: (wire.groups ?? []).map((group) => ({
            capability: group.capability,
            bucket: metricsBucketFromWire(group),
          })),
        }
      } catch {
        // 概览聚合未接通 / 失败：归一为 null，不造假零值指标。
        return null
      }
    },

    async disableRedemptionBatch(id: string, note?: string): Promise<AdminWriteResult> {
      try {
        const batch = await billing.disableBatch(id, note)
        // 批次实体无 CAS 版本列：revision 显式 null。
        return writeSuccess(batch.ID, null)
      } catch (err) {
        const { kind, message } = classifyError(err)
        return writeFailure(kind, message)
      }
    },

    async disableRedemptionCode(id: string, note?: string): Promise<AdminWriteResult> {
      try {
        const code = await billing.disableCode(id, note)
        // 单码实体无 CAS 版本列：revision 显式 null。
        return writeSuccess(code.ID, null)
      } catch (err) {
        const { kind, message } = classifyError(err)
        return writeFailure(kind, message)
      }
    },

    async createRedeemBatch(draft: RedeemBatchDraft): Promise<RedeemBatchCreateResult> {
      try {
        const batch = await billing.createRedeemBatch({
          microcredits: draft.microcredits,
          count: draft.count,
          note: draft.note,
          expiresAt: draft.expiresAt,
        })
        // 明文码仅在创建响应一次性返回；列表回显不再携带 Codes。
        return {
          ok: true,
          key: batch.ID,
          revision: null,
          codes: batch.Codes ?? [],
          expiresAt: displayExpiresAt(batch.ExpiresAt),
        }
      } catch (err) {
        const { kind, message } = classifyError(err)
        return { ok: false, kind, message }
      }
    },

    async resolveBillingOrder(draft: BillingResolveDraft): Promise<AdminWriteResult> {
      try {
        const order = await billing.resolveOrder({
          orderId: draft.orderId,
          action: draft.action,
          amountMicrocredits: draft.amountMicrocredits,
          note: draft.note,
        })
        // 订单实体无 CAS 版本列：revision 显式 null。
        return writeSuccess(order.ID, null)
      } catch (err) {
        const { kind, message } = classifyError(err)
        return writeFailure(kind, message)
      }
    },

    async resolveBillingOrdersBatch(
      items: BillingResolveDraft[],
    ): Promise<BillingBulkResolveResult> {
      try {
        const result = await billing.resolveOrdersBatch(
          items.map((item) => ({
            order_id: item.orderId,
            action: item.action,
            amount_microcredits: item.amountMicrocredits,
            note: item.note,
          })),
        )
        const failed = result.Outcomes.filter((outcome) => outcome.Status === 'failed').map(
          (outcome) => ({ orderId: outcome.OrderID, message: outcome.Message }),
        )
        return {
          resolved: result.Settled + result.Refunded,
          settled: result.Settled,
          refunded: result.Refunded,
          failedCount: result.Failed,
          skipped: result.Skipped,
          failed,
        }
      } catch {
        // 整批请求失败（网络 / 503 / 403）：空汇总，不逐条伪造成功。
        return {
          resolved: 0,
          settled: 0,
          refunded: 0,
          failedCount: items.length,
          skipped: 0,
          failed: items.map((item) => ({ orderId: item.orderId, message: '' })),
        }
      }
    },

    async grantCredits(
      userId: string,
      amountMicrocredits: number,
      memo?: string,
    ): Promise<AdminWriteResult> {
      try {
        const account = await billing.grantCredits({ userId, amountMicrocredits, memo })
        // Account 是 billing 域唯一携带真实 CAS 版本的实体：回执版本取自后端快照。
        return writeSuccess(account.UserID, account.Version)
      } catch (err) {
        const { kind, message } = classifyError(err)
        return writeFailure(kind, message)
      }
    },
  }
}
