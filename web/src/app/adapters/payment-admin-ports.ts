import type {
  OrderQuery,
  PaymentAdminExportPort,
  PaymentAdminReadPort,
  PaymentAdminWritePort,
  PaymentOrder,
  PaymentReconciliationPort,
  ReconcileReport,
  ReconciliationItemQuery,
  ReconciliationQuery,
} from '@/capabilities/payment'
import type {
  AdminFailure,
  AdminListPage,
  AdminPaymentOrderQuery,
  AdminPaymentOrderResult,
  AdminPaymentOrderView,
  AdminPaymentReconcileReport,
  AdminPaymentReconcileResult,
  AdminPaymentReconciliationItemQuery,
  AdminPaymentReconciliationQuery,
  AdminPorts,
  AdminRow,
} from '@/features/admin'

/**
 * payment 能力包 → admin 域端口翻译（装配层薄转发）。
 *
 * 仅映射后端真实存在且可被浏览器消费的轴：
 * - 读轴：`GET /payment/admin/orders`、`GET /payment/admin/reconciliations`、
 *   `GET /payment/admin/reconciliations/{run_id}/items`；域 query 映射为后端真实筛选项
 *   （含 `page` / `page_size`），空值不下发，不伪造后端没有的筛选；
 * - 导出轴：按日对账 CSV（legacy `export?day=`）与三条 `export.csv`；
 * - 写轴：`POST /payment/admin/reconciliations`（手动对账）、
 *   `POST /payment/admin/orders/{id}/query|close`（查单 / 关单）。
 *
 * 适配器只做字段改名 / 展示拼接，不重算支付规则：不算金额、不判权限、不造 URL；
 * 金额不做币种换算，`amount` 仅拼展示串（`AmountCents` + `Currency`）。
 *
 * 错误约定：
 * - 读轴：能力包分类化 `PaymentError` 原样上抛（调用方据此落不可用态，不伪造空页）；
 * - 导出轴：分类化失败原样上抛（`AdminFailure` 形状；forbidden / 校验 / 网络 /
 *   unavailable 均保留），不归一为 null、不伪造文件；
 * - 写轴：分类化失败转为可判别回执 `{ok:false, kind, message, status, code}`；
 *   成功回执只携带后端真实返回的对账报告 / 订单视图。
 */
export type PaymentAdminCapability = Pick<PaymentReconciliationPort, 'exportCsv'> &
  Pick<PaymentAdminReadPort, 'listOrders' | 'listReconciliations' | 'listReconciliationItems'> &
  PaymentAdminExportPort &
  PaymentAdminWritePort

/** 域查询 → 能力包 OrderQuery（只搬运已声明字段，不补后端不存在的筛选）。 */
function toOrderQuery(query: AdminPaymentOrderQuery = {}): OrderQuery {
  const mapped: OrderQuery = {}
  if (query.status !== undefined) mapped.status = query.status
  if (query.keyword !== undefined) mapped.keyword = query.keyword
  if (query.provider !== undefined) mapped.provider = query.provider
  if (query.timeField !== undefined) mapped.time_field = query.timeField
  if (query.from !== undefined) mapped.from = query.from
  if (query.to !== undefined) mapped.to = query.to
  if (query.page !== undefined) mapped.page = query.page
  if (query.pageSize !== undefined) mapped.page_size = query.pageSize
  return mapped
}

/** 域查询 → 能力包 ReconciliationQuery。 */
function toReconciliationQuery(query: AdminPaymentReconciliationQuery = {}): ReconciliationQuery {
  const mapped: ReconciliationQuery = {}
  if (query.status !== undefined) mapped.status = query.status
  if (query.from !== undefined) mapped.from = query.from
  if (query.to !== undefined) mapped.to = query.to
  if (query.page !== undefined) mapped.page = query.page
  if (query.pageSize !== undefined) mapped.page_size = query.pageSize
  return mapped
}

/** 域查询 → 能力包 ReconciliationItemQuery（runId 走路径，不在 query 内）。 */
function toItemQuery(query: AdminPaymentReconciliationItemQuery = {}): ReconciliationItemQuery {
  const mapped: ReconciliationItemQuery = {}
  if (query.result !== undefined) mapped.result = query.result
  if (query.page !== undefined) mapped.page = query.page
  if (query.pageSize !== undefined) mapped.page_size = query.pageSize
  return mapped
}

/** 分类化错误对象 → 域失败事实；不解析 message 猜分类。 */
function toFailure(error: unknown): AdminFailure {
  if (typeof error === 'object' && error !== null) {
    const record = error as Record<string, unknown>
    const rawKind = typeof record.kind === 'string' ? record.kind.trim() : ''
    const kind =
      rawKind.length > 0
        ? rawKind
        : error instanceof Error && error.name === 'AbortError'
          ? 'aborted'
          : 'unknown'
    const message =
      typeof record.message === 'string'
        ? record.message
        : error instanceof Error
          ? error.message
          : ''
    const status = typeof record.status === 'number' ? record.status : 0
    const code = typeof record.code === 'string' ? record.code : ''
    return { kind, message, status, code }
  }
  if (typeof error === 'string') return { kind: 'unknown', message: error, status: 0, code: '' }
  return { kind: 'unknown', message: '', status: 0, code: '' }
}

