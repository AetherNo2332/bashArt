import { describe, expect, test } from 'bun:test'
import { normalizeRunStatus } from './run-status'
import {
  applyRunEvent,
  createRunEventLedger,
  finalizeRunMessages,
  isRunEventConsumed,
  mapToolResultStatus,
  markRunEventConsumed,
  runAssistantMessageId,
  type RunEventContext,
} from './run-stream'
import type { AgentApprovalSnapshot, AgentEvent, AgentMessage, AgentRunSummary } from './types'

const NOW = 1_700_000_000_000

const APPROVAL: AgentApprovalSnapshot = {
  approvalId: 'ap-1',
  title: 'canvas.write',
  objects: [{ opId: 'op-1', label: 'write node', decision: 'pending' }],
  reason: 'needs approval',
  decided: false,
}

function runSummary(overrides: Partial<AgentRunSummary> = {}): AgentRunSummary {
  return {
    runId: 'r1',
    sessionId: 's1',
    status: 'running',
    latestSeq: 5,
    ...overrides,
  }
}

function reduce(messages: readonly AgentMessage[], event: AgentEvent, context: Partial<RunEventContext> = {}) {
  return applyRunEvent(messages, event, { now: NOW, ...context })
}

describe('run 状态与工具状态映射', () => {
  test('normalizeRunStatus 归一 succeeded/canceled 与等待阶段，未知返回 null', () => {
    expect(normalizeRunStatus('succeeded')).toBe('completed')
    expect(normalizeRunStatus('canceled')).toBe('cancelled')
    expect(normalizeRunStatus('waiting_model')).toBe('waiting_model')
    expect(normalizeRunStatus('  RUNNING ')).toBe('running')
    expect(normalizeRunStatus('complete')).toBeNull()
    expect(normalizeRunStatus('mystery')).toBeNull()
  })

  test('mapToolResultStatus 映射真实 tool_result.status', () => {
    expect(mapToolResultStatus('ok')).toBe('done')
    expect(mapToolResultStatus('error')).toBe('failed')
    expect(mapToolResultStatus('denied')).toBe('rejected')
    expect(mapToolResultStatus('pending_approval')).toBe('pending')
    expect(mapToolResultStatus(undefined)).toBe('done')
  })
})

