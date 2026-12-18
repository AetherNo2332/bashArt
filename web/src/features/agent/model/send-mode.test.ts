import { describe, expect, test } from 'bun:test'
import {
  canSubmitText,
  canSubmitWithLimit,
  overLimit,
  resolveSendAction,
  showCount,
} from './send-mode'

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

describe('字数上限纯判定', () => {
  test('缺省上限：非空即可提交，不超限、不显示字数', () => {
    expect(canSubmitWithLimit('  hi ')).toBe(true)
    expect(overLimit('hi')).toBe(false)
    expect(showCount('hi')).toBe(false)
  })

  test('超限阻止提交并标红；80% 以内不显示字数', () => {
    expect(canSubmitWithLimit('abcdef', 5)).toBe(false)
    expect(overLimit('abcdef', 5)).toBe(true)
    expect(showCount('abc', 5)).toBe(false)
    expect(showCount('abcde', 5)).toBe(true)
  })

  test('空白文本不可提交', () => {
    expect(canSubmitWithLimit('   ', 5)).toBe(false)
  })
})
