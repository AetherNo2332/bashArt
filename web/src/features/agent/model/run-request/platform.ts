import { baseModelRequirements } from '../context-usage'
import type { AgentCapabilities, AgentRunRequest, AgentSelection } from '../types'
import type { AgentPanelAdapter } from './contract'

/**
 * 运行请求轴（run-request）· platform scope 的请求形状。
 *
 * 平台适配器：固定 scope=platform/self，基础文本预算。
 */
export function buildPlatformRequest(
  selection: AgentSelection,
  _capabilities: AgentCapabilities,
): AgentRunRequest {
  return {
    definitionId: 'platform.default',
    scope: { kind: 'platform', id: 'self' },
    mode: selection.mode,
    prompt: selection.prompt,
    refs: selection.refs,
    budget: 20,
    requirements: baseModelRequirements(),
    ...(selection.modelId ? { modelId: selection.modelId } : {}),
    ...(selection.reasoningLevel ? { reasoningLevel: selection.reasoningLevel } : {}),
  }
}

export const platformAdapter: AgentPanelAdapter = {
  configId: 'platform',
  buildRequest: buildPlatformRequest,
}
