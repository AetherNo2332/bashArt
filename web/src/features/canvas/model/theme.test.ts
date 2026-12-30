import { describe, expect, test } from 'bun:test'
import {
  EDGE_BEAM_DURATION,
  EDGE_BEAM_LAYERS,
  EDGE_BEAM_PATH_LENGTH,
  EDGE_GEOMETRY,
  toneFor,
} from './theme'
import { GRID_BASE, GRID_BLEED, GRID_OPACITY, gridStep } from './viewport'

/**
 * 基础视觉域常量锁定：逐项对照老项目源码取值，改动需显式同步老项目外观。
 * 老源：lib/canvas-theme.ts:4、components/canvas/canvas-connections.tsx:63-99/122-152、
 * components/canvas/canvas-viewport.tsx:567-593、lib/canvas/canvas-live-viewport.ts:38-50。
 */

describe('连线几何（老 canvas-theme.ts:4 / canvas-connections.tsx:63-99）', () => {
  test('主线宽 1.4 / 命中 16 / 端点 r=2.5 / opacity .8', () => {
    expect(EDGE_GEOMETRY.strokeWidth).toBe(1.4)
    expect(EDGE_GEOMETRY.hitStrokeWidth).toBe(16)
    expect(EDGE_GEOMETRY.endpointRadius).toBe(2.5)
    expect(EDGE_GEOMETRY.opacity).toBe(0.8)
    expect(EDGE_GEOMETRY.minCurvature).toBe(50)
  })
})

describe('水滴流光 BEAM_LAYERS（老 canvas-connections.tsx:122-152）', () => {
  test('两层 dash 36/20、opacity .35/.7、offset 0/-16、宽 0.6/1.4', () => {
    expect(EDGE_BEAM_LAYERS).toEqual([
      { length: 36, offset: 0, width: 0.6, opacity: 0.35 },
      { length: 20, offset: -16, width: 1.4, opacity: 0.7 },
    ])
  })

  test('归一路径长 300，动画周期 1.5s', () => {
    expect(EDGE_BEAM_PATH_LENGTH).toBe(300)
    expect(EDGE_BEAM_DURATION).toBe('1.5s')
  })

  test('dasharray 周期 `${length} ${100-length}` 恒为 100（首尾无缝）', () => {
    for (const layer of EDGE_BEAM_LAYERS) {
      expect(layer.length + (100 - layer.length)).toBe(100)
    }
  })
})

describe('网格（老 canvas-viewport.tsx:567-593 / canvas-live-viewport.ts:38-50）', () => {
  test('dots base24 / lines base32、出血 64、opacity .62/.4', () => {
    expect(GRID_BASE).toEqual({ dots: 24, lines: 32 })
    expect(GRID_BLEED).toBe(64)
    expect(GRID_OPACITY).toEqual({ dots: 0.62, lines: 0.4 })
  })

  test('间距落在 [2/3 base, 4/3 base) 并按 2 倍折叠', () => {
    expect(gridStep(1, 24)).toBe(24)
    expect(gridStep(0.5, 24)).toBe(24) // 12 -> *2
    expect(gridStep(2, 24)).toBe(24) // 48 -> /2
    for (const k of [0.05, 0.2, 0.37, 0.75, 1, 1.3, 1.9, 2]) {
      const step = gridStep(k, 32)
      expect(step).toBeGreaterThanOrEqual((32 * 2) / 3)
      expect(step).toBeLessThan((32 * 4) / 3)
    }
  })
})

describe('节点类型色带回退', () => {
  test('未知类型不猜色，回退文本色带 FALLBACK_TONE（rawType 另行标观测）', () => {
    expect(toneFor('unknown')).toBe('var(--node-tone-text)')
  })
})
