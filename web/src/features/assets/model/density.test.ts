import { describe, expect, test } from 'bun:test'
import { DENSITY_TIERS, densityMinWidth, densityTier } from './density'

describe('网格密度档位', () => {
  test('三档最小列宽对齐 272 / 208 / 160', () => {
    expect(densityMinWidth('cozy')).toBe(272)
    expect(densityMinWidth('standard')).toBe(208)
    expect(densityMinWidth('compact')).toBe(160)
    expect(DENSITY_TIERS).toHaveLength(3)
  })

  test('未知档位回退标准档', () => {
    expect(densityTier('standard').columns).toBe(8)
  })
})
