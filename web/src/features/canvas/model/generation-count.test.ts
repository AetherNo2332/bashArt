import { describe, expect, test } from 'bun:test'
import { clampGenerationCount, GENERATION_COUNT_MAX } from './generation-count'

describe('clampGenerationCount 生成张数收敛', () => {
  test('正常整数原样保留（含上限）', () => {
    expect(clampGenerationCount(1)).toBe(1)
    expect(clampGenerationCount(7)).toBe(7)
    expect(clampGenerationCount(GENERATION_COUNT_MAX)).toBe(GENERATION_COUNT_MAX)
  })

  test('非数 / 0 / 负数回落 1；小数向下取整；超上限按上限收敛', () => {
    expect(clampGenerationCount(Number.NaN)).toBe(1)
    expect(clampGenerationCount(0)).toBe(1)
    expect(clampGenerationCount(-3)).toBe(1)
    expect(clampGenerationCount(7.9)).toBe(7)
    expect(clampGenerationCount(GENERATION_COUNT_MAX + 10)).toBe(GENERATION_COUNT_MAX)
  })

  test('自定义上限：下限仍为 1，上限不合法时收敛到 1', () => {
    expect(clampGenerationCount(9, 4)).toBe(4)
    expect(clampGenerationCount(3, 0)).toBe(1)
  })
})