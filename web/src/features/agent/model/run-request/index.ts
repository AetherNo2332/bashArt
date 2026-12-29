import { canvasAdapter } from './canvas'
import { dramaAdapter } from './drama'
import { homeAdapter } from './home'
import { platformAdapter } from './platform'
import { registerAgentPanelAdapter } from './registry'

/** 运行请求轴（run-request）· 内置翻译者注册入口。
 *
 * 注册本域内置适配器（platform / canvas / drama）。
 * 业务域自有适配器经 app 装配层调用 registerAgentPanelAdapter 注入。 */
export function registerBuiltinAgentPanelAdapters(): void {
  registerAgentPanelAdapter(platformAdapter)
  registerAgentPanelAdapter(homeAdapter)
  registerAgentPanelAdapter(canvasAdapter)
  registerAgentPanelAdapter(dramaAdapter)
}
