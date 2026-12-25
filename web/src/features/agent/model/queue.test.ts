import { describe, expect, test } from 'bun:test'
import {
  addQueueEntry,
  canPromoteQueueEntry,
  editQueueEntry,
  promoteQueueEntry,
  queueEntryBusy,
  queueShowsHeader,
  removeQueueEntry,
  retryQueueEntry,
  setQueueEntryStatus,
  visibleQueueEntries,
} from './queue'
import type { AgentQueueEntry } from './types'

function entry(id: string, text = `text-${id}`, status: AgentQueueEntry['status'] = 'pending'): AgentQueueEntry {
  return { id, text, mode: 'queue', status }
}

describe('队列纯操作', () => {
  test('追加保持不可变，原数组不变', () => {
    const initial: AgentQueueEntry[] = [entry('a')]
    const next = addQueueEntry(initial, entry('b'))
    expect(next.map((item) => item.id)).toEqual(['a', 'b'])
    expect(initial).toHaveLength(1)
  })

  test('按 id 移除', () => {
    const next = removeQueueEntry([entry('a'), entry('b')], 'a')
    expect(next.map((item) => item.id)).toEqual(['b'])
  })

  test('编辑只改对应条目文本', () => {
    const next = editQueueEntry([entry('a', 'old')], 'a', 'new')
    expect(next[0]!.text).toBe('new')
  })

  test('插队把条目移到队首', () => {
    const next = promoteQueueEntry([entry('a'), entry('b'), entry('c')], 'c')
    expect(next.map((item) => item.id)).toEqual(['c', 'a', 'b'])
  })

  test('重试把失败条目回到待发送态；setStatus 写状态', () => {
    const retried = retryQueueEntry([entry('a', 'x', 'failed')], 'a')
    expect(retried[0]!.status).toBe('pending')
    const marked = setQueueEntryStatus([entry('a')], 'a', 'sending')
    expect(marked[0]!.status).toBe('sending')
  })

  test('头部可见性：多条 / 暂停 / 等待回答任一命中即显示', () => {
    expect(queueShowsHeader([entry('a')], false)).toBe(false)
    expect(queueShowsHeader([entry('a'), entry('b')], false)).toBe(true)
    expect(queueShowsHeader([entry('a')], true)).toBe(true)
    const awaiting: AgentQueueEntry = { ...entry('a'), awaitingQuestion: true }
    expect(queueShowsHeader([awaiting], false)).toBe(true)
  })

  test('条目忙碌：派发中或发送中；待发送 / 失败不忙碌', () => {
    expect(queueEntryBusy(entry('a'))).toBe(false)
    expect(queueEntryBusy(entry('a', 'x', 'failed'))).toBe(false)
    expect(queueEntryBusy(entry('a', 'x', 'sending'))).toBe(true)
    expect(queueEntryBusy({ ...entry('a'), dispatching: true })).toBe(true)
  })

  test('visibleQueueEntries：排除活跃 Run 与未暂停的 inFlight 消息，保留后续排队项与失败项', () => {
    const m1 = entry('m1', 'first', 'sending')
    const m2 = entry('m2', 'second', 'pending')
    const mFail = entry('m3', 'broken', 'failed')

    // Active run message is hidden; queued follow-up and failed entry stay visible.
    expect(
      visibleQueueEntries({
        items: [m1, m2, mFail],
        paused: false,
        activeRunMessageId: 'm1',
      }).map((item) => item.id),
    ).toEqual(['m2', 'm3'])

    // Fresh send before scheduler claim (no activeRunMessageId yet): inFlight is hidden when unpaused.
    expect(
      visibleQueueEntries({
        items: [entry('m1', 'first', 'pending')],
        paused: false,
        inFlightMessageId: 'm1',
      }),
    ).toEqual([])

    // When queue is paused, inFlight must remain visible so user knows it is held.
    expect(
      visibleQueueEntries({
        items: [entry('m1', 'first', 'pending')],
        paused: true,
        inFlightMessageId: 'm1',
      }).map((item) => item.id),
    ).toEqual(['m1'])

    // Failed message must never be suppressed even if its id matches inFlightMessageId.
    expect(
      visibleQueueEntries({
        items: [entry('m1', 'first', 'failed')],
        paused: false,
        inFlightMessageId: 'm1',
      }).map((item) => item.id),
    ).toEqual(['m1'])
  })

  test('canPromoteQueueEntry：仅 pending 且 (暂停 或 非队首) 可插队', () => {
    const a = entry('a', 'first', 'pending')
    const b = entry('b', 'second', 'pending')
    const f = entry('f', 'fail', 'failed')
    expect(canPromoteQueueEntry([a], a, 0, false)).toBe(false)
    expect(canPromoteQueueEntry([a], a, 0, true)).toBe(true)
    expect(canPromoteQueueEntry([a, b], a, 0, false)).toBe(false)
    expect(canPromoteQueueEntry([a, b], b, 1, false)).toBe(true)
    expect(canPromoteQueueEntry([a, f], f, 1, true)).toBe(false)
  })
})
