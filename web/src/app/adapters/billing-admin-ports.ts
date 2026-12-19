import type {
  BillingAdminOrderReadPort,
  BillingAdminReadPort,
  BillingAdminWritePort,
} from '@/capabilities/billing'
import type { AdminListPage, AdminPorts, AdminRow, AdminWriteResult } from '@/features/admin'

/**
 * billing 能力包 → admin 域端口翻译（装配层薄转发）。
 *
 * 映射后端真实存在且可被浏览器消费的轴：
 * - `listCreditOperations` ← `GET /billing/admin/ledger`（跨用户账本流水）；
 * - `listRedemptionCodes` ← `GET /billing/admin/redeem-batches`（一行一批次）；
 * - `listBillingOrders` ← `GET /billing/admin/orders`（账单订单列表）；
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
  BillingAdminWritePort

/** big.Int 兼容形状（number | string）归一为有限数；无法解析时归 0，不做金额换算。 */
function toFiniteNumber(value: number | string): number {
  const parsed = typeof value === 'number' ? value : Number(value)
  return Number.isFinite(parsed) ? parsed : 0
}

/** 分类化写失败归一为 AdminWriteResult；成功回执携带对象 id，revision 由后端账本快照承担。 */
function writeResult(ok: boolean, id: string, kind: string, message: string): AdminWriteResult {
  return ok ? { ok: true, key: id, revision: 0 } : { ok: false, kind, message }
}

export function createBillingAdminPorts(
  billing: BillingAdminCapability,
  fallback: AdminPorts,
): AdminPorts {
  return {
    ...fallback,

    async listCreditOperations(): Promise<AdminListPage<AdminRow> | null> {
      const page = await billing.adminLedger()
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

    async listRedemptionCodes(): Promise<AdminListPage<AdminRow> | null> {
      const page = await billing.redeemBatches()
      const batches = page.Batches ?? []
      const rows: AdminRow[] = batches.map((batch) => ({
        code: batch.ID,
        note: batch.Note,
        amount: toFiniteNumber(batch.Microcredits),
        status: batch.Status,
        time: batch.CreatedAt,
        count: batch.Count,
        redeemedCount: batch.RedeemedCount,
        disabled: batch.Disabled,
      }))
      return { rows, total: page.Total, page: page.Page }
    },

    async listRedeemCodes(batchId: string): Promise<AdminListPage<AdminRow> | null> {
      const page = await billing.redeemCodes(batchId)
      const codes = page.Codes ?? []
      const rows: AdminRow[] = codes.map((code) => ({
        id: code.ID,
        batchId: code.BatchID,
        code: code.Code,
        amount: toFiniteNumber(code.AmountMicrocredits),
        status: code.Status,
        disabled: code.Disabled,
        redeemedBy: code.RedeemedBy,
        redeemedAt: code.RedeemedAt,
        createdAt: code.CreatedAt,
      }))
      return { rows, total: page.Total, page: page.Page }
    },

    async listBillingOrders(): Promise<AdminListPage<AdminRow> | null> {
      const page = await billing.listOrders()
      const orders = page.Orders ?? []
      const rows: AdminRow[] = orders.map((order) => ({
        order: order.ID,
        user: order.UserID,
        kind: order.Capability,
        amount: toFiniteNumber(order.ActualMicrocredits),
        status: order.Status,
        time: order.CreatedAt,
        reference: order.IdempotencyKey,
      }))
      return { rows, total: page.Total, page: page.Page }
    },

    async disableRedemptionBatch(id: string, note?: string): Promise<AdminWriteResult> {
      try {
        const batch = await billing.disableBatch(id, note)
        return writeResult(true, batch.ID, '', '')
      } catch (err) {
        const classified = err as { kind?: string; code?: string; message?: string }
        return writeResult(
          false,
          '',
          typeof classified.kind === 'string' ? classified.kind : 'unknown',
          typeof classified.message === 'string' ? classified.message : '',
        )
      }
    },

    async disableRedemptionCode(id: string, note?: string): Promise<AdminWriteResult> {
      try {
        const code = await billing.disableCode(id, note)
        return writeResult(true, code.ID, '', '')
      } catch (err) {
        const classified = err as { kind?: string; code?: string; message?: string }
        return writeResult(
          false,
          '',
          typeof classified.kind === 'string' ? classified.kind : 'unknown',
          typeof classified.message === 'string' ? classified.message : '',
        )
      }
    },
  }
}
