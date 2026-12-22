/**
 * task 能力包对外 wire 合同（对齐 `backend/capability/task/api/contract.go` 与
 * `surface/http/handler.go`，挂载在 `/api/tasks`）。
 *
 * 只声明线上 JSON 形状与错误分类，不含状态机 / 所有者 / 计费规则。
 * 字段名逐字对齐 Go json tag；Go 的 `omitempty` 字段在 TS 侧为可选。
 */

/** 后端持久状态词汇（canceled 为单 l，与域 `cancelled` 的映射归 app/ 适配器）。 */
export type TaskWireStatus = 'queued' | 'running' | 'succeeded' | 'failed' | 'canceled'

/** `GET /api/tasks` 查询串：每个非空字段都是精确匹配，全部 AND。 */
export interface TaskListQueryDTO {
  status?: TaskWireStatus
  canvas_id?: string
  target_kind?: string
  target_id?: string
  consumer_kind?: string
  type?: string
  capability?: string
  logical_model_id?: string
  model?: string
  /** 1-based；0 取后端默认。 */
  page?: number
  /** 1..100；0 取后端默认。 */
  page_size?: number
}

/**
 * `GET /admin/tasks?user_id=<id>` 查询串（管理端跨用户只读）。
 * `user_id` 由端口形参携带，不进 DTO；页面行 / 页 DTO 复用 `TaskListItemDTO` / `TaskListPageDTO`。
 */
export interface AdminTaskQueryDTO {
  status?: string
  page?: number
  page_size?: number
}

/** 任务产物资源（`api.Resource`）。 */
export interface TaskResourceDTO {
  id: string
  kind: string
  role?: string
  name?: string
}

/** 列表行（`api.TaskListItem`）：不含 title / prompt / 日志 / 结算投影。 */
export interface TaskListItemDTO {
  id: string
  type: string
  capability: string
  operation?: string
  consumer_kind: string
  target_kind: string
  target_id: string
  workbench_kind?: string
  application?: string
  business_ref?: string
  logical_model_id?: string
  model?: string
  status: TaskWireStatus
  stage: string
  progress: number
  attempts: number
  error?: string
  cancel_requested?: boolean
  provider_cancel_status?: string
  authorized_microcredits?: number
  resources: TaskResourceDTO[]
  created_at: string
  updated_at: string
  completed_at?: string
}

/** 一页所有者作用域任务摘要（`api.TaskListPage`）。 */
export interface TaskListPageDTO {
  items: TaskListItemDTO[]
  total: number
  page: number
  page_size: number
}

/** 任务生命周期投影（`api.Execution`）。 */
export interface TaskExecutionDTO {
  status: TaskWireStatus
  stage: string
  progress: number
  attempts: number
  provider_request_id?: string
  error?: string
  cancel_requested?: boolean
  cancel_requested_at?: string
  cancel_reason?: string
  provider_cancel_status?: string
  unbilled?: boolean
  delivery_state?: string
  delivery_attempts?: number
  delivery_last_error?: string
}

/** 订单投影（`api.Billing`，金额单位微积分）。 */
export interface TaskBillingDTO {
  order_id: string
  status: string
  amount: number
  charged: number
  refunded: number
}

/** 统一任务详情（`api.TaskSnapshot`）。 */
export interface TaskSnapshotDTO {
  id: string
  user_id: string
  type: string
  consumer_kind: string
  target_kind: string
  target_id: string
  workbench_kind?: string
  application?: string
  business_ref?: string
  execution: TaskExecutionDTO
  billing: TaskBillingDTO
  resources: TaskResourceDTO[]
  actions: TaskActionDTO[]
  result?: unknown
  created_at: string
  updated_at: string
  completed_at?: string
}

/** 服务端给出的动作提示（服务端仍对每次调用授权）。 */
export interface TaskActionDTO {
  name: string
  enabled: boolean
  reason?: string
}

/** `POST /api/tasks/{id}/cancel` 可选 body。 */
export interface TaskCancelRequestDTO {
  reason?: string
}

/** 提交或已授权取消的耐久回执（`api.Handle`）。 */
export interface TaskHandleDTO {
  task_id: string
  order_id?: string
  status: TaskWireStatus
  replayed: boolean
  cancel_requested?: boolean
  provider_cancel_status?: string
}

/**
 * `POST /api/tasks/{id}/retry` 的返回（`api.RetryAuthorization`）：
 * 是分类化的重试授权结果，不是重排队回执；门禁不改变任务状态或金额。
 */
export interface TaskRetryAuthorizationDTO {
  task_id: string
  order_id: string
  status: TaskWireStatus
  max_charge_microcredits: number
}

/**
 * `GET /api/tasks/{id}/logs` 查询串：page 1-based、page_size 1..200（`api.TaskLogQuery`）。
 * 省略时由后端套用唯一默认值（page=1、page_size=50）。
 */
export interface TaskLogQueryDTO {
  page?: number
  page_size?: number
}

/** 一条耐久运行日志（`api.TaskLogEntry`，对应 task_logs 表）。 */
export interface TaskLogEntryDTO {
  id: string
  /** 存储词汇：info / warn / error（未知值由域适配器归一为 info，不伪造级别）。 */
  level: string
  message: string
  /** 仅当 payload_json 是非空 JSON 且非 {} / null 时返回；可能为对象、数组或标量。 */
  payload?: unknown
  created_at: string
}

/** 一页运行日志（`api.TaskLogPage`，最新在前：created_at DESC, id DESC）。 */
export interface TaskLogPageDTO {
  items: TaskLogEntryDTO[]
  total: number
  page: number
  page_size: number
}

/**
 * `GET /api/tasks/{id}/provider-query` 返回（`api.ProviderQuery`）：只读本地任务
 * 快照里的上游事实（provider_request_id / provider_cancel_status / 取消请求等），
 * 不向上游 provider 发请求、不改任务或账务状态。
 */
export interface TaskProviderQueryDTO {
  task_id: string
  /** 唯一取值 `local_task_snapshot`：明示这是本地快照事实而非实时上游查询。 */
  source: string
  status: TaskWireStatus
  stage: string
  attempts: number
  provider_request_id?: string
  provider_cancel_status?: string
  cancel_requested?: boolean
  cancel_requested_at?: string
  cancel_reason?: string
  error?: string
  updated_at: string
  completed_at?: string
}

export type TaskErrorCode =
  | 'unauthenticated'
  | 'forbidden'
  | 'not_found'
  | 'conflict'
  | 'invalid'
  | 'method'
  | 'unavailable'
  | 'aborted'
  | 'network'
  | 'unknown'

/** 能力包分类化失败：保留 HTTP 状态与后端原始 wire code，不解析 message 做分支。 */
export interface TaskError {
  kind: TaskErrorCode
  status: number
  /** 后端原始 wire code；网络失败时为空串。 */
  code: string
  message: string
}
