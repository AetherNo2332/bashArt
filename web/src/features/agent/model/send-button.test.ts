import { describe, expect, test } from 'bun:test'
import { resolveSendButton, sendButtonEnabled } from './send-button'

const base = { connected: true, canSubmit: true, sendMode: 'queue' as const }

describe('resolveSendButton', () => {
  test('保存模式固定保存文案与 Check 语义', () => {
    expect(resolveSendButton({ ...base, submitMode: 'save' })).toEqual({
      labelKey: 'agent.composer.save',
      icon: 'save',
      busy: false,
    })
  })

  test('发送中文案转圈 busy', () => {
    expect(resolveSendButton({ ...base, sending: true })).toEqual({
      labelKey: 'agent.composer.sending',
      icon: 'sending',
      busy: true,
    })
  })

  test('按发送方式映射排队 / 插话', () => {
    expect(resolveSendButton(base).labelKey).toBe('agent.composer.queue')
    expect(resolveSendButton({ ...base, sendMode: 'interject' }).labelKey).toBe('agent.composer.interject')
  })

  test('显式 send 模式用普通发送文案', () => {
    expect(resolveSendButton({ ...base, submitMode: 'send' }).labelKey).toBe('agent.composer.send')
  })
})

describe('sendButtonEnabled', () => {
  test('未接入或不可提交时禁用', () => {
    expect(sendButtonEnabled(base)).toBe(true)
    expect(sendButtonEnabled({ ...base, connected: false })).toBe(false)
    expect(sendButtonEnabled({ ...base, canSubmit: false })).toBe(false)
  })
})
