import { describe, expect, test } from 'bun:test'
import {
  baseModelRequirements,
  CONTEXT_PHASE_KEYS,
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
    source: 'provider',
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

describe('contextPhase 相位与信号来源', () => {
  test('未测量 → idle；无预算 → unknown', () => {
    expect(contextPhase(usage({ measured: false }))).toBe('idle')
    expect(contextPhase(usage({ budget: 0, used: 0 }))).toBe('unknown')
  })

  test('provider 实测按比例分档：ok / watch / compress（接近上限）/ stale，不推导 compacting', () => {
    expect(contextPhase(usage({ used: 400, budget: 1000 }))).toBe('ok')
    expect(contextPhase(usage({ used: 700, budget: 1000 }))).toBe('watch')
    expect(contextPhase(usage({ used: 800, budget: 1000 }))).toBe('compress')
    expect(contextPhase(usage({ used: 850, budget: 1000 }))).toBe('compress')
    expect(contextPhase(usage({ used: 960, budget: 1000 }))).toBe('compress')
    expect(contextPhase(usage({ used: 999, budget: 1000 }))).toBe('compress')
    expect(contextPhase(usage({ used: 1000, budget: 1000 }))).toBe('stale')
    expect(contextPhase(usage({ used: 1200, budget: 1000 }))).toBe('stale')
  })

  test('估算读数 → estimated 且优先于比例分档；未带 source 的旧读数同样按估算展示', () => {
    expect(contextPhase(usage({ source: 'estimate', used: 400 }))).toBe('estimated')
    expect(contextPhase(usage({ source: 'estimate', used: 960 }))).toBe('estimated')
    expect(contextPhase(usage({ source: 'estimate', used: 1200 }))).toBe('estimated')
    expect(contextPhase(usage({ source: undefined, used: 960 }))).toBe('estimated')
  })

  test('新 provider 实测到达后自动退出估算态', () => {
    const estimate = usage({
      source: 'estimate',
      used: 23_185,
      budget: 96_000,
      remaining: 72_815,
      cacheHitRatio: null,
    })
    expect(contextPhase(estimate)).toBe('estimated')
    const measured = usage({
      source: 'provider',
      used: 57_348,
      budget: 96_000,
      remaining: 38_652,
      cacheHitRatio: null,
    })
    expect(contextPhase(measured)).toBe('ok')
  })

  test('只有真实运行状态 compacting=true 才返回 compacting，比例再高也不推导', () => {
    expect(contextPhase(usage({ used: 960, budget: 1000 }))).toBe('compress')
    expect(contextPhase(usage({ used: 1000, budget: 1000 }))).toBe('stale')
    expect(contextPhase(usage({ used: 960, budget: 1000 }), { compacting: true })).toBe('compacting')
    expect(contextPhase(usage({ used: 200, budget: 1000 }), { compacting: true })).toBe('compacting')
    // 真实运行状态优先于估算来源：压缩进行中不能仍显示“等待下一次实测”。
    expect(contextPhase(usage({ source: 'estimate', used: 960 }), { compacting: true })).toBe('compacting')
    // 未测量 / 无预算仍走更早的前置条件。
    expect(contextPhase(usage({ measured: false }), { compacting: true })).toBe('idle')
    expect(contextPhase(usage({ budget: 0 }), { compacting: true })).toBe('unknown')
  })

  test('相位文案 key 覆盖全部相位（含 estimated）', () => {
    expect(Object.keys(CONTEXT_PHASE_KEYS).sort()).toEqual([
      'compacting',
      'compress',
      'estimated',
      'idle',
      'ok',
      'stale',
      'unknown',
      'watch',
    ])
    expect(CONTEXT_PHASE_KEYS.estimated).toBe('agent.ring.phase.estimated')
    expect(CONTEXT_PHASE_KEYS.compress).toBe('agent.ring.phase.compress')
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
    expect(baseModelRequirements()).toEqual({ text: true })
  })
})
