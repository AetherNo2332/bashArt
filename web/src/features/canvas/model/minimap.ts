import type { ViewportState } from './viewport'
import { rectContains, unionRects, type Size, type WorldRect } from './geometry'

/**
 * 小地图几何纯函数（抽取自 ui/canvas-mini-map.tsx 现状算法与常量，行为保持一致）。
 * 不感知 React / DOM：映射只做世界坐标 ↔ 小地图坐标换算。
 */

/** 小地图画布尺寸（与现状一致）。 */
export const MINIMAP_WIDTH = 240
export const MINIMAP_HEIGHT = 160
/** 包围盒四周留白比例。 */
export const BOUNDS_PADDING_RATIO = 0.1

/** 无节点、无视口时的兜底世界范围。 */
const FALLBACK_BOUNDS: WorldRect = { x: -500, y: -500, width: 1000, height: 1000 }

export interface MinimapMapping {
  toMap(wx: number, wy: number): { x: number; y: number }
  toWorld(mx: number, my: number): { x: number; y: number }
  scale: number
}

/** 视口在世界坐标下的矩形；尺寸非法或缩放非正时返回 null。 */
export function viewportWorldRect(viewport: ViewportState, size: Size): WorldRect | null {
  if (size.width <= 0 || size.height <= 0 || viewport.scale <= 0) return null
  return {
    x: -viewport.x / viewport.scale,
    y: -viewport.y / viewport.scale,
    width: size.width / viewport.scale,
    height: size.height / viewport.scale,
  }
}

function paddedBounds(bounds: WorldRect): WorldRect {
  const padX = bounds.width * BOUNDS_PADDING_RATIO
  const padY = bounds.height * BOUNDS_PADDING_RATIO
  return {
    x: bounds.x - padX,
    y: bounds.y - padY,
    width: bounds.width + padX * 2,
    height: bounds.height + padY * 2,
  }
}

/**
 * 小地图世界范围：节点包围盒 ∪ 当前视口世界矩形，四周留 10% 边距；
 * 两者都为空时回退兜底范围。
 */
export function minimapBounds(
  nodeBounds: WorldRect | null,
  currentBounds: WorldRect | null,
): WorldRect {
  const union = unionRects([nodeBounds, currentBounds].filter(
    (rect): rect is WorldRect => rect !== null,
  ))
  return union ? paddedBounds(union) : FALLBACK_BOUNDS
}

/**
 * 世界 ↔ 小地图坐标映射：等比缩放并在画布内居中。
 * `toWorld` 是 `toMap` 的严格逆映射（旧组件公式在 offset 已含 `- bounds.x * scale`
 * 的情况下又加回 `bounds.x`，非原点包围盒下定位偏移；此处已修正）。
 */
export function minimapMapping(
  bounds: WorldRect,
  width: number,
  height: number,
): MinimapMapping {
  const safeWidth = Math.max(1, bounds.width)
  const safeHeight = Math.max(1, bounds.height)
  const scale = Math.min(width / safeWidth, height / safeHeight)
  const offsetX = (width - bounds.width * scale) / 2 - bounds.x * scale
  const offsetY = (height - bounds.height * scale) / 2 - bounds.y * scale
  return {
    scale,
    toMap: (wx, wy) => ({ x: wx * scale + offsetX, y: wy * scale + offsetY }),
    toWorld: (mx, my) => ({
      x: (mx - offsetX) / scale,
      y: (my - offsetY) / scale,
    }),
  }
}

/** 视口矩形是否完全落在小地图包围盒内（贴边算命中）。 */
export function isViewportInside(bounds: WorldRect, vpRect: WorldRect): boolean {
  return rectContains(bounds, vpRect)
}
