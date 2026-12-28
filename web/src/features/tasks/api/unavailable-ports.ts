import { unavailableAxes, type TasksPorts } from '../model/ports'
import { TASK_LOG_PAGE_SIZE, TASK_PAGE_SIZE, emptySyncState } from '../model/types'

/** 端口未接入错误：页面据此渲染 disabled 占位与缺口文案，不造本地假成功链路。 */
export class UnavailablePortError extends Error {
  constructor(public readonly port: string) {
    super(`tasks port unavailable: ${port}`)
    this.name = 'UnavailablePortError'
  }
}

function rejectUnavailable(port: string): Promise<never> {
  return Promise.reject(new UnavailablePortError(port))
}

/**
 * 缺省端口：任务能力未接入 / 未登录时的回退实现。
 * 读类方法返回空 / 未接入状态；写类 / 动作类方法拒绝，由 UI 按轴标缺口。
 * 真实端口由 `app/` 装配层注入（对齐 capability/task 的 list / snapshot / logs /
 * provider-query / cancel / retry）；日志与上游事实查询接通后，此回退仍只用于
 * 未接线 / 未登录：logs 返回空数组（availability.logs=false 时页面显示缺口），
 * queryProvider 诚实拒绝，不伪造本地事实。
 */
export function createUnavailableTasksPorts(accountScope = 'unauthenticated'): TasksPorts {
  return {
    available: false,
    unavailable: 'unwired',
    accountScope,
    availability: unavailableAxes(),
    catalog: {
      list: () =>
        Promise.resolve({
          items: [],
          total: 0,
          page: 1,
          pageSize: TASK_PAGE_SIZE,
          hasNext: false,
        }),
      get: (taskId: string) => rejectUnavailable(`catalog.get:${taskId}`),
      logs: () =>
        Promise.resolve({ items: [], total: 0, page: 1, pageSize: TASK_LOG_PAGE_SIZE, hasNext: false }),
    },
    actions: {
      retry: (taskId: string) => rejectUnavailable(`actions.retryGate:${taskId}`),
      cancel: (taskId: string) => rejectUnavailable(`actions.cancel:${taskId}`),
      recoverMedia: (taskId: string) => rejectUnavailable(`actions.recoverMedia:${taskId}`),
      queryProvider: (taskId: string) => rejectUnavailable(`actions.queryProvider:${taskId}`),
      exportDiagnostics: () => Promise.resolve(null),
    },
    access: {
      resolve: (resourceId: string) => rejectUnavailable(`access.resolve:${resourceId}`),
    },
    sync: {
      getSync: () => Promise.resolve(emptySyncState()),
      setSync: (taskId: string) => rejectUnavailable(`sync.setSync:${taskId}`),
    },
    meta: {
      listModels: () => Promise.resolve([]),
      listCanvases: () => Promise.resolve([]),
    },
  }
}
