import type { DisplayEdge } from './selectors'
import type { CanvasNode } from './types'
import { nodeRect, rectIntersects, type Size, type WorldRect } from './geometry'
import type { SpatialGrid } from './spatial-grid'

/**
 * 场景窗口选择与渲染预算（纯函数，无随机、无时间依赖）。
 *
 * 节点优先级：pinnedIds → 与 visibleRect 相交 → retain 内（viewportRect 已含出血）；
 * 同优先级按节点 id 稳定排序；超上限截断并置 `truncated`。
 * 边保留：两端节点都在 nodeIds 内，且两端节点矩形与 viewportRect 相交；
 * 超 maxEdges 按同一规则（稳定排序 id）截断。
 */

export type RenderLod = 'full' | 'compact' | 'proxy'

export interface RenderBudget {
  maxNodes: number
  maxEdges: number
  /** min(屏幕宽, 屏幕高) 小于此值 → compact。 */
  lodCompactBelowPx: number
  /** 小于此值 → proxy。 */
  lodProxyBelowPx: number
}

export type BudgetKey = 'auto' | 'balanced' | 'performance'

/** 初值（观测阈值，非结构判据）；档位阈值集中在这一张常量表。 */
const AUTO_BUDGET: RenderBudget = {
  maxNodes: 1000,
  maxEdges: 5000,
  lodCompactBelowPx: 120,
  lodProxyBelowPx: 48,
}

function scaleBudget(budget: RenderBudget, factor: number): RenderBudget {
  return {
    maxNodes: Math.max(1, Math.round(budget.maxNodes * factor)),
    maxEdges: Math.max(1, Math.round(budget.maxEdges * factor)),
    lodCompactBelowPx: budget.lodCompactBelowPx,
    lodProxyBelowPx: budget.lodProxyBelowPx,
  }
}

export const RENDER_BUDGETS: Record<BudgetKey, RenderBudget> = {
  auto: AUTO_BUDGET,
  balanced: scaleBudget(AUTO_BUDGET, 0.5),
  performance: scaleBudget(AUTO_BUDGET, 0.25),
}

/** 按屏幕短边判定全局 LOD 档位。 */
export function lodFor(screen: Size, budget: RenderBudget): RenderLod {
  const minSide = Math.min(screen.width, screen.height)
  if (minSide < budget.lodProxyBelowPx) return 'proxy'
  if (minSide < budget.lodCompactBelowPx) return 'compact'
  return 'full'
}

export interface SceneWindowInput {
  nodes: readonly CanvasNode[]
  edges: readonly DisplayEdge[]
  /** 已含 retain 出血的世界矩形。 */
  viewportRect: WorldRect
  /** 真实可见屏对应的世界矩形。 */
  visibleRect: WorldRect
  grid: SpatialGrid
  budget: RenderBudget
  /** 选中 / 面板 / 拖拽中的节点。 */
  pinnedIds: ReadonlySet<string>
  /** 当前容器屏幕尺寸，用于解析全局 LOD 档位。 */
  screenSize: Size
}

export interface SceneWindow {
  nodeIds: ReadonlySet<string>
  edgeIds: ReadonlySet<string>
  lodById: ReadonlyMap<string, RenderLod>
  truncated: boolean
}

export function selectSceneWindow(input: SceneWindowInput): SceneWindow {
  const { nodes, edges, viewportRect, visibleRect, grid, budget, pinnedIds, screenSize } = input
  const byId = new Map(nodes.map((node) => [node.id, node]))

  const pinned = [...pinnedIds].filter((id) => byId.has(id))
  pinned.sort()
  const pinnedSet = new Set(pinned)

  // 候选池：索引覆盖 retain 矩形的节点；pinned 已单列，不再重复归类。
  const visible: string[] = []
  const retain: string[] = []
  for (const id of grid.queryRect(viewportRect)) {
    const node = byId.get(id)
    if (!node || pinnedSet.has(id)) continue
    const rect = nodeRect(node)
    if (rectIntersects(visibleRect, rect)) visible.push(id)
    else if (rectIntersects(viewportRect, rect)) retain.push(id)
  }
  visible.sort()
  retain.sort()

  const ordered = [...pinned, ...visible, ...retain]
  const nodeTruncated = ordered.length > budget.maxNodes
  const nodeIds = new Set(ordered.slice(0, budget.maxNodes))

  const edgeCandidates = edges
    .filter((edge) => nodeIds.has(edge.from) && nodeIds.has(edge.to))
    .filter((edge) => {
      const from = byId.get(edge.from)
      const to = byId.get(edge.to)
      if (!from || !to) return false
      return rectIntersects(viewportRect, nodeRect(from)) && rectIntersects(viewportRect, nodeRect(to))
    })
  const edgeIds = edgeCandidates.map((edge) => edge.id)
  edgeIds.sort()
  const edgeTruncated = edgeIds.length > budget.maxEdges
  const keptEdgeIds = new Set(edgeIds.slice(0, budget.maxEdges))

  const lod = lodFor(screenSize, budget)
  const lodById = new Map<string, RenderLod>()
  for (const id of nodeIds) lodById.set(id, lod)

  return {
    nodeIds,
    edgeIds: keptEdgeIds,
    lodById,
    truncated: nodeTruncated || edgeTruncated,
  }
}
