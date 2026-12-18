import type {
  AgentCapabilities,
  AgentPanelConfig,
  PanelControls,
} from './types'

/**
 * 面板配置注册表 + 服务端覆盖规则（唯一真源落点）。
 *
 * 静态 config 是前端 fallback 默认值；服务端 capabilities.panel 逐字段覆盖。
 * 两处真源不得各写一份 controls 表：覆盖规则只在本文件实现并可单测。
 */

const configs = new Map<string, AgentPanelConfig>()

export function registerAgentPanelConfig(config: AgentPanelConfig): void {
  configs.set(config.id, config)
}

export function resolveAgentPanelConfig(configId: string): AgentPanelConfig | null {
  return configs.get(configId) ?? null
}

export function listRegisteredConfigIds(): readonly string[] {
  return [...configs.keys()]
}

/**
 * 未声明空位：ecommerce / creation 后端合同未到位（B-06），
 * 前端不造无合同的声明；解析时按"空位"展示缺口文案。
 */
export const UNDECLARED_CONFIG_IDS = ['ecommerce', 'creation'] as const

export function describeConfigStatus(
  configId: string,
): 'declared' | 'undeclared' | 'unknown' {
  if (configs.has(configId)) return 'declared'
  if ((UNDECLARED_CONFIG_IDS as readonly string[]).includes(configId)) return 'undeclared'
  return 'unknown'
}

export function defaultControls(): PanelControls {
  return {
    sendMode: true,
    reasoning: true,
    modelPicker: true,
    permissions: true,
    skills: true,
    approvalAccessory: true,
  }
}

/** 服务端 capabilities.panel 逐字段覆盖静态配置（唯一覆盖规则）。 */
export function applyCapabilities(
  config: AgentPanelConfig,
  capabilities: AgentCapabilities,
): AgentPanelConfig {
  const overlay = capabilities.panel
  if (!overlay) return config
  return {
    ...config,
    titleKey: overlay.titleKey ?? config.titleKey,
    placeholderKey: overlay.placeholderKey ?? config.placeholderKey,
    welcomeKey: overlay.welcomeKey ?? config.welcomeKey,
    controls: { ...config.controls, ...overlay.controls },
    docking: overlay.docking ?? config.docking,
    extensions: overlay.extensions ?? config.extensions,
  }
}

export function controlEnabled(
  config: AgentPanelConfig,
  key: keyof PanelControls,
): boolean {
  return config.controls[key]
}
