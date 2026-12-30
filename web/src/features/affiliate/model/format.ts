/**
 * account 域展示格式化纯函数。数字 / 金额 / 比例 / 时间的派生投影，
 * 不接服务端事实、不做持久化。
 */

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

/** 返佣比例：入参为百分比数值（0–100）。 */
export function formatPercent(rate: number): string {
  const rounded = Math.round(rate * 100) / 100
  return `${rounded}%`
}

/** 一积分 = 1_000_000 微积分（后端 `pricing.CreditScale`）；不做金额精度换算。 */
const MICROCREDITS_PER_CREDIT = 1_000_000

/** 后端微积分 → 积分有限数；无法解析归 0，前端不持有 big.Int 运算。 */
export function microcreditsToCredits(value: number | string | null | undefined): number {
  const parsed = typeof value === 'number' ? value : Number(value)
  return Number.isFinite(parsed) ? parsed / MICROCREDITS_PER_CREDIT : 0
}

export function formatRecordTime(timestamp: number): string {
  if (!Number.isFinite(timestamp) || timestamp <= 0) return ''
  return recordTime.format(new Date(timestamp))
}
