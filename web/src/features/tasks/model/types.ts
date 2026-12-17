/**
 * tasks 域纯值类型（无 React / IO / 兄弟层依赖）。
 *
 * 形状对齐老项目 `services/api/task-center.ts` 的 GenerationTask / TaskLog（侦察 §3.C），
 * 字段语义以后端 task 能力包（B-04）合同为准；wire 适配归 `api/`。
 */

export type TaskStatus = 'queued' | 'running' | 'succeeded' | 'failed' | 'cancelled'

export type TaskKind =
  | 'image'
  | 'video'
  | 'text'
  | 'audio'
  | 'script'
  | 'drawing'
  | 'frame'

/** 状态筛选口径：非终态一律计入「进行中」（枚举外中间态也归入，保证各档之和=总数）。 */
export type TaskStatusFilter = 'all' | 'active' | 'succeeded' | 'failed'

export type TaskViewMode = 'list' | 'grid'

/** 媒体同步三级规则（项目 / 画布 / 单图），侦察 §2.C 媒体云同步。 */
export type MediaSyncMode = 'project' | 'canvas' | 'single'

export interface TaskMedia {
  mediaId: string
  kind: TaskKind
  /** 解析后的可读 URL（由访问解析端口签发；未接入时为空串）。 */
  url: string
  thumbUrl: string
  width: number | null
  height: number | null
  durationMillis: number | null
  label: string
}

export type TaskLogLevel = 'info' | 'warn' | 'error'

export interface TaskLogEntry {
  at: number
  level: TaskLogLevel
  message: string
}

export interface MediaSyncState {
  mode: MediaSyncMode | null
  /** true = 仅有本机缓存，云端无副本。 */
  localOnly: boolean
  /** 同步能力是否可用（B-04 未接入时 false）。 */
  available: boolean
}

export interface TaskItem {
  id: string
  title: string
  status: TaskStatus
  kind: TaskKind
  modelId: string
  modelName: string
  canvasId: string
  canvasName: string
  /** 0–100；null = 该任务不支持进度展示。 */
  progress: number | null
  error: string | null
  credits: number | null
  prompt: string
  media: TaskMedia[]
  logs: TaskLogEntry[]
  parameters: Record<string, string>
  rawResult: string
  sync: MediaSyncState
  createdAt: number
  updatedAt: number
}

/** 列表筛选 / 视图本地状态（不含 IO）。 */
export interface TaskFilters {
  keyword: string
  canvasId: string | null
  kind: TaskKind | null
  modelId: string | null
  status: TaskStatusFilter
  groupByCanvas: boolean
  viewMode: TaskViewMode
}

export interface TaskGroupCounts {
  active: number
  succeeded: number
  failed: number
  total: number
}

export interface TaskGroup {
  canvasId: string
  canvasName: string
  items: TaskItem[]
  counts: TaskGroupCounts
}

export interface ModelOption {
  id: string
  name: string
}

export interface CanvasOption {
  id: string
  name: string
}

export const TASK_STATUSES: readonly TaskStatus[] = [
  'queued',
  'running',
  'succeeded',
  'failed',
  'cancelled',
]

export const TASK_KINDS: readonly TaskKind[] = [
  'image',
  'video',
  'text',
  'audio',
  'script',
  'drawing',
  'frame',
]

export function emptySyncState(): MediaSyncState {
  return { mode: null, localOnly: false, available: false }
}

export function emptyFilters(): TaskFilters {
  return {
    keyword: '',
    canvasId: null,
    kind: null,
    modelId: null,
    status: 'all',
    groupByCanvas: true,
    viewMode: 'list',
  }
}
