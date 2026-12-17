import type {
  CanvasOption,
  MediaSyncMode,
  MediaSyncState,
  ModelOption,
  TaskFilters,
  TaskItem,
  TaskLogEntry,
} from './types'

/**
 * tasks 域端口（纯类型声明）。IO（fetch / EventSource / localStorage / localforage /
 * crypto.randomUUID）一律经此注入，业务组件不直接访问 services（守卫 G4）。
 *
 * 后端合同未对齐的能力，端口返回 null / 空数组 / 不可用结果，页面据此渲染外壳、
 * 筛选骨架与空态；不造本地假成功提交链路。真实 wire 适配由 `app/` 装配层注入。
 */

/** 任务目录读：列表 / 详情 / 日志。对应后端 task 能力包（B-04）的前端端口。 */
export interface TaskCatalogPort {
  list(filter: TaskFilters, signal?: AbortSignal): Promise<TaskItem[]>
  get(taskId: string, signal?: AbortSignal): Promise<TaskItem>
  logs(taskId: string, signal?: AbortSignal): Promise<TaskLogEntry[]>
}

/** 任务写动作：重试 / 取消 / 恢复媒体 / 查询上游 / 导出诊断。 */
export interface TaskActionPort {
  retry(taskId: string, signal?: AbortSignal): Promise<TaskItem>
  cancel(taskId: string, signal?: AbortSignal): Promise<void>
  recoverMedia(taskId: string, signal?: AbortSignal): Promise<TaskItem>
  queryProvider(taskId: string, signal?: AbortSignal): Promise<Record<string, string>>
  exportDiagnostics(taskId: string, signal?: AbortSignal): Promise<{ bundleId: string } | null>
}

/** 媒体云同步规则（B-04：task 侧同步端点未建，先 disabled 占位）。 */
export interface TaskSyncPort {
  getSync(taskId: string, signal?: AbortSignal): Promise<MediaSyncState>
  setSync(taskId: string, mode: MediaSyncMode, signal?: AbortSignal): Promise<MediaSyncState>
}

/** 模型目录 / 画布目录候选（B-03/B-06：未接入时返回空列表，页面用已读任务兜底）。 */
export interface TaskCatalogMetaPort {
  listModels(signal?: AbortSignal): Promise<ModelOption[]>
  listCanvases(signal?: AbortSignal): Promise<CanvasOption[]>
}

/** 本域完整端口集；`available=false` 时页面渲染外壳 + disabled 占位 + 缺口文案。 */
export interface TasksPorts {
  available: boolean
  accountScope: string
  catalog: TaskCatalogPort
  actions: TaskActionPort
  sync: TaskSyncPort
  meta: TaskCatalogMetaPort
}
