/**
 * 面板布局纯计算：三态尺寸（compact / docked / floating）、宽度 / 高度夹取、键盘调宽增量。
 * 纯函数，不碰 DOM；视口订阅与拖拽监听归 hooks 层。几何口径对齐老项目
 * `lib/agent/agent-panel-layout.ts` 与 `agent-panel-dock.ts`。
 */

/** 视口宽度低于该值 → compact 全宽。 */
export const COMPACT_VIEWPORT = 640
/** 视口窄于该值 → 停靠自动回到浮动（保证画布至少留一半）。 */
export const DOCK_MIN_VIEWPORT = 960
/** 面板宽度达到该值，会话列表才内联；否则走抽屉。 */
export const INLINE_SIDEBAR_MIN_WIDTH = 720
/** 视口窄于该值 → 会话列表一律抽屉，不内联。 */
export const SIDEBAR_DRAWER_MAX_VIEWPORT = 1024
/** 默认停靠 / 浮动宽。 */
export const DEFAULT_PANEL_WIDTH = 420
const MIN_DOCK_WIDTH = 360
const MAX_DOCK_WIDTH = 720
const MIN_FLOAT_WIDTH = 360
const MIN_FLOAT_HEIGHT = 420
const MARGIN = 12
/** 默认浮动窗口从顶栏下方开始，不压住画布顶栏。 */
export const DEFAULT_FLOAT_TOP = 72
const KEYBOARD_STEP = 10
const KEYBOARD_STEP_SHIFT = 40

export type PanelLayoutKind = 'compact' | 'docked' | 'floating'

export interface PanelGeometry {
  kind: PanelLayoutKind
  width: number
  height: number
  /** 浮动态位置（停靠 / compact 态忽略）。 */
  left: number
  top: number
}

const clamp = (value: number, min: number, max: number) => Math.min(Math.max(value, min), max)

/** 停靠宽度夹取：[360, min(720, floor(viewportWidth / 2))]。 */
export function dockWidthBounds(viewportWidth: number): { min: number; max: number } {
  return {
    min: MIN_DOCK_WIDTH,
    max: Math.max(MIN_DOCK_WIDTH, Math.min(MAX_DOCK_WIDTH, Math.floor(viewportWidth / 2))),
  }
}

export function clampPanelWidth(width: number, viewportWidth: number): number {
  const { min, max } = dockWidthBounds(viewportWidth)
  const value = Number.isFinite(width) ? width : DEFAULT_PANEL_WIDTH
  return Math.round(clamp(value, min, max))
}

/** 默认浮动窗口几何：右侧对齐、顶栏下方、高占满可用区。 */
export function defaultFloatingRect(
  viewportWidth: number,
  viewportHeight: number,
): { left: number; top: number; width: number; height: number } {
  const width = clamp(DEFAULT_PANEL_WIDTH, MIN_FLOAT_WIDTH, Math.max(MARGIN, viewportWidth - MARGIN * 2))
  const height = clamp(viewportHeight - DEFAULT_FLOAT_TOP - MARGIN, MIN_FLOAT_HEIGHT, Math.max(MARGIN, viewportHeight - MARGIN * 2))
  return {
    width,
    height,
    left: Math.max(0, viewportWidth - width - MARGIN),
    top: DEFAULT_FLOAT_TOP,
  }
}

/** 浮动态矩形夹取：宽 / 高 / 位置均限制在视口边距内，不出现负坐标。 */
export function clampFloatingRect(
  rect: { left: number; top: number; width: number; height: number },
  viewportWidth: number,
  viewportHeight: number,
): { left: number; top: number; width: number; height: number } {
  const width = clamp(
    rect.width,
    Math.min(MIN_FLOAT_WIDTH, Math.max(1, viewportWidth - MARGIN * 2)),
    Math.max(1, viewportWidth - MARGIN * 2),
  )
  const height = clamp(
    rect.height,
    Math.min(MIN_FLOAT_HEIGHT, Math.max(1, viewportHeight - MARGIN * 2)),
    Math.max(1, viewportHeight - MARGIN * 2),
  )
  return {
    width,
    height,
    left: clamp(rect.left, MARGIN, Math.max(MARGIN, viewportWidth - width - MARGIN)),
    top: clamp(rect.top, MARGIN, Math.max(MARGIN, viewportHeight - height - MARGIN)),
  }
}

