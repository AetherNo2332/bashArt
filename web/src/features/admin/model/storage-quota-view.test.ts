import { describe, expect, test } from 'bun:test'
import { quotaStateView, remainingBytes } from './storage-quota-view'
import type { AdminStorageOverviewView } from './types'

function overview(overrides: Partial<AdminStorageOverviewView> = {}): AdminStorageOverviewView {
  return {
    userId: 'u1',
    usedBytes: 100,
    reservedBytes: 0,
    effectiveBytes: 1000,
    baseBytes: 1000,
    overLimit: false,
    overLimitSince: '',
    graceExpired: false,
    readOnly: false,
    purchasedBytes: 0,
    nextExpiresAt: '',
    grants: [],
    ...overrides,
  }
}

describe('存储概览视图派生', () => {
  test('剩余容量下限 0', () => {
    expect(remainingBytes(overview({ usedBytes: 400, effectiveBytes: 1000 }))).toBe(600)
    expect(remainingBytes(overview({ usedBytes: 1200, effectiveBytes: 1000 }))).toBe(0)
  })

  test('状态档位优先级：只读 > 宽限 > 超额 > 正常', () => {
    expect(quotaStateView(overview()).code).toBe('ok')
    expect(quotaStateView(overview({ overLimit: true })).code).toBe('over_limit')
    expect(quotaStateView(overview({ overLimit: true, graceExpired: true })).code).toBe('grace')
    expect(quotaStateView(overview({ graceExpired: true, readOnly: true })).code).toBe('read_only')
  })
})
