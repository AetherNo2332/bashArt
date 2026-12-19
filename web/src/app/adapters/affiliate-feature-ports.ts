import type { AffiliateOverviewReaderPort } from '@/capabilities/affiliate'
import { REFERRAL_PAGE_SIZE } from '@/features/affiliate'
import type {
  AffiliatePorts,
  ReferralOverview,
  ReferralRecord,
  ReferralRecordPage,
} from '@/features/affiliate'

/**
 * affiliate 能力包 → 推广中心域端口翻译（装配层薄转发）。
 *
 * 只做 wire DTO ↔ 域形状映射：不判归属、不算佣金、不造推广链接；后端概览只返回推广码，
 * 推广链接字段以推广码投影（链接生成属后端 / 后续闭环）。失败归一为不可用空态，不造假数据。
 */

/** big.Int 兼容形状（number | string）归一为有限数；无法解析时归 0，不做金额换算。 */
function finite(value: number | string): number {
  const parsed = typeof value === 'number' ? value : Number(value)
  return Number.isFinite(parsed) ? parsed : 0
}

/** ISO 时间串归一为 epoch 毫秒；无法解析时归 0（空态展示）。 */
function epoch(iso: string): number {
  const parsed = Date.parse(iso)
  return Number.isFinite(parsed) ? parsed : 0
}

export function createAffiliateFeaturePorts(reader: AffiliateOverviewReaderPort): AffiliatePorts {
  return {
    async getReferralOverview(): Promise<ReferralOverview | null> {
      try {
        const overview = await reader.overview()
        return {
          available: true,
          link: overview.code,
          code: overview.code,
          commissionRate: overview.rate_bps / 100,
          stats: {
            registered: overview.stats.referred_count,
            paidUsers: overview.stats.paid_invitee_count,
            // 后端 affiliate 表不存订单本金，充值金额留 0（本金口径属 payment 读面，后续闭环）。
            rechargeAmount: 0,
            commissionCredits: finite(overview.stats.total_commission_microcredits),
          },
        }
      } catch {
        return null
      }
    },

    async getReferralRecords(kind, page): Promise<ReferralRecordPage> {
      try {
        if (kind === 'invite') {
          const result = await reader.invitees({ page, page_size: REFERRAL_PAGE_SIZE })
          const records: ReferralRecord[] = (result.invitees ?? []).map((invitee) => ({
            id: invitee.referred_user_id,
            kind: 'invite',
            description: invitee.referred_user_id,
            amount: finite(invitee.commission_microcredits),
            createdAt: epoch(invitee.created_at),
          }))
          return { records, total: result.total, page: result.page }
        }
        const result = await reader.ownCommissions({ page, page_size: REFERRAL_PAGE_SIZE })
        const records: ReferralRecord[] = (result.commissions ?? []).map((commission) => ({
          id: commission.id,
          kind: 'commission',
          description: commission.reference_key || commission.order_id,
          amount: finite(commission.amount_microcredits),
          createdAt: epoch(commission.created_at),
        }))
        return { records, total: result.total, page: result.page }
      } catch {
        return { records: [], total: 0, page }
      }
    },
  }
}
