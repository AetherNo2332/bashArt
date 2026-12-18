import { canvasAdapter } from './canvas'
import { dramaAdapter } from './drama'
import { platformAdapter } from './platform'
import { registerAgentPanelAdapter } from './registry'

/** 注册本域内置适配器（platform / canvas / drama）。
 * 业务域自有适配器经 app 装配层调用 registerAgentPanelAdapter 注入。 */
export function registerBuiltinAgentPanelAdapters(): void {
  registerAgentPanelAdapter(platformAdapter)
  registerAgentPanelAdapter(canvasAdapter)
  registerAgentPanelAdapter(dramaAdapter)
}
