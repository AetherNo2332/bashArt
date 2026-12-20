import type {
  TaskCancelRequestDTO,
  TaskHandleDTO,
  TaskListPageDTO,
  TaskListQueryDTO,
  TaskRetryAuthorizationDTO,
  TaskSnapshotDTO,
} from './contracts'

/**
 * task 能力包端口：按能力轴切分，不打包依赖袋。
 *
 * - 读轴：所有者作用域任务列表（分页 / 精确筛选）与统一任务快照；
 * - 写轴：已授权取消（幂等回执）与重试授权门禁（只判授权，不重排队）。
 *
 * 参数与返回值只使用能力包自有 DTO；`signal` 透传到注入的 fetch 实现。
 */

/** 列表读轴：`GET /api/tasks`。 */
export interface TaskListReadPort {
  listTasks(query: TaskListQueryDTO, signal?: AbortSignal): Promise<TaskListPageDTO>
}

/** 详情读轴：`GET /api/tasks/{id}`（所有者作用域统一快照）。 */
export interface TaskSnapshotReadPort {
  snapshot(taskId: string, signal?: AbortSignal): Promise<TaskSnapshotDTO>
}

/** 取消写轴：`POST /api/tasks/{id}/cancel`（body 可选 `{reason}`）。 */
export interface TaskCancelPort {
  cancel(taskId: string, req?: TaskCancelRequestDTO, signal?: AbortSignal): Promise<TaskHandleDTO>
}

/** 重试授权门禁轴：`POST /api/tasks/{id}/retry`（无 body；不改变任务状态）。 */
export interface TaskRetryGatePort {
  retry(taskId: string, signal?: AbortSignal): Promise<TaskRetryAuthorizationDTO>
}
