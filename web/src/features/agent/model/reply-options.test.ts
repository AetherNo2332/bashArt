import { describe, expect, test } from 'bun:test'
import { extractReplyOptions, replyOptionsTarget } from './reply-options'
import type { AgentMessage, ReplyOption } from './types'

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

describe('extractReplyOptions', () => {
  test('提取编号行并拆分标题 / 说明', () => {
    const options = extractReplyOptions('1. 构思故事：主题、人物与冲突\n2. 规划镜头：景别与节奏')
    expect(options).toEqual<ReplyOption[]>([
      { label: '构思故事', detail: '主题、人物与冲突' },
      { label: '规划镜头', detail: '景别与节奏' },
    ])
  })

  test('代码围栏内的编号行被忽略', () => {
    const options = extractReplyOptions('正文\n```\n1. 围栏内选项\n```\n2. 围栏外选项')
    expect(options).toEqual([{ label: '围栏外选项' }])
  })

  test('最多取 4 条', () => {
    const text = ['1. 甲', '2. 乙', '3. 丙', '4. 丁', '5. 戊'].join('\n')
    expect(extractReplyOptions(text)).toHaveLength(4)
  })

  test('陈述语气列表不生成选项', () => {
    expect(extractReplyOptions('- 未编号条目')).toEqual([])
  })
})

describe('replyOptionsTarget', () => {
  test('返回最后一条带选项的助手消息', () => {
    const target = replyOptionsTarget([
      message({ id: 'm1', replyOptions: [{ label: '旧' }] }),
      message({ id: 'm2', replyOptions: [{ label: '新' }] }),
    ])
    expect(target?.id).toBe('m2')
  })

  test('流式期间不展示选项', () => {
    expect(replyOptionsTarget([message({ streaming: true, replyOptions: [{ label: 'x' }] })])).toBeNull()
  })

  test('无候选返回 null', () => {
    expect(replyOptionsTarget([message()])).toBeNull()
  })
})
