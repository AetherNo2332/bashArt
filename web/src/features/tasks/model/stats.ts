import type { TaskItem } from './types'
import { isActive } from './status'

/** 任务中心顶部统计卡分桶口径（本地派生，无服务端聚合端点）。 */
export interface TaskStats {
  /** 服务端匹配总数（复用列表读面 `total`，不随本地分桶改写）。 */
  total: number
  /** 本地日界内创建的任务数（年 / 月 / 日对齐浏览器本地时区）。 */
  today: number
  /** 进行中：排队 / 运行（含枚举外中间态）。 */
  active: number
  succeeded: number
  /** 失败档对齐老仓口径：failed + cancelled 计入失败。 */
  failed: number
}

function sameLocalDay(at: number, now: Date): boolean {
  if (!Number.isFinite(at) || at <= 0) return false
  const created = new Date(at)
  if (Number.isNaN(created.getTime())) return false
  return (
    created.getFullYear() === now.getFullYear() &&
    created.getMonth() === now.getMonth() &&
    created.getDate() === now.getDate()
  )
}

/**
 * 由当前已加载集合派生统计卡分桶。后端无聚合端点：各桶只覆盖已加载的本地页口径，
 * 不预建服务端聚合，也不把本地桶数回填为服务端总数；总数由调用方按读面 `total` 覆盖。
 */
export function summarizeTasks(
  items: readonly TaskItem[],
  now: Date = new Date(),
): Omit<TaskStats, 'total'> {
  const stats: Omit<TaskStats, 'total'> = { today: 0, active: 0, succeeded: 0, failed: 0 }
  for (const item of items) {
    if (sameLocalDay(item.createdAt, now)) stats.today += 1
    if (isActive(item.status)) stats.active += 1
    else if (item.status === 'succeeded') stats.succeeded += 1
    else stats.failed += 1
  }
  return stats
}
