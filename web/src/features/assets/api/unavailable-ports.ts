import type { AssetCapabilityFlags, AssetsPorts } from '../model/ports'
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

/** 未接入时所有能力轴均不可用。 */
export const UNAVAILABLE_ASSET_CAPABILITIES: AssetCapabilityFlags = {
  library: false,
  lifecycle: false,
  folderFilter: false,
  folderManage: false,
  upload: false,
  edit: false,
  fileOps: false,
  probe: false,
}

/**
 * 缺省端口：后端合同未接入时的回退实现。
 * 读类方法返回空分页 / 未知配额；写类 / 解析类方法拒绝，由 UI 标注缺口。
 * 真实端口由 `app/` 装配层注入（对齐 capability/assets 列表 / 回收站 / 文件夹 / scope / quota / access / ingest）。
 */
export function createUnavailableAssetsPorts(): AssetsPorts {
  return {
    available: false,
    accountScope: 'unauthenticated',
    capabilities: UNAVAILABLE_ASSET_CAPABILITIES,
    catalog: {
      list: () =>
        Promise.resolve({
          items: [],
          total: 0,
          page: 1,
          pageSize: 20,
        }),
      folders: () =>
        Promise.resolve({
          items: [],
          total: 0,
          page: 1,
          pageSize: 20,
        }),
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
      trash: () => rejectUnavailable('deletion.trash'),
      restore: () => rejectUnavailable('deletion.restore'),
      purge: () => rejectUnavailable('deletion.purge'),
    },
    scope: {
      bind: () => rejectUnavailable('scope.bind'),
      unbind: () => rejectUnavailable('scope.unbind'),
    },
    probe: null,
    ark: null,
    external: null,
  }
}
