import type { ConversationSummary, HistoryBucketKey, HistoryGroup } from './types'

/** 按更新时间倒序；空会话（messageCount = 0）不进历史。 */
export function sortHistory(entries: readonly ConversationSummary[]): ConversationSummary[] {
  return entries
    .filter((entry) => entry.messageCount > 0)
    .slice()
    .sort((a, b) => b.updatedAt - a.updatedAt)
}

/** 关键词命中标题（大小写不敏感）。 */
export function searchHistory(
  entries: readonly ConversationSummary[],
  keyword: string,
): ConversationSummary[] {
  const normalized = keyword.trim().toLowerCase()
  if (normalized === '') return [...entries]
  return entries.filter((entry) => entry.title.toLowerCase().includes(normalized))
}

function startOfDay(ts: number): number {
  const date = new Date(ts)
  date.setHours(0, 0, 0, 0)
  return date.getTime()
}

const DAY_MS = 24 * 60 * 60 * 1000

/**
 * 历史分组：今天 / 昨天 / 本周（近 7 天，不含今天昨天）/ 更早。
 * `now` 由调用方传入，纯函数便于窄测；分组内仍按更新时间倒序。
 */
export function groupHistory(
  entries: readonly ConversationSummary[],
  now: number = Date.now(),
): HistoryGroup[] {
  const todayStart = startOfDay(now)
  const yesterdayStart = todayStart - DAY_MS
  const weekStart = todayStart - 7 * DAY_MS

  const buckets: Record<HistoryBucketKey, ConversationSummary[]> = {
    today: [],
    yesterday: [],
    week: [],
    earlier: [],
  }

  for (const entry of entries) {
    const day = startOfDay(entry.updatedAt)
    if (day >= todayStart) buckets.today.push(entry)
    else if (day >= yesterdayStart) buckets.yesterday.push(entry)
    else if (day >= weekStart) buckets.week.push(entry)
    else buckets.earlier.push(entry)
  }

  return (Object.keys(buckets) as HistoryBucketKey[])
    .map((key) => ({ key, entries: buckets[key] }))
    .filter((group) => group.entries.length > 0)
}
