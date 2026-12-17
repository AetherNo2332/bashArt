import type { AccountPorts } from '../model/ports'
import type {
  AccountFeatureFlags,
  ReferralOverview,
  ReferralRecordPage,
} from '../model/types'

/**
 * 未接入回退端口：所有后端合同未对齐的能力返回明确的未接入 / 空 / 不可用结果。
 *
 * 页面据此渲染外壳、表单骨架与空态；这里不造本地假数据、不写假成功回执。
 * 真实 wire 适配由 app 装配层注入实现了 `AccountPorts` 的适配器替换本回退。
 */

const EMPTY_REFERRAL_PAGE: ReferralRecordPage = { records: [], total: 0, page: 1 }

const UNAVAILABLE_REFERRAL: ReferralOverview = {
  available: false,
  link: '',
  code: '',
  commissionRate: 0,
  stats: { registered: 0, paidUsers: 0, rechargeAmount: 0, commissionCredits: 0 },
}

const FLAGS: AccountFeatureFlags = {
  customChannelsEnabled: false,
  runningHubEnabled: false,
  arkAssetsEnabled: false,
}

let instance: AccountPorts | null = null

/**
 * 未接入回退端口是无状态单例：引用稳定，避免消费方 effect 因依赖引用变化反复重跑。
 */
export function createUnavailableAccountPorts(): AccountPorts {
  if (instance === null) {
    instance = {
      async getFeatureFlags() {
        return FLAGS
      },
      async getProfile() {
        return null
      },
      async getPreferences() {
        return null
      },
      async getModelDefaults() {
        return []
      },
      async getPromptTemplates() {
        return []
      },
      async getAgentMemory() {
        return []
      },
      async getFeedbacks() {
        return []
      },
      async getReferralOverview() {
        return UNAVAILABLE_REFERRAL
      },
      async getReferralRecords() {
        return EMPTY_REFERRAL_PAGE
      },
      async exportDiagnostics() {
        return null
      },
    }
  }
  return instance
}
