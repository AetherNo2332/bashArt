import type {
  PaymentAdminExportPort,
  PaymentAdminReadPort,
  PaymentReconciliationPort,
} from '@/capabilities/payment'
import type { AdminListPage, AdminPorts, AdminRow } from '@/features/admin'

/**
 * payment 能力包 → admin 域端口翻译（装配层薄转发）。
 *
 * 仅映射后端真实存在且可被浏览器消费的轴：
 * - `listPayments` ← `GET /payment/admin/orders`（管理员订单列表）；
 * - `listPaymentReconciliations` ← `GET /payment/admin/reconciliations`（对账批次）；
 * - `listPaymentReconciliationItems` ← 批次明细分页；
 * - `exportPaymentReconciliationCsv` ← 按日对账报告 CSV；
 * - `exportPaymentOrdersCsv` / `exportPaymentRunsCsv` / `exportPaymentItemsCsv` ← 三条导出 CSV。
 *
 * 适配器只做字段改名 / 展示拼接，不重算支付规则：不算金额、不判权限、不造 URL；
 * 金额不做币种换算，`amount` 仅拼展示串（`AmountCents` + `Currency`）。
 *
 * 域端口 `Promise<Blob | null>` 语义：能力包端口失败抛分类化 `PaymentError`，
 * 这里归一为 `null`（未接通 / 不可用回退），不返回假成功回执；其余未接通轴沿用 fallback。
 */
export type PaymentAdminCapability = Pick<PaymentReconciliationPort, 'exportCsv'> &
  Pick<PaymentAdminReadPort, 'listOrders' | 'listReconciliations' | 'listReconciliationItems'> &
  PaymentAdminExportPort

export function createPaymentAdminPorts(
  payment: PaymentAdminCapability,
  fallback: AdminPorts,
): AdminPorts {
  return {
    ...fallback,

    async listPayments(): Promise<AdminListPage<AdminRow> | null> {
      const page = await payment.listOrders()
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

    async listPaymentReconciliations(): Promise<AdminListPage<AdminRow> | null> {
      const page = await payment.listReconciliations()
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

    async listPaymentReconciliationItems(runId: string): Promise<AdminListPage<AdminRow> | null> {
      const page = await payment.listReconciliationItems(runId)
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

    async exportPaymentReconciliationCsv(day: string, signal?: AbortSignal): Promise<Blob | null> {
      try {
        return await payment.exportCsv(day, signal)
      } catch {
        // 分类化失败（含 forbidden / 校验失败 / 网络 / abort）归一为不可用，不吞成假文件。
        return null
      }
    },

    async exportPaymentOrdersCsv(signal?: AbortSignal): Promise<Blob | null> {
      try {
        return await payment.exportOrdersCsv({}, signal)
      } catch {
        return null
      }
    },

    async exportPaymentRunsCsv(signal?: AbortSignal): Promise<Blob | null> {
      try {
        return await payment.exportReconciliationsCsv({}, signal)
      } catch {
        return null
      }
    },

    async exportPaymentItemsCsv(runId: string, signal?: AbortSignal): Promise<Blob | null> {
      try {
        return await payment.exportItemsCsv(runId, {}, signal)
      } catch {
        return null
      }
    },
  }
}
