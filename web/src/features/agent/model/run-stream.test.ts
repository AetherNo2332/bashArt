import { describe, expect, test } from 'bun:test'
import { normalizeRunStatus } from './run-status'
import {
  applyRunEvent,
  finalizeRunMessages,
  mapToolResultStatus,
  runAssistantMessageId,
  type RunEventContext,
} from './run-stream'
import type { AgentEvent, AgentMessage, AgentRunSummary } from './types'

const NOW = 1_700_000_000_000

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
