/**
 * CSV 纯函数（无 DOM / IO / React），同构后端 `backend/foundation/httpx/csv.go`。
 * 职责：公式注入净化 + Go `encoding/csv` 风格引号转义。列集合由调用方组装。
 */

import { err, ok, type Result } from '@/foundation/result'

/** 公式前导字符（净化后首个存活字符命中即前缀 `'`）。 */
const FORMULA_LEADERS = new Set(['=', '+', '-', '@'])

/** BOM 码位。 */
const BOM = '\uFEFF'

/** 被视为前导空白 / 控制字符 / BOM 的单字符谓词，对齐 Go `unicode.IsSpace || unicode.IsControl || r == '\ufeff'`。 */
function isTrimLeftChar(ch: string): boolean {
  if (ch === BOM) return true
  const code = ch.codePointAt(0)
  if (code === undefined) return false
  if (code <= 0x1f) return true
  if (code >= 0x7f && code <= 0x9f) return true
  return /^\s/u.test(ch)
}

/** 去掉前导空白 / 控制字符 / BOM，返回剩余字符串（不改原值）。 */
function trimLeftPadding(value: string): string {
  let index = 0
  while (index < value.length) {
    const ch = value[index]
    if (ch === undefined || !isTrimLeftChar(ch)) break
    index += 1
  }
  return value.slice(index)
}

/**
 * 净化单个字段，使电子表格不会把它当公式求值。
 * 前导空白 / BOM / 控制字符先剥掉再判断；首个存活字符是 `= + - @`，
 * 或原值含 `\t` / `\r` / `\n` 时，在原值前加单引号前缀（保留原 padding / BOM）。
 * 空串原样返回；全空白串剥后为空，原样保留。
 */
export function sanitizeCsvField(value: string): string {
  if (value === '') return ''
  const candidate = trimLeftPadding(value)
  if (candidate === '') return value
  const lead = candidate[0]
  if (lead !== undefined && FORMULA_LEADERS.has(lead)) {
    return `'${value}`
  }
  if (value.includes('\t') || value.includes('\r') || value.includes('\n')) {
    return `'${value}`
  }
  return value
}

/** 对齐 Go `encoding/csv` 默认规则：字段非空且含逗号 / 引号 / 换行，或首字符为空白，或恰为 `\.` 时加引号。 */
function needsQuote(field: string): boolean {
  if (field === '') return false
  if (field.includes(',') || field.includes('"') || field.includes('\r') || field.includes('\n')) return true
  if (/^\s/u.test(field)) return true
  return field === '\\.'
}

function quoteField(field: string): string {
  return `"${field.replace(/"/g, '""')}"`
}

/**
 * 把行集合渲染为 CSV 文档。逐字段净化后按 Go csv 编码器引号；每条记录以 `\n` 结尾（含最后一行）。
 * `maxRows <= 0` 不限；`rows.length > maxRows` 时返回 `err('too_many_rows')`，不产出任何内容。
 * 不修改入参数组。
 */
export function renderCsv(
  rows: readonly (readonly string[])[],
  maxRows = 0,
): Result<string, 'too_many_rows'> {
  if (maxRows > 0 && rows.length > maxRows) {
    return err('too_many_rows')
  }
  const lines = rows.map((row) =>
    row
      .map((raw) => {
        const sanitized = sanitizeCsvField(raw)
        return needsQuote(sanitized) ? quoteField(sanitized) : sanitized
      })
      .join(','),
  )
  const body = lines.length === 0 ? '' : `${lines.join('\n')}\n`
  return ok(body)
}
