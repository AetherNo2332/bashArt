import { describe, expect, test } from 'bun:test'
import { createHomeAgentStart, isHomeAgentStartCurrent } from './home-agent-route'

describe('home agent route state', () => {
  test('createHomeAgentStart：trim prompt、生成稳定键、记录账号 scope', () => {
    const pending = createHomeAgentStart('  hello  ', 'u-1', () => 'key-1')
    expect(pending).toEqual({ prompt: 'hello', idempotencyKey: 'key-1', accountScope: 'u-1' })
  })

  test('isHomeAgentStartCurrent：仅同账号保留', () => {
    const pending = createHomeAgentStart('hello', 'u-1', () => 'key-1')
    expect(isHomeAgentStartCurrent(pending, 'u-1')).toBe(true)
    expect(isHomeAgentStartCurrent(pending, 'u-2')).toBe(false)
    expect(isHomeAgentStartCurrent(null, 'u-1')).toBe(false)
  })
})
