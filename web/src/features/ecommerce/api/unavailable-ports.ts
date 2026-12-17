import type { EcommercePorts } from '../model/ports'

/** 端口未接入错误：页面据此渲染 disabled 占位与缺口文案，不造本地假成功链路。 */
export class UnavailablePortError extends Error {
  constructor(public readonly port: string) {
    super(`ecommerce port unavailable: ${port}`)
    this.name = 'UnavailablePortError'
  }
}

function rejectUnavailable(port: string): Promise<never> {
  return Promise.reject(new UnavailablePortError(port))
}

let instance: EcommercePorts | null = null

/**
 * 缺省端口：后端合同未接入时的回退实现（无状态单例，引用稳定）。
 * 读类目录方法返回空；写类 / 提交 / 解析 / 报价方法拒绝或返回未知占位。
 * 真实端口由 `app/` 装配层注入（对齐 generation / task / logicalmodel / provider 合同）。
 */
export function createUnavailableEcommercePorts(): EcommercePorts {
  if (instance === null) {
    instance = {
      available: false,
      accountScope: 'unauthenticated',
      catalog: {
        listScenes: () => Promise.resolve([]),
        listPlatforms: () => Promise.resolve([]),
        listLanguages: () => Promise.resolve([]),
        listRegions: () => Promise.resolve([]),
        listModels: () => Promise.resolve([]),
        listRatios: () => Promise.resolve([]),
        listClarities: () => Promise.resolve([]),
        listCreativeOptions: () => Promise.resolve([]),
        listPhrases: () => Promise.resolve([]),
      },
      assets: {
        pickRefs: (_role, current) =>
          rejectUnavailable(`assets.pickRefs:${current.map((ref) => ref.resourceId).join(',')}`),
      },
      generation: {
        submit: () => rejectUnavailable('generation.submit'),
        listRounds: () => Promise.resolve([]),
        retry: (roundId) => rejectUnavailable(`generation.retry:${roundId}`),
        cancel: (roundId) => rejectUnavailable(`generation.cancel:${roundId}`),
        listDirections: () => Promise.resolve([]),
        selectDirection: (directionId) => rejectUnavailable(`generation.selectDirection:${directionId}`),
        listProjects: () => Promise.resolve([]),
        loadProject: (projectId) => rejectUnavailable(`generation.loadProject:${projectId}`),
        saveDraft: (draft) => rejectUnavailable(`generation.saveDraft:${draft.sceneId ?? 'new'}`),
        deleteProject: (projectId) => rejectUnavailable(`generation.deleteProject:${projectId}`),
        downloadZip: (roundId) => rejectUnavailable(`generation.downloadZip:${roundId}`),
        downloadLongImage: (roundId) => rejectUnavailable(`generation.downloadLongImage:${roundId}`),
        openVideoWorkbench: (roundId) => rejectUnavailable(`generation.openVideoWorkbench:${roundId}`),
        openAssetLibrary: () => rejectUnavailable('generation.openAssetLibrary'),
      },
      quote: {
        quote: () => Promise.resolve({ known: false, credits: null }),
      },
    }
  }
  return instance
}
