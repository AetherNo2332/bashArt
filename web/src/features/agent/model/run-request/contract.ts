import type {
  AgentCapabilities,
  AgentRunRequest,
  AgentSelection,
} from '../types'

/**
 * 运行请求轴（run-request）· 翻译者契约。
 *
 * 本轴：把统一选择形状（AgentSelection）翻译为业务运行请求（AgentRunRequest）。
 * 本文件只声明「谁有资格成为本轴的翻译者」，不含实现。
 * 纯函数（不放 React hook）；业务域 bindings 经 app 注入，适配器不 import 业务域。
 */
export interface AgentPanelAdapter {
  configId: string
  buildRequest(selection: AgentSelection, capabilities: AgentCapabilities): AgentRunRequest
}
