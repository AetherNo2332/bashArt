/**
 * assets 域纯值类型（无 React / IO / 兄弟层依赖）。
 *
 * 引用归一唯一口径：跨域只传 `AssetRef.resourceId + Pin(version)`，
 * 不传 storageKey、不传裸 URL（见 AGENTS.md §8.3 / 侦察报告 §7.3）。
 */

/**
 * 素材类型。`file` 对应后端 `Resource.Kind` 的默认兜底值（未知 kind 也归此档，
 * 是诚实的收窄而不是把未知类型伪造成 image/video）。
 */
export type AssetKind = 'text' | 'image' | 'video' | 'audio' | 'model' | 'entity' | 'file'

/** 业务分类标识（分类目录由后端 / 装配层提供，前端只持有标识）。 */
export type AssetCategory = string

export type AssetStatus = 'active' | 'trash'

export type UploadStatus = 'queued' | 'uploading' | 'done' | 'failed'

/** 归一引用：resourceId 为唯一标识，version 为钉住的版本（null = 未钉版本）。 */
export interface AssetRef {
  resourceId: string
  version: number | null
}

/** 媒体探测结论（对应后端 ProbeInfo 的前端投影）。 */
export interface AssetFacts {
  width: number | null
  height: number | null
  durationMillis: number | null
  sizeBytes: number | null
  container: string | null
  codec: string | null
}

/** 一条目录素材。字段语义以 capability/assets catalog 为准，wire 适配在 api/。 */
export interface AssetItem {
  id: string
  ref: AssetRef
  kind: AssetKind
  /** 后端 `Resource` 无 name 字段时为 `''`；展示层用诚实空态文案兜底，不伪造名称。 */
  name: string
  category: string
  tags: string[]
  folderId: string | null
  source: string
  note: string
  arkAssetId: string | null
  status: AssetStatus
  facts: AssetFacts
  createdAt: number
  /** 后端 `Resource` 无 updated_at；未知时为 0。 */
  updatedAt: number
  /** 进入回收站的时刻（ms）；活跃资源为 null。 */
  trashedAt: number | null
  /** 失败的硬删除 outbox 仍持有该行；此时还原会被后端归 failed(deletion_pending)。 */
  deletionPending: boolean
  /** 最近一次删除失败原因；无失败为空串。 */
  deletionError: string
}

export interface AssetFolder {
  id: string
  name: string
  parentId: string | null
  /** 目录读模型无素材计数时为 null（不伪造 0）；能由真实素材归属推导时填数值。 */
  count: number | null
}

/** 一页资源（对应 capability `AssetsResourcePage` 的域投影）。 */
export interface AssetPage {
  items: AssetItem[]
  total: number
  page: number
  pageSize: number
}

/** 一页目录文件夹。 */
export interface AssetFolderPage {
  items: AssetFolder[]
  total: number
  page: number
  pageSize: number
}

/** 资源列表排序（以后端 store `resourceOrderSQL` 实际接受的白名单为准；name 排序只属文件夹）。 */
export type AssetSort =
  | 'created_at_desc'
  | 'created_at_asc'
  | 'stored_bytes_desc'
  | 'stored_bytes_asc'

export const ASSET_SORTS: readonly AssetSort[] = [
  'created_at_desc',
  'created_at_asc',
  'stored_bytes_desc',
  'stored_bytes_asc',
]

/** 文件夹排序（与后端 `AssetFolderFilter.Sort` 一致）。 */
export type AssetFolderSort = 'created_at_desc' | 'created_at_asc' | 'name_asc' | 'name_desc'

/** 文件夹分页查询（与后端 `AssetFolderFilter` 对齐）。 */
export interface AssetFolderQuery {
  parentId?: string | null
  root?: boolean
  keyword?: string
  sort?: AssetFolderSort
  page?: number
  pageSize?: number
}

/** 不透明 ownership scope；类型与 ID 由调用域决定，assets 只透传。 */
export interface AssetScope {
  type: string
  id: string
}

