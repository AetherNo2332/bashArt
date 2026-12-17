import type { DramaPorts } from '../model/ports'
import { unavailableQuote } from '../model/rules'

/** 端口未接入错误：页面据此渲染 disabled 占位与缺口文案，不造本地假成功链路。 */
export class UnavailablePortError extends Error {
  constructor(public readonly port: string) {
    super(`drama port unavailable: ${port}`)
    this.name = 'UnavailablePortError'
  }
}

function rejectUnavailable(port: string): Promise<never> {
  return Promise.reject(new UnavailablePortError(port))
}

let instance: DramaPorts | null = null

/**
 * 缺省回退端口：后端合同未对齐时的实现（无状态单例，引用稳定）。
 * 读类目录方法返回空 / 不可用估算；写类方法返回 false / null，由 UI 标注缺口。
 * 真实端口由 `app/` 装配层注入实现了 `DramaPorts` 的适配器替换本回退。
 */
export function createUnavailableDramaPorts(): DramaPorts {
  if (instance === null) {
    instance = {
      available: false,
      listProjects: () => Promise.resolve([]),
      getProject: () => Promise.resolve(null),
      listEpisodes: () => Promise.resolve([]),
      listCast: () => Promise.resolve([]),
      listInbox: () => Promise.resolve([]),
      listQueue: () => Promise.resolve([]),
      listModels: () => Promise.resolve([]),
      estimateQuote: () => Promise.resolve(unavailableQuote()),
      createProject: () => Promise.resolve(null),
      saveDraft: () => Promise.resolve(false),
      deleteProject: () => Promise.resolve(false),
      renameEpisode: () => rejectUnavailable('renameEpisode'),
      addEpisode: () => rejectUnavailable('addEpisode'),
      deleteEpisode: () => rejectUnavailable('deleteEpisode'),
      handoffToCanvas: () => Promise.resolve(null),
    }
  }
  return instance
}
