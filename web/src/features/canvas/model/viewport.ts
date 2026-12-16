import type { Size, WorldRect } from './geometry'

/**
 * 视口规则（唯一常量源）：缩放夹取、滚轮公式、网格折叠、适配留白。
 * 全部照 `docs/build/recon/old-canvas-frontend-recon-2026-12-14.md` §4 的事实取值，
 * 组件与 hook 只从这里读，不各写一份数字。
 */

export interface ViewportState {
  x: number
  y: number
  scale: number
}

/** 夹取区间 0.05–2（旧视口 `clampScale`）。 */
export const VIEWPORT_MIN_SCALE = 0.05
export const VIEWPORT_MAX_SCALE = 2

/** 滚轮缩放：`Math.pow(1.1, -deltaY / delta)`；ctrl/meta 视为 pinch（delta 24）。 */
export const ZOOM_RATIO = 1.1
export const WHEEL_ZOOM_DELTA = 72
export const TRACKPAD_PINCH_ZOOM_DELTA = 24

/** 缩放按钮步进 0.1（旧控制器口径）。 */
export const ZOOM_BUTTON_STEP = 0.1

/** 适配内容：padding 88、max 1；适配选中：max 1.25。 */
export const FIT_PADDING = 88
export const FIT_MAX_SCALE = 1
export const FIT_SELECTION_MAX_SCALE = 1.25

/** 三网格：dots 24 / lines 32，出血 64，opacity .62 / .4。 */
export const GRID_BASE = { dots: 24, lines: 32 } as const
export const GRID_BLEED = 64
export const GRID_OPACITY = { dots: 0.62, lines: 0.4 } as const

/** 框选拖动阈值 4/k；对齐吸附 7 世界坐标。 */
export const MARQUEE_DRAG_THRESHOLD = 4
export const ALIGN_SNAP_THRESHOLD = 7

/** `scale < 0.35` 隐藏外置标题栏。 */
export const NODE_HEADER_MIN_SCALE = 0.35

export type GridMode = 'dots' | 'lines' | 'blank'

export function clampScale(scale: number): number {
  if (!Number.isFinite(scale)) return 1
  return Math.min(VIEWPORT_MAX_SCALE, Math.max(VIEWPORT_MIN_SCALE, scale))
}

/** 滚轮增量 → 缩放因子（非 pinch 也缩放：滚轮即缩放，平移靠空格/中键）。 */
export function zoomFactorFromWheel(deltaY: number, pinch: boolean): number {
  const delta = pinch ? TRACKPAD_PINCH_ZOOM_DELTA : WHEEL_ZOOM_DELTA
  return Math.pow(ZOOM_RATIO, -deltaY / delta)
}

/**
 * 以指针为锚缩放：指针下的世界点保持不动。
 * `origin` 是视口容器的屏幕原点（`getBoundingClientRect`）。
 */
export function zoomAtPoint(
  current: ViewportState,
  origin: { left: number; top: number },
  point: { clientX: number; clientY: number },
  factor: number,
): ViewportState {
  const scale = clampScale(current.scale * factor)
  if (scale === current.scale) return current
  const localX = point.clientX - origin.left
  const localY = point.clientY - origin.top
  const worldX = (localX - current.x) / current.scale
  const worldY = (localY - current.y) / current.scale
  return { scale, x: localX - worldX * scale, y: localY - worldY * scale }
}

/** 按钮缩放：按 0.1 步进并夹取，锚点默认视口中心。 */
export function stepScale(scale: number, direction: 1 | -1): number {
  const next = scale + direction * ZOOM_BUTTON_STEP
  return clampScale(Math.round(next * 100) / 100)
}

/** 网格屏幕间距：把 `base * scale` 折叠进 `[2/3 base, 4/3 base)`，避免缩放后网格过密或过疏。 */
export function gridStep(scale: number, base: number): number {
  const safe = scale <= 0 ? 1 : scale
  let step = base * safe
  while (step < (base * 2) / 3) step *= 2
  while (step >= (base * 4) / 3) step /= 2
  return step
}

/** 网格背景的尺寸与偏移（CSS 渐变绘制，不做 canvas）。 */
export function gridMetrics(
  viewport: ViewportState,
  base: number,
): { step: number; offsetX: number; offsetY: number } {
  const step = gridStep(viewport.scale, base)
  const mod = (value: number) => ((value % step) + step) % step
  return { step, offsetX: mod(viewport.x), offsetY: mod(viewport.y) }
}

/** 适配一个世界矩形到容器尺寸；返回 null 表示没有可适配内容。 */
export function fitToBounds(bounds: WorldRect | null, size: Size, maxScale: number): ViewportState | null {
  if (!bounds || size.width <= 0 || size.height <= 0) return null
  const usableWidth = Math.max(1, size.width - FIT_PADDING * 2)
  const usableHeight = Math.max(1, size.height - FIT_PADDING * 2)
  const width = Math.max(1, bounds.width)
  const height = Math.max(1, bounds.height)
  const scale = clampScale(Math.min(usableWidth / width, usableHeight / height, maxScale))
  return {
    scale,
    x: (size.width - width * scale) / 2 - bounds.x * scale,
    y: (size.height - height * scale) / 2 - bounds.y * scale,
  }
}

/** 1:1 时的居中：世界原点落在容器中心。 */
export function centeredViewport(size: Size): ViewportState {
  return { scale: 1, x: size.width / 2, y: size.height / 2 }
}