/**
 * 渠道自定义请求头纯逻辑（无 IO、无 React、无译文）：
 * 行草稿 ↔ `headers_json`、分类化校验（空 key / 非法头名 / 大小写不敏感重复 / 值类型 /
 * 控制字符 / 长度与总量）以及敏感请求头标记与脱敏展示建议。
 *
 * 后端展示 DTO 不回显请求头，编辑态“留空保留旧值、填写整体替换”的语义由渠道表单承担；
 * 本文件只回答：草稿是否合法、规范 JSON 是什么、哪些头需要脱敏显示。
 */

import type { MessageKey } from '@/i18n'

export const MAX_CHANNEL_HEADERS = 32
export const MAX_HEADER_NAME_LENGTH = 128
export const MAX_HEADER_VALUE_LENGTH = 4096
export const MAX_HEADER_TOTAL_BYTES = 16 * 1024

/** RFC 7230 tchar 集合：合法 HTTP Header 名称。 */
const HEADER_NAME_PATTERN = /^[!#$%&'*+.^_`|~0-9A-Za-z-]+$/
/** 除水平制表外的控制字符（含 CR / LF）：HTTP Header 值不允许携带，防头注入。 */
const CONTROL_CHAR_PATTERN = /[\u0000-\u0008\u000a-\u001f\u007f]/
const SENSITIVE_NAME_PATTERN = /(authorization|auth|token|secret|key|cookie|signature)/i
const SENSITIVE_EXACT_NAMES = new Set([
  'authorization',
  'proxy-authorization',
  'cookie',
  'set-cookie',
  'x-api-key',
  'api-key',
  'x-goog-api-key',
  'x-auth-token',
  'x-access-token',
])
const MASKED_VALUE = '••••••'

/** 一行请求头草稿（受控组件持有；保存前经校验归一）。 */
export interface ChannelHeaderRow {
  name: string
  value: string
}

export type ChannelHeaderIssueCode =
  | 'too_many'
  | 'empty_name'
  | 'invalid_name'
  | 'duplicate_name'
  | 'invalid_value'
  | 'control_char'
  | 'too_long'
  | 'total_too_large'
  | 'serialize_failed'

export interface ChannelHeaderRowIssue {
  rowIndex: number
  code: ChannelHeaderIssueCode
}

export type ChannelHeadersValidation =
  | { ok: true; headers: Record<string, string>; sensitiveCount: number }
  | { ok: false; rowIssues: ChannelHeaderRowIssue[]; formIssue: ChannelHeaderIssueCode | null }

export type ChannelHeadersBuildResult =
  | { ok: true; headers: Record<string, string>; headersJson: string | undefined; sensitiveCount: number }
  | { ok: false; rowIssues: ChannelHeaderRowIssue[]; formIssue: ChannelHeaderIssueCode | null }

export type ChannelHeadersJsonErrorCode = 'invalid_json' | 'invalid_shape' | 'invalid_name' | 'invalid_value'

export type ChannelHeadersParseResult =
  | { ok: true; rows: ChannelHeaderRow[]; headers: Record<string, string>; sensitiveCount: number }
  | { ok: false; code: ChannelHeadersJsonErrorCode }

export const CHANNEL_HEADER_ISSUE_KEYS: Record<ChannelHeaderIssueCode, MessageKey> = {
  too_many: 'admin.channelWorkspace.headers.error.tooMany',
  empty_name: 'admin.channelWorkspace.headers.error.emptyName',
  invalid_name: 'admin.channelWorkspace.headers.error.invalidName',
  duplicate_name: 'admin.channelWorkspace.headers.error.duplicateName',
  invalid_value: 'admin.channelWorkspace.headers.error.invalidValue',
  control_char: 'admin.channelWorkspace.headers.error.controlChar',
  too_long: 'admin.channelWorkspace.headers.error.tooLong',
  total_too_large: 'admin.channelWorkspace.headers.error.totalTooLarge',
  serialize_failed: 'admin.channelWorkspace.headers.error.serializeFailed',
}

/** 分类化校验码 → i18n key（单一映射 owner，UI 只查表）。 */
export function headerIssueKey(code: ChannelHeaderIssueCode): MessageKey {
  return CHANNEL_HEADER_ISSUE_KEYS[code]
}

/** 请求头是否需要脱敏显示：常见凭证头精确命中，其余按名称词根兜底。 */
export function isSensitiveHeaderName(name: string): boolean {
  const normalized = name.trim().toLowerCase()
  if (!normalized) return false
  return SENSITIVE_EXACT_NAMES.has(normalized) || SENSITIVE_NAME_PATTERN.test(normalized)
}

/** 敏感值的脱敏展示建议；空值保持空，非空一律整段遮蔽不透出任何字符。 */
export function maskHeaderValue(value: string): string {
  return value ? MASKED_VALUE : ''
}

function byteLength(value: string): number {
  return new TextEncoder().encode(value).length
}

/**
 * 校验行草稿并产出归一后的请求头表（名称 / 值均 trim；完全空白的行忽略）。
 * 失败时返回逐行分类错误（`rowIssues`）与表单级错误（`formIssue`），不返回半成品表。
 */
export function validateChannelHeaders(rows: readonly ChannelHeaderRow[]): ChannelHeadersValidation {
  if (rows.length > MAX_CHANNEL_HEADERS) {
    return { ok: false, rowIssues: [], formIssue: 'too_many' }
  }
  const rowIssues: ChannelHeaderRowIssue[] = []
  const headers: Record<string, string> = {}
  const seen = new Set<string>()
  let totalBytes = 0
  let sensitiveCount = 0
  let formIssue: ChannelHeaderIssueCode | null = null

  rows.forEach((row, rowIndex) => {
    const rawName: unknown = row.name
    const rawValue: unknown = row.value
    const name = typeof rawName === 'string' ? rawName.trim() : ''

    if (!name) {
      if (rawValue === undefined || rawValue === null || rawValue === '') return
      if (typeof rawValue === 'string' && rawValue.trim() === '') return
      rowIssues.push({ rowIndex, code: typeof rawValue === 'string' ? 'empty_name' : 'invalid_value' })
      return
    }
    if (!HEADER_NAME_PATTERN.test(name)) {
      rowIssues.push({ rowIndex, code: 'invalid_name' })
      return
    }
    if (typeof rawValue !== 'string') {
      rowIssues.push({ rowIndex, code: 'invalid_value' })
      return
    }
    const value = rawValue.trim()
    const normalizedName = name.toLowerCase()
    if (seen.has(normalizedName)) {
      rowIssues.push({ rowIndex, code: 'duplicate_name' })
      return
    }
    if (CONTROL_CHAR_PATTERN.test(value)) {
      rowIssues.push({ rowIndex, code: 'control_char' })
      return
    }
    if (name.length > MAX_HEADER_NAME_LENGTH || value.length > MAX_HEADER_VALUE_LENGTH) {
      rowIssues.push({ rowIndex, code: 'too_long' })
      return
    }
    totalBytes += byteLength(name + value)
    if (totalBytes > MAX_HEADER_TOTAL_BYTES) {
      formIssue = 'total_too_large'
      return
    }
    seen.add(normalizedName)
    headers[name] = value
    if (isSensitiveHeaderName(name)) sensitiveCount += 1
  })

  if (rowIssues.length > 0 || formIssue) {
    return { ok: false, rowIssues, formIssue }
  }
  return { ok: true, headers, sensitiveCount }
}

/**
 * 行草稿 → 规范 `headers_json`：
 * - 空表（或全部为空白行）返回 `headersJson: undefined`，调用方不提交该键（后端保留旧值）；
 * - 非空按名称小写字典序稳定排序，保证同一份草稿序列化字节稳定。
 */
export function buildChannelHeadersJson(rows: readonly ChannelHeaderRow[]): ChannelHeadersBuildResult {
  const validation = validateChannelHeaders(rows)
  if (!validation.ok) return validation
  const entries = Object.entries(validation.headers)
  if (entries.length === 0) {
    return { ok: true, headers: {}, headersJson: undefined, sensitiveCount: 0 }
  }
  entries.sort(([left], [right]) => {
    const a = left.toLowerCase()
    const b = right.toLowerCase()
    if (a !== b) return a < b ? -1 : 1
    return left < right ? -1 : left > right ? 1 : 0
  })
  const canonical: Record<string, string> = {}
  for (const [name, value] of entries) canonical[name] = value
  try {
    const headersJson = JSON.stringify(canonical)
    return {
      ok: true,
      headers: canonical,
      headersJson: headersJson === '{}' ? undefined : headersJson,
      sensitiveCount: validation.sensitiveCount,
    }
  } catch {
    return { ok: false, rowIssues: [], formIssue: 'serialize_failed' }
  }
}

/**
 * 反向归一：`headers_json` → 行草稿（供未来回显 / 粘贴导入复用）。
 * 非法 JSON、非对象、非法头名与非字符串值均分类拒绝，不静默丢字段。
 */
export function parseChannelHeadersJson(raw: string): ChannelHeadersParseResult {
  const text = raw.trim()
  if (!text) return { ok: true, rows: [], headers: {}, sensitiveCount: 0 }
  let parsed: unknown
  try {
    parsed = JSON.parse(text)
  } catch {
    return { ok: false, code: 'invalid_json' }
  }
  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
    return { ok: false, code: 'invalid_shape' }
  }
  const rows: ChannelHeaderRow[] = []
  const headers: Record<string, string> = {}
  let sensitiveCount = 0
  for (const [name, value] of Object.entries(parsed as Record<string, unknown>)) {
    if (!HEADER_NAME_PATTERN.test(name)) return { ok: false, code: 'invalid_name' }
    if (typeof value !== 'string') return { ok: false, code: 'invalid_value' }
    rows.push({ name, value })
    headers[name] = value
    if (isSensitiveHeaderName(name)) sensitiveCount += 1
  }
  return { ok: true, rows, headers, sensitiveCount }
}
