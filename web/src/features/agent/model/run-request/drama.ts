import { baseModelRequirements } from '../context-usage'
import type { AgentCapabilities, AgentRunRequest, AgentSelection } from '../types'
import type { AgentPanelAdapter } from './contract'

/**
 * 运行请求轴（run-request）· drama scope 的请求形状。
 *
 * 短剧适配器：声明注入 scopeKind 后，作品面板发 drama/<作品 id>，分集面板发
 * drama_episode/<剧集 id>；id 缺省时由调用方校验，适配器不补默认对象。
 */
export function buildDramaRequest(
  selection: AgentSelection,
  _capabilities: AgentCapabilities,
): AgentRunRequest {
  const scopeId = selection.scopeId ?? ''
  return {
    definitionId: 'drama.analysis',
    scope: { kind: selection.scopeKind === 'drama_episode' ? 'drama_episode' : 'drama', id: scopeId },
    mode: selection.mode,
    prompt: selection.prompt,
    refs: selection.refs,
    budget: 20,
    requirements: baseModelRequirements(),
    ...(selection.modelId ? { modelId: selection.modelId } : {}),
    ...(selection.reasoningLevel ? { reasoningLevel: selection.reasoningLevel } : {}),
  }
}

export const dramaAdapter: AgentPanelAdapter = {
  configId: 'drama',
  buildRequest: buildDramaRequest,
}
