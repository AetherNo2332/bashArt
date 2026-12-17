import { describe, expect, test } from 'bun:test'
import {
  DEFAULT_PANEL_WIDTH,
  INLINE_SIDEBAR_MIN_WIDTH,
  SIDEBAR_DRAWER_MAX_VIEWPORT,
  changeFloatingRect,
  clampFloatingPosition,
  clampFloatingRect,
  clampPanelWidth,
  defaultFloatingRect,
  dockWidthBounds,
  keyboardSizeDelta,
  resolveArrowDirection,
  resolveLayoutKind,
  shouldInlineSidebar,
} from './layout'

describe('resolveLayoutKind', () => {
  test('视口低于紧凑阈值 → compact', () => {
    expect(resolveLayoutKind(500, 'docked', 'docked')).toBe('compact')
  })

  test('停靠配置按 dockMode；浮动配置强制 floating；窄视口自动浮动', () => {
    expect(resolveLayoutKind(800, 'floating', 'docked')).toBe('floating')
    expect(resolveLayoutKind(1200, 'docked', 'docked')).toBe('docked')
    expect(resolveLayoutKind(900, 'docked', 'docked')).toBe('floating')
    expect(resolveLayoutKind(1200, 'docked', 'floating')).toBe('floating')
  })
})

describe('停靠宽度夹取', () => {
  test('夹取在 360..min(720, 视口一半)', () => {
    expect(clampPanelWidth(100, 1200)).toBe(360)
    expect(clampPanelWidth(900, 1200)).toBe(600)
    expect(clampPanelWidth(420, 1200)).toBe(420)
    const bounds = dockWidthBounds(1200)
    expect(bounds.min).toBe(360)
    expect(bounds.max).toBe(600)
  })

  test('视口很窄时下限回落 360，不出现负宽', () => {
    expect(clampPanelWidth(420, 500)).toBe(360)
  })
})

describe('浮动矩形几何', () => {
  test('默认窗口右侧对齐、顶栏下方、高占满可用区', () => {
    const rect = defaultFloatingRect(1200, 800)
    expect(rect.width).toBe(DEFAULT_PANEL_WIDTH)
    expect(rect.top).toBe(72)
    expect(rect.left).toBe(1200 - DEFAULT_PANEL_WIDTH - 12)
    expect(rect.height).toBe(800 - 72 - 12)
  })

  test('夹取不出现负坐标与越界宽高', () => {
    const rect = clampFloatingRect({ left: -50, top: -30, width: 420, height: 560 }, 1000, 800)
    expect(rect.left).toBe(12)
    expect(rect.top).toBe(12)
    expect(rect.width).toBeLessThanOrEqual(1000 - 24)
    expect(rect.height).toBeLessThanOrEqual(800 - 24)
  })

  test('拖拽平移：夹取在视口内', () => {
    const start = defaultFloatingRect(1200, 800)
    const next = changeFloatingRect(start, 'move', 800, 400, 1200, 800)
    expect(next.left).toBeLessThanOrEqual(1200 - next.width - 12)
    expect(next.top).toBeLessThanOrEqual(800 - next.height - 12)
  })

  test('north / west 缩放：宽高不低于下限', () => {
    const start = defaultFloatingRect(1200, 800)
    const west = changeFloatingRect(start, 'west', -400, 0, 1200, 800)
    expect(west.width).toBeGreaterThanOrEqual(360)
    const north = changeFloatingRect(start, 'north', 0, -400, 1200, 800)
    expect(north.height).toBeGreaterThanOrEqual(420)
  })
})

describe('键盘增量与方向解析', () => {
  test('方向 × 步长（Shift 40，否则 10）', () => {
    expect(keyboardSizeDelta(1, false)).toBe(10)
    expect(keyboardSizeDelta(-1, true)).toBe(-40)
  })

  test('方向键解析到轴与方向', () => {
    expect(resolveArrowDirection('ArrowLeft')).toEqual({ axis: 'width', direction: -1 })
    expect(resolveArrowDirection('ArrowRight')).toEqual({ axis: 'width', direction: 1 })
    expect(resolveArrowDirection('ArrowUp')).toEqual({ axis: 'height', direction: -1 })
    expect(resolveArrowDirection('ArrowDown')).toEqual({ axis: 'height', direction: 1 })
    expect(resolveArrowDirection('Enter')).toBeNull()
  })
})

describe('侧栏内联与浮动位置夹取', () => {
  test('视口与面板宽度同时达标才内联', () => {
    expect(shouldInlineSidebar(INLINE_SIDEBAR_MIN_WIDTH, SIDEBAR_DRAWER_MAX_VIEWPORT)).toBe(true)
    expect(shouldInlineSidebar(INLINE_SIDEBAR_MIN_WIDTH - 1, SIDEBAR_DRAWER_MAX_VIEWPORT)).toBe(false)
    expect(shouldInlineSidebar(INLINE_SIDEBAR_MIN_WIDTH, SIDEBAR_DRAWER_MAX_VIEWPORT - 1)).toBe(false)
  })

  test('浮动位置夹在视口内，不出现负坐标', () => {
    const position = clampFloatingPosition(-50, -30, 1000, 800)
    expect(position.left).toBe(12)
    expect(position.top).toBe(12)
  })
})
