import { describe, expect, test } from 'bun:test'
import {
  DIAGNOSTIC_WINDOWS,
  MAX_DIAGNOSTIC_DESCRIPTION,
  MAX_DIAGNOSTIC_EVENTS,
  diagnoseDescription,
  isDiagnosticWindow,
} from './diagnostics'

describe('诊断常量与描述校验', () => {
  test('时间窗四档齐备', () => {
    expect([...DIAGNOSTIC_WINDOWS]).toEqual(['15m', '30m', '1h', '24h'])
    expect(isDiagnosticWindow('1h')).toBe(true)
    expect(isDiagnosticWindow('7d')).toBe(false)
  })

  test('事件上限为 500', () => {
    expect(MAX_DIAGNOSTIC_EVENTS).toBe(500)
  })

  test('描述剩余字数：超长为负，上限 1000', () => {
    expect(MAX_DIAGNOSTIC_DESCRIPTION).toBe(1000)
    expect(diagnoseDescription('').remaining).toBe(1000)
    const long = 'x'.repeat(1001)
    const result = diagnoseDescription(long)
    expect(result.ok).toBe(false)
    expect(result.remaining).toBe(-1)
  })
})
