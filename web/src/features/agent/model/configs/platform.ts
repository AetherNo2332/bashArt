import { defaultControls } from '../panel-config'
import type { AgentPanelConfig } from '../types'

/** 平台默认助手声明（无业务对象，scope=platform/self）。 */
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
