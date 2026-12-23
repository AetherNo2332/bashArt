import type {
  AdminTaskQueryDTO,
  TaskCancelRequestDTO,
  TaskHandleDTO,
  TaskLogPageDTO,
  TaskLogQueryDTO,
  TaskListPageDTO,
  TaskListQueryDTO,
  TaskProviderQueryDTO,
  TaskRetryAuthorizationDTO,
  TaskSnapshotDTO,
} from './contracts'

/**
 * task 能力包端口：按能力轴切分，不打包依赖袋。
 *
 * - 读轴：所有者作用域任务列表（分页 / 精确筛选）与统一任务快照；
 * - 诊断读轴：所有者作用域运行日志（分页，最新在前）与只读本地上游事实；
 * - 写轴：已授权取消（幂等回执）与重试授权门禁（只判授权，不重排队）。
 *
 * 参数与返回值只使用能力包自有 DTO；`signal` 透传到注入的 fetch 实现。
 */

/** 列表读轴：`GET /api/tasks`。 */
export interface TaskListReadPort {
  listTasks(query: TaskListQueryDTO, signal?: AbortSignal): Promise<TaskListPageDTO>
}

/**
 * 管理端跨用户任务读轴：`GET /admin/tasks?user_id=...`（非管理员 403）。
 * 与所有者作用域列表读轴分属不同能力轴，不复用 `TaskListReadPort`。
 */
export interface TaskAdminReadPort {
  adminUserTasks(
    userId: string,
    query?: AdminTaskQueryDTO,
    signal?: AbortSignal,
  ): Promise<TaskListPageDTO>
}

/** 详情读轴：`GET /api/tasks/{id}`（所有者作用域统一快照）。 */
export interface TaskSnapshotReadPort {
  snapshot(taskId: string, signal?: AbortSignal): Promise<TaskSnapshotDTO>
}

/** 运行日志读轴：`GET /api/tasks/{id}/logs`（所有者作用域，最新在前）。 */
export interface TaskLogsReadPort {
  logs(taskId: string, query?: TaskLogQueryDTO, signal?: AbortSignal): Promise<TaskLogPageDTO>
}

/** 上游事实只读轴：`GET /api/tasks/{id}/provider-query`（只读本地快照，不发上游请求）。 */
export interface TaskProviderQueryPort {
  queryProvider(taskId: string, signal?: AbortSignal): Promise<TaskProviderQueryDTO>
}

/** 取消写轴：`POST /api/tasks/{id}/cancel`（body 可选 `{reason}`）。 */
export interface TaskCancelPort {
  cancel(taskId: string, req?: TaskCancelRequestDTO, signal?: AbortSignal): Promise<TaskHandleDTO>
}

/** 重试授权门禁轴：`POST /api/tasks/{id}/retry`（无 body；不改变任务状态）。 */
export interface TaskRetryGatePort {
  retry(taskId: string, signal?: AbortSignal): Promise<TaskRetryAuthorizationDTO>
}
