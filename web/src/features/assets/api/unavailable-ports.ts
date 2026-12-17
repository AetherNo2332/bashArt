import type { AssetsPorts } from '../model/ports'
import { unknownQuota } from '../model/types'

/** 端口未接入错误：页面据此渲染 disabled 占位与缺口文案，不造本地假成功链路。 */
export class UnavailablePortError extends Error {
  constructor(public readonly port: string) {
    super(`assets port unavailable: ${port}`)
    this.name = 'UnavailablePortError'
  }
}

function rejectUnavailable(port: string): Promise<never> {
  return Promise.reject(new UnavailablePortError(port))
}

/**
 * 缺省端口：后端合同未接入时的回退实现。
 * 读类方法返回空 / 未知配额；写类 / 解析类方法拒绝，由 UI 标注缺口。
 * 真实端口由 `app/` 装配层注入（对齐 capability/assets catalog/ingest/quota/access/deletion/probe）。
 */
export function createUnavailableAssetsPorts(): AssetsPorts {
  return {
    available: false,
    accountScope: 'unauthenticated',
    catalog: {
      list: () => Promise.resolve([]),
      folders: () => Promise.resolve([]),
      get: (assetId: string) => rejectUnavailable(`catalog.get:${assetId}`),
    },
    quota: {
      status: () => Promise.resolve(unknownQuota()),
    },
    ingest: {
      reserve: () => rejectUnavailable('ingest.reserve'),
      uploadChunk: () => rejectUnavailable('ingest.uploadChunk'),
      complete: () => rejectUnavailable('ingest.complete'),
      registerDirect: () => rejectUnavailable('ingest.registerDirect'),
    },
    access: {
      resolve: () => rejectUnavailable('access.resolve'),
    },
    deletion: {
      remove: () => rejectUnavailable('deletion.remove'),
      restore: () => rejectUnavailable('deletion.restore'),
      purge: () => rejectUnavailable('deletion.purge'),
    },
    probe: {
      probe: () => rejectUnavailable('probe.probe'),
    },
    ark: null,
    external: null,
  }
}
