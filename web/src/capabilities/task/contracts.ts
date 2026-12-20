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
