import type {
  AgentCapabilities,
  AgentRunRequest,
  AgentSelection,
} from '../types'

/**
 * 面板适配器：把统一选择形状翻译为业务运行请求。
 * 纯函数（不放 React hook）；业务域 bindings 经 app 注入，适配器不 import 业务域。
 */
export interface AgentPanelAdapter {
  configId: string
  buildRequest(selection: AgentSelection, capabilities: AgentCapabilities): AgentRunRequest
}
