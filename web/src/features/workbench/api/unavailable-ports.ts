import type { WorkbenchPorts } from '../model/ports'
import { unavailableQuote } from '../model/rules'

/** 端口未接入错误：页面据此渲染 disabled 占位与缺口文案，不造本地假成功链路。 */
export class UnavailablePortError extends Error {
  constructor(public readonly port: string) {
    super(`workbench port unavailable: ${port}`)
    this.name = 'UnavailablePortError'
  }
}

function rejectUnavailable(port: string): Promise<never> {
  return Promise.reject(new UnavailablePortError(port))
}

let instance: WorkbenchPorts | null = null

/**
 * 缺省端口：后端合同未接入时的回退实现（无状态单例，引用稳定）。
 * 读类目录方法返回空；写类 / 提交 / 解析 / 报价方法拒绝或返回未知占位。
 * 真实端口由 `app/` 装配层注入（对齐 generation / task / logicalmodel / provider 合同）。
 */
export function createUnavailableWorkbenchPorts(): WorkbenchPorts {
  if (instance === null) {
    instance = {
      available: false,
      accountScope: 'unauthenticated',
      catalog: {
        listCategories: () => Promise.resolve([]),
        listScenes: () => Promise.resolve([]),
        listModels: () => Promise.resolve([]),
        listSpecs: () => Promise.resolve([]),
        listPresets: () => Promise.resolve([]),
      },
      assets: {
        pickRefs: (_kind, slotKind) => rejectUnavailable(`assets.pickRefs:${slotKind}`),
      },
      generation: {
        submit: () => rejectUnavailable('generation.submit'),
        listBatches: () => Promise.resolve([]),
        retry: (batchId) => rejectUnavailable(`generation.retry:${batchId}`),
        cancel: (batchId) => rejectUnavailable(`generation.cancel:${batchId}`),
        downloadOutput: (output) => rejectUnavailable(`generation.download:${output.id}`),
        useAsReference: (output) => rejectUnavailable(`generation.useAsReference:${output.id}`),
        makeVideo: (output) => rejectUnavailable(`generation.makeVideo:${output.id}`),
      },
      quote: {
        quote: () => Promise.resolve(unavailableQuote()),
      },
    }
  }
  return instance
}
