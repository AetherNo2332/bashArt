import type { AffiliatePorts } from '../model/ports'
import type { ReferralOverview, ReferralRecordPage } from '../model/types'

/**
 * affiliate 域未接入回退端口：概览 / 记录后端端点未对齐时返回明确的不可用结果。
 * 不造本地假数据、不写假成功回执；真实 wire 适配由 app 装配层注入替换本回退。
 */

const EMPTY_REFERRAL_PAGE: ReferralRecordPage = { records: [], total: 0, page: 1 }

const UNAVAILABLE_REFERRAL: ReferralOverview = {
  available: false,
  link: '',
  code: '',
  commissionRate: 0,
  stats: { registered: 0, paidUsers: 0, rechargeAmount: 0, commissionCredits: 0 },
}

let instance: AffiliatePorts | null = null

/** 无状态单例：引用稳定，避免消费方 effect 因依赖引用变化反复重跑。 */
export function createUnavailableAffiliatePorts(): AffiliatePorts {
  if (instance === null) {
    instance = {
      async getReferralOverview() {
        return UNAVAILABLE_REFERRAL
      },
      async getReferralRecords() {
        return EMPTY_REFERRAL_PAGE
      },
      async getBonusStatus() {
        return null
      },
      async checkin() {
        return { ok: false, kind: 'unavailable', message: '' }
      },
    }
  }
  return instance
}