/**
 * 轴：存储资源目录。
 *
 * 归属：assets 能力包管理面（资源目录、引用校验删除、原始字节读取）。
 *
 * 归属判定：资源目录、批量删除仲裁与原始字节读取同属 assets 的一份资源事实；作业队列与容量账本各有所有者，另立两轴。
 *
 * 可用性表达：原始字节读轴未接通返回 AssetResourceUnavailable（null），不造假文件；资源列表读轴失败抛错，不返回 null。
 *
 * 失败语义：删除轴返回仲裁摘要 AdminDeleteSummary（成功 / 失败 / 被引用分类）。
 *
 * 列表读轴收窄依据（2026-12-22）：两份实现都不返回 null——真实实现 app/adapters/admin-capability-ports.ts:2423 恒返回 {rows,total,page}（assetsAdmin.listResources 失败即抛错，无 catch 转 null）；未接通回退 features/admin/api/unavailable-ports.ts:226 用 emptyPage 返回空页。消费方 ui/storage-resources-panel.tsx 的 `=== null` 分支与两份实现均矛盾，已按不可达删除，失败路径统一走 catch。
 */

import type {
  AdminListPage,
  AdminReference,
  AdminRow,
  AdminStorageResourceSort,
  AdminStorageResourceState,
} from '../types'

/**
 * 存储资源查询筛选（对齐 assets 管理面 `AdminResourceFilter` 的可表达字段）。
 * 空值不下发；`state` 与 `trashed` 同时给出且语义冲突时由后端返回 400。
 */
export interface AdminStorageResourceQuery {
  userId?: string
  /** 自由文本账号检索（wire `user_query`；后端经目录端口解析为 user_id IN (...)）。 */
  userQuery?: string
  /** 已解析的用户 ID 清单（wire `user_ids`；一般由后端解析，前端仅透传）。 */
  userIds?: string[]
  keyword?: string
  kind?: string
  location?: string
  /** active / trashed / all；管理面缺省（不过滤）等价 all。 */
  state?: AdminStorageResourceState
  /** 回收站布尔过滤（与 state 二选一；面板用 state 表达）。 */
  trashed?: boolean
  sort?: AdminStorageResourceSort
  /** 项目 scope（wire `project_id`）。 */
  projectId?: string
  /** 画布 scope（wire `canvas_id`）。 */
  canvasId?: string
  /** 任意类型 scope；type 与 id 必须成对给出（wire `scope_type` + `scope_id`）。 */
  scopeType?: string
  scopeId?: string
  /** migration 00075 事实列过滤：供应商 / 桶 / 就绪状态；空值不下发。 */
  provider?: string
  bucket?: string
  /** `ready` / `uploading` / `blocked`；空值不下发。 */
  status?: string
  page?: number
  pageSize?: number
}

/** 批量删除仲裁摘要；`references` 为被引用资源的引用方明细（截断展示，`referenceTotal` 为全量）。 */
export interface AdminDeleteSummary {
  deleted: string[]
  failed: string[]
  referenced: string[]
  references: AdminReference[]
  referenceTotal: number
}

/** 存储资源轴的「未接通 / 读取失败」值：null（不伪造下载文件）。 */
export type AssetResourceUnavailable = null

/** 存储资源目录轴的端口：只含本轴操作，实现由 app 装配层注入。 */
export interface AssetResourcePorts {
  listStorageResources(query?: AdminStorageResourceQuery): Promise<AdminListPage<AdminRow>>
  deleteStorageResources(ids: string[]): Promise<AdminDeleteSummary>
  readStorageResourceFile(id: string): Promise<Blob | AssetResourceUnavailable>
}
