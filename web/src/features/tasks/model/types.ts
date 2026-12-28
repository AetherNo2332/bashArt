/**
 * tasks 域纯值类型（无 React / IO / 兄弟层依赖）。
 *
 * 形状对齐后端 task 能力包公开合同（`backend/capability/task/api/contract.go`）：
 * - 状态以域词汇 `cancelled` 表达，wire 的 `canceled` 只在 app/ 适配器翻译；
 * - 任务类别来自后端冻结的 `type` / `capability` 词表（`canvas_*` / `agent_*`）；
 * - 后端没有 title / prompt / 同步端点：派生展示标题与空值都在字段注释标清，
 *   不把占位字符串伪装成服务端事实；运行日志与只读上游事实由 task 能力包提供。
 */

export type TaskStatus = 'queued' | 'running' | 'succeeded' | 'failed' | 'cancelled'

/** 后端真实任务族 + 渲染兜底 `other`（未知未来类型）。 */
export type TaskKind =
  | 'image'
  | 'video'
  | 'text'
  | 'audio'
  | 'agent'
  | 'agent_model_step'
  | 'other'

/**
 * 状态筛选口径：`active` = queued + running（后端一次只接受单一 status，由适配器
 * 分两次精确查询合并）；`cancelled` 映射 wire `canceled`。
 */
export type TaskStatusFilter = 'all' | 'active' | 'succeeded' | 'failed' | 'cancelled'

export type TaskViewMode = 'list' | 'grid'

/** 媒体同步三级规则（项目 / 画布 / 单图）；后端当前没有同步端点，端口保持不可用。 */
export type MediaSyncMode = 'project' | 'canvas' | 'single'

export interface TaskMedia {
  mediaId: string
  kind: TaskKind
  /** 后端任务快照不含已签发 URL；资源仅映射 id / kind / role / name，URL 留空不伪造。 */
  url: string
  thumbUrl: string
  width: number | null
  height: number | null
  durationMillis: number | null
  label: string
  role: string | null
}

export type TaskLogLevel = 'info' | 'warn' | 'error'

export interface TaskLogEntry {
  at: number
  level: TaskLogLevel
  message: string
}

/** 重存回执里登记的产物资源（不伪造完整 TaskItem）。 */
export interface TaskRescueResource {
  id: string
  kind: TaskKind
  role: string | null
  name: string
}

/** 主人端重存（recover-media）回执投影：recovered=新落库，replayed=已存在幂等重放。 */
export interface TaskRescueResult {
  taskId: string
  status: 'recovered' | 'replayed'
  replayed: boolean
  resource: TaskRescueResource | null
}

export interface MediaSyncState {
  mode: MediaSyncMode | null
  /** true = 仅有本机缓存，云端无副本。 */
  localOnly: boolean
  /** 同步能力是否可用（后端无同步端点时恒为 false）。 */
  available: boolean
}

/** 详情里的服务端动作提示（`TaskSnapshot.actions`）；列表行没有该字段，为空数组。 */
export interface TaskActionHint {
  name: string
  enabled: boolean
  reason: string | null
}

/** 订单投影（微积分原始值 + 换算后的积分；金额以微积分整数为准）。 */
export interface TaskBilling {
  orderId: string
  status: string
  amountMicrocredits: number
  chargedMicrocredits: number
  refundedMicrocredits: number
  amountCredits: number | null
  chargedCredits: number | null
  refundedCredits: number | null
}

export interface TaskItem {
  id: string
  /** 派生展示标题：operation / business_ref / type / id 依次回退；后端列表项与快照都没有 title 字段。 */
  title: string
  status: TaskStatus
  kind: TaskKind
  /** wire 冻结任务类型（如 `canvas_image`）；空串表示响应未提供。 */
  type: string
  /** 能力名（如 `image`）；快照合同不含该字段，合并列表身份后才可得。 */
  capability: string
  operation: string | null
  consumerKind: string
  targetKind: string
  targetId: string
  businessRef: string | null
  /** 冻结 logical model id（对应 `/api/models` 的 `id`）；快照不含时由列表项合并。 */
  modelId: string
  /** 冻结核由模型键（wire `model`，不是别名）；快照不含时由列表项合并。 */
  modelKey: string
  /** 展示名：优先 `/api/models` 目录名称，目录缺省时为真实核由键 / 空串，不编造名称。 */
  modelName: string
  /** `target_kind === 'canvas'` 时的画布 id，否则空串。 */
  canvasId: string
  /** 展示名：优先 `/api/canvases` 标题，目录缺省时为真实画布 id，不编造名称。 */
  canvasName: string
  stage: string | null
  /** 0–100；null 表示该读面未提供进度。 */
  progress: number | null
  attempts: number
  error: string | null
  /** 授权 / 订单金额换算后的积分；null = 未授权或未计费。 */
  credits: number | null
  billing: TaskBilling | null
  cancelRequested: boolean
  cancelReason: string | null
  providerRequestId: string | null
  providerCancelStatus: string | null
  unbilled: boolean
  /** 后端任务快照不包含提示词正文；仅保留字段，当前恒为空串，页面诚实标注不可用。 */
  prompt: string
  media: TaskMedia[]
  logs: TaskLogEntry[]
  rawResult: string
  sync: MediaSyncState
  actions: TaskActionHint[]
  createdAt: number
  updatedAt: number
  completedAt: number | null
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
  cancelled: number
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

export const TASK_STATUS_FILTERS: readonly TaskStatusFilter[] = [
  'all',
  'active',
  'succeeded',
  'failed',
  'cancelled',
]

/** 可选的任务类别（只列后端能按 `type` 精确筛选的真实任务族；`other` 仅用于渲染未知类型）。 */
export const TASK_KINDS: readonly TaskKind[] = [
  'image',
  'video',
  'text',
  'audio',
  'agent',
  'agent_model_step',
]

/** 列表分页大小：与后端默认页大小一致（1..100）。 */
export const TASK_PAGE_SIZE = 20

/** 详情日志读取的请求页大小：取后端日志上限内的一页（1..200），最新在前。 */
export const TASK_LOG_PAGE_SIZE = 100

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
