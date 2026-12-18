import { useEffect, useMemo, useRef, useState } from 'react'
import { visibleWorldRect } from '../model/connections'
import { rectContains, type Size, type WorldRect } from '../model/geometry'
import { activePerfMetrics } from '../model/perf-metrics'
import {
  lodFor,
  RENDER_BUDGETS,
  selectSceneWindow,
  type BudgetKey,
  type RenderLod,
} from '../model/render-budget'
import type { DisplayEdge } from '../model/selectors'
import { buildSpatialGrid } from '../model/spatial-grid'
import type { CanvasNode } from '../model/types'
import type { ViewportController } from '../model/viewport-controller'
import type { FrameScheduler } from './use-frame-scheduler'

/**
 * 场景窗口（设计 §4.6 / §3.1 派生接缝）：文档快照引用 × live 位姿 → 挂载集合 / LOD。
 *
 * 这是**唯一**同时读「文档快照引用 + live pose」的派生模块：
 * - 帧任务用 `controller.getPose()` 算可见屏世界矩形与 retain 出血矩形；
 * - 仅当视口移出上次 retain 矩形、`nodes`/`edges` 引用变化、`budgetKey` 变化、
 *   `pinnedIds` 成员变化时才重算；否则本帧不做事；
 * - 重算后与上次结果比较（集合成员相等 & LOD 相同 & truncated 相同）才把新对象推给
 *   React（`useState`），成员/档位未变则保持旧引用；
 * - 空间索引按 `nodes` 引用 memo；重算后把访问 / 挂载计数上报 perf-metrics。
 *
 * 边界：本模块不写 store / commands、不写视口通道；React 订阅只体现在成员 / LOD 变化时
 *  setState（双通道 D8 允许的唯一例外）。
 */

export interface SceneWindowStats {
  visitedNodes: number
  visitedEdges: number
  mountedNodes: number
  mountedEdges: number
}

export interface SceneWindow {
  nodeIds: ReadonlySet<string>
  edgeIds: ReadonlySet<string>
  lodById: ReadonlyMap<string, RenderLod>
  /** 汇总档（按容器屏幕短边解析的全局 LOD）。 */
  lodTier: RenderLod
  truncated: boolean
  stats: SceneWindowStats
}

export interface SceneWindowArgs {
  nodes: readonly CanvasNode[]
  edges: readonly DisplayEdge[]
  controller: ViewportController
  containerSize: Size
  budgetKey: BudgetKey
  pinnedIds: ReadonlySet<string>
  scheduler: FrameScheduler
}

interface PrevRecord {
  nodes: readonly CanvasNode[]
  edges: readonly DisplayEdge[]
  budgetKey: BudgetKey
  pinnedIds: ReadonlySet<string>
  nodeIds: ReadonlySet<string>
  edgeIds: ReadonlySet<string>
  lodById: ReadonlyMap<string, RenderLod>
  truncated: boolean
  retainRect: WorldRect | null
}

function emptyStats(): SceneWindowStats {
  return { visitedNodes: 0, visitedEdges: 0, mountedNodes: 0, mountedEdges: 0 }
}

function emptyWindow(): SceneWindow {
  return {
    nodeIds: new Set(),
    edgeIds: new Set(),
    lodById: new Map(),
    lodTier: 'full',
    truncated: false,
    stats: emptyStats(),
  }
}

function sameSet(a: ReadonlySet<string>, b: ReadonlySet<string>): boolean {
  if (a.size !== b.size) return false
  for (const id of a) {
    if (!b.has(id)) return false
  }
  return true
}

function sameLod(a: ReadonlyMap<string, RenderLod>, b: ReadonlyMap<string, RenderLod>): boolean {
  if (a.size !== b.size) return false
  for (const [id, lod] of a) {
    if (b.get(id) !== lod) return false
  }
  return true
}

/** 可见屏世界矩形（不含 retain 出血）；scale 取下限避免除零。 */
function visibleRectOf(pose: { x: number; y: number; scale: number }, size: Size): WorldRect {
  const safe = Math.max(pose.scale, 0.05)
  return {
    x: -pose.x / safe,
    y: -pose.y / safe,
    width: Math.max(2, size.width / safe),
    height: Math.max(2, size.height / safe),
  }
}

