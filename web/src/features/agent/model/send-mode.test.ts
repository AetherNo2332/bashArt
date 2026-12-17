import { describe, expect, test } from 'bun:test'
import { canSubmitText, resolveSendAction } from './send-mode'

describe('canSubmitText', () => {
  test('空 / 纯空白不可提交', () => {
    expect(canSubmitText('')).toBe(false)
    expect(canSubmitText('   ')).toBe(false)
  })

  test('有可见文本即可提交', () => {
    expect(canSubmitText('  hi ')).toBe(true)
  })
})

describe('resolveSendAction', () => {
  const base = { shiftKey: false, ctrlKey: false, metaKey: false, defaultMode: 'queue' as const }

  test('Shift+Enter 换行', () => {
    expect(resolveSendAction({ ...base, shiftKey: true }, true)).toBe('insert-newline')
  })

  test('不可提交时一律换行，不触发发送', () => {
    expect(resolveSendAction(base, false)).toBe('insert-newline')
    expect(resolveSendAction({ ...base, ctrlKey: true }, false)).toBe('insert-newline')
  })

  test('Enter 走默认方式；Ctrl/⌘+Enter 取相反方式', () => {
    expect(resolveSendAction(base, true)).toBe('queue')
    expect(resolveSendAction({ ...base, ctrlKey: true }, true)).toBe('interject')
    expect(resolveSendAction({ ...base, metaKey: true, defaultMode: 'interject' }, true)).toBe('queue')
  })
})
