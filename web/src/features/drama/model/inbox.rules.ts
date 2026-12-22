import type { DramaTone, InboxItem, InboxKind, QueueItem, QueueStatus } from './types'

/**
 * 收件箱与队列不变量：待处理项与任务队列的展示口径（顺序 / 语义色 / 计数）。
 *
 * 拥有的不变量：队列恒定按「进行中 → 排队 → 失败 → 取消 → 已完成」呈现；
 * 收件箱与队列的状态各自映射到唯一中性语义色；未处理计数 = 条目数。
 */

/** 队列展示顺序：进行中 → 排队 → 失败 → 取消 → 已完成。 */
const QUEUE_ORDER: Record<QueueStatus, number> = {
  running: 0,
  queued: 1,
  failed: 2,
  canceled: 3,
  succeeded: 4,
}

export function sortQueue(queue: QueueItem[]): QueueItem[] {
  return [...queue].sort((a, b) => QUEUE_ORDER[a.status] - QUEUE_ORDER[b.status])
}

/** 队列状态 → 中性语义色。 */
export function queueStatusTone(status: QueueStatus): DramaTone {
  switch (status) {
    case 'queued':
      return 'default'
    case 'running':
      return 'info'
    case 'succeeded':
      return 'success'
    case 'failed':
      return 'danger'
    case 'canceled':
      return 'default'
  }
}

/** 收件箱条目类型 → 中性语义色。 */
export function inboxTone(kind: InboxKind): DramaTone {
  switch (kind) {
    case 'mediaReady':
      return 'info'
    case 'review':
      return 'warning'
    case 'error':
      return 'danger'
    case 'paused':
      return 'warning'
    case 'castingFailed':
      return 'danger'
    case 'segmentFailed':
      return 'danger'
  }
}

/** 收件箱未处理计数（待处理视图角标用）。 */
export function inboxCount(inbox: InboxItem[]): number {
  return inbox.length
}
