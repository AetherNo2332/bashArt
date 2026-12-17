import type { ShortplayPorts } from '../model/ports'
import { defaultSettings } from '../model/rules'

/** 端口未接入错误：页面据此渲染 disabled 占位与缺口文案，不造本地假成功链路。 */
export class UnavailablePortError extends Error {
  constructor(public readonly port: string) {
    super(`shortplay port unavailable: ${port}`)
    this.name = 'UnavailablePortError'
  }
}

function rejectUnavailable(port: string): Promise<never> {
  return Promise.reject(new UnavailablePortError(port))
}

/**
 * 缺省端口：后端合同未接入时的回退实现。
 * 读类目录方法返回空 / 默认设置；写类 / 提取 / 解析 / 画布方法拒绝，由 UI 标注缺口。
 * 真实端口由 `app/` 装配层注入（对齐业务域 module、generation、task、logicalmodel、provider 合同）。
 */
export function createUnavailableShortplayPorts(): ShortplayPorts {
  return {
    available: false,
    accountScope: 'unauthenticated',
    projects: {
      listProjects: () => Promise.resolve([]),
      getProject: (projectId: string) => rejectUnavailable(`projects.get:${projectId}`),
      createProject: () => rejectUnavailable('projects.create'),
      deleteProject: (projectId: string) => rejectUnavailable(`projects.delete:${projectId}`),
    },
    assets: {
      listAssets: () => Promise.resolve([]),
      extractAssets: () => rejectUnavailable('assets.extract'),
      requestImage: (assetId: string) => rejectUnavailable(`assets.requestImage:${assetId}`),
      requestAudio: (assetId: string) => rejectUnavailable(`assets.requestAudio:${assetId}`),
      retryAsset: (assetId: string) => rejectUnavailable(`assets.retry:${assetId}`),
      setLocked: (assetId: string, locked: boolean) =>
        rejectUnavailable(`assets.setLocked:${assetId}:${String(locked)}`),
    },
    settings: {
      getSettings: () => Promise.resolve(defaultSettings()),
      saveSettings: () => rejectUnavailable('settings.save'),
    },
    vocab: {
      listStyles: () => Promise.resolve([]),
      listLanguages: () => Promise.resolve([]),
      listReferenceSchemes: () => Promise.resolve([]),
      listModelSlots: () => Promise.resolve([]),
    },
    canvas: {
      ensureEpisodeCanvas: (projectId: string, episodeId: string) =>
        rejectUnavailable(`canvas.ensure:${projectId}:${episodeId}`),
    },
  }
}
