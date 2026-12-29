import { describe, expect, test } from 'bun:test'
import {
  createAgentStart,
  isAgentStartCurrent,
  parseAgentStartState,
} from './agent-start-state'

describe('agent start state', () => {
  test('createAgentStart：trim prompt、生成稳定键、记录账号 scope 与可选模型/推理档位', () => {
    const start = createAgentStart('  hello  ', 'u-1', () => 'key-1')
    expect(start).toEqual({ prompt: 'hello', idempotencyKey: 'key-1', accountScope: 'u-1' })

    const withOptions = createAgentStart('  hello  ', 'u-1', () => 'key-2', {
      modelId: '  text-b  ',
      reasoningLevel: '  high  ',
    })
    expect(withOptions).toEqual({
      prompt: 'hello',
      idempotencyKey: 'key-2',
      accountScope: 'u-1',
      modelId: 'text-b',
      reasoningLevel: 'high',
    })
  })

  test('isAgentStartCurrent：同账号或刚登录空 scope 允许承接，跨账号拒绝', () => {
    const start = createAgentStart('hello', 'u-1', () => 'key-1')
    expect(isAgentStartCurrent(start, 'u-1')).toBe(true)
    expect(isAgentStartCurrent(start, 'u-2')).toBe(false)
    expect(isAgentStartCurrent(createAgentStart('hello', '', () => 'key-2'), 'u-1')).toBe(true)
    expect(isAgentStartCurrent(null, 'u-1')).toBe(false)
  })

  test('parseAgentStartState：校验字段并过滤非法或跨账号 state，往返保留 modelId/reasoningLevel', () => {
    expect(
      parseAgentStartState(
        { prompt: ' hi ', idempotencyKey: ' k1 ', accountScope: 'u-1', modelId: ' text-a ', reasoningLevel: ' low ' },
        'u-1',
      ),
    ).toEqual({
      prompt: 'hi',
      idempotencyKey: 'k1',
      accountScope: 'u-1',
      modelId: 'text-a',
      reasoningLevel: 'low',
    })
    expect(
      parseAgentStartState(
        { prompt: 'hi', idempotencyKey: 'k1', accountScope: '', modelId: '   ', reasoningLevel: 42 },
        'u-2',
      ),
    ).toEqual({
      prompt: 'hi',
      idempotencyKey: 'k1',
      accountScope: '',
    })
    expect(parseAgentStartState({ prompt: 'hi', idempotencyKey: 'k1', accountScope: 'u-1' }, 'u-2')).toBeNull()
    expect(parseAgentStartState({ prompt: '  ', idempotencyKey: 'k1', accountScope: 'u-1' }, 'u-1')).toBeNull()
    expect(parseAgentStartState({ prompt: 'hi', idempotencyKey: '', accountScope: 'u-1' }, 'u-1')).toBeNull()
    expect(parseAgentStartState(null, 'u-1')).toBeNull()
  })
})
