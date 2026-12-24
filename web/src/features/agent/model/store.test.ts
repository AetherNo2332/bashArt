import { describe, expect, test } from 'bun:test'
import { createAgentStore, useAgentStore } from './store'

describe('createAgentStore', () => {
  test('返回独立实例：写入彼此及全局单例互不影响', () => {
    const a = createAgentStore()
    const b = createAgentStore()
    a.getState().setDraft('only-a')
    expect(a.getState().draft).toBe('only-a')
    expect(b.getState().draft).toBe('')
    expect(useAgentStore.getState().draft).not.toBe('only-a')
  })
})
