import { describe, expect, test } from 'bun:test'
import { formatCompactCount, normalizeCategory, uniqueCategories } from './catalog'

describe('计数压缩格式化', () => {
  test('千 / 百万档保留一位小数，不足千原样', () => {
    expect(formatCompactCount(0)).toBe('0')
    expect(formatCompactCount(999)).toBe('999')
    expect(formatCompactCount(1200)).toBe('1.2k')
    expect(formatCompactCount(1_200_000)).toBe('1.2m')
  })

  test('非法 / 负数回 0', () => {
    expect(formatCompactCount(Number.NaN)).toBe('0')
    expect(formatCompactCount(-5)).toBe('0')
  })
})

describe('分类名归一', () => {
  test('去首尾空白并折叠内部空白，空串返回 null', () => {
    expect(normalizeCategory('  video   clip  ')).toBe('video clip')
    expect(normalizeCategory('   ')).toBeNull()
  })

  test('去重排序，空分类不计', () => {
    expect(uniqueCategories(['image', ' image ', 'text', ''])).toEqual(['image', 'text'])
  })
})
