/**
 * 浮动节点面板的几何：宽度派生、落位都是纯函数，组件只负责把结果拍上去。
 *
 * 口径（老 composer，`canvas-overlay-layout.ts:110-124`）：
 * - 宽度 = `clamp(round(节点屏宽 × 1.5), 680, 920)`；节点屏宽 = 世界宽 × 视口缩放 k。
 *   窄视口退化为 `视口宽 − 2×GAP`，任何情况不横向越界、不出横向滚动。
 * - 落位 = 节点**下方居中**（水平中心对节点中心），下方放不下且上方放得下时翻到上方；
 *   两侧与上下都夹在视口内。老项目没有"贴节点右上角"这回事。
 *
 * **宽度只有一个来源**：本文件的常量与 `panelWidthFor`。组件把返回值同时用于
 * `style.width` 与落位夹取，CSS 里不再写第二份 `clamp()`。
 */

/** 面板与视口边缘的间距（老 `canvasOverlayBounds` 的 12px 内缩，本项目取 16）。 */
export const PANEL_GAP = 16

/** 面板与节点之间的垂直间距（老 `placeCanvasNodePanel` 的 10px）。 */
export const PANEL_NODE_GAP = 10

/** 面板宽度下限 / 上限（老 composer 口径）。 */
export const PANEL_WIDTH_MIN = 680
export const PANEL_WIDTH_MAX = 920

/** 节点屏宽到面板宽度的放大系数（老 composer 取 1.5）。 */
export const PANEL_WIDTH_SCALE_FACTOR = 1.5

/** 面板最大高度相对容器高度的内缩量（老 composer `calc(100% - 84px)` 的 84）。 */
export const PANEL_MAX_BLOCK_INSET = 84

export interface PanelSize {
  width: number
  height: number
}

export interface PanelViewport {
  width: number
  height: number
}

/** 绑定节点在容器内的屏幕矩形（含拖拽偏移 / 缩放预览后的实时值）。 */
export interface PanelAnchorRect {
  x: number
  y: number
  width: number
  height: number
}

/**
 * 面板宽度：随节点屏宽（世界宽 × 缩放）联动，再夹到 680–920；
 * 窄视口下继续收窄到 `视口宽 − 2×GAP`，保证不越界。
 */
export function panelWidthFor(input: {
  /** 节点屏幕宽度 = 世界宽 × 视口缩放 k。 */
  nodeScreenWidth: number
  viewportWidth: number
}): number {
  const preferred = Math.round(input.nodeScreenWidth * PANEL_WIDTH_SCALE_FACTOR)
  const bounded = Math.min(PANEL_WIDTH_MAX, Math.max(PANEL_WIDTH_MIN, preferred))
  const viewportCeiling = input.viewportWidth - PANEL_GAP * 2
  return Math.max(1, Math.min(bounded, viewportCeiling))
}

export type PanelPlacement = 'above' | 'below'

/**
 * 面板落位：节点下方居中，下方放不下且上方放得下时翻到上方，最后整体夹进视口。
 * `anchor` 为 null（节点还没量到）时落右下默认位。
 */
export function placePanel(input: {
  anchor: PanelAnchorRect | null
  size: PanelSize
  viewport: PanelViewport
}): { left: number; top: number; placement: PanelPlacement } {
  const { anchor, size, viewport } = input
  const maxLeft = Math.max(PANEL_GAP, viewport.width - size.width - PANEL_GAP)
  const maxTop = Math.max(PANEL_GAP, viewport.height - size.height - PANEL_GAP)
  if (anchor === null) return { left: maxLeft, top: maxTop, placement: 'below' }

  const center = anchor.x + anchor.width / 2
  const below = anchor.y + anchor.height + PANEL_NODE_GAP
  const above = anchor.y - size.height - PANEL_NODE_GAP
  const placement: PanelPlacement =
    below + size.height > viewport.height - PANEL_GAP && above >= PANEL_GAP ? 'above' : 'below'

  return {
    left: Math.min(Math.max(center - size.width / 2, PANEL_GAP), maxLeft),
    top: Math.min(Math.max(placement === 'above' ? above : below, PANEL_GAP), maxTop),
    placement,
  }
}