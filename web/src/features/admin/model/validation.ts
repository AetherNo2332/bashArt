import type { AdminRow, ConfigField } from './types'

/**
 * 表单字段校验（纯函数）。错误以分类码返回，文案由渲染层按码取 i18n，
 * 不在 model 里拼译文。
 */

export type FieldErrorCode = 'empty' | 'invalid' | 'range' | 'json'

/** 单字段校验；通过返回 null。 */
export function validateFieldValue(
  field: ConfigField,
  value: AdminRow[string],
): FieldErrorCode | null {
  const text = typeof value === 'string' ? value.trim() : ''

  if (field.kind === 'switch') return null

  if (field.required && text.length === 0) return 'empty'

  if (field.kind === 'number') {
    // allowEmpty 的字段把空值视为“未声明”，由后端缺失 / 0 回落默认；非空仍按 min/max 校验。
    if (
      field.allowEmpty === true &&
      (value === null || value === '' || (typeof value === 'string' && value.trim() === ''))
    ) {
      return null
    }
    if (value === null || value === '' || Number.isNaN(Number(value))) return 'invalid'
    const numeric = Number(value)
    if (field.min !== undefined && numeric < field.min) return 'range'
    if (field.max !== undefined && numeric > field.max) return 'range'
    return null
  }

  if (field.kind === 'json') {
    if (text.length === 0) return null
    try {
      JSON.parse(text)
      return null
    } catch {
      return 'json'
    }
  }

  return null
}

/** 整份草稿校验；返回字段 key → 错误码（无错则为空对象）。 */
export function validateDraft(
  fields: readonly ConfigField[],
  draft: AdminRow,
): Record<string, FieldErrorCode> {
  const errors: Record<string, FieldErrorCode> = {}
  for (const field of fields) {
    const code = validateFieldValue(field, draft[field.key] ?? null)
    if (code !== null) errors[field.key] = code
  }
  return errors
}

/** 草稿是否通过校验。 */
export function draftValid(fields: readonly ConfigField[], draft: AdminRow): boolean {
  return Object.keys(validateDraft(fields, draft)).length === 0
}
