/**
 * account 域纯校验规则。返回机器可读的原因码，文案由 UI 经 i18n 映射；
 * 本文件不解析错误字符串、不碰 IO / React。
 */

const EMAIL_PATTERN = /^[^\s@]+@[^\s@]+\.[^\s@]+$/
const PASSWORD_MIN_LENGTH = 8
const PASSWORD_MAX_LENGTH = 128

export type PasswordIssue = 'tooShort' | 'tooLong'

export function validateEmail(email: string): boolean {
  return EMAIL_PATTERN.test(email.trim())
}

export function validatePassword(password: string): PasswordIssue | null {
  if (password.length < PASSWORD_MIN_LENGTH) return 'tooShort'
  if (password.length > PASSWORD_MAX_LENGTH) return 'tooLong'
  return null
}

export interface MemoryItemDraft {
  label: string
  note: string
}

export interface MemoryItemErrors {
  label?: 'empty'
  note?: 'empty'
}

export function validateMemoryItem(draft: MemoryItemDraft): MemoryItemErrors {
  const errors: MemoryItemErrors = {}
  if (draft.label.trim() === '') errors.label = 'empty'
  if (draft.note.trim() === '') errors.note = 'empty'
  return errors
}

export interface ChannelDraft {
  name: string
  endpoint: string
  secretKey: string
  protocolIds: string
}

export interface ChannelDraftErrors {
  name?: 'empty'
  endpoint?: 'empty' | 'invalid'
  secretKey?: 'empty'
  protocolIds?: 'empty'
}

export function validateChannelDraft(draft: ChannelDraft): ChannelDraftErrors {
  const errors: ChannelDraftErrors = {}
  if (draft.name.trim() === '') errors.name = 'empty'
  if (draft.endpoint.trim() === '') {
    errors.endpoint = 'empty'
  } else if (!/^https?:\/\//.test(draft.endpoint.trim())) {
    errors.endpoint = 'invalid'
  }
  if (draft.secretKey.trim() === '') errors.secretKey = 'empty'
  if (draft.protocolIds.trim() === '') errors.protocolIds = 'empty'
  return errors
}

/** 整数夹取：偏好数量类输入的边界纯函数。 */
export function clampInt(value: number, min: number, max: number): number {
  if (Number.isNaN(value)) return min
  return Math.min(max, Math.max(min, Math.round(value)))
}
