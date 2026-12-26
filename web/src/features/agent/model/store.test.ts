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

  test('resetConversation 默认保留模型与思考强度，clearPreferences 时清空', () => {
    const store = createAgentStore()
    store.getState().setSessionId('s1')
    store.getState().setDraft('draft')
    store.getState().setModelId('deepseek-flash')
    store.getState().setReasoningLevel('high')
    expect(store.getState().reasoningExplicit).toBe(true)

    store.getState().resetConversation()
    expect(store.getState().sessionId).toBe('')
    expect(store.getState().draft).toBe('')
    expect(store.getState().modelId).toBe('deepseek-flash')
    expect(store.getState().reasoningLevel).toBe('high')
    expect(store.getState().reasoningExplicit).toBe(true)

    store.getState().resetConversation({ clearPreferences: true })
    expect(store.getState().modelId).toBeUndefined()
    expect(store.getState().reasoningLevel).toBe('off')
    expect(store.getState().reasoningExplicit).toBe(false)
  })

  test('setReasoningLevel 支持非显式默认值标记', () => {
    const store = createAgentStore()
    expect(store.getState().reasoningExplicit).toBe(false)
    store.getState().setReasoningLevel('medium', { explicit: false })
    expect(store.getState().reasoningLevel).toBe('medium')
    expect(store.getState().reasoningExplicit).toBe(false)
    store.getState().setReasoningLevel('off')
    expect(store.getState().reasoningLevel).toBe('off')
    expect(store.getState().reasoningExplicit).toBe(true)
  })
})
