import type { AdminRow, ConfigField } from './types'

/**
 * 表单字段校验（纯函数）。错误以分类码返回，文案由渲染层按码取 i18n，
 * 不在 model 里拼译文。
 */

export type FieldErrorCode = 'empty' | 'invalid' | 'range' | 'json'

/** 单字段校验；通过返回 null。 */
export function validateFieldValue(
  field: ConfigField,
  value: AdminRow[string] | undefined,
): FieldErrorCode | null {
  const text = typeof value === 'string' ? value.trim() : ''

  if (field.kind === 'switch') return null

  if (field.required && text.length === 0) return 'empty'

  if (field.kind === 'number') {
    const blank =
      value === null ||
      value === undefined ||
      (typeof value === 'string' && value.trim() === '')
    // allowEmpty 的字段把空值视为“未声明”，由后端缺失 / 0 回落默认；非空仍按 min/max 校验。
    if (field.allowEmpty === true && blank) return null
    if (blank) return 'invalid'
    // 注册表的 number 字段均为整数语义（次数 / 端口 / 微积分 / 万分比）：小数与非有限值按 invalid 拒绝。
    const numeric = typeof value === 'number' ? value : Number(String(value).trim())
    if (!Number.isInteger(numeric)) return 'invalid'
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
