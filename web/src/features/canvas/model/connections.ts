import type { DisplayEdge } from './selectors'
import { nodeRect, type WorldRect } from './geometry'
import { EDGE_GEOMETRY } from './theme'
import { VIEWPORT_MIN_SCALE } from './viewport'
import type { CanvasNode } from './types'

/**
 * 连线几何纯函数（无 React / DOM / IO）。
 *
 * 公式照抄老项目 `web/src/components/canvas/canvas-connections.tsx`：
 * - 端口锚点恒取边垂直中心（普通节点不按指针落点散开端口，见老 :188-199）；
 * - 三次贝塞尔 `curvature = max(|dx| * 0.5, 50)`；
 * - 草稿线自由端跟随指针，控制点偏移取 `distance * 0.5`。
 *
 * 常量来源与对照表见 W3 交付报告。
 */

export interface Point {
  x: number
  y: number
}

/** source = 右轨（出），target = 左轨（入）。 */
export type PortSide = 'source' | 'target'

export type Rect = WorldRect

/** 端口命中区：80 屏幕像素，与缩放无关（老 canvas-node.tsx:909）。 */
export const PORT_RAIL_SIZE = 80

/** 内部加号圆：`Math.max(20, 8 / k)`，k 下限 0.05（老 canvas-node.tsx:908-912）。 */
export const PORT_HANDLE_MIN_SIZE = 20
export const PORT_HANDLE_SCALE_FACTOR = 8

/** 吸附半径：56 屏幕像素（112px 屏幕直径，老 controller:57-60）。 */
export const SNAP_RADIUS_SCREEN = 56

/** 连线层 retain 出血：144/k 世界坐标（老 render-model.ts:147-154）。 */
export const EDGE_RETAIN_PADDING_PX = 144

/** 标签锚点相对贝塞尔中点的世界坐标上移量（老 connections.tsx:49-53 的 `y - 4`）。 */
const LABEL_Y_OFFSET = 4

/** 端口锚点：source 取右中，target 取左中；Y 恒为边垂直中心。 */
export function portAnchor(rect: Rect, side: PortSide): Point {
  const y = rect.y + rect.height / 2
  return side === 'source' ? { x: rect.x + rect.width, y } : { x: rect.x, y }
}

export interface EdgeGeometry {
  pathD: string
  start: Point
  end: Point
  /** 控制点水平偏移量（诊断 / 测试用）。 */
  curvature: number
}

/**
 * 已建边三次贝塞尔。公式照抄老 `canvasConnectionPath`（connections.tsx:162-164）：
 *   dx = |end.x - start.x|
 *   curvature = max(dx * 0.5, minCurvature)
 *   M start start C start+curvature start, end-curvature end, end end
 */
export function edgePath(from: Point, to: Point): EdgeGeometry {
  const dx = Math.abs(to.x - from.x)
  const curvature = Math.max(dx * 0.5, EDGE_GEOMETRY.minCurvature)
  const pathD = `M ${from.x} ${from.y} C ${from.x + curvature} ${from.y}, ${to.x - curvature} ${to.y}, ${to.x} ${to.y}`
  return { pathD, start: from, end: to, curvature }
}

/**
 * 本地草稿路径。照抄老 `activeConnectionPath`（connections.tsx:171-177）：
 * 源端自由端 = free，目标端自由端 = free；`distance = |endX - startX|`。
 */
export function draftPath(origin: Point, free: Point, side: PortSide): string {
  const start = side === 'source' ? origin : free
  const end = side === 'source' ? free : origin
  const distance = Math.abs(end.x - start.x)
  return `M ${start.x} ${start.y} C ${start.x + distance * 0.5} ${start.y}, ${end.x - distance * 0.5} ${end.y}, ${end.x} ${end.y}`
}

