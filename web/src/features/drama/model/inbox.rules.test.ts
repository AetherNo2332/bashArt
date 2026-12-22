import { describe, expect, test } from 'bun:test'
import { inboxCount, sortQueue } from './inbox.rules'
import type { InboxItem, QueueItem } from './types'

describe('sortQueue', () => {
  const q1: QueueItem = { id: 'q1', episodeId: 'e1', label: 'Done', status: 'succeeded' }
  const q2: QueueItem = { id: 'q2', episodeId: 'e1', label: 'Run', status: 'running' }
  const q3: QueueItem = { id: 'q3', episodeId: 'e2', label: 'Fail', status: 'failed' }
  const q4: QueueItem = { id: 'q4', episodeId: 'e2', label: 'Wait', status: 'queued' }
  const queue = [q1, q2, q3, q4]

  test('进行中 → 排队 → 失败 → 取消 → 已完成', () => {
    expect(sortQueue(queue).map((item) => item.id)).toEqual(['q2', 'q4', 'q3', 'q1'])
  })
})

describe('inboxCount', () => {
  test('inboxCount 返回未处理条目数', () => {
    const inbox: InboxItem[] = [
      { id: 'i1', kind: 'review', episodeId: 'e1', message: 'one' },
      { id: 'i2', kind: 'error', episodeId: 'e1', message: 'two' },
    ]
    expect(inboxCount(inbox)).toBe(2)
    expect(inboxCount([])).toBe(0)
  })
})
