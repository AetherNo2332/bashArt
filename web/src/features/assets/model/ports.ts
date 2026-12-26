import type {
  ArkGroup,
  AssetFacts,
  AssetFilter,
  AssetFolder,
  AssetFolderPage,
  AssetFolderQuery,
  AssetItem,
  AssetPage,
  AssetRef,
  AssetScope,
  DeleteResult,
  ExternalAssetItem,
  ExternalAssetSource,
  QuotaStatus,
  RestoreResult,
  TrashResult,
} from './types'

/**
 * 本域声明的端口（纯类型），由 `app/` 装配层注入。
 *
 * IO 名册：fetch / localStorage / sessionStorage / localforage / crypto.randomUUID /
 * EventSource 一律不出现在 `features/**`，只能经这些端口注入（守卫 G4）。
 * 端口请求带账号语义：账号切换后旧结果由消费方丢弃（session scope，见 use-asset-library）。
 *
 * 可用性按能力轴表达：`available` 只表示整域已接真实能力包；具体 UI 动作是否可用看
 * `capabilities`（哪些轴真正接通），不拿整域布尔给未接实现的动作开门。
 */

/** 目录读：本人资源分页列表 / 回收站分页列表 / 目录文件夹分页列表。 */
export interface AssetCatalogPort {
  /** 活跃资源分页（`GET /assets/resources`）；`filter.trashed=true` 时走回收站列表（`GET /assets/trash`）。 */
  list(filter: AssetFilter, signal?: AbortSignal): Promise<AssetPage>
  /** 目录文件夹分页（`GET /assets/catalog/folders`）；缺省参数由后端分页兜底。 */
  folders(query?: AssetFolderQuery, signal?: AbortSignal): Promise<AssetFolderPage>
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

/** 访问解析：签出稳定读 URL；不回传裸 storageKey。`expiresAt` 为过期 ms 时间戳；`null` 表示无有效期（legacy 永久直链）。 */
export interface AssetAccessPort {
  resolve(ref: AssetRef, signal?: AbortSignal): Promise<{ url: string; expiresAt: number | null }>
}

/**
 * 回收站生命周期：移入回收站 / 还原 / 彻底删除。
 * 写操作返回逐 ID 分类结果；只有鉴权 / 传输类失败才抛错。
 */
export interface AssetDeletionPort {
  trash(ids: string[], signal?: AbortSignal): Promise<TrashResult>
  restore(ids: string[], signal?: AbortSignal): Promise<RestoreResult>
  purge(ids: string[], signal?: AbortSignal): Promise<DeleteResult>
}

/** 资源 ownership scope 绑定 / 解绑（不透明类型 + ID，不是内容引用）。 */
export interface AssetScopePort {
  bind(resourceId: string, scope: AssetScope, signal?: AbortSignal): Promise<AssetScope>
  unbind(resourceId: string, scope: AssetScope, signal?: AbortSignal): Promise<void>
}

/**
 * 媒体探测（纯解析，无 ffmpeg / shell；域端口按上传 key 提交）。
 * 当前后端 `POST /assets/probe` 只接收原始媒体字节，且没有按 uploadKey 读回本人字节的端点，
 * 因此装配层保持 `probe: null`，不伪造成功。
 */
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

/**
 * 各能力轴是否已接通真实实现（供 UI 精确 gating，避免整域 available 解锁后出现假按钮）。
 * 由装配层按实际接线声明；`createUnavailableAssetsPorts` 全部为 false。
 */
export interface AssetCapabilityFlags {
  /** 资源列表 / 回收站列表 / 文件夹列表（读轴）。 */
  library: boolean
  /** 移入回收站 / 还原 / 彻底删除。 */
  lifecycle: boolean
  /** 按文件夹筛选资源（后端 Resource 无 folder_id 字段，当前 false）。 */
  folderFilter: boolean
  /** 新建 / 重命名 / 删除文件夹（后端只有 Create/List，无改删，当前 false）。 */
  folderManage: boolean
  /** 真实文件字节上传（分片 / 合并 / 直传登记；当前域端口不携带字节，false）。 */
  upload: boolean
  /** 新建 / 编辑素材元数据（后端无资源元数据写端点，当前 false）。 */
  edit: boolean
  /** 复制 / 下载 / 移动 / 导入导出等本地文件动作（当前 false）。 */
  fileOps: boolean
  /** 按 uploadKey 的媒体探测（能力包只接收原始字节，当前 false）。 */
  probe: boolean
}

/** 本域完整端口集；`available=false` 时页面渲染外壳 + disabled 占位 + 缺口文案。 */
export interface AssetsPorts {
  available: boolean
  accountScope: string
  capabilities: AssetCapabilityFlags
  catalog: AssetCatalogPort
  quota: AssetQuotaPort
  ingest: AssetIngestPort
  access: AssetAccessPort
  deletion: AssetDeletionPort
  /** scope 绑定 / 解绑；当前 UI 无入口，端口供后续消费方与装配测试使用。 */
  scope: AssetScopePort
  /** 介质探测；按 uploadKey 无法从现有后端合同忠实映射时为 null（诚实不可用）。 */
  probe: AssetProbePort | null
  ark: ArkCertifyPort | null
  external: ExternalSourcePort | null
}