describe('applyRunEvent', () => {
  test('snapshot 建立唯一助手消息；text_delta 原样追加；重复 snapshot 不产生第二条', () => {
    const snapshot = reduce([], { seq: 0, kind: 'snapshot', run: runSummary() })
    expect(snapshot.messages).toHaveLength(1)
    expect(snapshot.messages[0]).toMatchObject({
      id: runAssistantMessageId('r1'),
      kind: 'assistant',
      streaming: true,
      status: 'running',
      text: '',
    })
    expect(snapshot.runStatus).toBe('running')
    expect(snapshot.terminal).toBe(false)

    const withFirst = reduce(snapshot.messages, { seq: 1, kind: 'text_delta', runId: 'r1', text: 'Hel' })
    expect(withFirst.messages[0]?.text).toBe('Hel')
    expect(withFirst.messages[0]?.streaming).toBe(true)

    const again = reduce(withFirst.messages, { seq: 0, kind: 'snapshot', run: runSummary() })
    expect(again.messages).toHaveLength(1)
    expect(again.messages[0]?.text).toBe('Hel')

    const withSecond = reduce(again.messages, { seq: 2, kind: 'text_delta', runId: 'r1', text: 'lo' })
    expect(withSecond.messages[0]?.text).toBe('Hello')
  })

  test('tool_call / tool_result 更新工具项；工具后的新文本以空行分隔', () => {
    const started = reduce([], {
      seq: 1,
      kind: 'text_delta',
      runId: 'r1',
      text: 'I will inspect the canvas.',
    })
    const called = reduce(started.messages, {
      seq: 2,
      kind: 'tool_call',
      runId: 'r1',
      callId: 'call-1',
      name: 'canvas.read',
    })
    expect(called.afterTool).toBe(true)
    expect(called.messages[0]?.toolCalls).toEqual([
      {
        id: 'call-1',
        toolName: 'canvas.read',
        status: 'running',
        summary: 'canvas.read',
      },
    ])

    const result = reduce(called.messages, {
      seq: 3,
      kind: 'tool_result',
      runId: 'r1',
      callId: 'call-1',
      name: 'canvas.read',
      status: 'ok',
      text: 'nodes: 2',
    })
    expect(result.messages[0]?.toolCalls[0]).toMatchObject({ status: 'done' })
    expect(result.afterTool).toBe(true)

    const finalText = reduce(
      result.messages,
      {
        seq: 4,
        kind: 'text_delta',
        runId: 'r1',
        text: 'Final answer.',
      },
      { afterTool: result.afterTool },
    )
    expect(finalText.messages[0]?.text).toBe('I will inspect the canvas.\n\nFinal answer.')
    expect(finalText.afterTool).toBe(false)
  })

  test('tool_result 失败/拒绝写入错误详情；未知调用也能按真实结果建条目', () => {
    const failed = reduce([], {
      seq: 1,
      kind: 'tool_result',
      runId: 'r1',
      callId: 'call-9',
      name: 'canvas.write',
      status: 'error',
      text: 'permission denied',
    })
    expect(failed.messages[0]?.toolCalls[0]).toMatchObject({
      id: 'call-9',
      toolName: 'canvas.write',
      status: 'failed',
      error: 'permission denied',
    })
  })

  test('status pending_approval 标记等待审批与回读；工具批次 complete 不误判整轮完成', () => {
    const base = reduce([], { seq: 0, kind: 'snapshot', run: runSummary() })
    const waiting = reduce(base.messages, {
      seq: 1,
      kind: 'status',
      runId: 'r1',
      status: 'pending_approval',
    })
    expect(waiting.runStatus).toBe('waiting_approval')
    expect(waiting.needsApprovalRefresh).toBe(true)
    expect(waiting.messages[0]?.status).toBe('waiting_approval')
    expect(waiting.terminal).toBe(false)

    const toolDone = reduce(
      waiting.messages,
      {
        seq: 2,
        kind: 'status',
        runId: 'r1',
        status: 'complete',
      },
      { runStatus: 'waiting_approval', afterTool: true },
    )
    expect(toolDone.runStatus).toBe('waiting_approval')
    expect(toolDone.terminal).toBe(false)
    expect(toolDone.needsApprovalRefresh).toBe(false)
  })

  test('terminal 结束 streaming、补最终文本、失败带 error 时追加错误卡；空助手占位被清理', () => {
    const streamed = reduce([], { seq: 1, kind: 'text_delta', runId: 'r1', text: 'partial' })
    const done = reduce(streamed.messages, {
      seq: 2,
      kind: 'terminal',
      runId: 'r1',
      status: 'succeeded',
      run: runSummary({ status: 'completed', latestSeq: 2 }),
    })
    expect(done.terminal).toBe(true)
    expect(done.runStatus).toBe('completed')
    expect(done.messages[0]?.streaming).toBe(false)
    expect(done.messages[0]?.status).toBe('completed')
    expect(done.messages[0]?.text).toBe('partial')
    expect(done.messages.some((message) => message.kind === 'error')).toBe(false)

    // 没有收到 text_delta 时，terminal 自带的 final_text（event.text）是权威最终文本。
    const terminalOnly = reduce([], {
      seq: 2,
      kind: 'terminal',
      runId: 'r1',
      status: 'succeeded',
      text: 'final from terminal',
      run: runSummary({ status: 'completed' }),
    })
    expect(terminalOnly.messages).toHaveLength(1)
    expect(terminalOnly.messages[0]).toMatchObject({
      kind: 'assistant',
      text: 'final from terminal',
      streaming: false,
      status: 'completed',
    })

    const failed = reduce([], {
      seq: 3,
      kind: 'terminal',
      runId: 'r2',
      status: 'failed',
      run: runSummary({
        runId: 'r2',
        status: 'failed',
        error: { runId: 'r2', message: 'model exploded', diagnostic: 'model_error', severity: 'error' },
      }),
    })
    expect(failed.runStatus).toBe('failed')
    // 空助手占位被清理，只留下真实 run.error 的错误卡。
    expect(failed.messages).toHaveLength(1)
    expect(failed.messages[0]).toMatchObject({
      id: 'run:r2:error',
      kind: 'error',
      error: { runId: 'r2', message: 'model exploded', diagnostic: 'model_error', severity: 'error' },
    })

    const cancelled = reduce([], {
      seq: 4,
      kind: 'terminal',
      runId: 'r3',
      status: 'canceled',
      run: runSummary({ runId: 'r3', status: 'cancelled' }),
    })
    expect(cancelled.runStatus).toBe('cancelled')
    expect(cancelled.messages).toEqual([])
  })

  test('finalizeRunMessages 只调整已有助手消息的流态，不凭空创建消息', () => {
    const started = reduce([], { seq: 1, kind: 'text_delta', runId: 'r1', text: 'hello' })
    const stopped = finalizeRunMessages(started.messages, 'r1', 'cancelled', NOW + 4_000)
    expect(stopped[0]).toMatchObject({
      streaming: false,
      status: 'cancelled',
      text: 'hello',
      startedAt: NOW,
      completedAt: NOW + 4_000,
    })
    expect(finalizeRunMessages([], 'missing', 'cancelled')).toEqual([])
  })

  test('snapshot 写入 startedAt，后续增量不覆盖；terminal 定格 completedAt', () => {
    const snapshot = reduce([], {
      seq: 0,
      kind: 'snapshot',
      run: runSummary({ startedAt: NOW - 3_000 }),
    })
    const delta = reduce(
      snapshot.messages,
      { seq: 1, kind: 'text_delta', runId: 'r1', text: 'Hi' },
      { now: NOW + 2_000 },
    )
    expect(delta.messages[0]?.startedAt).toBe(NOW - 3_000)

    const done = reduce(
      delta.messages,
      {
        seq: 2,
        kind: 'terminal',
        runId: 'r1',
        status: 'succeeded',
        run: runSummary({ status: 'completed', startedAt: NOW - 3_000, completedAt: NOW + 17_000 }),
      },
      { now: NOW + 19_000 },
    )
    expect(done.messages[0]?.startedAt).toBe(NOW - 3_000)
    expect(done.messages[0]?.completedAt).toBe(NOW + 17_000)
  })
})

