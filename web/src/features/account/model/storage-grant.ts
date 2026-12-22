/**
 * 额度账本行状态纯求值（无 IO、无外部规则）。
 *
 * 后端零值时间为 `0001-01-01T00:00:00Z`；null / 空串同样按未设置处理。
 * 状态只由该行自身的起止 / 撤销时间与当前时刻推导，不在此重算额度规则或账本归属。
 */

import type { AccountStorageGrantStatus } from './types'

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