/** 后端 `PaymentOrder` → 域订单视图（字段逐项搬运，不推导状态）。 */
function orderToView(order: PaymentOrder): AdminPaymentOrderView {
  return {
    id: order.ID,
    userId: order.UserID,
    productId: order.ProductID,
    provider: order.Provider,
    providerOrderId: order.ProviderOrderID,
    tradeNo: order.TradeNo,
    amountCents: order.AmountCents,
    paidCents: order.PaidCents,
    currency: order.Currency,
    status: order.Status,
    creditedMicrocredits: order.CreditedMicrocredits,
    stockReserved: order.StockReserved,
    idempotencyKey: order.IdempotencyKey,
    payUrl: order.PayURL,
    createdAt: order.CreatedAt,
    updatedAt: order.UpdatedAt,
    paidAt: order.PaidAt,
    creditedAt: order.CreditedAt,
  }
}

/** 后端 `ReconcileReport` → 域对账摘要投影；空明细归一为空数组。 */
function reportToView(report: ReconcileReport): AdminPaymentReconcileReport {
  return {
    day: report.Day,
    runId: report.RunID,
    checked: report.Checked,
    mismatched: report.Mismatched,
    items: report.Items ?? [],
  }
}

export function createPaymentAdminPorts(
  payment: PaymentAdminCapability,
  fallback: AdminPorts,
): AdminPorts {
  return {
    ...fallback,

    async listPayments(
      query?: AdminPaymentOrderQuery,
    ): Promise<AdminListPage<AdminRow> | null> {
      const page = await payment.listOrders(toOrderQuery(query))
      const orders = page.Orders ?? []
      const rows: AdminRow[] = orders.map((order) => ({
        order: order.ID,
        user: order.UserID,
        amount: `${order.AmountCents} ${order.Currency}`.trim(),
        status: order.Status,
        time: order.CreatedAt,
      }))
      return { rows, total: page.Total, page: page.Page }
    },

    async listPaymentReconciliations(
      query?: AdminPaymentReconciliationQuery,
    ): Promise<AdminListPage<AdminRow> | null> {
      const page = await payment.listReconciliations(toReconciliationQuery(query))
      const runs = page.Runs ?? []
      const rows: AdminRow[] = runs.map((run) => ({
        id: run.ID,
        day: run.Day,
        checked: run.Checked,
        mismatched: run.Mismatched,
        status: run.Status,
        time: run.CreatedAt,
      }))
      return { rows, total: page.Total, page: page.Page }
    },

    async listPaymentReconciliationItems(
      runId: string,
      query?: AdminPaymentReconciliationItemQuery,
    ): Promise<AdminListPage<AdminRow> | null> {
      const page = await payment.listReconciliationItems(runId, toItemQuery(query))
      const items = page.Items ?? []
      const rows: AdminRow[] = items.map((item) => ({
        order: item.PaymentOrderID,
        kind: item.Kind,
        reference: item.ID,
        time: item.CreatedAt,
        memo: item.Detail,
      }))
      return { rows, total: page.Total, page: page.Page }
    },

    // 导出轴：分类化失败原样上抛（保留 kind / status / code / message），不吞成 null。
    async exportPaymentReconciliationCsv(day: string, signal?: AbortSignal): Promise<Blob> {
      return payment.exportCsv(day, signal)
    },

    async exportPaymentOrdersCsv(signal?: AbortSignal): Promise<Blob> {
      return payment.exportOrdersCsv({}, signal)
    },

    async exportPaymentRunsCsv(signal?: AbortSignal): Promise<Blob> {
      return payment.exportReconciliationsCsv({}, signal)
    },

    async exportPaymentItemsCsv(runId: string, signal?: AbortSignal): Promise<Blob> {
      return payment.exportItemsCsv(runId, {}, signal)
    },

    async runPaymentReconciliation(
      day: string,
      signal?: AbortSignal,
    ): Promise<AdminPaymentReconcileResult> {
      try {
        const report = await payment.runReconciliation(day, signal)
        return { ok: true, report: reportToView(report) }
      } catch (err) {
        return { ok: false, ...toFailure(err) }
      }
    },

    async queryPaymentOrder(
      orderId: string,
      signal?: AbortSignal,
    ): Promise<AdminPaymentOrderResult> {
      try {
        const order = await payment.queryOrder(orderId, signal)
        return { ok: true, order: orderToView(order) }
      } catch (err) {
        return { ok: false, ...toFailure(err) }
      }
    },

    async closePaymentOrder(
      orderId: string,
      signal?: AbortSignal,
    ): Promise<AdminPaymentOrderResult> {
      try {
        const order = await payment.closeOrder(orderId, signal)
        return { ok: true, order: orderToView(order) }
      } catch (err) {
        return { ok: false, ...toFailure(err) }
      }
    },
  }
}
