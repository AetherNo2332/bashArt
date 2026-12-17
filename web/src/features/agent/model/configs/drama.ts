import { defaultControls } from '../panel-config'
import type { AgentPanelConfig } from '../types'

/** 短剧助手声明：仅浮动，绑定剧集目标，模型来源为项目文本。 */
export const dramaPanelConfig: AgentPanelConfig = {
  id: 'drama',
  businessType: 'drama',
  agentDefinitionId: 'drama.analysis',
  titleKey: 'agent.config.drama.title',
  placeholderKey: 'agent.config.drama.placeholder',
  welcomeKey: 'agent.config.drama.welcome',
  modelSource: 'project-text',
  controls: defaultControls(),
  extensions: ['episode-target'],
  docking: 'floating',
}
