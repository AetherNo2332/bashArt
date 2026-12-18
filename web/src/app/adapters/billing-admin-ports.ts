import type { BillingAdminReadPort } from '@/capabilities/billing'
import type { AdminListPage, AdminPorts, AdminRow } from '@/features/admin'

/**
 * billing 能力包 → admin 域端口翻译（装配层薄转发）。
 *
 * 仅映射后端真实存在且可被浏览器消费的读轴：
 * - `listCreditOperations` ← `GET /billing/admin/ledger`（跨用户账本流水）；
 * - `listRedemptionCodes` ← `GET /billing/admin/redeem-batches`（一行一批次；
 *   批次内单码明细读轴已在能力包暴露，明细 UI 留第二轮）。
 *
 * 适配器只做字段改名 / 展示拼接，不重算账本规则：不算金额、不判权限、不判归属；
 * 流水无状态概念，`status` 留空，参考键 / 备注 / 订单号 / 操作者作为附加行字段透传。
 */
export type BillingAdminCapability = Pick<BillingAdminReadPort, 'adminLedger' | 'redeemBatches'>

/** big.Int 兼容形状（number | string）归一为有限数；无法解析时归 0，不做金额换算。 */
function toFiniteNumber(value: number | string): number {
  const parsed = typeof value === 'number' ? value : Number(value)
  return Number.isFinite(parsed) ? parsed : 0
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
      }))
      return { rows, total: page.Total, page: page.Page }
    },
  }
}
