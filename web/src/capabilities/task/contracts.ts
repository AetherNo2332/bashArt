/**
 * task 能力包对外 wire 合同（对齐 `backend/capability/task/api/contract.go` 与
 * `surface/http/handler.go`，挂载在 `/api/tasks`）。
 *
 * 对齐口径：
 * - wire DTO 由后端声明生成物提供，落点 `./generated/contracts.ts`（`// Code generated`
 *   标记，真源 `backend/capability/task/api` DTO 与 `surface/http` 路由）；本文件以
 *   `*Wire` 别名转发，DTO 投影派生自 wire 别名，不再手写 wire 字段清单；
 * - 本文件保留前端投影（可空 / 状态词汇 / 既有包内形状口径）、非 wire 的查询 / 请求
 *   信封与错误分类常量；
 * - 字段名逐字对齐 Go json tag；Go 的 `omitempty` 字段在 TS 侧为可选；
 * - 错误体为 `{"code":"task.xxx","message":"..."}`；会话由 HttpOnly session cookie 维持，
 *   前端调用必须带 `credentials: 'include'`。
 *
 * 本文件只放纯类型、错误分类常量与投影，不含 IO / 浏览器 API。
 */

// ---------------------------------------------------------------------------
// wire DTO（转发自生成物；字段名与后端 Go json tag 一致）
// ---------------------------------------------------------------------------

import type {
  Action as ActionWire,
  Billing as BillingWire,
  Execution as ExecutionWire,
  Handle as HandleWire,
  ProviderQuery as ProviderQueryWire,
  TaskResource as ResourceWire,
  RetryAuthorization as RetryAuthorizationWire,
  TaskListPage as TaskListPageWire,
  TaskListItem as TaskListItemWire,
  TaskListQuery as TaskListQueryWire,
  TaskLogEntry as TaskLogEntryWire,
  TaskLogPage as TaskLogPageWire,
  TaskLogQuery as TaskLogQueryWire,
  TaskRescueResult as RescueResultWire,
  TaskSnapshot as TaskSnapshotWire,
} from './generated/contracts'

export type {
  ActionWire,
  BillingWire,
  ExecutionWire,
  HandleWire,
  ProviderQueryWire,
  ResourceWire,
  RescueResultWire,
  RetryAuthorizationWire,
  TaskListPageWire,
  TaskListItemWire,
  TaskListQueryWire,
  TaskLogEntryWire,
  TaskLogPageWire,
  TaskLogQueryWire,
  TaskSnapshotWire,
}

// ---------------------------------------------------------------------------
// 读面 DTO 投影（派生自 wire 别名；状态词汇 / 可空口径与既有前端形状一致）
// ---------------------------------------------------------------------------

/** 后端持久状态词汇（canceled 为单 l，与域 `cancelled` 的映射归 app/ 适配器）。 */
export type TaskWireStatus = 'queued' | 'running' | 'succeeded' | 'failed' | 'canceled'

/** `GET /api/tasks` 查询串：每个非空字段都是精确匹配，全部 AND。 */
export type TaskListQueryDTO = Omit<TaskListQueryWire, 'status'> & {
  status?: TaskWireStatus
}

/**
 * `GET /admin/tasks?user_id=<id>` 查询串（管理端跨用户只读；seam，不在生成物面内）。
 * `user_id` 由端口形参携带，不进 DTO；页面行 / 页 DTO 复用 `TaskListItemDTO` / `TaskListPageDTO`。
 */
export interface AdminTaskQueryDTO {
  status?: string
  page?: number
  page_size?: number
}

/** 任务产物资源（生成物 `TaskResource`；后端 `api.TaskResource`）。 */
export type TaskResourceDTO = ResourceWire

/** 列表行（生成物 `TaskListItem`）：不含 title / prompt / 日志 / 结算投影。 */
export type TaskListItemDTO = Omit<TaskListItemWire, 'status' | 'resources'> & {
  status: TaskWireStatus
  resources: TaskResourceDTO[]
}

/** 一页所有者作用域任务摘要（生成物 `TaskListPage`）。 */
export type TaskListPageDTO = Omit<TaskListPageWire, 'items'> & {
  items: TaskListItemDTO[]
}

/** 任务生命周期投影（生成物 `Execution`）。 */
export type TaskExecutionDTO = Omit<ExecutionWire, 'status'> & {
  status: TaskWireStatus
}

/** 订单投影（生成物 `Billing`，金额单位微积分）。 */
export type TaskBillingDTO = BillingWire

/** 统一任务详情（生成物 `TaskSnapshot`）。 */
export type TaskSnapshotDTO = Omit<
  TaskSnapshotWire,
  'execution' | 'billing' | 'resources' | 'actions'
> & {
  execution: TaskExecutionDTO
  billing: TaskBillingDTO
  resources: TaskResourceDTO[]
  actions: TaskActionDTO[]
}

/** 服务端给出的动作提示（生成物 `Action`；服务端仍对每次调用授权）。 */
export type TaskActionDTO = ActionWire

/** `POST /api/tasks/{id}/cancel` 可选 body（seam，不在生成物面内）。 */
export interface TaskCancelRequestDTO {
  reason?: string
}

/** 提交或已授权取消的耐久回执（生成物 `Handle`；后端 `api.Handle`）。 */
export type TaskHandleDTO = Omit<HandleWire, 'status'> & {
  status: TaskWireStatus
}

/**
 * `POST /api/tasks/{id}/retry` 的返回（生成物 `RetryAuthorization`）：
 * 是分类化的重试授权结果，不是重排队回执；门禁不改变任务状态或金额。
 */
export type TaskRetryAuthorizationDTO = Omit<RetryAuthorizationWire, 'status'> & {
  status: TaskWireStatus
}

/**
 * `POST /api/tasks/{id}/recover-media` 的返回（生成物 `TaskRescueResult`）：
 * 主人端「已出片、保存失败」任务的重存回执。`status` 仅 `recovered`（新落库）或
 * `replayed`（已存在，幂等重放）；`resource` 为本次登记的产物资源，可缺省。
 */
export type TaskRescueResultDTO = Omit<RescueResultWire, 'status' | 'resource'> & {
  status: 'recovered' | 'replayed'
  resource: TaskResourceDTO | null
}

/**
 * `GET /api/tasks/{id}/logs` 查询串：page 1-based、page_size 1..200（生成物 `TaskLogQuery`）。
 * 省略时由后端套用唯一默认值（page=1、page_size=50）。
 */
export type TaskLogQueryDTO = TaskLogQueryWire

/** 一条耐久运行日志（生成物 `TaskLogEntry`，对应 task_logs 表）。 */
export type TaskLogEntryDTO = TaskLogEntryWire

/** 一页运行日志（生成物 `TaskLogPage`，最新在前：created_at DESC, id DESC）。 */
export type TaskLogPageDTO = Omit<TaskLogPageWire, 'items'> & {
  items: TaskLogEntryDTO[]
}

/**
 * `GET /api/tasks/{id}/provider-query` 返回（生成物 `ProviderQuery`）：只读本地任务
 * 快照里的上游事实（provider_request_id / provider_cancel_status / 取消请求等），
 * 不向上游 provider 发请求、不改任务或账务状态。
 */
export type TaskProviderQueryDTO = Omit<ProviderQueryWire, 'status'> & {
  status: TaskWireStatus
}

// ---------------------------------------------------------------------------
// 错误分类
// ---------------------------------------------------------------------------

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
