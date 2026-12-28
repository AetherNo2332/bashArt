import type {
  CanvasOption,
  MediaSyncMode,
  MediaSyncState,
  ModelOption,
  TaskFilters,
  TaskItem,
  TaskLogEntry,
  TaskRescueResult,
  TaskStatus,
} from './types'

/**
 * tasks 域端口（纯类型声明）。IO（fetch / 剪贴板 / 存储 / 随机数）一律经此注入。
 *
 * 后端 task 能力包真实存在的能力轴逐一声明端口；没有后端端点的轴保留在端口上
 * 但由 `TaskAxisAvailability` 显式标 false，页面据此禁用并说明缺口，不伪造成功：
 * - 真实轴：列表读（分页 / 精确筛选 / 关键词服务端检索）、详情快照读、运行日志读
 *   （`/api/tasks/{id}/logs`，最新在前）、本地上游事实只读
 *   （`/api/tasks/{id}/provider-query`，只读快照，不发上游请求）、取消写、重试授权门禁、
 *   主人端重存（`/api/tasks/{id}/recover-media`）、模型目录读（`/api/models`）、
 *   画布目录读（`/api/canvases`）、产物资源 URL 经 assets 访问轴按资源 ID 签出；
 * - 后端缺口：导出诊断、媒体云同步；
 * - `TaskFilters.status = 'active'` 后端不支持单值查询：适配器分别查询 queued /
 *   running 后合并当页（显式降级，总数 = 两查询 total 之和）。
 */

export type TaskUnavailableReason = 'unauthenticated' | 'unwired'

/** 按能力轴的可用性：整域单一布尔不得决定全部动作的启停。 */
export interface TaskAxisAvailability {
  list: boolean
  detail: boolean
  cancel: boolean
  /** 重试授权门禁（不是重排队动作）。 */
  retryGate: boolean
  logs: boolean
  recoverMedia: boolean
  queryProvider: boolean
  exportDiagnostics: boolean
  sync: boolean
  models: boolean
  canvases: boolean
  /** 产物资源 URL 经 assets 访问轴签出（预览 / 播放 / 下载）。 */
  assetsAccess: boolean
}

export interface TaskPageRequest {
  page: number
  pageSize: number
}

export interface TaskListPage {
  items: TaskItem[]
  /** 服务端匹配总数（未应用仅本页的关键词过滤）。 */
  total: number
  page: number
  pageSize: number
  /** 是否还有下一页；`active` 合并两查询时任一查询仍有下一页即为 true。 */
  hasNext: boolean
}

/** 一页运行日志（后端最新在前；`hasNext` 由已加载条数与服务端 total 比较得出）。 */
export interface TaskLogPage {
  items: TaskLogEntry[]
  total: number
  page: number
  pageSize: number
  hasNext: boolean
}

export interface TaskCancelRequest {
  reason?: string
}

/** 已授权取消的回执投影；`cancelRequested && status === 'running'` 只代表请求已被受理。 */
export interface TaskCancelResult {
  taskId: string
  status: TaskStatus
  replayed: boolean
  cancelRequested: boolean
  providerCancelStatus: string | null
}

/**
 * 重试授权门禁结果：后端只判授权与重试上限，不改变任务状态、不重排队。
 * UI 不得把它渲染成“已重跑成功”。
 */
export interface TaskRetryGateResult {
  taskId: string
  orderId: string
  status: TaskStatus
  maxChargeMicrocredits: number
  maxChargeCredits: number
}

/** 任务目录读：列表 / 详情 / 日志。 */
export interface TaskCatalogPort {
  list(filters: TaskFilters, page: TaskPageRequest, signal?: AbortSignal): Promise<TaskListPage>
  get(taskId: string, signal?: AbortSignal): Promise<TaskItem>
  /** 运行日志读页（后端最新在前，1..200 条/页）；未接线时返回空页，页面按 availability.logs 区分缺口。 */
  logs(taskId: string, request?: TaskPageRequest, signal?: AbortSignal): Promise<TaskLogPage>
}

