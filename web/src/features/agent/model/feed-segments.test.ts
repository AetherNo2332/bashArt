import { describe, expect, test } from 'bun:test'
import { buildOperationSegments } from './feed-segments'
import type { AgentMessage, ToolCallEntry } from './types'

function tool(overrides: Partial<ToolCallEntry> = {}): ToolCallEntry {
  return {
    id: 't',
    toolName: 'read_state',
    status: 'done',
    summary: '读取画布',
    ...overrides,
  }
}

function message(overrides: Partial<AgentMessage> = {}): AgentMessage {
  return {
    id: 'm',
    kind: 'assistant',
    author: 'agent',
    text: '',
    reasoning: [],
    toolCalls: [],
    attachments: [],
    createdAt: 0,
    ...overrides,
  }
}

describe('buildOperationSegments', () => {
  test('连续工具调用聚合为一段，最新摘要取最后一条', () => {
    const segments = buildOperationSegments([
      message({ id: 'm1', toolCalls: [tool({ id: 't1', summary: '第一步' })] }),
      message({ id: 'm2', toolCalls: [tool({ id: 't2', summary: '第二步' }), tool({ id: 't3', summary: '第三步' })] }),
    ])
    expect(segments).toHaveLength(1)
    const segment = segments[0]
    expect(segment?.id).toBe('m1')
    expect(segment?.toolCalls).toHaveLength(3)
    expect(segment?.latestSummary).toBe('第三步')
    expect(segment?.failed).toBe(false)
  })

  test('无工具调用的消息打断分段', () => {
    const segments = buildOperationSegments([
      message({ id: 'm1', toolCalls: [tool({ id: 't1' })] }),
      message({ id: 'm2', text: '说明' }),
      message({ id: 'm3', toolCalls: [tool({ id: 't2' })] }),
    ])
    expect(segments).toHaveLength(2)
    expect(segments[0]?.id).toBe('m1')
    expect(segments[1]?.id).toBe('m3')
  })

  test('任一 failed / rejected 判定失败段', () => {
    const segments = buildOperationSegments([
      message({
        id: 'm1',
        toolCalls: [tool({ status: 'done' }), tool({ id: 't2', status: 'rejected' })],
      }),
    ])
    expect(segments[0]?.failed).toBe(true)
  })

  test('空消息流返回空段', () => {
    expect(buildOperationSegments([])).toEqual([])
  })
})
