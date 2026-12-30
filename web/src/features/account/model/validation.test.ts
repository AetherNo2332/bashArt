import { describe, expect, test } from 'bun:test'
import {
  clampInt,
  feedbackAttachmentKind,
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

  test('反馈附件类型：仅图片 / 视频放行，其余拒绝', () => {
    expect(feedbackAttachmentKind(new File(['x'], 'a.png', { type: 'image/png' }))).toBe('image')
    expect(feedbackAttachmentKind(new File(['x'], 'a.jpg', { type: 'image/jpeg' }))).toBe('image')
    expect(feedbackAttachmentKind(new File(['x'], 'a.mp4', { type: 'video/mp4' }))).toBe('video')
    expect(feedbackAttachmentKind(new File(['x'], 'a.webm', { type: 'video/webm' }))).toBe('video')
    // 缺 MIME 时按扩展名兜底。
    expect(feedbackAttachmentKind(new File(['x'], 'clip.mov', { type: '' }))).toBe('video')
    expect(feedbackAttachmentKind(new File(['x'], 'note.txt', { type: 'text/plain' }))).toBeNull()
    expect(feedbackAttachmentKind(new File(['x'], 'model.bin', { type: 'application/octet-stream' }))).toBeNull()
  })

  test('反馈草稿：标题必填、类型须在词表、长度上限', () => {
    expect(
      validateFeedbackDraft({ title: '', kind: 'bug', content: '', contact: '', attachmentIds: [] }),
    ).toEqual({ title: 'empty' })
    expect(
      validateFeedbackDraft({ title: '标题', kind: 'weird', content: '', contact: '', attachmentIds: [] }),
    ).toEqual({ kind: 'invalid' })
    expect(
      validateFeedbackDraft({
        title: 't'.repeat(201),
        kind: 'feature',
        content: 'x'.repeat(20_001),
        contact: 'c'.repeat(201),
        attachmentIds: [],
      }),
    ).toEqual({ title: 'tooLong', content: 'tooLong', contact: 'tooLong' })
    expect(
      validateFeedbackDraft({
        title: '标题',
        kind: 'other',
        content: '描述',
        contact: 'alice@example.com',
        attachmentIds: ['res-1'],
      }),
    ).toEqual({})
  })
})
