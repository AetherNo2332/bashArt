import type { AuthSettings } from '../model/types'
import type { AuthPorts } from './ports'

/**
 * 默认未接入端口：后端合同未对齐前，页面收到明确的 unavailable 结果，
 * 渲染外壳 + disabled 占位 + 缺口文案；不造本地假成功提交链路。
 */
export function defaultUnavailableSettings(): AuthSettings {
  return {
    available: false,
    firstUser: false,
    allowRegister: false,
    requireEmailOnRegister: false,
    requireVerificationOnRegister: false,
    emailRecoveryEnabled: false,
    loginMode: 'modal',
    loginMethods: [],
    agreementTitle: '',
    agreementContent: '',
    oidcProviders: [],
    linuxDoEnabled: false,
  }
}

export function createUnavailableAuthPorts(): AuthPorts {
  return {
    loadSettings: async () => defaultUnavailableSettings(),
    login: async () => ({ ok: false, failure: { kind: 'unavailable' } }),
    register: async () => ({ ok: false, failure: { kind: 'unavailable' } }),
    startVerification: async () => ({ ok: false, failure: { kind: 'unavailable' } }),
    requestRecovery: async () => ({ ok: false, failure: { kind: 'unavailable' } }),
    resetPassword: async () => ({ ok: false, failure: { kind: 'unavailable' } }),
    beginOAuth: async () => ({ ok: false, failure: { kind: 'unavailable' } }),
    completeOAuth: async () => ({ ok: false, failure: { kind: 'unavailable' } }),
    loadSharedCanvas: async () => ({ ok: false, failure: { kind: 'unavailable' } }),
  }
}

/** 无状态默认端口单例：缺省注入时保持引用稳定，避免设置 hook 反复重载。 */
export const unavailableAuthPorts: AuthPorts = createUnavailableAuthPorts()
