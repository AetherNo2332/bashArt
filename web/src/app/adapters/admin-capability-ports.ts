import type { AffiliateAdminPort } from '@/capabilities/affiliate'
import type { AdminListPage, AdminPorts, AdminRow } from '@/features/admin'

/**
 * affiliate 能力包 → admin 端口翻译（装配层）。
 *
 * 只翻译后台佣金列表这一条能力轴：调 `/affiliate/admin/commissions`，把
 * `CommissionPage` 映射成 `AdminListPage<AdminRow>`（列 key 对齐 admin 注册表
 * 的 COL_USER / COL_KIND / COL_AMOUNT / COL_TIME）。其余 admin 端口原样回退。
 */

function toFiniteNumber(value: number | string): number {
  const parsed = typeof value === 'number' ? value : Number(value)
  return Number.isFinite(parsed) ? parsed : 0
}

export function createAdminCapabilityPorts(
  affiliate: Pick<AffiliateAdminPort, 'commissions'>,
  fallback: AdminPorts,
): AdminPorts {
  return {
    ...fallback,
    async listAffiliateCommissions(): Promise<AdminListPage<AdminRow> | null> {
      const result = await affiliate.commissions({ page: 1, page_size: 20 })
      const commissions = result.commissions ?? []
      const rows: AdminRow[] = commissions.map((record) => ({
        user: `${record.referrer_user_id} → ${record.referred_user_id}`,
        kind: record.reference_key,
        amount: toFiniteNumber(record.amount_microcredits),
        time: record.created_at,
      }))
      return { rows, total: result.total, page: result.page }
    },
  }
}