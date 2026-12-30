import { describe, expect, test } from 'bun:test'
import { applyRunEvent, finalizeRunMessages, runAssistantMessageId } from './run-stream'
import type { AgentEvent, AgentMessage, AgentRunStatus } from './types'

const NOW = 1_700_000_000_000
const runId = 'r1'

function snapshot(status: AgentRunStatus = 'running'): AgentEvent {
  return {
    seq: 0,
    kind: 'snapshot',
    run: { runId, sessionId: 's1', status, latestSeq: 5 },
  }
}

function status(value: string, seq: number): AgentEvent {
  return { seq, kind: 'status', runId, status: value }
}

function reduce(messages: readonly AgentMessage[], event: AgentEvent, runStatus: AgentRunStatus | null = 'running') {
  return applyRunEvent(messages, event, { now: NOW, runStatus })
}

function started(): AgentMessage[] {
  return reduce([], snapshot()).messages
}

describe('真实压缩状态投影', () => {
  test('compacting → compacted → terminal 在同一助手消息上只保留一份通知，正文照常', () => {
    let messages = started()
    let result = reduce(messages, status('compacting', 1))
    messages = result.messages
    expect(result.runStatus).toBe('compacting')
    expect(messages).toHaveLength(1)
    expect(messages[0]?.compaction).toEqual({ status: 'running', automatic: true, text: '' })

    result = reduce(messages, { seq: 2, kind: 'text_delta', runId, text: '真正回答' })
    messages = result.messages
    expect(messages[0]?.text).toBe('真正回答')
    expect(messages[0]?.compaction?.status).toBe('running')

    result = reduce(messages, status('compacted', 3), 'compacting')
    messages = result.messages
    expect(result.runStatus).toBe('running')
    expect(messages).toHaveLength(1)
    expect(messages[0]?.compaction).toEqual({ status: 'done', automatic: true, text: '' })
    expect(messages[0]?.text).toBe('真正回答')

    result = reduce(messages, { seq: 4, kind: 'terminal', runId, status: 'succeeded' }, 'running')
    messages = result.messages
    expect(messages).toHaveLength(1)
    expect(messages[0]?.compaction).toEqual({ status: 'done', automatic: true, text: '' })
    expect(messages[0]?.streaming).toBe(false)
    expect(messages[0]?.text).toBe('真正回答')
  })

  test('重复的压缩 status 不创建第二条通知，也不改正文', () => {
    let messages = started()
    for (const [value, seq] of [
      ['compacting', 1],
      ['compacting', 2],
      ['compacted', 3],
      ['compacted', 4],
    ] as const) {
      messages = reduce(messages, status(value, seq)).messages
    }
    expect(messages).toHaveLength(1)
    expect(messages[0]?.compaction).toEqual({ status: 'done', automatic: true, text: '' })
    expect(messages[0]?.text).toBe('')
  })

  test('compaction_failed 退出进行中并保留到失败终态，随后可以正常开新对话', () => {
    let messages = started()
    messages = reduce(messages, status('compacting', 1)).messages
    let result = reduce(messages, status('compaction_failed', 2), 'compacting')
    messages = result.messages
    expect(result.runStatus).toBe('running')
    expect(messages[0]?.compaction?.status).toBe('failed')

    result = reduce(messages, {
      seq: 3,
      kind: 'terminal',
      runId,
      status: 'failed',
      run: { runId, sessionId: 's1', status: 'failed', latestSeq: 3, error: { message: 'summarize failed', diagnostic: 'internal', severity: 'error' } },
    })
    messages = result.messages
    expect(messages.find((message) => message.id === runAssistantMessageId(runId))?.compaction?.status).toBe('failed')
    expect(messages.some((message) => message.kind === 'error')).toBe(true)

    // A new run gets its own assistant message and its own single notice.
    result = reduce(messages, { seq: 0, kind: 'snapshot', run: { runId: 'r2', sessionId: 's1', status: 'running', latestSeq: 1 } })
    messages = result.messages
    messages = reduce(messages, { seq: 1, kind: 'status', runId: 'r2', status: 'compacting' }, 'running').messages
    const r1 = messages.find((message) => message.id === runAssistantMessageId('r1'))
    const r2 = messages.find((message) => message.id === runAssistantMessageId('r2'))
    expect(r1?.compaction?.status).toBe('failed')
    expect(r2?.compaction?.status).toBe('running')
    expect(messages.filter((message) => message.compaction !== undefined)).toHaveLength(2)
  })

  test('没有最终 status 时终态负责收尾：成功→done，失败→failed，取消→cancelled', () => {
    for (const [terminal, expected] of [
      ['succeeded', 'done'],
      ['failed', 'failed'],
      ['canceled', 'cancelled'],
    ] as const) {
      let messages = started()
      messages = reduce(messages, status('compacting', 1)).messages
      const result = reduce(messages, { seq: 2, kind: 'terminal', runId, status: terminal }, 'compacting')
      expect(result.messages[0]?.compaction?.status).toBe(expected)
      expect(result.messages[0]?.streaming).toBe(false)
    }
  })

  test('本地取消回执 finalizeRunMessages 同样结束 running 通知', () => {
    let messages = started()
    messages = reduce(messages, status('compacting', 1)).messages
    const finalized = finalizeRunMessages(messages, runId, 'cancelled', NOW + 1000)
    expect(finalized[0]?.compaction).toEqual({ status: 'cancelled', automatic: true, text: '' })
    expect(finalized[0]?.streaming).toBe(false)
    // A completed compaction notice is not rewritten by a later local cancel.
    const done = reduce(started(), status('compacting', 1)).messages
    const doneMessages = reduce(done, status('compacted', 2), 'compacting').messages
    expect(finalizeRunMessages(doneMessages, runId, 'cancelled')[0]?.compaction?.status).toBe('done')
  })

  test('只有压缩通知、没有正文的终态助手消息也不会被当空消息删掉', () => {
    let messages = started()
    messages = reduce(messages, status('compacting', 1)).messages
    messages = reduce(messages, status('compaction_failed', 2), 'compacting').messages
    const result = reduce(messages, { seq: 3, kind: 'terminal', runId, status: 'failed' }, 'running')
    expect(result.messages.some((message) => message.id === runAssistantMessageId(runId))).toBe(true)
    expect(result.messages.find((message) => message.id === runAssistantMessageId(runId))?.compaction?.status).toBe('failed')
  })

  test('压缩 status 不改工具后正文分隔与原有文本追加行为', () => {
    let result = applyRunEvent([], snapshot(), { now: NOW })
    const next = (event: AgentEvent) =>
      applyRunEvent(result.messages, event, { now: NOW, afterTool: result.afterTool, runStatus: result.runStatus })
    result = next({ seq: 1, kind: 'text_delta', runId, text: '第一段' })
    result = next(status('compacting', 2))
    result = next(status('compacted', 3))
    result = next({ seq: 4, kind: 'text_delta', runId, text: '第一段' })
    // Same text is intentional model output and is never deduplicated.
    expect(result.messages[0]?.text).toBe('第一段\n\n第一段')
  })
})
