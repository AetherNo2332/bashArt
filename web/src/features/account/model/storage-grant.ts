/**
 * 额度账本行状态纯求值（无 IO、无外部规则）。
 *
 * 后端零值时间为 `0001-01-01T00:00:00Z`；null / 空串同样按未设置处理。
 * 状态只由该行自身的起止 / 撤销时间与当前时刻推导，不在此重算额度规则或账本归属。
 */

import type { AccountStorageGrantEntry, AccountStorageGrantStatus } from './types'

/** 后端零值时间（Go `time.Time{}`）。 */
const ZERO_TIME = '0001-01-01T00:00:00Z'

/** RFC3339 时间是否未设置（null / 空串 / 后端零值）。 */
export function isStorageZeroTime(value: string | null | undefined): boolean {
  return value === null || value === undefined || value === '' || value === ZERO_TIME
}

/**
 * 解析一行账本的当前状态。
 *
 * 判定顺序：撤销 → 未生效 → 已过期 → 生效。`now` 由调用方注入，便于窄测试固定时刻。
 */
export function resolveStorageGrantStatus(
  grant: { startsAt: string | null; expiresAt: string | null; revokedAt: string | null },
  now: Date,
): AccountStorageGrantStatus {
  if (!isStorageZeroTime(grant.revokedAt)) return 'revoked'

  const start = Date.parse(grant.startsAt ?? '')
  if (!Number.isNaN(start) && start > now.getTime()) return 'pending'

  if (!isStorageZeroTime(grant.expiresAt)) {
    const expiry = Date.parse(grant.expiresAt ?? '')
    if (!Number.isNaN(expiry) && expiry <= now.getTime()) return 'expired'
  }

  return 'active'
}

/**
 * 已购 / 已发放容量合计：只累加当前生效（active）账本行；字节口径 int64，前端不做单位换算。
 * 无生效账本行时归 0。
 */
export function purchasedBytes(grants: readonly AccountStorageGrantEntry[]): number {
  let total = 0
  for (const grant of grants) {
    if (grant.status !== 'active') continue
    total += grant.bytes
  }
  return total
}

/**
 * 最早到期时间：取生效账本行中非零到期时间的最小值；永久额度（无到期时间）不参与比较。
 * 无生效行或全部永久额度时返回 null，由展示层落空态。
 */
export function nextExpiresAt(grants: readonly AccountStorageGrantEntry[]): string | null {
  let earliest: string | null = null
  let earliestMs = Number.POSITIVE_INFINITY
  for (const grant of grants) {
    if (grant.status !== 'active' || isStorageZeroTime(grant.expiresAt)) continue
    const expiry = Date.parse(grant.expiresAt ?? '')
    if (Number.isNaN(expiry) || expiry >= earliestMs) continue
    earliestMs = expiry
    earliest = grant.expiresAt
  }
  return earliest
}
