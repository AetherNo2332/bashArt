import { describe, expect, test } from 'bun:test'
import { groupHistory, searchHistory, sortHistory } from './history'
import type { ConversationSummary, HistoryBucketKey } from './types'

const HOUR = 60 * 60 * 1000
const DAY = 24 * HOUR

function entry(id: string, updatedAt: number, messageCount = 2): ConversationSummary {
  return { id, title: `Session ${id}`, updatedAt, messageCount }
}

describe('sortHistory', () => {
  test('按更新时间倒序，空会话不进历史', () => {
    const a = entry('a', 1000)
    const b = entry('b', 3000)
    const c = entry('c', 2000, 0)
    expect(sortHistory([a, b, c])).toEqual([b, a])
  })
})

describe('searchHistory', () => {
  test('标题大小写不敏感命中', () => {
    const a = entry('a', 1000)
    const b = entry('b', 2000)
    expect(searchHistory([a, b], 'session A')).toEqual([a])
    expect(searchHistory([a, b], 'missing')).toEqual([])
    expect(searchHistory([a, b], '')).toEqual([a, b])
  })
})

describe('groupHistory', () => {
  const now = new Date('2026-12-16T12:00:00Z').getTime()

  test('按今天 / 昨天 / 本周 / 更早分桶', () => {
    const today = entry('today', now - 2 * HOUR)
    const yesterday = entry('yesterday', now - 30 * HOUR)
    const week = entry('week', now - 3 * DAY)
    const earlier = entry('earlier', now - 20 * DAY)
    const groups = groupHistory([today, yesterday, week, earlier], now)
    const byKey = Object.fromEntries(groups.map((group) => [group.key, group.entries])) as Record<
      HistoryBucketKey,
      ConversationSummary[]
    >
    expect(byKey.today.map((e) => e.id)).toEqual(['today'])
    expect(byKey.yesterday.map((e) => e.id)).toEqual(['yesterday'])
    expect(byKey.week.map((e) => e.id)).toEqual(['week'])
    expect(byKey.earlier.map((e) => e.id)).toEqual(['earlier'])
  })

  test('空桶不出现在结果里', () => {
    const today = entry('today', now - HOUR)
    const groups = groupHistory([today], now)
    expect(groups.map((group) => group.key)).toEqual(['today'])
  })
})