export function useSceneWindow(args: SceneWindowArgs): SceneWindow {
  const { nodes, edges, controller, containerSize, budgetKey, pinnedIds, scheduler } = args

  // 空间索引按 nodes 引用 memo；nodes 引用不变时复用同一网格。
  const grid = useMemo(() => buildSpatialGrid(nodes), [nodes])

  const [window, setWindow] = useState<SceneWindow>(emptyWindow)

  // 最新输入快照供帧任务读取，避免闭包过期。
  const inputRef = useRef({ nodes, edges, budgetKey, pinnedIds, containerSize, grid })
  inputRef.current = { nodes, edges, budgetKey, pinnedIds, containerSize, grid }

  const prevRef = useRef<PrevRecord | null>(null)
  const runRef = useRef<() => void>(() => {})

  useEffect(() => {
    const run = () => {
      const input = inputRef.current
      const live = controller.getPose()
      // 位姿非有限（测量环境异常）时回退 committed，避免 NaN 世界矩形清空挂载集合。
      const pose =
        Number.isFinite(live.x) && Number.isFinite(live.y) && Number.isFinite(live.scale)
          ? live
          : controller.getCommittedPose()
      const visibleRect = visibleRectOf(pose, input.containerSize)
      const viewportRect = visibleWorldRect(pose, input.containerSize)

      const prev = prevRef.current
      const inputsChanged =
        prev === null ||
        prev.nodes !== input.nodes ||
        prev.edges !== input.edges ||
        prev.budgetKey !== input.budgetKey ||
        !sameSet(prev.pinnedIds, input.pinnedIds)
      const prevRect = prev?.retainRect ?? null
      const insideRetain = prevRect !== null && rectContains(prevRect, visibleRect)

      // 滞回：当前可见屏仍在上次 retain 矩形内，且输入引用 / 档位 / pinned 未变 → 本帧跳过。
      if (!inputsChanged && insideRetain) return

      const budget = RENDER_BUDGETS[input.budgetKey]
      const result = selectSceneWindow({
        nodes: input.nodes,
        edges: input.edges,
        viewportRect,
        visibleRect,
        grid: input.grid,
        budget,
        pinnedIds: input.pinnedIds,
        screenSize: input.containerSize,
      })

      const visitedNodes = input.grid.queryRect(viewportRect).length
      const visitedEdges = input.edges.length
      const nextWindow: SceneWindow = {
        nodeIds: result.nodeIds,
        edgeIds: result.edgeIds,
        lodById: result.lodById,
        lodTier: lodFor(input.containerSize, budget),
        truncated: result.truncated,
        stats: {
          visitedNodes,
          visitedEdges,
          mountedNodes: result.nodeIds.size,
          mountedEdges: result.edgeIds.size,
        },
      }

      const unchanged =
        prev !== null &&
        sameSet(prev.nodeIds, nextWindow.nodeIds) &&
        sameSet(prev.edgeIds, nextWindow.edgeIds) &&
        sameLod(prev.lodById, nextWindow.lodById) &&
        prev.truncated === nextWindow.truncated

      activePerfMetrics().setScene(nextWindow.stats)
      prevRef.current = {
        nodes: input.nodes,
        edges: input.edges,
        budgetKey: input.budgetKey,
        pinnedIds: input.pinnedIds,
        nodeIds: nextWindow.nodeIds,
        edgeIds: nextWindow.edgeIds,
        lodById: nextWindow.lodById,
        truncated: nextWindow.truncated,
        retainRect: viewportRect,
      }

      // 集合成员与 LOD 未变：保持旧引用，不推 React。
      if (!unchanged) setWindow(nextWindow)
    }

    runRef.current = run

    const unregister = scheduler.register('scene-window', run)
    run()
    scheduler.invalidate()
    return unregister
  }, [controller, scheduler])

  // 文档快照引用 / 档位 / pinned 变化：提交后同步重算一次；成员与 LOD 未变则不推送新引用。
  useEffect(() => {
    runRef.current()
  })

  return window
}
