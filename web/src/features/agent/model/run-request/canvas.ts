import { baseModelRequirements } from '../context-usage'
import type { AgentCapabilities, AgentRunRequest, AgentSelection } from '../types'
import type { AgentPanelAdapter } from './contract'

/**
 * 运行请求轴（run-request）· canvas scope 的请求形状。
 *
 * 画布适配器：scope=canvas/<画布 id>；是否需要工具调用能力由服务端 writeTools 决定，
 * 预算随 writeTools 数量上浮（基础预算 + 工具数）。
 */
export function buildCanvasRequest(
  selection: AgentSelection,
  capabilities: AgentCapabilities,
): AgentRunRequest {
  const requirements = {
    ...baseModelRequirements(),
    toolCalling: capabilities.writeTools.length > 0,
  }
  return {
    definitionId: 'canvas.default',
    scope: { kind: 'canvas', id: selection.scopeId ?? '' },
    mode: selection.mode,
    prompt: selection.prompt,
    refs: selection.refs,
    budget: 12 + capabilities.writeTools.length,
    requirements,
    ...(selection.modelId ? { modelId: selection.modelId } : {}),
    ...(selection.reasoningLevel ? { reasoningLevel: selection.reasoningLevel } : {}),
  }
}

export const canvasAdapter: AgentPanelAdapter = {
  configId: 'canvas',
  buildRequest: buildCanvasRequest,
}