describe('原始事件级判重账本', () => {
  test('同一 seq 的 approval + status 都要生效；重复的同 (seq, kind) 跳过；重复文本照常追加', () => {
    const ledger = createRunEventLedger('r1')
    let messages: AgentMessage[] = []
    const snapshot: AgentEvent = { seq: 0, kind: 'snapshot', run: runSummary() }
    expect(isRunEventConsumed(ledger, 'r1', snapshot)).toBe(false)
    let res = reduce(messages, snapshot)
    markRunEventConsumed(ledger, 'r1', snapshot)
    messages = res.messages

    // 适配器把一帧拆成 approval + status 两个同 seq 域事件：两个都要消费。
    const approvalEvent: AgentEvent = { seq: 1, kind: 'approval', runId: 'r1', approval: APPROVAL }
    const statusEvent: AgentEvent = { seq: 1, kind: 'status', runId: 'r1', status: 'pending_approval' }
    expect(isRunEventConsumed(ledger, 'r1', approvalEvent)).toBe(false)
    expect(isRunEventConsumed(ledger, 'r1', statusEvent)).toBe(false)
    res = reduce(messages, approvalEvent, { runStatus: null })
    markRunEventConsumed(ledger, 'r1', approvalEvent)
    messages = res.messages
    expect(res.approval).toEqual(APPROVAL)
    res = reduce(messages, statusEvent, { runStatus: null })
    markRunEventConsumed(ledger, 'r1', statusEvent)
    messages = res.messages
    expect(res.runStatus).toBe('waiting_approval')
    expect(res.needsApprovalRefresh).toBe(true)

    // 同 (seq, kind) 的重复投递才是重放：跳过；但同一帧的另一个 kind 已经生效。
    expect(isRunEventConsumed(ledger, 'r1', approvalEvent)).toBe(true)
    expect(isRunEventConsumed(ledger, 'r1', statusEvent)).toBe(true)

    // 文本永不去重：新 seq 上相同的正文逐次追加。
    const first: AgentEvent = { seq: 2, kind: 'text_delta', runId: 'r1', text: '哈' }
    const second: AgentEvent = { seq: 3, kind: 'text_delta', runId: 'r1', text: '哈' }
    expect(isRunEventConsumed(ledger, 'r1', first)).toBe(false)
    res = reduce(messages, first, { runStatus: 'waiting_approval' })
    markRunEventConsumed(ledger, 'r1', first)
    messages = res.messages
    expect(isRunEventConsumed(ledger, 'r1', second)).toBe(false)
    res = reduce(messages, second, { runStatus: 'waiting_approval' })
    markRunEventConsumed(ledger, 'r1', second)
    expect(res.messages[0]?.text).toBe('哈哈')
  })

  test('snapshot 沿用恢复游标 seq（不是存储事件序号）：与已消费事件同 seq 仍应用，且不重复追加文本', () => {
    const ledger = createRunEventLedger('r1')
    let messages: AgentMessage[] = []
    const snapshot: AgentEvent = { seq: 0, kind: 'snapshot', run: runSummary() }
    let res = reduce(messages, snapshot)
    markRunEventConsumed(ledger, 'r1', snapshot)
    messages = res.messages
    for (const event of [
      { seq: 1, kind: 'text_delta', runId: 'r1', text: '先看工具' },
      { seq: 2, kind: 'tool_call', runId: 'r1', callId: 'call-1', name: 'canvas.read' },
      { seq: 3, kind: 'tool_result', runId: 'r1', callId: 'call-1', name: 'canvas.read', status: 'ok' },
    ] as AgentEvent[]) {
      res = reduce(messages, event, { afterTool: event.kind === 'tool_result' })
      markRunEventConsumed(ledger, 'r1', event)
      messages = res.messages
    }
    expect(ledger.seq).toBe(3)
    // 重连：afterSeq = 3，服务端首帧 snapshot 的 seq 也是 3（不是存储 event seq）。
    const cursorSnapshot: AgentEvent = {
      seq: 3,
      kind: 'snapshot',
      run: runSummary({ status: 'waiting_approval', approval: APPROVAL }),
    }
    expect(isRunEventConsumed(ledger, 'r1', cursorSnapshot)).toBe(false)
    const snapRes = reduce(messages, cursorSnapshot, { afterTool: true, runStatus: 'running' })
    expect(snapRes.runStatus).toBe('waiting_approval')
    expect(snapRes.messages.find((message) => message.id === runAssistantMessageId('r1'))?.text).toBe('先看工具')
    // 工具后的分隔状态经 snapshot 刷新仍保留。
    expect(snapRes.afterTool).toBe(true)
    markRunEventConsumed(ledger, 'r1', cursorSnapshot)
    messages = snapRes.messages
    // snapshot 是连接态刷新：再次重连收到同 seq snapshot 仍要应用，不能被账本吞掉。
    expect(isRunEventConsumed(ledger, 'r1', cursorSnapshot)).toBe(false)

    const nextText: AgentEvent = { seq: 4, kind: 'text_delta', runId: 'r1', text: '继续' }
    expect(isRunEventConsumed(ledger, 'r1', nextText)).toBe(false)
    const next = reduce(messages, nextText, { afterTool: snapRes.afterTool, runStatus: snapRes.runStatus })
    expect(next.messages.find((message) => message.id === runAssistantMessageId('r1'))?.text).toBe('先看工具\n\n继续')
    // 已消费的存储事件重放仍被识别（例如重连重叠投递了 seq 3 的 tool_result）。
    expect(
      isRunEventConsumed(ledger, 'r1', {
        seq: 3,
        kind: 'tool_result',
        runId: 'r1',
        callId: 'call-1',
        name: 'canvas.read',
        status: 'ok',
      }),
    ).toBe(true)
  })

  test('账本按 run 隔离：切到新 run 清空已消费集合，旧 run 的 seen 不影响新 run', () => {
    const ledger = createRunEventLedger('r1')
    const oldEvent: AgentEvent = { seq: 1, kind: 'text_delta', runId: 'r1', text: 'old' }
    markRunEventConsumed(ledger, 'r1', oldEvent)
    expect(isRunEventConsumed(ledger, 'r1', oldEvent)).toBe(true)
    expect(isRunEventConsumed(ledger, 'r2', oldEvent)).toBe(false)
    markRunEventConsumed(ledger, 'r2', { seq: 1, kind: 'text_delta', runId: 'r2', text: 'new' })
    expect(ledger.runId).toBe('r2')
    expect(ledger.seq).toBe(1)
    // r1 已消费的集合被清空，之后不会再拿旧 run 的账本判断。
    expect(isRunEventConsumed(ledger, 'r1', oldEvent)).toBe(false)
    expect(isRunEventConsumed(ledger, 'r2', { seq: 1, kind: 'text_delta', runId: 'r2', text: 'new' })).toBe(true)
  })
})
