import { baseModelRequirements } from '../context-usage'
import type { AgentCapabilities, AgentRunRequest, AgentSelection } from '../types'
import type { AgentPanelAdapter } from './contract'

/** 首页整页助手使用独立的 home/self 工具范围。 */
export function buildHomeRequest(selection: AgentSelection, _capabilities: AgentCapabilities): AgentRunRequest {
  return {
    definitionId: 'platform.agent',
    scope: { kind: 'home', id: 'self' },
    mode: selection.mode,
    prompt: selection.prompt,
    refs: selection.refs,
    budget: 20,
    requirements: baseModelRequirements(),
    ...(selection.modelId ? { modelId: selection.modelId } : {}),
    ...(selection.reasoningLevel ? { reasoningLevel: selection.reasoningLevel } : {}),
  }
}

export const homeAdapter: AgentPanelAdapter = {
  configId: 'home',
  buildRequest: buildHomeRequest,
}
