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

/**
 * 仅展示真正待发或失败的条目：排除正在由当前活跃 Run 执行的消息，以及刚发出
 * 且队列未暂停、尚未被调度器 claim 的首发/当前消息（`inFlightMessageId`）。
 * 失败条目（`status === 'failed'`）永远保留可见，避免被静默吞掉。
 */
export function visibleQueueEntries(args: {
  items: readonly AgentQueueEntry[]
  paused: boolean
  activeRunMessageId?: string
  inFlightMessageId?: string
}): AgentQueueEntry[] {
  const activeId = args.activeRunMessageId?.trim() || ''
  const inFlightId = !args.paused ? args.inFlightMessageId?.trim() || '' : ''
  return args.items.filter((entry) => {
    if (entry.status === 'failed') return true
    if (activeId !== '' && entry.id === activeId) return false
    if (inFlightId !== '' && entry.id === inFlightId) return false
    return true
  })
}

/** 是否允许对该条目显示「插队」：仅限待发项，且队列已暂停或不在队首。 */
export function canPromoteQueueEntry(
  entries: readonly AgentQueueEntry[],
  entry: AgentQueueEntry,
  index: number,
  paused: boolean,
): boolean {
  if (entry.status !== 'pending' || entry.dispatching) return false
  return paused || (entries.length > 1 && index > 0)
}
