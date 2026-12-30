import { registerAgentPanelConfig } from '../panel-config'
import { canvasPanelConfig } from './canvas'
import { dramaPanelConfig } from './drama'
import { homePanelConfig, homePanelDeclaration } from './home'
import { platformPanelConfig, platformPanelDeclaration } from './platform'

/** 注册本域内置静态配置（platform / canvas / drama）。 */
export function registerBuiltinAgentPanelConfigs(): void {
  registerAgentPanelConfig(platformPanelConfig)
  registerAgentPanelConfig(homePanelConfig)
  registerAgentPanelConfig(canvasPanelConfig)
  registerAgentPanelConfig(dramaPanelConfig)
}

export { platformPanelDeclaration }
export { homePanelDeclaration }
