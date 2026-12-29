import { isTerminalRunStatus } from './run-status'
import type { AgentQueueEntry, AgentQueueView, AgentRunStatus, AgentRunSummary, SendMode } from './types'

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

/**
 * 服务端队列视图里仍可能产生 run 的消息 id：未失败的真实排队项，加上当前活跃
 * run 的消息 id。已完成 / 已撤回的消息不在视图里；failed 项保持可见但不再候选。
 */
export function pendingQueueMessageIds(
  view: Pick<AgentQueueView, 'items' | 'activeRunMessageId'>,
): string[] {
  const ids: string[] = []
  const seen = new Set<string>()
  for (const entry of view.items) {
    if (entry.status === 'failed') continue
    if (!seen.has(entry.id)) {
      seen.add(entry.id)
      ids.push(entry.id)
    }
  }
  const active = view.activeRunMessageId?.trim() ?? ''
  if (active !== '' && !seen.has(active)) ids.push(active)
  return ids
}

/** 队列回读的先后 / revision 游标（见 `isQueueViewFresh`）。 */
export interface QueueViewCursor {
  revision: number | null
  appliedOrder: number
}

/**
 * 旧队列响应不得覆盖新状态：
 * - 比已应用请求更早发起的响应（order 更小）作废；
 * - revision 比已应用状态更旧（更小）的响应作废；
 * - 相同 revision 或更新 revision、且请求不更早 → 可以应用。
 */
export function isQueueViewFresh(
  cursor: QueueViewCursor,
  view: Pick<AgentQueueView, 'revision'>,
  order: number,
): boolean {
  if (order < cursor.appliedOrder) return false
  if (cursor.revision !== null && view.revision < cursor.revision) return false
  return true
}

export function advanceQueueViewCursor(
  cursor: QueueViewCursor,
  view: Pick<AgentQueueView, 'revision'>,
  order: number,
): QueueViewCursor {
  return {
    appliedOrder: Math.max(cursor.appliedOrder, order),
    revision: cursor.revision === null ? view.revision : Math.max(cursor.revision, view.revision),
  }
}

/**
 * Session SSE 是否带来「上次已处理 SSE revision」之外的新 revision。
 * 同 revision 仍可能推送 active_run.status 变化（不触发快完成兜底）；
 * 只有新 revision 才允许做一次 listRuns 精确挂接。
 */
export function isNewSessionRevision(
  previousSseRevision: number | null,
  incomingRevision: number,
): boolean {
  return previousSseRevision === null || incomingRevision !== previousSseRevision
}

/**
 * active_run 投影与本地当前 run 状态比较：
 * - 同一 run 且本地已终态时，迟到的非终态投影不得把终态改回进行中；
 * - 其余情况只在状态确实变化时写回（同 revision 的 running ↔ waiting_approval 也要更新）。
 */
export function shouldSyncActiveRunStatus(
  currentStatus: AgentRunStatus | null | undefined,
  projectedStatus: AgentRunStatus,
): boolean {
  if (isTerminalRunStatus(currentStatus) && !isTerminalRunStatus(projectedStatus)) return false
  return currentStatus !== projectedStatus
}

/**
 * 按服务端事实挑选下一条要接续的 Run。
 *
 * - 只认候选消息 id（服务端队列的排队项 / active 消息）与 activeRunId；绝不回落到
 *   `runs[0]` 猜测，也不按本地发送顺序决定；
 * - 已终态的 Run 也是合法匹配：本轮可能已经很快完成，挂接后仍要重放 SSE / 收尾；
 * - listRuns 最新在前，多个候选都已派发时按服务端 created_at 升序（缺失时反向 API
 *   顺序）取最早的一条，保证按服务端实际派发顺序接续，而不是按本地数组顺序。
 */
export function pickRunForQueuedMessages(
  runs: readonly AgentRunSummary[],
  candidateMessageIds: Iterable<string>,
  handledRunIds: ReadonlySet<string>,
  activeRunId?: string,
): AgentRunSummary | null {
  const candidates = new Set<string>()
  for (const id of candidateMessageIds) {
    const trimmed = id.trim()
    if (trimmed !== '') candidates.add(trimmed)
  }
  const active = activeRunId?.trim() ?? ''
  const unhandled = runs
    .map((run, index) => ({ run, index }))
    .filter(({ run }) => !handledRunIds.has(run.runId))
  if (active !== '') {
    const activeMatch = unhandled.find(({ run }) => run.runId === active)
    if (activeMatch) return activeMatch.run
  }
  if (candidates.size === 0) return null
  const matched = unhandled.filter(({ run }) => {
    const messageId = run.messageId?.trim() ?? ''
    return messageId !== '' && candidates.has(messageId)
  })
  if (matched.length === 0) return null
  matched.sort((a, b) => {
    const at = typeof a.run.createdAt === 'number' && Number.isFinite(a.run.createdAt) ? a.run.createdAt : null
    const bt = typeof b.run.createdAt === 'number' && Number.isFinite(b.run.createdAt) ? b.run.createdAt : null
    if (at !== null && bt !== null && at !== bt) return at - bt
    // listRuns 最新在前：索引越大越早派发。
    return b.index - a.index
  })
  return matched[0]!.run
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
