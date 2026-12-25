import { describe, expect, test } from 'bun:test'
import { createAgentStore } from './store'

describe('conversation skill selection actions', () => {
  test('selectSkill 添加一次，重复选中同一 id 幂等且不改变顺序', () => {
    const store = createAgentStore()
    store.getState().selectSkill('sk-align')
    store.getState().selectSkill('sk-align')
    expect(store.getState().skillIds).toEqual(['sk-align'])

    store.getState().selectSkill('sk-tone')
    store.getState().selectSkill(' sk-align ')
    expect(store.getState().skillIds).toEqual(['sk-align', 'sk-tone'])
  })

  test('selectSkill 忽略空白 id，且不把 toggleSkill 的移出语义带进来', () => {
    const store = createAgentStore()
    store.getState().selectSkill('   ')
    expect(store.getState().skillIds).toEqual([])
    store.getState().selectSkill('sk-align')
    store.getState().toggleSkill('sk-align')
    expect(store.getState().skillIds).toEqual([])
  })

  test('既有 toggleSkill / setSkillIds 行为不变', () => {
    const store = createAgentStore()
    store.getState().toggleSkill('sk-a')
    store.getState().toggleSkill('sk-b')
    expect(store.getState().skillIds).toEqual(['sk-a', 'sk-b'])
    store.getState().toggleSkill('sk-a')
    expect(store.getState().skillIds).toEqual(['sk-b'])
    store.getState().setSkillIds([' sk-c ', 'sk-c', '', 'sk-d'])
    expect(store.getState().skillIds).toEqual(['sk-c', 'sk-d'])
  })

  test('resetConversation 清空已选技能', () => {
    const store = createAgentStore()
    store.getState().selectSkill('sk-align')
    store.getState().resetConversation()
    expect(store.getState().skillIds).toEqual([])
  })
})
