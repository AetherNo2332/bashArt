import type { TaskItem, TaskStatus, TaskStatusFilter } from './types'

/** 进行中：排队 / 运行（含枚举外中间态归入口径）。 */
export function isActive(status: TaskStatus): boolean {
  return status === 'queued' || status === 'running'
}

/** 状态归并到筛选档：active / succeeded / failed。 */
export function classifyStatus(status: TaskStatus): Exclude<TaskStatusFilter, 'all'> {
  if (status === 'succeeded') return 'succeeded'
  if (status === 'failed') return 'failed'
  return 'active'
}

/** 按当前筛选档保留任务；`all` 不过滤。 */
export function filterByStatus(items: readonly TaskItem[], filter: TaskStatusFilter): TaskItem[] {
  if (filter === 'all') return [...items]
  return items.filter((item) => classifyStatus(item.status) === filter)
}

/** 各状态档计数（`all` = 总数）；非终态统一计入 active，保证各档之和=总数。 */
export function countByStatus(items: readonly TaskItem[]): Record<TaskStatusFilter, number> {
  const counts: Record<TaskStatusFilter, number> = {
    all: items.length,
    active: 0,
    succeeded: 0,
    failed: 0,
  }
  for (const item of items) {
    counts[classifyStatus(item.status)] += 1
  }
  return counts
}

/** 失败态：可触发重试 / 展示失败原因。 */
export function isFailed(item: TaskItem): boolean {
  return item.status === 'failed'
}

/** 重试被阻塞：终态成功 / 取消不可重试；失败与进行中之外的状态不阻塞（由端口校验）。 */
export function isRetryBlocked(status: TaskStatus): boolean {
  return status === 'succeeded' || status === 'cancelled'
}
