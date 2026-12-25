import type { FeedbackCategory, FeedbackDraft } from './types'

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

/** 反馈分类枚举（与后端 `capability/feedback/api` 对齐）。 */
export const FEEDBACK_CATEGORIES: readonly FeedbackCategory[] = [
  'bug',
  'feature',
  'improvement',
  'other',
]
export const FEEDBACK_TITLE_MAX_LENGTH = 120
export const FEEDBACK_CONTENT_MAX_LENGTH = 4000

export interface FeedbackDraftErrors {
  title?: 'empty' | 'tooLong'
  content?: 'empty' | 'tooLong'
}

/** 按 Unicode 码点校验反馈草稿（对齐后端 `utf8.RuneCountInString`）。 */
export function validateFeedbackDraft(draft: FeedbackDraft): FeedbackDraftErrors {
  const errors: FeedbackDraftErrors = {}
  const titleLen = [...draft.title.trim()].length
  const contentLen = [...draft.content.trim()].length
  if (titleLen === 0) errors.title = 'empty'
  else if (titleLen > FEEDBACK_TITLE_MAX_LENGTH) errors.title = 'tooLong'
  if (contentLen === 0) errors.content = 'empty'
  else if (contentLen > FEEDBACK_CONTENT_MAX_LENGTH) errors.content = 'tooLong'
  return errors
}

/** 整数夹取：偏好数量类输入的边界纯函数。 */
export function clampInt(value: number, min: number, max: number): number {
  if (Number.isNaN(value)) return min
  return Math.min(max, Math.max(min, Math.round(value)))
}
