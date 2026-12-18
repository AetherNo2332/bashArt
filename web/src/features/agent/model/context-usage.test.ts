import { describe, expect, test } from 'bun:test'
import {
  baseModelRequirements,
  contextPhase,
  contextRingDeg,
  emptyContextUsage,
  formatTokenCount,
  ratioOf,
} from './context-usage'
import type { AgentContextUsage } from './types'

function usage(overrides: Partial<AgentContextUsage> = {}): AgentContextUsage {
  return {
    measured: true,
    used: 600,
    budget: 1000,
    remaining: 400,
    cacheHitRatio: 0.3,
    breakdown: [],
    ...overrides,
  }
}

describe('ratioOf / contextRingDeg', () => {
  test('预算为 0 时比例为 0，角度为 0', () => {
    expect(ratioOf(usage({ budget: 0, used: 500 }))).toBe(0)
    expect(contextRingDeg(0)).toBe(0)
  })

  test('比例夹取在 0..1，角度按 360 折算并四舍五入', () => {
    expect(ratioOf(usage({ used: 1200, budget: 1000 }))).toBe(1)
    expect(contextRingDeg(0.25)).toBe(90)
    expect(contextRingDeg(0.999)).toBe(360)
  })
})

describe('contextPhase 七档相位', () => {
  test('未测量 → idle；无预算 → unknown', () => {
    expect(contextPhase(usage({ measured: false }))).toBe('idle')
    expect(contextPhase(usage({ budget: 0, used: 0 }))).toBe('unknown')
  })

  test('按比例分档：ok / watch / compress / compacting / stale', () => {
    expect(contextPhase(usage({ used: 400, budget: 1000 }))).toBe('ok')
    expect(contextPhase(usage({ used: 700, budget: 1000 }))).toBe('watch')
    expect(contextPhase(usage({ used: 850, budget: 1000 }))).toBe('compress')
    expect(contextPhase(usage({ used: 960, budget: 1000 }))).toBe('compacting')
    expect(contextPhase(usage({ used: 1000, budget: 1000 }))).toBe('stale')
  })
})

describe('formatTokenCount', () => {
  test('≥1M 折 M，≥1K 折 K，否则原样', () => {
    expect(formatTokenCount(999)).toBe('999')
    expect(formatTokenCount(1_500)).toBe('1.5K')
    expect(formatTokenCount(2_400_000)).toBe('2.4M')
  })

  test('非有限值回退 0，忽略负值', () => {
    expect(formatTokenCount(Number.NaN)).toBe('0')
    expect(formatTokenCount(-800)).toBe('800')
  })
})

describe('emptyContextUsage / baseModelRequirements', () => {
  test('空态未测量、计数为 0', () => {
    const empty = emptyContextUsage()
    expect(empty.measured).toBe(false)
    expect(empty.used).toBe(0)
    expect(empty.budget).toBe(0)
  })

  test('基础需求：文本对话，不强制工具调用 / 视觉', () => {
    expect(baseModelRequirements()).toEqual({
      text: true,
      toolCalling: false,
      streamOutput: true,
      vision: false,
    })
  })
})
