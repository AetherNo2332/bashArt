/**
 * account 域展示格式化纯函数。数字 / 金额 / 比例 / 时间的派生投影，
 * 不接服务端事实、不做持久化。
 */

import { isStorageZeroTime } from './storage-grant'

const compactCount = new Intl.NumberFormat(undefined, {
  notation: 'compact',
  maximumFractionDigits: 1,
})

const groupedNumber = new Intl.NumberFormat(undefined, {
  maximumFractionDigits: 2,
})

const recordTime = new Intl.DateTimeFormat(undefined, {
  year: 'numeric',
  month: 'short',
  day: 'numeric',
  hour: '2-digit',
  minute: '2-digit',
})

/** 大数字紧凑展示（如 1.2k / 3.4M）。 */
export function formatCompactCount(value: number): string {
  return compactCount.format(value)
}

/** 金额 / 积分：分组 + 最多两位小数。 */
export function formatMoney(value: number): string {
  return groupedNumber.format(value)
}

/** 一积分 = 1_000_000 微积分（后端 `pricing.CreditScale`）；不做金额精度换算。 */
const MICROCREDITS_PER_CREDIT = 1_000_000

/** 后端微积分 → 积分有限数；无法解析归 0，前端不持有 big.Int 运算。 */
export function microcreditsToCredits(value: number | string): number {
  const parsed = typeof value === 'number' ? value : Number(value)
  return Number.isFinite(parsed) ? parsed / MICROCREDITS_PER_CREDIT : 0
}

/** 返佣比例：入参为百分比数值（0–100）。 */
export function formatPercent(rate: number): string {
  const rounded = Math.round(rate * 100) / 100
  return `${rounded}%`
}

export function formatRecordTime(timestamp: number): string {
  if (!Number.isFinite(timestamp) || timestamp <= 0) return ''
  return recordTime.format(new Date(timestamp))
}

/** 把字节数格式化为可读大小；空值 / NaN 占位为 `—`。 */
export function formatBytes(bytes: number | null | undefined): string {
  if (bytes === null || bytes === undefined || !Number.isFinite(bytes)) return '—'
  if (bytes < 1024) return `${bytes} B`
  const units = ['KB', 'MB', 'GB', 'TB']
  let value = bytes / 1024
  let index = 0
  while (value >= 1024 && index < units.length - 1) {
    value /= 1024
    index += 1
  }
  return `${value.toFixed(1)} ${units[index]}`
}

/**
 * 配额占用百分比 0–100；额度未知（≤0）返回 0，避免 aria-valuenow=0 误导由调用方另判。
 */
export function usagePercent(usedBytes: number, grantedBytes: number): number {
  if (!Number.isFinite(usedBytes) || !Number.isFinite(grantedBytes) || grantedBytes <= 0) return 0
  const ratio = (usedBytes / grantedBytes) * 100
  return Math.min(100, Math.max(0, Math.round(ratio)))
}

/** 剩余容量 = 有效容量 − 已用；下限 0，不产生负余额语义。 */
export function remainingQuotaBytes(effectiveBytes: number, usedBytes: number): number {
  const effective = Number.isFinite(effectiveBytes) ? effectiveBytes : 0
  const used = Number.isFinite(usedBytes) ? usedBytes : 0
  return Math.max(0, effective - used)
}

/** RFC3339 时间 → 本地日期时间；null / 零值 / 不可解析占位为 `—`。 */
export function formatStorageDateTime(value: string | null): string {
  if (isStorageZeroTime(value)) return '—'
  const time = Date.parse(value ?? '')
  if (Number.isNaN(time)) return '—'
  return new Date(time).toLocaleString(undefined, {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
  })
}
