import { defaultControls } from '../panel-config'
import type { AgentPanelConfig, AgentPanelDeclaration } from '../types'

/** 整页助手声明。工具范围由 home/self 界定，定义沿用平台 Agent。 */
export const homePanelDeclaration: AgentPanelDeclaration = {
  configId: 'home',
  businessType: 'home',
  definitionId: 'platform.agent',
  scope: { kind: 'home', id: 'self' },
  enabled: true,
}

export const homePanelConfig: AgentPanelConfig = {
  id: 'home',
  businessType: 'home',
  agentDefinitionId: 'platform.agent',
  titleKey: 'agent.config.platform.title',
  placeholderKey: 'agent.config.platform.placeholder',
  welcomeKey: 'agent.config.platform.welcome',
  modelSource: 'user-text',
  controls: defaultControls(),
  extensions: [],
  docking: 'floating',
}
