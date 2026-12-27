import { describe, expect, test } from 'bun:test'
import {
  advanceQueueViewCursor,
  addQueueEntry,
  canPromoteQueueEntry,
  editQueueEntry,
  isQueueViewFresh,
  pendingQueueMessageIds,
  pickRunForQueuedMessages,
  promoteQueueEntry,
  queueEntryBusy,
  queueShowsHeader,
  removeQueueEntry,
  setQueueEntryStatus,
  visibleQueueEntries,
} from './queue'
import type { AgentQueueEntry, AgentRunSummary } from './types'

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

  test('setStatus 写状态', () => {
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

function runSummary(overrides: Partial<AgentRunSummary> = {}): AgentRunSummary {
  return {
    runId: 'r1',
    sessionId: 's1',
    status: 'running',
    latestSeq: 1,
    ...overrides,
  }
}

describe('服务端队列候选与 Run 选择', () => {
  test('pendingQueueMessageIds：保留未失败排队项与 active 消息，排除 failed，保持服务端顺序', () => {
    const view = {
      items: [
        entry('m1', 'first', 'sending'),
        entry('m2', 'second', 'pending'),
        entry('m3', 'broken', 'failed'),
        entry('m4', 'fourth', 'pending'),
      ],
      activeRunMessageId: 'm1',
    }
    expect(pendingQueueMessageIds(view)).toEqual(['m1', 'm2', 'm4'])
    // active 消息不在 items 里（例如 claimed 后被过滤）也要作为候选。
    expect(pendingQueueMessageIds({ items: [entry('m2')], activeRunMessageId: 'm-active' })).toEqual([
      'm2',
      'm-active',
    ])
    expect(pendingQueueMessageIds({ items: [entry('m-failed', 'x', 'failed')] })).toEqual([])
  })

  test('pickRunForQueuedMessages：绝不回落 runs[0]；只按 messageId 精确匹配，允许已终态的本轮', () => {
    const oldTerminal = runSummary({
      runId: 'r-old',
      messageId: 'm-old',
      status: 'completed',
      createdAt: 10,
    })
    const matchedTerminal = runSummary({
      runId: 'r-new',
      messageId: 'm-new',
      status: 'completed',
      createdAt: 20,
    })
    // 旧终态排在第一位（甚至没有 messageId 的历史 run）：不能被当成新一轮。
    const legacy = runSummary({ runId: 'r-legacy', status: 'completed', createdAt: 5 })
    expect(pickRunForQueuedMessages([legacy, oldTerminal, matchedTerminal], ['m-new'], new Set())).toBe(
      matchedTerminal,
    )
    // 没有候选消息时即使列表有未处理 run 也返回 null（禁止 runs[0] 猜测）。
    expect(pickRunForQueuedMessages([oldTerminal, legacy], [], new Set())).toBeNull()
    // 候选 id 与任何 run 的 messageId 都不匹配 → null。
    expect(pickRunForQueuedMessages([oldTerminal], ['m-unknown'], new Set())).toBeNull()
    // 已处理过的 run 不再匹配。
    expect(
      pickRunForQueuedMessages([matchedTerminal], ['m-new'], new Set(['r-new'])),
    ).toBeNull()
  })

  test('pickRunForQueuedMessages：activeRunId 优先；active 已处理时回到候选 messageId', () => {
    const active = runSummary({ runId: 'r-active', messageId: 'm-active', status: 'waiting_approval' })
    const other = runSummary({ runId: 'r-other', messageId: 'm-other', status: 'running' })
    expect(pickRunForQueuedMessages([other, active], ['m-other'], new Set(), 'r-active')).toBe(active)
    expect(
      pickRunForQueuedMessages([other, active], ['m-other'], new Set(['r-active']), 'r-active'),
    ).toBe(other)
  })

  test('pickRunForQueuedMessages：多候选都已派发时按服务端派发顺序（createdAt 升序）接续，不按本地顺序', () => {
    // 本地先后：m1 先发、m2 后发；服务端插队后先派发 m2、后派发 m1（r-m2 的 createdAt 更早）。
    // listRuns 最新在前 → [r-m1(createdAt 20), r-m2(createdAt 10)]。
    const runs = [
      runSummary({ runId: 'r-m1', messageId: 'm1', createdAt: 20 }),
      runSummary({ runId: 'r-m2', messageId: 'm2', createdAt: 10 }),
    ]
    expect(pickRunForQueuedMessages(runs, ['m1', 'm2'], new Set())?.runId).toBe('r-m2')
    // 缺少时间戳的历史/精简摘要：按 listRuns 最新在前的反向顺序，仍取更早派发的那条。
    const untimed = [
      runSummary({ runId: 'r-m1', messageId: 'm1' }),
      runSummary({ runId: 'r-m2', messageId: 'm2' }),
    ]
    expect(pickRunForQueuedMessages(untimed, ['m1', 'm2'], new Set())?.runId).toBe('r-m2')
    // 已终态但最早派发的 run 仍要接续（很快完成的本轮）。
    const firstDone = [
      runSummary({ runId: 'r-m1', messageId: 'm1', createdAt: 20 }),
      runSummary({ runId: 'r-m2', messageId: 'm2', status: 'completed', createdAt: 10 }),
    ]
    expect(pickRunForQueuedMessages(firstDone, ['m1', 'm2'], new Set())?.runId).toBe('r-m2')
  })

  test('isQueueViewFresh / advanceQueueViewCursor：旧 revision 与更早请求的迟到回包都作废', () => {
    const start = { revision: null as number | null, appliedOrder: 0 }
    expect(isQueueViewFresh(start, { revision: 1 }, 1)).toBe(true)
    const afterFirst = advanceQueueViewCursor(start, { revision: 1 }, 1)
    expect(afterFirst).toEqual({ revision: 1, appliedOrder: 1 })
    // 后发起的请求（order 2）返回更新 revision → 可应用。
    expect(isQueueViewFresh(afterFirst, { revision: 2 }, 2)).toBe(true)
    // 更早发起的请求（order 0）就算 revision 更高也作废（请求先后）。
    expect(isQueueViewFresh(afterFirst, { revision: 3 }, 0)).toBe(false)
    // 新请求返回旧 revision → 作废（旧响应不能覆盖新状态）。
    expect(isQueueViewFresh(afterFirst, { revision: 0 }, 2)).toBe(false)
    const afterSecond = advanceQueueViewCursor(afterFirst, { revision: 3 }, 2)
    expect(afterSecond).toEqual({ revision: 3, appliedOrder: 2 })
    // 相同 revision、不更早的请求可以应用（幂等回读）。
    expect(isQueueViewFresh(afterSecond, { revision: 3 }, 3)).toBe(true)
    // 游标只前进不后退。
    expect(advanceQueueViewCursor(afterSecond, { revision: 2 }, 1)).toEqual({ revision: 3, appliedOrder: 2 })
  })
})
