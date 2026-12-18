import { defaultControls } from '../panel-config'
import type { AgentPanelConfig } from '../types'

/** 画布助手声明：可停靠 / 可浮动，扩展槽含上下文、审批、预览。 */
export const canvasPanelConfig: AgentPanelConfig = {
  id: 'canvas',
  businessType: 'canvas',
  agentDefinitionId: 'canvas.default',
  titleKey: 'agent.config.canvas.title',
  placeholderKey: 'agent.config.canvas.placeholder',
  welcomeKey: 'agent.config.canvas.welcome',
  modelSource: 'user-text',
  controls: defaultControls(),
  extensions: ['canvas-context', 'canvas-approval', 'canvas-preview'],
  docking: 'floating-and-docked',
}
