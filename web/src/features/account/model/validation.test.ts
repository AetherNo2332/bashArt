import { describe, expect, test } from 'bun:test'
import {
  FEEDBACK_CONTENT_MAX_LENGTH,
  FEEDBACK_TITLE_MAX_LENGTH,
  clampInt,
  validateChannelDraft,
  validateEmail,
  validateFeedbackDraft,
  validateMemoryItem,
  validatePassword,
} from './validation'

describe('资料与渠道校验', () => {
  test('邮箱格式', () => {
    expect(validateEmail('user@example.com')).toBe(true)
    expect(validateEmail('user@example')).toBe(false)
    expect(validateEmail('@example.com')).toBe(false)
  })

  test('密码长度：8–128', () => {
    expect(validatePassword('short')).toBe('tooShort')
    expect(validatePassword('')).toBe('tooShort')
    expect(validatePassword('a'.repeat(129))).toBe('tooLong')
    expect(validatePassword('long-enough-password')).toBeNull()
  })

  test('记忆条目：标签与备注必填', () => {
    expect(validateMemoryItem({ label: '', note: 'x' })).toEqual({ label: 'empty' })
    expect(validateMemoryItem({ label: ' ', note: '' })).toEqual({ label: 'empty', note: 'empty' })
    expect(validateMemoryItem({ label: 'label', note: 'note' })).toEqual({})
  })

  test('渠道草稿：必填与地址协议', () => {
    expect(
      validateChannelDraft({ name: '', endpoint: '', secretKey: '', protocolIds: '' }),
    ).toEqual({
      name: 'empty',
      endpoint: 'empty',
      secretKey: 'empty',
      protocolIds: 'empty',
    })
    expect(
      validateChannelDraft({
        name: 'n',
        endpoint: 'ftp://x',
        secretKey: 'k',
        protocolIds: 'p',
      }),
    ).toEqual({ endpoint: 'invalid' })
    expect(
      validateChannelDraft({
        name: 'n',
        endpoint: 'https://x',
        secretKey: 'k',
        protocolIds: 'p',
      }),
    ).toEqual({})
  })

  test('clampInt 夹取边界并 NaN 回落最小值', () => {
    expect(clampInt(0, 1, 9)).toBe(1)
    expect(clampInt(20, 1, 9)).toBe(9)
    expect(clampInt(4.6, 1, 9)).toBe(5)
    expect(clampInt(Number.NaN, 1, 9)).toBe(1)
  })

  test('反馈草稿校验：必填与按码点长度上限', () => {
    expect(validateFeedbackDraft({ category: 'bug', title: '   ', content: '' })).toEqual({
      title: 'empty',
      content: 'empty',
    })
    expect(
      validateFeedbackDraft({
        category: 'feature',
        title: 'a'.repeat(FEEDBACK_TITLE_MAX_LENGTH + 1),
        content: 'b'.repeat(FEEDBACK_CONTENT_MAX_LENGTH + 1),
      }),
    ).toEqual({
      title: 'tooLong',
      content: 'tooLong',
    })
    expect(
      validateFeedbackDraft({
        category: 'improvement',
        title: '😀'.repeat(FEEDBACK_TITLE_MAX_LENGTH),
        content: 'ok',
      }),
    ).toEqual({})
  })
})
