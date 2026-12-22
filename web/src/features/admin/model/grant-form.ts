/**
 * 管理员额度发放表单的纯求值（无 IO、不重算额度规则）。
 *
 * 口径对齐后端校验：字节数 > 0；有效期天数 0..3650（0 = 永久）；备注 ≤ 500 字；
 * 幂等键可选。GB 按后端字节口径换算（1 GB = 1024³ 字节）；域草稿为 camelCase，
 *  wire snake_case 由装配层适配器翻译。
 */

import type { AdminStorageGrantDraft } from './types'

/** GB 整数上限（对齐旧仓与后端输入面）。 */
export const GRANT_GB_MAX = 100_000
/** 有效期天数上限（后端 `maxGrantDays = 3650`）。 */
export const GRANT_DAYS_MAX = 3650
/** 备注长度上限。 */
export const GRANT_NOTE_MAX = 500
/** 1 GB 对应的字节数（二进制口径）。 */
export const BYTES_PER_GB = 1024 ** 3

/** 表单校验失败原因；不解析后端字符串，仅表达前端输入面非法。 */
export type GrantFormError = 'invalidGb' | 'invalidDays' | 'invalidNote'

export interface GrantFormInput {
  gb: string
  days: string
  note: string
  referenceKey: string
}

export interface GrantFormResult {
  draft: AdminStorageGrantDraft | null
  error: GrantFormError | null
}

/** 解析非负整数字符串；空串 / 非数字 / 非安全整数返回 null。 */
function parseInteger(raw: string): number | null {
  const trimmed = raw.trim()
  if (!/^\d+$/.test(trimmed)) return null
  const value = Number(trimmed)
  return Number.isSafeInteger(value) ? value : null
}

/**
 * 把表单输入归一为域发放草稿。先校验容量，再校验天数，最后校验备注；
 * 幂等键 trim 后为空则不下发。非法输入返回 `draft: null` 与对应错误原因。
 */
export function parseGrantDraft(input: GrantFormInput): GrantFormResult {
  const gb = parseInteger(input.gb)
  if (gb === null || gb < 1 || gb > GRANT_GB_MAX) {
    return { draft: null, error: 'invalidGb' }
  }

  const days = parseInteger(input.days)
  if (days === null || days < 0 || days > GRANT_DAYS_MAX) {
    return { draft: null, error: 'invalidDays' }
  }

  const note = input.note.trim()
  if (note.length > GRANT_NOTE_MAX) {
    return { draft: null, error: 'invalidNote' }
  }

  const referenceKey = input.referenceKey.trim()
  return {
    draft: {
      bytes: gb * BYTES_PER_GB,
      durationDays: days,
      note,
      ...(referenceKey ? { referenceKey } : {}),
    },
    error: null,
  }
}
