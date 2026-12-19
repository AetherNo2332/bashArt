import { describe, expect, test } from 'bun:test'
import { toFiniteNumber } from './scalars'

describe('foundation/normalize scalars', () => {
  test('有限数原样返回', () => {
    expect(toFiniteNumber(42)).toBe(42)
    expect(toFiniteNumber(-3.5)).toBe(-3.5)
  })

  test('数字字符串按 Number 解析', () => {
    expect(toFiniteNumber('100')).toBe(100)
    expect(toFiniteNumber('0')).toBe(0)
  })

  test('布尔 / null 归 0，true 归 1', () => {
    expect(toFiniteNumber(false)).toBe(0)
    expect(toFiniteNumber(true)).toBe(1)
    expect(toFiniteNumber(null)).toBe(0)
  })

  test('NaN / Infinity / undefined / 非法字符串归 0', () => {
    expect(toFiniteNumber(undefined)).toBe(0)
    expect(toFiniteNumber(Number.NaN)).toBe(0)
    expect(toFiniteNumber(Number.POSITIVE_INFINITY)).toBe(0)
    expect(toFiniteNumber('not-a-number')).toBe(0)
  })
})
