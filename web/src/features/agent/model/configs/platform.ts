import { defaultControls } from '../panel-config'
import type { AgentPanelConfig, AgentPanelDeclaration } from '../types'

/** 平台默认助手声明（无业务对象，scope=platform/self）。host 未收到 declaration 时回落此值。 */
export const platformPanelDeclaration: AgentPanelDeclaration = {
  configId: 'platform',
  businessType: 'platform',
  definitionId: 'platform.default',
  scope: { kind: 'platform', id: 'self' },
  enabled: true,
}

/** 平台默认助手静态配置。 */
export const platformPanelConfig: AgentPanelConfig = {
  id: 'platform',
  businessType: 'platform',
  agentDefinitionId: 'platform.default',
  titleKey: 'agent.config.platform.title',
  placeholderKey: 'agent.config.platform.placeholder',
  welcomeKey: 'agent.config.platform.welcome',
  modelSource: 'user-text',
  controls: defaultControls(),
  extensions: [],
  docking: 'floating',
}