/**
 * 拖拽 / 缩放后的浮动矩形。
 * - `move`：平移；`north`：纵向改高；`west`：横向改宽；`northwest`：双向。
 */
export function changeFloatingRect(
  start: { left: number; top: number; width: number; height: number },
  gesture: 'move' | 'north' | 'west' | 'northwest',
  dx: number,
  dy: number,
  viewportWidth: number,
  viewportHeight: number,
): { left: number; top: number; width: number; height: number } {
  if (gesture === 'move') {
    return clampFloatingRect({ ...start, left: start.left + dx, top: start.top + dy }, viewportWidth, viewportHeight)
  }
  const right = start.left + start.width
  const bottom = start.top + start.height
  const left = gesture === 'north' ? start.left : clamp(start.left + dx, MARGIN, right - Math.min(MIN_FLOAT_WIDTH, start.width))
  const top = gesture === 'west' ? start.top : clamp(start.top + dy, MARGIN, bottom - Math.min(MIN_FLOAT_HEIGHT, start.height))
  return clampFloatingRect(
    { left, top, width: right - left, height: bottom - top },
    viewportWidth,
    viewportHeight,
  )
}

/** 键盘方向键调尺寸：方向 × 步长（Shift 40，否则 10）。 */
export function keyboardSizeDelta(direction: 1 | -1, shift: boolean): number {
  return direction * (shift ? KEYBOARD_STEP_SHIFT : KEYBOARD_STEP)
}

/** 方向解析：左右 → 宽（direction 右 + / 左 -），上下 → 高（下 + / 上 -）。 */
export function resolveArrowDirection(key: string): { axis: 'width' | 'height'; direction: 1 | -1 } | null {
  if (key === 'ArrowLeft') return { axis: 'width', direction: -1 }
  if (key === 'ArrowRight') return { axis: 'width', direction: 1 }
  if (key === 'ArrowUp') return { axis: 'height', direction: -1 }
  if (key === 'ArrowDown') return { axis: 'height', direction: 1 }
  return null
}

export function applyWidthDelta(current: number, delta: number, viewportWidth: number): number {
  return clampPanelWidth(current + delta, viewportWidth)
}

/** 面板布局归属：compact / docked / floating。视口 < 960 自动浮动。 */
export function resolveLayoutKind(
  viewportWidth: number,
  docking: string,
  dockMode: 'docked' | 'floating',
): PanelLayoutKind {
  if (viewportWidth < COMPACT_VIEWPORT) return 'compact'
  if (docking === 'floating' || dockMode === 'floating' || viewportWidth < DOCK_MIN_VIEWPORT) return 'floating'
  return 'docked'
}

/** 会话列表是否内联（窄视口 / 窄面板一律抽屉）。 */
export function shouldInlineSidebar(panelWidth: number, viewportWidth: number): boolean {
  return viewportWidth >= SIDEBAR_DRAWER_MAX_VIEWPORT && panelWidth >= INLINE_SIDEBAR_MIN_WIDTH
}

/** 浮动态贴边夹取（旧签名保留，按视口宽高夹位置）。 */
export function clampFloatingPosition(
  left: number,
  top: number,
  viewportWidth: number,
  viewportHeight: number,
): { left: number; top: number } {
  const rect = clampFloatingRect({ left, top, width: DEFAULT_PANEL_WIDTH, height: viewportHeight }, viewportWidth, viewportHeight)
  return { left: rect.left, top: rect.top }
}