/** 一次批量生命周期调用中单个资源的分类结果。 */
export interface ResourceOutcome {
  resourceId: string
  outcome: string
  reason: string
}

/** 配额读模型（对应后端 QuotaStatus 的前端投影；known=false 表示配额未知）。 */
export interface QuotaStatus {
  known: boolean
  usedBytes: number
  grantedBytes: number
  reservedBytes: number
  dailyUsedBytes: number
  dailyBudgetBytes: number
  overLimit: boolean
  graceExpired: boolean
}

export interface ArkGroup {
  id: string
  name: string
  certified: boolean
  sizeBytes: number
  memberCount: number
}

export interface ExternalAssetSource {
  id: string
  name: string
  description: string
  connected: boolean
}

export interface ExternalAssetItem {
  id: string
  sourceId: string
  title: string
  kind: AssetKind
  note: string
  meta: Record<string, string>
}

/** 批量上传队列中的一项（只持有描述符，不持有 File / blob）。 */
export interface UploadItem {
  key: string
  name: string
  sizeBytes: number
  kind: AssetKind
  status: UploadStatus
  progress: number
  error: string | null
}

/**
 * 素材库筛选条件。
 * 后端资源列表只认 kind / keyword / state(trashed) / scope / sort / page / page_size；
 * `category` 与 `folderId` 无对应后端字段，只做本地收窄（映射出的资源两者恒为空 / null），
 * UI 对后端不支持的筛选入口保持诚实禁用。
 */
export interface AssetFilter {
  kind: AssetKind | null
  category: string | null
  folderId: string | null
  keyword: string
  trashed: boolean
  sort: AssetSort
  page: number
  pageSize: number
  /** 等价于后端 `project_id` scope 过滤；null 不下发。 */
  projectId: string | null
  /** 等价于后端 `canvas_id` scope 过滤；null 不下发。 */
  canvasId: string | null
  /** 任意类型 scope（`scope_type` + `scope_id`）；null 不下发。 */
  scope: AssetScope | null
}

export type AssetDensity = 'cozy' | 'standard' | 'compact'

export interface DeleteResult {
  deleted: string[]
  failed: string[]
  referenced: string[]
  notFound: string[]
  outcomes: ResourceOutcome[]
}

/** 移入回收站的结果：逐 ID 分类，部分失败不压成 boolean。 */
export interface TrashResult {
  trashed: string[]
  failed: string[]
  referenced: string[]
  notFound: string[]
  outcomes: ResourceOutcome[]
}

/** 还原的结果：deletion_pending 行归 failed。 */
export interface RestoreResult {
  restored: string[]
  failed: string[]
  notFound: string[]
  outcomes: ResourceOutcome[]
}

/** 新建 / 编辑表单草稿（提交前的本地形状，不直接落库）。 */
export interface AssetFormDraft {
  kind: AssetKind
  category: string
  name: string
  tags: string[]
  arkAssetId: string | null
  source: string
  note: string
  body: string
}

/** 全部素材类型（顺序即筛选口径）；`file` 为后端默认 kind 与未知 kind 的归并档。 */
export const ASSET_KINDS: readonly AssetKind[] = [
  'text',
  'image',
  'video',
  'audio',
  'model',
  'entity',
  'file',
]

export const EMPTY_FACTS: AssetFacts = {
  width: null,
  height: null,
  durationMillis: null,
  sizeBytes: null,
  container: null,
  codec: null,
}

export function emptyFilter(): AssetFilter {
  return {
    kind: null,
    category: null,
    folderId: null,
    keyword: '',
    trashed: false,
    sort: 'created_at_desc',
    page: 1,
    pageSize: 20,
    projectId: null,
    canvasId: null,
    scope: null,
  }
}

export function unknownQuota(): QuotaStatus {
  return {
    known: false,
    usedBytes: 0,
    grantedBytes: 0,
    reservedBytes: 0,
    dailyUsedBytes: 0,
    dailyBudgetBytes: 0,
    overLimit: false,
    graceExpired: false,
  }
}
