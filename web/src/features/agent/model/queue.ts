import type { AgentQueueEntry, SendMode } from './types'

/**
 * 待发队列纯操作（不可变返回新数组）。
 * 队列提交 / 插队 / 续发的真实链路缺口 B-04/B-06；这里只维护本地 UI 态。
 */

export function addQueueEntry(
  entries: readonly AgentQueueEntry[],
  entry: AgentQueueEntry,
): AgentQueueEntry[] {
  return [...entries, entry]
}

export function removeQueueEntry(
  entries: readonly AgentQueueEntry[],
  id: string,
): AgentQueueEntry[] {
  return entries.filter((entry) => entry.id !== id)
}

export function editQueueEntry(
  entries: readonly AgentQueueEntry[],
  id: string,
  text: string,
): AgentQueueEntry[] {
  return entries.map((entry) => (entry.id === id ? { ...entry, text } : entry))
}

/** 插队：把条目移到队首。 */
export function promoteQueueEntry(
  entries: readonly AgentQueueEntry[],
  id: string,
): AgentQueueEntry[] {
  const target = entries.find((entry) => entry.id === id)
  if (!target) return [...entries]
  return [target, ...entries.filter((entry) => entry.id !== id)]
}

/** 重试：失败条目回到待发送态（留在原位置）。 */
export function retryQueueEntry(
  entries: readonly AgentQueueEntry[],
  id: string,
): AgentQueueEntry[] {
  return entries.map((entry) =>
    entry.id === id ? { ...entry, status: 'pending' } : entry,
  )
}

export function setQueueEntryStatus(
  entries: readonly AgentQueueEntry[],
  id: string,
  status: AgentQueueEntry['status'],
): AgentQueueEntry[] {
  return entries.map((entry) => (entry.id === id ? { ...entry, status } : entry))
}

export function queueCount(entries: readonly AgentQueueEntry[]): number {
  return entries.length
}

export function queuePendingCount(entries: readonly AgentQueueEntry[]): number {
  return entries.filter((entry) => entry.status !== 'failed').length
}

/** 新条目默认发送方式。 */
export function defaultEntryMode(defaultMode: SendMode): SendMode {
  return defaultMode
}

/** 头部是否可见：多条目、暂停中或存在等待回答条目。 */
export function queueShowsHeader(entries: readonly AgentQueueEntry[], paused: boolean): boolean {
  return entries.length > 1 || paused || entries.some((entry) => entry.awaitingQuestion)
}

/** 条目是否处于忙碌（派发中 / 发送中），操作钮应禁用。 */
export function queueEntryBusy(entry: AgentQueueEntry): boolean {
  return entry.dispatching === true || entry.status === 'sending'
}
