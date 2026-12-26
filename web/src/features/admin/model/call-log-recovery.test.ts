import { describe, expect, test } from 'bun:test'
import { newCallLogRecoveryIdempotencyKey } from './call-log-recovery'

describe('call-log-recovery 幂等键', () => {
  test('非空、两次调用不同、总长 ≤160', () => {
    const first = newCallLogRecoveryIdempotencyKey('recover')
    const second = newCallLogRecoveryIdempotencyKey('recover')
    expect(first.length).toBeGreaterThan(0)
    expect(first).not.toBe(second)
    expect(first.length).toBeLessThanOrEqual(160)
    expect(second.length).toBeLessThanOrEqual(160)
  })

  test('超长前缀仍 ≤160、两次不同且保留前缀', () => {
    const first = newCallLogRecoveryIdempotencyKey('x'.repeat(500))
    const second = newCallLogRecoveryIdempotencyKey('x'.repeat(500))
    expect(first.length).toBeLessThanOrEqual(160)
    expect(second.length).toBeLessThanOrEqual(160)
    expect(first).not.toBe(second)
    expect(first.startsWith('x')).toBe(true)
  })

  test('空 / 空白前缀回退 recover', () => {
    expect(newCallLogRecoveryIdempotencyKey('').startsWith('recover-')).toBe(true)
    expect(newCallLogRecoveryIdempotencyKey('   ').startsWith('recover-')).toBe(true)
  })

  test('常规前缀按约定包含在结果中', () => {
    expect(newCallLogRecoveryIdempotencyKey('restore').startsWith('restore-')).toBe(true)
  })
})
