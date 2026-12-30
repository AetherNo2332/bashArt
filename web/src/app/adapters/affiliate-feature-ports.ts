import {
  referralLink,
  type AffiliateBonusPort,
  type AffiliateOverviewReaderPort,
} from '@/capabilities/affiliate'
import { toFiniteNumber } from '@/foundation/normalize'
import { REFERRAL_PAGE_SIZE, microcreditsToCredits } from '@/features/affiliate'
import type {
  AffiliatePorts,
  ReferralOverview,
  ReferralRecord,
  ReferralRecordPage,
} from '@/features/affiliate'

/**
 * affiliate 能力包 → 推广中心域端口翻译（装配层薄转发）。
 *
 * 只做 wire DTO ↔ 域形状映射：不判归属、不算佣金；推广链接由能力包纯函数
 * `referralLink` 按 R3 派生（origin 取当前浏览器源），不在此拼串；名称用后端
 * 脱敏结果，前端不造掩码；失败归一为不可用空态，不造假数据。
 */

/** ISO 时间串归一为 epoch 毫秒；无法解析时归 0（空态展示）。 */
function epoch(iso: string): number {
  const parsed = Date.parse(iso)
  return Number.isFinite(parsed) ? parsed : 0
}

/** 后端脱敏名空串时回退用户 ID；不自行拼掩码。 */
function displayName(name: string | null | undefined, fallbackId: string): string {
  return typeof name === 'string' && name.trim() !== '' ? name : fallbackId
}

/** 推广读轴 + 奖励签到轴；app 可按需取任一轴注入。 */
type AffiliateFeatureReader = AffiliateOverviewReaderPort & AffiliateBonusPort

export function createAffiliateFeaturePorts(reader: AffiliateFeatureReader): AffiliatePorts {
  return {
    async getReferralOverview(): Promise<ReferralOverview | null> {
      try {
        const overview = await reader.overview()
        return {
          available: true,
          link: referralLink(overview.code, window.location.origin),
          code: overview.code,
          commissionRate: overview.rate_bps / 100,
          stats: {
            registered: overview.stats.referred_count,
            paidUsers: overview.stats.paid_invitee_count,
            rechargeAmount: toFiniteNumber(overview.stats.recharge_amount_cents),
            commissionCredits: microcreditsToCredits(
              overview.stats.total_commission_microcredits,
            ),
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
            referredName: displayName(invitee.referred_name, invitee.referred_user_id),
            amount: microcreditsToCredits(invitee.commission_microcredits),
            rechargeCents: 0,
            orderCredits: 0,
            rateBps: 0,
            createdAt: epoch(invitee.created_at),
          }))
          return { records, total: result.total, page: result.page }
        }
        const result = await reader.ownCommissions({ page, page_size: REFERRAL_PAGE_SIZE })
        const records: ReferralRecord[] = (result.commissions ?? []).map((commission) => ({
          id: commission.id,
          kind: 'commission',
          description: commission.reference_key || commission.order_id,
          referredName: displayName(commission.referred_name, commission.referred_user_id),
          amount: microcreditsToCredits(commission.amount_microcredits),
          rechargeCents: toFiniteNumber(commission.recharge_cents),
          orderCredits: microcreditsToCredits(commission.order_credits_microcredits),
          rateBps: toFiniteNumber(commission.rate_bps),
          createdAt: epoch(commission.created_at),
        }))
        return { records, total: result.total, page: result.page }
      } catch {
        return { records: [], total: 0, page }
      }
    },

    async getBonusStatus() {
      try {
        const status = await reader.bonusStatus()
        return {
          signupGranted: status.signup_granted,
          checkinClaimed: status.checkin_claimed,
          checkinToday: status.checkin_today,
          signupBonusCredits: microcreditsToCredits(status.signup_bonus_microcredits),
          checkinBonusCredits: microcreditsToCredits(status.checkin_bonus_microcredits),
        }
      } catch {
        return null
      }
    },

    async checkin() {
      try {
        const grant = await reader.checkin()
        return {
          ok: true as const,
          result: {
            granted: grant.granted,
            alreadyClaimed: grant.already_claimed,
            amountCredits: microcreditsToCredits(grant.amount_microcredits),
            checkinDate: grant.checkin_date,
          },
        }
      } catch (err) {
        const classified = err as { kind?: string; message?: string }
        return {
          ok: false as const,
          kind: typeof classified.kind === 'string' ? classified.kind : 'unknown',
          message: typeof classified.message === 'string' ? classified.message : '',
        }
      }
    },
  }
}
