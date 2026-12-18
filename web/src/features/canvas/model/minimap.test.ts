import { describe, expect, test } from 'bun:test'
import type { ViewportState } from './viewport'
import type { WorldRect } from './geometry'
import {
  isViewportInside,
  minimapBounds,
  minimapMapping,
  viewportWorldRect,
} from './minimap'

const VIEWPORT: ViewportState = { x: 100, y: 80, scale: 1 }

describe('viewportWorldRect', () => {
  test('正常视口：世界矩形由屏幕尺寸 / 缩放换算', () => {
    expect(viewportWorldRect(VIEWPORT, { width: 800, height: 600 })).toEqual({
      x: -100,
      y: -80,
      width: 800,
      height: 600,
    })
  })

  test('尺寸为 0 / 缩放非正：返回 null', () => {
    expect(viewportWorldRect(VIEWPORT, { width: 0, height: 600 })).toBeNull()
    expect(viewportWorldRect(VIEWPORT, { width: 800, height: 0 })).toBeNull()
    expect(viewportWorldRect({ x: 0, y: 0, scale: 0 }, { width: 800, height: 600 })).toBeNull()
    expect(viewportWorldRect({ x: 0, y: 0, scale: -1 }, { width: 800, height: 600 })).toBeNull()
  })

  test('缩放大于 1：世界矩形相应缩小', () => {
    const rect = viewportWorldRect({ x: 0, y: 0, scale: 2 }, { width: 400, height: 200 })
    expect(rect?.width).toBe(200)
    expect(rect?.height).toBe(100)
    expect(rect?.x).toBeCloseTo(0, 10)
    expect(rect?.y).toBeCloseTo(0, 10)
  })
})

describe('minimapBounds', () => {
  test('节点包围盒 ∪ 视口矩形，四周留 10% 边距', () => {
    const nodeBounds: WorldRect = { x: 0, y: 0, width: 100, height: 100 }
    const currentBounds: WorldRect = { x: 200, y: 200, width: 50, height: 50 }
    // 并集 { x: 0, y: 0, width: 250, height: 250 }，padding 25
    expect(minimapBounds(nodeBounds, currentBounds)).toEqual({
      x: -25,
      y: -25,
      width: 300,
      height: 300,
    })
  })

  test('两者都为空：回退兜底范围', () => {
    expect(minimapBounds(null, null)).toEqual({ x: -500, y: -500, width: 1000, height: 1000 })
  })

  test('只有节点包围盒：按其自身留边距', () => {
    expect(minimapBounds({ x: 100, y: 100, width: 200, height: 200 }, null)).toEqual({
      x: 80,
      y: 80,
      width: 240,
      height: 240,
    })
  })
})

describe('minimapMapping 往返', () => {
  test('原点包围盒：toMap → toWorld 往返还原世界坐标', () => {
    const bounds: WorldRect = { x: 0, y: 0, width: 300, height: 300 }
    const mapping = minimapMapping(bounds, 240, 160)
    expect(mapping.scale).toBe(Math.min(240 / 300, 160 / 300))
    for (const point of [
      { wx: 0, wy: 0 },
      { wx: 100, wy: 50 },
      { wx: 300, wy: 300 },
    ]) {
      const mapped = mapping.toMap(point.wx, point.wy)
      const back = mapping.toWorld(mapped.x, mapped.y)
      expect(back.x).toBeCloseTo(point.wx, 10)
      expect(back.y).toBeCloseTo(point.wy, 10)
    }
  })

  test('非原点包围盒：toMap → toWorld 往返还原世界坐标（严格逆映射）', () => {
    const bounds: WorldRect = { x: -25, y: -25, width: 300, height: 300 }
    const mapping = minimapMapping(bounds, 240, 160)
    expect(mapping.scale).toBeCloseTo(8 / 15, 10)
    for (const point of [
      { wx: -25, wy: -25 },
      { wx: 100, wy: 100 },
      { wx: 275, wy: 275 },
    ]) {
      const mapped = mapping.toMap(point.wx, point.wy)
      const back = mapping.toWorld(mapped.x, mapped.y)
      expect(back.x).toBeCloseTo(point.wx, 10)
      expect(back.y).toBeCloseTo(point.wy, 10)
    }
  })

  test('非原点包围盒：toWorld 不再重复加回 bounds 原点（旧公式回归）', () => {
    const bounds: WorldRect = { x: 120, y: 60, width: 200, height: 200 }
    const mapping = minimapMapping(bounds, 240, 160)
    // 包围盒左上角映射到画布内居中位置，逆映射必须回到 bounds 原点。
    const mapped = mapping.toMap(bounds.x, bounds.y)
    const back = mapping.toWorld(mapped.x, mapped.y)
    expect(back.x).toBeCloseTo(bounds.x, 10)
    expect(back.y).toBeCloseTo(bounds.y, 10)
  })

  test('退化包围盒（宽/高为 0）：不除零、不产生 NaN', () => {
    const mapping = minimapMapping({ x: 0, y: 0, width: 0, height: 0 }, 240, 160)
    expect(Number.isFinite(mapping.scale)).toBe(true)
    const mapped = mapping.toMap(10, 10)
    expect(Number.isFinite(mapped.x)).toBe(true)
    expect(Number.isFinite(mapped.y)).toBe(true)
  })
})

describe('isViewportInside', () => {
  test('视口矩形完全落在包围盒内 → true（贴边算命中）', () => {
    const bounds: WorldRect = { x: 0, y: 0, width: 400, height: 400 }
    expect(isViewportInside(bounds, { x: 50, y: 50, width: 100, height: 100 })).toBe(true)
    expect(isViewportInside(bounds, { x: 0, y: 0, width: 400, height: 400 })).toBe(true)
  })

  test('视口矩形越出包围盒 → false', () => {
    const bounds: WorldRect = { x: 0, y: 0, width: 400, height: 400 }
    expect(isViewportInside(bounds, { x: 350, y: 50, width: 100, height: 100 })).toBe(false)
    expect(isViewportInside(bounds, { x: -10, y: 50, width: 100, height: 100 })).toBe(false)
  })
})
