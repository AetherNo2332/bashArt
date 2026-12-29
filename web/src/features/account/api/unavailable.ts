import type { AccountPorts } from '../model/ports'
import type { AccountFeatureFlags } from '../model/types'

/**
 * 未接入回退端口：所有后端合同未对齐的能力返回明确的未接入 / 空 / 不可用结果。
 *
 * 页面据此渲染外壳、表单骨架与空态；这里不造本地假数据、不写假成功回执。
 * 真实 wire 适配由 app 装配层注入实现了 `AccountPorts` 的适配器替换本回退。
 */

const FLAGS: AccountFeatureFlags = {
  creditsEnabled: false,
  customChannelsEnabled: false,
  frontendModelsEnabled: false,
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
      async updateModelDefault() {
        return { ok: false, kind: 'unavailable', message: '' }
      },
      async getPromptTemplates() {
        return []
      },
      async getAgentMemory() {
        return []
      },
      async listFeedbacks() {
        return { ok: false, kind: 'unavailable', message: '' }
      },
      async submitFeedback() {
        return { ok: false, kind: 'unavailable', message: '' }
      },
      async submitFeedback() {
        return { ok: false, kind: 'unavailable', message: '' }
      },
      async uploadFeedbackAttachment() {
        return { ok: false, kind: 'unavailable', message: '' }
      },
      async getWalletBalance() {
        return null
      },
      async getWalletLedger() {
        return []
      },
      async redeemWalletCode() {
        return { ok: false, kind: 'unavailable', message: '' }
      },
      async getStorageUsage() {
        return null
      },
      async listStorageGrants() {
        return []
      },
      async getUserOSS() {
        return null
      },
      async saveUserOSS() {
        return { ok: false, kind: 'unavailable', message: '' }
      },
      async testUserOSS() {
        return null
      },
      async exportDiagnostics() {
        return null
      },
      async changePassword() {
        return { ok: false, kind: 'unavailable', message: '' }
      },
      async requestEmailCode() {
        return { ok: false, kind: 'unavailable', message: '' }
      },
      async changeEmail() {
        return { ok: false, kind: 'unavailable', message: '' }
      },
      async getAvatarBlob() {
        return null
      },
      async updateAvatar() {
        return null
      },
      async selectAvatarPreset() {
        return null
      },
      async resetAvatar() {
        return null
      },
      async beginOAuthRebind() {
        return { ok: false, kind: 'unavailable', message: '' }
      },
    }
  }
  return instance
}
