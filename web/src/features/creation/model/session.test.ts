import { describe, expect, test } from 'bun:test'
import {
  canSubmitDraft,
  isCreationMode,
  normalizePrompt,
  shotRailFromMessages,
  unavailableQuote,
} from './session'
import type { CreationMessage } from './types'

describe('提交门禁', () => {
  test('空白草稿不可提交，非空可提交', () => {
    expect(canSubmitDraft('')).toBe(false)
    expect(canSubmitDraft('   ')).toBe(false)
    expect(canSubmitDraft('  a prompt  ')).toBe(true)
  })

  test('normalizePrompt 去首尾空白', () => {
    expect(normalizePrompt('  hello world  ')).toBe('hello world')
  })
})

describe('模式守卫', () => {
  test('已知模式通过，未知值收窄失败', () => {
    expect(isCreationMode('image')).toBe(true)
    expect(isCreationMode('agent')).toBe(true)
    expect(isCreationMode('canvas')).toBe(false)
  })
})

describe('镜头轨道派生', () => {
  test('只收集助手消息的结果', () => {
    const messages: CreationMessage[] = [
      { id: 'm1', role: 'user', text: 'hi', status: 'done', results: [] },
      {
        id: 'm2',
        role: 'assistant',
        text: 'out',
        status: 'done',
        results: [
          { id: 'r1', kind: 'video', status: 'placeholder' },
          { id: 'r2', kind: 'image', status: 'placeholder' },
        ],
      },
    ]
    expect(shotRailFromMessages(messages)).toEqual([
      { id: 'r1', kind: 'video' },
      { id: 'r2', kind: 'image' },
    ])
  })
})

describe('报价占位', () => {
  test('不可用估算无积分', () => {
    expect(unavailableQuote()).toEqual({ available: false, credits: null, note: '' })
  })
})
