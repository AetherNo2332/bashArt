import type {
  ArkGroup,
  AssetFacts,
  AssetFilter,
  AssetFolder,
  AssetItem,
  AssetRef,
  DeleteResult,
  ExternalAssetItem,
  ExternalAssetSource,
  QuotaStatus,
} from './types'

/**
 * 本域声明的端口（纯类型），由 `app/` 装配层注入。
 *
 * IO 名册：fetch / localStorage / sessionStorage / localforage / crypto.randomUUID /
 * EventSource 一律不出现在 `features/**`，只能经这些端口注入（守卫 G4）。
 * 端口请求带账号语义：账号切换后旧结果由消费方丢弃（session scope，见 use-asset-library）。
 */

/** 目录读：列表 / 详情。 */
export interface AssetCatalogPort {
  list(filter: AssetFilter, signal?: AbortSignal): Promise<AssetItem[]>
  folders(signal?: AbortSignal): Promise<AssetFolder[]>
  get(assetId: string, signal?: AbortSignal): Promise<AssetItem>
}

/** 配额读模型。 */
export interface AssetQuotaPort {
  status(signal?: AbortSignal): Promise<QuotaStatus>
}

/** 上传预留 / 分片 / 完成 / 直传登记（对应后端 ResourceManager 的前端端口）。 */
export interface AssetIngestRequest {
  uploadKey: string
  fileName: string
  sizeBytes: number
  kind: string
  folderId: string | null
  category: string
  tags: string[]
}

export interface AssetIngestPort {
  reserve(req: AssetIngestRequest, signal?: AbortSignal): Promise<{ uploadKey: string; sizeBytes: number }>
  uploadChunk(req: AssetIngestRequest, index: number, total: number, signal?: AbortSignal): Promise<void>
  complete(req: AssetIngestRequest, signal?: AbortSignal): Promise<AssetItem>
  registerDirect(req: AssetIngestRequest, signal?: AbortSignal): Promise<AssetItem>
}

/** 访问解析：签出稳定读 URL；不回传裸 storageKey。 */
export interface AssetAccessPort {
  resolve(ref: AssetRef, signal?: AbortSignal): Promise<{ url: string; expiresAt: number }>
}

/** 删除仲裁：移入回收站 / 还原 / 彻底删除。 */
export interface AssetDeletionPort {
  remove(ids: string[], signal?: AbortSignal): Promise<DeleteResult>
  restore(ids: string[], signal?: AbortSignal): Promise<void>
  purge(ids: string[], signal?: AbortSignal): Promise<void>
}

/** 媒体探测（纯解析，无 ffmpeg / shell）。 */
export interface AssetProbePort {
  probe(uploadKey: string, signal?: AbortSignal): Promise<AssetFacts>
}

/** ARK 认证请求（B-06：外部火山方舟服务，后端无对应 capability，先 disabled 占位）。 */
export interface ArkCertifyRequest {
  groupId: string
  virtualGroupName: string | null
  assetIds: string[]
  mode: 'real' | 'virtual'
}

export interface ArkCertifyPort {
  groups(signal?: AbortSignal): Promise<ArkGroup[]>
  submit(req: ArkCertifyRequest, signal?: AbortSignal): Promise<void>
}

/** 外部素材源（如 Eagle 本地服务），由 app 注入实现；本域只消费。 */
export interface ExternalSourcePort {
  listSources(signal?: AbortSignal): Promise<ExternalAssetSource[]>
  listItems(sourceId: string, signal?: AbortSignal): Promise<ExternalAssetItem[]>
}

/** 本域完整端口集；`available=false` 时页面渲染外壳 + disabled 占位 + 缺口文案。 */
export interface AssetsPorts {
  available: boolean
  accountScope: string
  catalog: AssetCatalogPort
  quota: AssetQuotaPort
  ingest: AssetIngestPort
  access: AssetAccessPort
  deletion: AssetDeletionPort
  probe: AssetProbePort
  ark: ArkCertifyPort | null
  external: ExternalSourcePort | null
}
