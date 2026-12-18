import type { CanvasNode } from './types'

/**
 * 纯几何：世界坐标 <-> 屏幕坐标、矩形并集与相交、节点包围盒。
 * 不做任何 React / DOM 读写，视口 hook、框选、小地图、对齐线共用同一套换算。
 */

export interface Size {
  width: number
  height: number
}

export interface WorldRect {
  x: number
  y: number
  width: number
  height: number
}

export interface ScreenOrigin {
  left: number
  top: number
}

export function screenToWorld(
  viewport: { x: number; y: number; scale: number },
  origin: ScreenOrigin,
  point: { clientX: number; clientY: number },
): { x: number; y: number } {
  return {
    x: (point.clientX - origin.left - viewport.x) / viewport.scale,
    y: (point.clientY - origin.top - viewport.y) / viewport.scale,
  }
}

export function worldToScreen(
  viewport: { x: number; y: number; scale: number },
  origin: ScreenOrigin,
  point: { x: number; y: number },
): { x: number; y: number } {
  return {
    x: point.x * viewport.scale + viewport.x + origin.left,
    y: point.y * viewport.scale + viewport.y + origin.top,
  }
}

/** 两点的规范化矩形（拖动方向无关）。 */
export function rectFromPoints(
  a: { x: number; y: number },
  b: { x: number; y: number },
): WorldRect {
  return {
    x: Math.min(a.x, b.x),
    y: Math.min(a.y, b.y),
    width: Math.abs(a.x - b.x),
    height: Math.abs(a.y - b.y),
  }
}

/** 节点包围盒：几何字段缺失时按 0 处理，宽度/高度缺失按 1 处理（不为 UI 猜默认尺寸）。 */
export function nodeRect(node: CanvasNode): WorldRect {
  const width = Number(node.fields['width'] ?? 0)
  const height = Number(node.fields['height'] ?? 0)
  return {
    x: Number(node.fields['x'] ?? 0),
    y: Number(node.fields['y'] ?? 0),
    width: Number.isFinite(width) && width > 0 ? width : 1,
    height: Number.isFinite(height) && height > 0 ? height : 1,
  }
}

/**
 * 节点**渲染**几何（与 `nodeRect` 的"存储几何"是两个量，不要混用）：
 * - 结构字段缺失时退回该类型的声明默认尺寸（节点壳画多大，这里就是多大）；
 * - 手势期优先用缩放预览，其次叠加拖拽偏移——节点壳与浮动面板都从这里取，
 *   面板因此能在拖动/缩放过程中贴着节点走，而不是只在提交后跳到新位置。
 */
export function renderedRect(
  node: CanvasNode,
  fallback: Size,
  offset?: { dx: number; dy: number },
  preview?: WorldRect | null,
): WorldRect {
  if (preview) return preview
  const stored = nodeRect(node)
  const width = Number(node.fields['width']) > 0 ? stored.width : fallback.width
  const height = Number(node.fields['height']) > 0 ? stored.height : fallback.height
  return {
    x: stored.x + (offset?.dx ?? 0),
    y: stored.y + (offset?.dy ?? 0),
    width,
    height,
  }
}

export function unionRects(rects: readonly WorldRect[]): WorldRect | null {
  if (rects.length === 0) return null
  let minX = Number.POSITIVE_INFINITY
  let minY = Number.POSITIVE_INFINITY
  let maxX = Number.NEGATIVE_INFINITY
  let maxY = Number.NEGATIVE_INFINITY
  for (const rect of rects) {
    minX = Math.min(minX, rect.x)
    minY = Math.min(minY, rect.y)
    maxX = Math.max(maxX, rect.x + rect.width)
    maxY = Math.max(maxY, rect.y + rect.height)
  }
  return { x: minX, y: minY, width: maxX - minX, height: maxY - minY }
}

export function boundsOfNodes(nodes: readonly CanvasNode[]): WorldRect | null {
  return unionRects(nodes.map(nodeRect))
}

export function boundsOfNodesById(
  nodes: readonly CanvasNode[],
  ids: readonly string[],
): WorldRect | null {
  const wanted = new Set(ids)
  return unionRects(nodes.filter((node) => wanted.has(node.id)).map(nodeRect))
}

/** 框选 contain：节点四边完全落在矩形内才算选中（贴边算命中）。 */
export function rectContains(outer: WorldRect, inner: WorldRect): boolean {
  return (
    inner.x >= outer.x &&
    inner.y >= outer.y &&
    inner.x + inner.width <= outer.x + outer.width &&
    inner.y + inner.height <= outer.y + outer.height
  )
}

export function nodeIdsWithin(
  nodes: readonly CanvasNode[],
  rect: WorldRect,
): string[] {
  return nodes.filter((node) => rectContains(rect, nodeRect(node))).map((node) => node.id)
}

/**
 * 框选 intersect：矩形与节点严格相交（四边均为严格不等号，仅贴边不算命中）。
 * 左拖（currentX < startX）走这一支，口径对齐老 canvas-selection.ts。
 */
export function rectIntersects(a: WorldRect, b: WorldRect): boolean {
  return (
    b.x + b.width > a.x &&
    b.x < a.x + a.width &&
    b.y + b.height > a.y &&
    b.y < a.y + a.height
  )
}

/** 框选 intersect 命中：与框严格相交的节点 id。 */
export function nodeIdsIntersect(
  nodes: readonly CanvasNode[],
  rect: WorldRect,
): string[] {
  return nodes.filter((node) => rectIntersects(rect, nodeRect(node))).map((node) => node.id)
}