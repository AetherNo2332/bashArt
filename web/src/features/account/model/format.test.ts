import { describe, expect, test } from 'bun:test'
import { formatCompactCount, formatMoney, formatPercent, formatRecordTime } from './format'

describe('展示格式化', () => {
  test('大数字紧凑展示', () => {
    expect(formatCompactCount(999)).toBe('999')
    expect(formatCompactCount(1500).length).toBeGreaterThan(0)
  })

  test('金额分组且最多两位小数', () => {
    expect(formatMoney(1234.567)).toBe('1,234.57')
    expect(formatMoney(0)).toBe('0')
  })

  test('返佣比例补百分号', () => {
    expect(formatPercent(12.5)).toBe('12.5%')
    expect(formatPercent(10)).toBe('10%')
  })

  test('时间戳为 0 / 非法时返回空串', () => {
    expect(formatRecordTime(0)).toBe('')
    expect(formatRecordTime(Number.NaN)).toBe('')
    expect(formatRecordTime(1_700_000_000_000).length).toBeGreaterThan(0)
  })
})
