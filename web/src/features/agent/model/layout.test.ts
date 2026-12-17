import { describe, expect, test } from 'bun:test'
import {
  INLINE_SIDEBAR_MIN_WIDTH,
  clampFloatingPosition,
  clampPanelWidth,
  keyboardWidthDelta,
  applyWidthDelta,
  resolveLayoutKind,
  shouldInlineSidebar,
} from './layout'

describe('resolveLayoutKind', () => {
  test('视口低于紧凑阈值 → compact', () => {
    expect(resolveLayoutKind(500, 'docked')).toBe('compact')
  })

  test('停靠配置按 dockMode；浮动配置强制 floating', () => {
    expect(resolveLayoutKind(800, 'floating')).toBe('floating')
    expect(resolveLayoutKind(800, 'docked')).toBe('docked')
  })
})

describe('宽度夹取与键盘增量', () => {
  test('夹取在 320..640 区间', () => {
    expect(clampPanelWidth(100)).toBe(320)
    expect(clampPanelWidth(900)).toBe(640)
    expect(clampPanelWidth(420)).toBe(420)
  })

  test('键盘增量：方向 × 步长（Shift 40，否则 10）', () => {
    expect(keyboardWidthDelta(1, false)).toBe(10)
    expect(keyboardWidthDelta(-1, true)).toBe(-40)
    expect(applyWidthDelta(420, keyboardWidthDelta(1, false))).toBe(430)
  })
})

describe('侧栏内联与浮动位置夹取', () => {
  test('宽度达到内联阈值才内联', () => {
    expect(shouldInlineSidebar(INLINE_SIDEBAR_MIN_WIDTH)).toBe(true)
    expect(shouldInlineSidebar(INLINE_SIDEBAR_MIN_WIDTH - 1)).toBe(false)
  })

  test('浮动位置夹在视口内，不出现负坐标', () => {
    const position = clampFloatingPosition(-50, -30, 1000, 800)
    expect(position.left).toBe(0)
    expect(position.top).toBe(0)
  })
})
