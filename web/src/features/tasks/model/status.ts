import type { TaskItem, TaskStatus, TaskStatusFilter } from './types'

/** 进行中：排队 / 运行（含枚举外中间态归入口径）。 */
export function isActive(status: TaskStatus): boolean {
  return status === 'queued' || status === 'running'
}

/** 状态归并到筛选档：active / succeeded / failed / cancelled（取消单独成档）。 */
export function classifyStatus(status: TaskStatus): Exclude<TaskStatusFilter, 'all'> {
  if (status === 'succeeded') return 'succeeded'
  if (status === 'failed') return 'failed'
  if (status === 'cancelled') return 'cancelled'
  return 'active'
}

/** 按当前筛选档保留任务；`all` 不过滤。 */
export function filterByStatus(items: readonly TaskItem[], filter: TaskStatusFilter): TaskItem[] {
  if (filter === 'all') return [...items]
  return items.filter((item) => classifyStatus(item.status) === filter)
}

/** 各状态档计数（`all` = 总数）；各档之和 = 总数。 */
export function countByStatus(items: readonly TaskItem[]): Record<TaskStatusFilter, number> {
  const counts: Record<TaskStatusFilter, number> = {
    all: items.length,
    active: 0,
    succeeded: 0,
    failed: 0,
    cancelled: 0,
  }
  for (const item of items) {
    counts[classifyStatus(item.status)] += 1
  }
  return counts
}

/** 失败态：可触发重试授权门禁 / 展示失败原因。 */
export function isFailed(item: TaskItem): boolean {
  return item.status === 'failed'
}

/**
 * 状态层面的重试阻塞：后端重试门禁对 queued/running/succeeded 返回 conflict，
 * failed 与 canceled 才进入授权判断（取消任务仍可能因退款 / 控制租约被拒）。
 */
export function isRetryBlocked(status: TaskStatus): boolean {
  return status === 'succeeded' || isActive(status)
}

export interface RetryGateAvailability {
  allowed: boolean
  /** 后端动作提示 `actions[].reason`（仅详情快照有）；空表示无附加原因。 */
  reason: string | null
}

/**
 * 重试门禁是否可调用：详情快照带 `actions[]` 时以服务端提示为准（失败/取消且
 * 非退款、非控制租约才 enabled）；列表行没有 actions，只按状态做保守判断，
 * 最终仍由后端门禁裁决。该函数只决定按钮是否可点，不代表重试成功。
 */
export function retryGateAvailability(task: Pick<TaskItem, 'status' | 'actions'>): RetryGateAvailability {
  const hint = task.actions.find((action) => action.name === 'retry')
  if (hint) {
    return { allowed: hint.enabled, reason: hint.enabled ? null : hint.reason?.trim() || null }
  }
  if (isRetryBlocked(task.status)) return { allowed: false, reason: null }
  return { allowed: true, reason: null }
}

/** 取消是否可调用：详情带 `actions[]` 时以服务端提示为准；列表按 active 状态判断。 */
export function cancelGateAllowed(task: Pick<TaskItem, 'status' | 'actions'>): boolean {
  const hint = task.actions.find((action) => action.name === 'cancel')
  if (hint) return hint.enabled
  return isActive(task.status)
}

export interface RescueGateAvailability {
  allowed: boolean
  reason: string | null
}

/**
 * 主人端重存是否可调用：后端只接纳「已出片、落库失败」且登记了产物的失败任务，
 * 前端保守判断为 failed 且快照含产物资源；最终资格（退款 / 尝试次数 / 间隔）由后端闸门裁决。
 * 快照 `actions[]` 目前不携带重存提示，故不读服务端 hint。
 */
export function rescueGateAvailability(task: Pick<TaskItem, 'status' | 'media'>): RescueGateAvailability {
  if (task.status !== 'failed') return { allowed: false, reason: null }
  if (task.media.length === 0) return { allowed: false, reason: null }
  return { allowed: true, reason: null }
}
