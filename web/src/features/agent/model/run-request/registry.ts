import type { AgentPanelAdapter } from './contract'

/**
 * 运行请求轴（run-request）· configId → 翻译者 的解析（本轴唯一写者）。
 *
 * 适配器注册表：configId → adapter。业务域适配器由 app 装配层注入注册。
 */
const adapters = new Map<string, AgentPanelAdapter>()

export function registerAgentPanelAdapter(adapter: AgentPanelAdapter): void {
  adapters.set(adapter.configId, adapter)
}

export function getAgentPanelAdapter(configId: string): AgentPanelAdapter | null {
  return adapters.get(configId) ?? null
}

export function listRegisteredAdapterIds(): readonly string[] {
  return [...adapters.keys()]
}
