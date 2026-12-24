import { describe, expect, it } from 'bun:test'
import {
  DEFAULT_REASONING_LEVEL,
  REASONING_LEVEL_OPTIONS,
  reasoningLevelsForModel,
  reasoningOptionsForModel,
} from './reasoning-options'

describe('reasoning-options 推理强度档位声明', () => {
  it('使用 Pi 词表（off/minimal/low/medium/high/xhigh/max），顺序稳定', () => {
    expect(REASONING_LEVEL_OPTIONS.map((option) => option.value)).toEqual([
      'off',
      'minimal',
      'low',
      'medium',
      'high',
      'xhigh',
      'max',
    ])
  })

  it('每档带唯一 i18n 文案 key，默认档为 off', () => {
    const keys = REASONING_LEVEL_OPTIONS.map((option) => option.labelKey)
    expect(new Set(keys).size).toBe(keys.length)
    expect(DEFAULT_REASONING_LEVEL).toBe('off')
    expect(REASONING_LEVEL_OPTIONS.some((option) => option.value === DEFAULT_REASONING_LEVEL)).toBe(true)
  })

  it('可用选项由模型 supported levels 决定，off 恒在', () => {
    expect(reasoningLevelsForModel(undefined)).toEqual(['off'])
    expect(reasoningLevelsForModel({ supported: false, levels: [] })).toEqual(['off'])
    expect(reasoningLevelsForModel({ supported: true, levels: ['low', 'high'] })).toEqual(['off', 'low', 'high'])
    expect(reasoningOptionsForModel({ supported: true, levels: ['low', 'high'] }).map((o) => o.value)).toEqual([
      'off',
      'low',
      'high',
    ])
  })
})
