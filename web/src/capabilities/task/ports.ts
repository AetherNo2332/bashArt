import type {
  AdminTaskQueryDTO,
  TaskCancelRequestDTO,
  TaskHandleDTO,
  TaskLogPageDTO,
  TaskLogQueryDTO,
  TaskListPageDTO,
  TaskListQueryDTO,
  TaskProviderQueryDTO,
  TaskRescueResultDTO,
  TaskRetryAuthorizationDTO,
  TaskSnapshotDTO,
} from './contracts'
import type { TaskPolicy, TaskPolicySnapshot } from './policy'

/**
 * task 能力包端口：按能力轴切分，不打包依赖袋。
 *
 * - 读轴：所有者作用域任务列表（分页 / 精确筛选）与统一任务快照；
 * - 诊断读轴：所有者作用域运行日志（分页，最新在前）与只读本地上游事实；
 * - 写轴：已授权取消（幂等回执）与重试授权门禁（只判授权，不重排队）；
 * - 策略管理轴：task.policy 文档读取 / CAS 保存 / 恢复默认（不重写归一与区间规则）。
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

/**
 * 主人端重存轴：`POST /api/tasks/{id}/recover-media`（无 body；把已出片但落库失败的
 * 产物重新登记进 assets；资格闸门由后端裁决，不补扣 / 免除账务）。
 */
export interface RescueMediaPort {
  rescueMedia(taskId: string, signal?: AbortSignal): Promise<TaskRescueResultDTO>
}

/** 策略管理轴：`task.policy` 文档的读取 / CAS 保存 / 恢复默认。 */
export interface TaskPolicyAdminPort {
  /** `GET /admin/policy`：读取归一化策略文档与 revision。 */
  getPolicy(signal?: AbortSignal): Promise<TaskPolicySnapshot>
  /** `PUT /admin/policy`：按 expected_revision 做 CAS 保存，返回新快照。 */
  savePolicy(
    draft: TaskPolicy,
    expectedRevision: number,
    signal?: AbortSignal,
  ): Promise<TaskPolicySnapshot>
  /** `POST /admin/policy/reset`：按 expected_revision 恢复内置默认策略，返回新快照。 */
  resetPolicy(expectedRevision: number, signal?: AbortSignal): Promise<TaskPolicySnapshot>
}
