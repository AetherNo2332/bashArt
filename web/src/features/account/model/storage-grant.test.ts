import { describe, expect, test } from 'bun:test'
import {
  isStorageZeroTime,
  nextExpiresAt,
  purchasedBytes,
  resolveStorageGrantStatus,
} from './storage-grant'
import type { AccountStorageGrantEntry } from './types'

const NOW = new Date('2026-12-22T12:00:00Z')

function grant(partial: Partial<AccountStorageGrantEntry>): AccountStorageGrantEntry {
  return {
    id: partial.id ?? 'g1',
    source: 'payment',
    productName: '',
    bytes: 0,
    durationDays: 30,
    startsAt: null,
    expiresAt: null,
    revokedAt: null,
    note: '',
    revokeReason: '',
    createdAt: null,
    status: 'active',
    ...partial,
  }
}

describe('额度账本行状态求值', () => {
  test('已生效：已开始且未过期', () => {
    expect(
      resolveStorageGrantStatus(
        { startsAt: '2026-12-01T00:00:00Z', expiresAt: '2027-01-01T00:00:00Z', revokedAt: null },
        NOW,
      ),
    ).toBe('active')
  })

  test('未开始：发放时间在未来', () => {
    expect(
      resolveStorageGrantStatus(
        { startsAt: '2026-12-25T00:00:00Z', expiresAt: null, revokedAt: null },
        NOW,
      ),
    ).toBe('pending')
  })

  test('已过期：到期时间已过', () => {
    expect(
      resolveStorageGrantStatus(
        { startsAt: '2026-11-01T00:00:00Z', expiresAt: '2026-12-01T00:00:00Z', revokedAt: null },
        NOW,
      ),
    ).toBe('expired')
  })

  test('已撤销：撤销时间优先于起止判定', () => {
    expect(
      resolveStorageGrantStatus(
        { startsAt: '2026-12-01T00:00:00Z', expiresAt: '2027-01-01T00:00:00Z', revokedAt: '2026-12-10T00:00:00Z' },
        NOW,
      ),
    ).toBe('revoked')
  })

  test('永久额度（无到期时间）且已开始 → 已生效；null / 零值时间按未设置处理', () => {
    expect(
      resolveStorageGrantStatus(
        { startsAt: '2026-12-01T00:00:00Z', expiresAt: null, revokedAt: null },
        NOW,
      ),
    ).toBe('active')
    expect(isStorageZeroTime('')).toBe(true)
    expect(isStorageZeroTime('0001-01-01T00:00:00Z')).toBe(true)
    expect(isStorageZeroTime(null)).toBe(true)
    expect(isStorageZeroTime('2026-12-01T00:00:00Z')).toBe(false)
  })

  test('时间字段全 null 时不抛错，归为已生效', () => {
    expect(resolveStorageGrantStatus({ startsAt: null, expiresAt: null, revokedAt: null }, NOW)).toBe('active')
  })
})

describe('额度账本聚合派生', () => {
  test('purchasedBytes 只合计生效行，过期 / 未开始 / 撤销不计入', () => {
    const grants = [
      grant({ id: 'a', bytes: 1024, status: 'active' }),
      grant({ id: 'b', bytes: 2048, status: 'active', expiresAt: '2027-01-01T00:00:00Z' }),
      grant({ id: 'c', bytes: 4096, status: 'expired' }),
      grant({ id: 'd', bytes: 8192, status: 'pending' }),
      grant({ id: 'e', bytes: 16384, status: 'revoked' }),
    ]
    expect(purchasedBytes(grants)).toBe(1024 + 2048)
    expect(purchasedBytes([])).toBe(0)
  })

  test('nextExpiresAt 取生效行最早到期；永久额度不参与，无生效行返回 null', () => {
    const grants = [
      grant({ id: 'a', expiresAt: '2027-03-01T00:00:00Z', status: 'active' }),
      grant({ id: 'b', expiresAt: '2027-01-10T00:00:00Z', status: 'active' }),
      grant({ id: 'c', expiresAt: '2027-02-01T00:00:00Z', status: 'expired' }),
      grant({ id: 'd', expiresAt: null, status: 'active' }),
    ]
    expect(nextExpiresAt(grants)).toBe('2027-01-10T00:00:00Z')
    expect(nextExpiresAt([grant({ expiresAt: null, status: 'active' })])).toBeNull()
    expect(nextExpiresAt([])).toBeNull()
  })
})
