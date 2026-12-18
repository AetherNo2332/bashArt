import { describe, expect, it } from 'bun:test'
import { DEFAULT_REASONING_LEVEL, REASONING_LEVEL_OPTIONS } from './reasoning-options'

describe('reasoning-options 推理强度档位声明', () => {
  it('固定三档 low / balanced / high，顺序稳定', () => {
    expect(REASONING_LEVEL_OPTIONS.map((option) => option.value)).toEqual(['low', 'balanced', 'high'])
  })

  it('每档带唯一 i18n 文案 key，默认档为 balanced', () => {
    const keys = REASONING_LEVEL_OPTIONS.map((option) => option.labelKey)
    expect(new Set(keys).size).toBe(keys.length)
    expect(keys).toEqual(['agent.reasoning.low', 'agent.reasoning.balanced', 'agent.reasoning.high'])
    expect(REASONING_LEVEL_OPTIONS.some((option) => option.value === DEFAULT_REASONING_LEVEL)).toBe(true)
  })
})