/**
 * 主人端产物资源 URL 签出轴：按资源 ID 经 assets 访问轴取稳定读地址。
 * `file` = 原始文件（下载 / 图片预览）；`playback` = 播放流（视频 / 音频）。
 * 按需调用，不轮询、不批量预签；失败抛分类化错误。
 */
export type TaskAssetResolveMode = 'file' | 'playback'

export interface TaskResolvedAssetURL {
  url: string
  /** 签名有效期；null = 无有效期（永久）。 */
  expiresAt: number | null
}

export interface TaskAssetAccessPort {
  resolve(resourceId: string, mode: TaskAssetResolveMode, signal?: AbortSignal): Promise<TaskResolvedAssetURL>
}

/** 任务写动作：重试授权门禁 / 取消 / 主人端重存 / 缺口动作（保持诚实拒绝或空结果）。 */
export interface TaskActionPort {
  /** 只调用重试授权门禁并返回授权结果；不返回、不伪造已重排队的 TaskItem。 */
  retry(taskId: string, signal?: AbortSignal): Promise<TaskRetryGateResult>
  cancel(taskId: string, req?: TaskCancelRequest, signal?: AbortSignal): Promise<TaskCancelResult>
  /** 主人端重存已出片但落库失败的产物；只返回重存回执，不伪造完整 TaskItem。 */
  recoverMedia(taskId: string, signal?: AbortSignal): Promise<TaskRescueResult>
  /** 只读本地任务快照里的上游事实（provider_request_id / provider_cancel_status / ...），不向上游发请求。 */
  queryProvider(taskId: string, signal?: AbortSignal): Promise<Record<string, string>>
  exportDiagnostics(taskId: string, signal?: AbortSignal): Promise<{ bundleId: string } | null>
}

/** 媒体云同步规则（后端无同步端点：读返回不可用空态，写拒绝）。 */
export interface TaskSyncPort {
  getSync(taskId: string, signal?: AbortSignal): Promise<MediaSyncState>
  setSync(taskId: string, mode: MediaSyncMode, signal?: AbortSignal): Promise<MediaSyncState>
}

/** 模型目录 / 画布目录候选（真实 `/api/models` 与 `/api/canvases`，无会话时不发请求）。 */
export interface TaskCatalogMetaPort {
  listModels(signal?: AbortSignal): Promise<ModelOption[]>
  listCanvases(signal?: AbortSignal): Promise<CanvasOption[]>
}

/** 本域端口集：`available` 表示任务目录后端轴已接入；逐轴开关见 `availability`。 */
export interface TasksPorts {
  available: boolean
  /** `available=false` 时的诚实原因：未登录 / 未接线。 */
  unavailable: TaskUnavailableReason | null
  accountScope: string
  availability: TaskAxisAvailability
  catalog: TaskCatalogPort
  actions: TaskActionPort
  access: TaskAssetAccessPort
  sync: TaskSyncPort
  meta: TaskCatalogMetaPort
}

export function unavailableAxes(): TaskAxisAvailability {
  return {
    list: false,
    detail: false,
    cancel: false,
    retryGate: false,
    logs: false,
    recoverMedia: false,
    queryProvider: false,
    exportDiagnostics: false,
    sync: false,
    models: false,
    canvases: false,
    assetsAccess: false,
  }
}

/** 已接入后端端点、保持诚实降级的轴（导出诊断 / 同步仍为 false）。 */
export function wiredTaskAxes(): TaskAxisAvailability {
  return {
    list: true,
    detail: true,
    cancel: true,
    retryGate: true,
    logs: true,
    recoverMedia: true,
    queryProvider: true,
    exportDiagnostics: false,
    sync: false,
    models: true,
    canvases: true,
    assetsAccess: true,
  }
}
