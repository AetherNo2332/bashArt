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

  test('额度未知（有效容量 ≤ 0）落 unknown，不产生 0% 误导', () => {
    const view = quotaStateView(overview({ effectiveBytes: 0 }))
    expect(view.code).toBe('unknown')
    expect(view.percent).toBe(0)
    expect(view.remainingBytes).toBe(0)
  })

  test('占用 ≥70% 且未超限为预警，其余正常', () => {
    expect(quotaStateView(overview({ usedBytes: 100, effectiveBytes: 1000 })).code).toBe('ok')
    expect(quotaStateView(overview({ usedBytes: 720, effectiveBytes: 1000 })).code).toBe('warn')
  })

  test('状态档位优先级：只读 > 宽限 > 超额 > 预警 > 正常', () => {
    expect(quotaStateView(overview()).code).toBe('ok')
    expect(quotaStateView(overview({ overLimit: true })).code).toBe('over_limit')
    expect(quotaStateView(overview({ overLimit: true, graceExpired: true })).code).toBe('grace')
    expect(quotaStateView(overview({ graceExpired: true, readOnly: true })).code).toBe('read_only')
  })

  test('占用百分比与剩余容量随事实投影', () => {
    const view = quotaStateView(overview({ usedBytes: 250, effectiveBytes: 1000 }))
    expect(view.percent).toBe(25)
    expect(view.remainingBytes).toBe(750)
  })
})
