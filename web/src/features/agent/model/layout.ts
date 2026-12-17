/**
 * 面板布局纯计算：三态尺寸（compact / docked / floating）、宽度夹取、键盘调宽增量。
 * 纯函数，不碰 DOM；视口订阅与拖拽监听归 hooks 层。
 */

/** 视口宽度低于该值 → compact 全宽。 */
export const COMPACT_VIEWPORT = 640
/** 面板宽度达到该值，会话列表才内联；否则走抽屉。 */
export const INLINE_SIDEBAR_MIN_WIDTH = 720
/** 默认停靠宽。 */
export const DEFAULT_DOCK_WIDTH = 420
const MIN_DOCK_WIDTH = 320
const MAX_DOCK_WIDTH = 640
const KEYBOARD_STEP = 10
const KEYBOARD_STEP_SHIFT = 40

export type PanelLayoutKind = 'compact' | 'docked' | 'floating'

export interface PanelGeometry {
  kind: PanelLayoutKind
  width: number
  /** 浮动态位置（停靠态忽略）。 */
  left: number
  top: number
}

export function resolveLayoutKind(viewportWidth: number, docking: string): PanelLayoutKind {
  if (viewportWidth < COMPACT_VIEWPORT) return 'compact'
  if (docking === 'floating') return 'floating'
  return 'docked'
}

export function clampPanelWidth(width: number): number {
  return Math.min(MAX_DOCK_WIDTH, Math.max(MIN_DOCK_WIDTH, width))
}

/** 键盘方向键调宽：方向向右 / 加宽 +，向左 / 减宽 -；Shift 增量 40，否则 10。 */
export function keyboardWidthDelta(direction: 1 | -1, shift: boolean): number {
  return direction * (shift ? KEYBOARD_STEP_SHIFT : KEYBOARD_STEP)
}

export function applyWidthDelta(current: number, delta: number): number {
  return clampPanelWidth(current + delta)
}

/** 会话列表是否内联（窄屏 / 窄面板一律抽屉）。 */
export function shouldInlineSidebar(width: number): boolean {
  return width >= INLINE_SIDEBAR_MIN_WIDTH
}

/** 浮动态贴边夹取（视口宽高由调用方传入）。 */
export function clampFloatingPosition(left: number, top: number, viewportWidth: number, viewportHeight: number): { left: number; top: number } {
  const width = DEFAULT_DOCK_WIDTH
  const height = Math.min(viewportHeight, 560)
  return {
    left: Math.min(Math.max(0, left), Math.max(0, viewportWidth - width)),
    top: Math.min(Math.max(0, top), Math.max(0, viewportHeight - height)),
  }
}
