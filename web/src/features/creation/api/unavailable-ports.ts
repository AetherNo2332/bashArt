import type { CreationPorts } from '../model/ports'
import { unavailableQuote } from '../model/session'

/** 端口未接入错误：页面据此渲染 disabled 占位与缺口文案，不造本地假成功链路。 */
export class UnavailablePortError extends Error {
  constructor(public readonly port: string) {
    super(`creation port unavailable: ${port}`)
    this.name = 'UnavailablePortError'
  }
}

/**
 * 缺省回退端口：后端合同未对齐时的实现。
 * 读类方法返回空 / 不可用估算；写类方法返回 false / null，由 UI 标注缺口。
 * 真实端口由 `app/` 装配层注入实现了 `CreationPorts` 的适配器替换本回退。
 */
let instance: CreationPorts | null = null

/**
 * 未接入回退端口是无状态单例：引用稳定，避免消费方 effect 因依赖引用变化反复重跑。
 */
export function createUnavailableCreationPorts(): CreationPorts {
  if (instance === null) {
    instance = {
      available: false,
      listTemplates: () => Promise.resolve([]),
      listModels: () => Promise.resolve([]),
      submitGeneration: () => Promise.resolve(null),
      listHistory: () => Promise.resolve([]),
      renameConversation: () => Promise.resolve(false),
      deleteConversation: () => Promise.resolve(false),
      exportConversation: () => Promise.resolve(null),
      estimateQuote: () => Promise.resolve(unavailableQuote()),
      handoffToCanvas: () => Promise.resolve(null),
      // 门禁合同（/public/welcome）未定义；外壳先按可渲染处理，接入后由路由侧裁决。
      welcomeEnabled: () => Promise.resolve(true),
    }
  }
  return instance
}
