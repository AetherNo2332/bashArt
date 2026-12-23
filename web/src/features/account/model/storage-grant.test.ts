import { describe, expect, test } from 'bun:test'
import { isStorageZeroTime, resolveStorageGrantStatus } from './storage-grant'

const NOW = new Date('2026-12-22T12:00:00Z')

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
