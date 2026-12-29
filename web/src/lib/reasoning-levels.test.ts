import { describe, expect, it } from 'bun:test'
import {
  DEFAULT_REASONING_LEVEL,
  REASONING_LEVEL_OPTIONS,
  REASONING_LEVELS,
  reasoningLevelsForModel,
  reasoningOptionsForModel,
  resolveReasoningLevel,
} from './reasoning-levels'

describe('reasoning-levels 推理强度唯一真源', () => {
  it('使用 Pi 词表（off/minimal/low/medium/high/xhigh/max），顺序稳定', () => {
    expect(REASONING_LEVELS).toEqual(['off', 'minimal', 'low', 'medium', 'high', 'xhigh', 'max'])
    expect(REASONING_LEVEL_OPTIONS.map((option) => option.value)).toEqual([...REASONING_LEVELS])
  })

  it('每档带唯一 app.reasoning.* i18n key，默认档为 off', () => {
    const keys = REASONING_LEVEL_OPTIONS.map((option) => option.labelKey)
    expect(new Set(keys).size).toBe(keys.length)
    expect(keys.every((key) => key.startsWith('app.reasoning.'))).toBe(true)
    expect(DEFAULT_REASONING_LEVEL).toBe('off')
    expect(REASONING_LEVEL_OPTIONS.some((option) => option.value === DEFAULT_REASONING_LEVEL)).toBe(true)
  })

  it('可用选项由模型 supported levels 决定，off 恒在', () => {
    expect(reasoningLevelsForModel(undefined)).toEqual(['off'])
    expect(reasoningLevelsForModel({ supported: false, levels: ['high'] })).toEqual(['off'])
    expect(reasoningLevelsForModel({ supported: true, levels: ['high', 'low'] })).toEqual(['off', 'low', 'high'])
    expect(reasoningOptionsForModel({ supported: true, levels: ['low', 'high'] }).map((o) => o.value)).toEqual([
      'off',
      'low',
      'high',
    ])
  })

  it('resolveReasoningLevel：保留合法当前值，否则回落合法 default，再否则 off', () => {
    expect(resolveReasoningLevel({ supported: true, levels: ['low', 'high'], default: 'high' }, 'low')).toBe('low')
    expect(resolveReasoningLevel({ supported: true, levels: ['low', 'high'], default: 'high' }, 'max')).toBe('high')
    expect(resolveReasoningLevel({ supported: true, levels: ['low'], default: 'high' }, 'max')).toBe('off')
    expect(resolveReasoningLevel(undefined, 'high')).toBe('off')
  })
})
