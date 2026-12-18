/**
 * assets 域纯值类型（无 React / IO / 兄弟层依赖）。
 *
 * 引用归一唯一口径：跨域只传 `AssetRef.resourceId + Pin(version)`，
 * 不传 storageKey、不传裸 URL（见 AGENTS.md §8.3 / 侦察报告 §7.3）。
 */

export type AssetKind = 'text' | 'image' | 'video' | 'audio' | 'model' | 'entity'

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
  updatedAt: number
}

export interface AssetFolder {
  id: string
  name: string
  parentId: string | null
  count: number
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
  kind: AssetKind | 'file'
  status: UploadStatus
  progress: number
  error: string | null
}

/** 素材库筛选条件。 */
export interface AssetFilter {
  kind: AssetKind | null
  category: string | null
  folderId: string | null
  keyword: string
  trashed: boolean
}

export type AssetDensity = 'cozy' | 'standard' | 'compact'

export interface DeleteResult {
  deleted: string[]
  failed: string[]
  referenced: string[]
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

/** 全部素材类型（顺序即筛选口径）。 */
export const ASSET_KINDS: readonly AssetKind[] = ['text', 'image', 'video', 'audio', 'model', 'entity']

export const EMPTY_FACTS: AssetFacts = {
  width: null,
  height: null,
  durationMillis: null,
  sizeBytes: null,
  container: null,
  codec: null,
}

export function emptyFilter(): AssetFilter {
  return { kind: null, category: null, folderId: null, keyword: '', trashed: false }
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