/** 标签锚点：贝塞尔 t=0.5 处，再上移 LABEL_Y_OFFSET。v1 不做遮挡避让（DEBT-C-06）。 */
export function labelAnchor(geometry: EdgeGeometry): Point {
  const t = 0.5
  const w0 = (1 - t) ** 3
  const w1 = 3 * (1 - t) ** 2 * t
  const w2 = 3 * (1 - t) * t ** 2
  const w3 = t ** 3
  const p1 = { x: geometry.start.x + geometry.curvature, y: geometry.start.y }
  const p2 = { x: geometry.end.x - geometry.curvature, y: geometry.end.y }
  return {
    x: w0 * geometry.start.x + w1 * p1.x + w2 * p2.x + w3 * geometry.end.x,
    y: w0 * geometry.start.y + w1 * p1.y + w2 * p2.y + w3 * geometry.end.y - LABEL_Y_OFFSET,
  }
}

/** 内部加号圆屏显尺寸：远看不缩成亚像素点（老 canvas-node.tsx:910-915）。 */
export function portHandleSize(scale: number): number {
  const inverse = 1 / Math.max(scale, VIEWPORT_MIN_SCALE)
  return Math.max(PORT_HANDLE_MIN_SIZE, PORT_HANDLE_SCALE_FACTOR * inverse)
}

/** 吸附世界半径：56 / k，k 下限 0.05（老 controller:496, :524）。 */
export function snapRadiusWorld(scale: number): number {
  return SNAP_RADIUS_SCREEN / Math.max(scale, VIEWPORT_MIN_SCALE)
}

function rectIntersects(a: WorldRect, b: WorldRect): boolean {
  return a.x <= b.x + b.width && b.x <= a.x + a.width && a.y <= b.y + b.height && b.y <= a.y + a.height
}

/**
 * 视口 retain 世界矩形：可见屏 + 四周 EDGE_RETAIN_PADDING_PX/k 出血。
 * 边两端节点矩形与该矩形相交才保留；不建空间索引（DEBT-C-03）。
 */
export function visibleWorldRect(
  viewport: { x: number; y: number; scale: number },
  size: { width: number; height: number },
): WorldRect {
  const safe = Math.max(viewport.scale, VIEWPORT_MIN_SCALE)
  const pad = EDGE_RETAIN_PADDING_PX / safe
  return {
    x: -viewport.x / safe - pad,
    y: -viewport.y / safe - pad,
    width: Math.max(2, size.width / safe + pad * 2),
    height: Math.max(2, size.height / safe + pad * 2),
  }
}

/**
 * 可见性派生：端点节点都在视口 retain 矩形内才保留；端点缺失的边丢弃。
 * 派生边 / 视觉边统一过这套裁剪；不做每帧全量重算。
 */
export function visibleEdges(
  edges: readonly DisplayEdge[],
  nodes: readonly CanvasNode[],
  viewport: WorldRect,
): DisplayEdge[] {
  const byId = new Map(nodes.map((node) => [node.id, node]))
  return edges.filter((edge) => {
    const from = byId.get(edge.from)
    const to = byId.get(edge.to)
    if (!from || !to) return false
    return rectIntersects(viewport, nodeRect(from)) && rectIntersects(viewport, nodeRect(to))
  })
}

/**
 * 吸附命中：指针落在节点主体内 → 命中；否则测对侧端口圆，半径内取最近。
 * 自连禁止；隐藏 / 折叠 / 帧节点的排除策略见 DEBT-C-02（本轮不做策略校验）。
 *
 * @param originSide 拖出端口所在侧；候选锚点取对侧（source 拖出 → 落 target 锚点）。
 */
export function findSnapTarget(
  nodes: readonly CanvasNode[],
  point: Point,
  radiusWorld: number,
  excludeNodeId: string,
  originSide: PortSide,
): string | null {
  const targetSide: PortSide = originSide === 'source' ? 'target' : 'source'
  let best: string | null = null
  let bestDist = radiusWorld
  for (const node of nodes) {
    if (node.id === excludeNodeId) continue
    const rect = nodeRect(node)
    const inBody =
      point.x >= rect.x && point.x <= rect.x + rect.width && point.y >= rect.y && point.y <= rect.y + rect.height
    if (inBody) return node.id
    const anchor = portAnchor(rect, targetSide)
    const dist = Math.hypot(point.x - anchor.x, point.y - anchor.y)
    if (dist <= bestDist) {
      best = node.id
      bestDist = dist
    }
  }
  return best
}
