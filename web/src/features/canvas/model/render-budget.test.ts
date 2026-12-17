import { describe, expect, test } from 'bun:test'
import type { CanvasNode } from './types'
import type { DisplayEdge } from './selectors'
import type { WorldRect } from './geometry'
import { buildSpatialGrid, type SpatialGrid } from './spatial-grid'
import {
  lodFor,
  RENDER_BUDGETS,
  selectSceneWindow,
  type RenderBudget,
  type RenderLod,
} from './render-budget'

function node(id: string, x: number, y: number, width: number, height: number): CanvasNode {
  return {
    id,
    type: 'text',
    rawType: 'text',
    scopeId: null,
    version: 1,
    fields: { x, y, width, height },
    settings: {},
    runtime: {},
    slots: {},
  }
}

function edge(id: string, from: string, to: string): DisplayEdge {
  return { id, from, to, labels: [], source: 'derived' }
}

/** 可见屏世界矩形：[100,300]×[100,300]；retain 出血矩形：[0,400]×[0,400]。 */
const VISIBLE_RECT: WorldRect = { x: 100, y: 100, width: 200, height: 200 }
const VIEWPORT_RECT: WorldRect = { x: 0, y: 0, width: 400, height: 400 }

function fixture(): { nodes: CanvasNode[]; edges: DisplayEdge[]; grid: SpatialGrid } {
  const nodes = [
    node('p1', -500, -500, 40, 40), // pinned，屏外
    node('v1', 150, 150, 40, 40), // 可见
    node('v2', 250, 150, 40, 40), // 可见
    node('r1', 350, 350, 40, 40), // retain 内、可见外
    node('o1', 800, 800, 40, 40), // 两者之外
  ]
  const edges = [
    edge('e-vv', 'v1', 'v2'),
    edge('e-vr', 'v2', 'r1'),
    edge('e-ro', 'r1', 'o1'),
    edge('e-oo', 'o1', 'o1'),
    edge('e-miss', 'v1', 'ghost'),
  ]
  return { nodes, edges, grid: buildSpatialGrid(nodes) }
}

function select(budget: RenderBudget, pinned: ReadonlySet<string> = new Set(['p1'])) {
  const { nodes, edges, grid } = fixture()
  return selectSceneWindow({
    nodes,
    edges,
    viewportRect: VIEWPORT_RECT,
    visibleRect: VISIBLE_RECT,
    grid,
    budget,
    pinnedIds: pinned,
    screenSize: { width: 1200, height: 800 },
  })
}

describe('RENDER_BUDGETS 档位初值', () => {
  test('auto 1000/5000，balanced 50%，performance 25%；LOD 阈值不变', () => {
    expect(RENDER_BUDGETS.auto).toEqual({
      maxNodes: 1000,
      maxEdges: 5000,
      lodCompactBelowPx: 120,
      lodProxyBelowPx: 48,
    })
    expect(RENDER_BUDGETS.balanced.maxNodes).toBe(500)
    expect(RENDER_BUDGETS.balanced.maxEdges).toBe(2500)
    expect(RENDER_BUDGETS.performance.maxNodes).toBe(250)
    expect(RENDER_BUDGETS.performance.maxEdges).toBe(1250)
    expect(RENDER_BUDGETS.balanced.lodCompactBelowPx).toBe(120)
    expect(RENDER_BUDGETS.performance.lodProxyBelowPx).toBe(48)
  })
})

describe('lodFor 全局档位', () => {
  test('短边小于 proxy 阈值 → proxy', () => {
    expect(lodFor({ width: 10, height: 10 }, RENDER_BUDGETS.auto)).toBe('proxy')
    expect(lodFor({ width: 47, height: 900 }, RENDER_BUDGETS.auto)).toBe('proxy')
  })

  test('短边介于两阈值之间 → compact；达到 compact 阈值 → full', () => {
    expect(lodFor({ width: 100, height: 100 }, RENDER_BUDGETS.auto)).toBe('compact')
    expect(lodFor({ width: 48, height: 48 }, RENDER_BUDGETS.auto)).toBe('compact')
    expect(lodFor({ width: 120, height: 120 }, RENDER_BUDGETS.auto)).toBe('full')
    expect(lodFor({ width: 200, height: 200 }, RENDER_BUDGETS.auto)).toBe('full')
  })

  test('零尺寸按 proxy 处理（短边 0 小于 proxy 阈值）', () => {
    expect(lodFor({ width: 0, height: 800 }, RENDER_BUDGETS.auto)).toBe('proxy')
  })
})

describe('selectSceneWindow 节点选择优先级', () => {
  test('pinned → 可见 → retain；屏外节点不入选；未截断', () => {
    const result = select(RENDER_BUDGETS.auto)
    expect([...result.nodeIds].sort()).toEqual(['p1', 'r1', 'v1', 'v2'])
    expect(result.nodeIds.has('o1')).toBe(false)
    expect(result.truncated).toBe(false)
  })

  test('pinned 节点即使屏外也保留，且排在可见节点之前', () => {
    const result = select(RENDER_BUDGETS.auto)
    expect(result.nodeIds.has('p1')).toBe(true)
    const ordered = [...result.nodeIds]
    expect(ordered[0]).toBe('p1')
  })

  test('pinnedIds 中不存在的节点被忽略', () => {
    const result = select(RENDER_BUDGETS.auto, new Set(['p1', 'ghost']))
    expect(result.nodeIds.has('ghost')).toBe(false)
  })
})

describe('selectSceneWindow 截断', () => {
  test('超 maxNodes：按优先级 + id 排序截断，truncated 置位', () => {
    const budget: RenderBudget = { ...RENDER_BUDGETS.auto, maxNodes: 2 }
    const result = select(budget)
    expect([...result.nodeIds]).toEqual(['p1', 'v1'])
    expect(result.truncated).toBe(true)
  })

  test('超 maxEdges：按边 id 稳定排序截断，truncated 置位', () => {
    const budget: RenderBudget = { ...RENDER_BUDGETS.auto, maxEdges: 1 }
    const result = select(budget)
    // 候选边 e-vr / e-vv，排序后 e-vr 在前，截断只留第一条
    expect([...result.edgeIds]).toEqual(['e-vr'])
    expect(result.truncated).toBe(true)
  })

  test('节点与边都未超上限：truncated 为 false', () => {
    const result = select(RENDER_BUDGETS.auto)
    expect(result.truncated).toBe(false)
  })
})

describe('selectSceneWindow 边过滤', () => {
  test('两端都在 nodeIds 且两端矩形与 viewportRect 相交才保留', () => {
    const result = select(RENDER_BUDGETS.auto)
    expect([...result.edgeIds].sort()).toEqual(['e-vr', 'e-vv'])
    // 端点缺失 / 端点在 nodeIds 外 / 端点矩形不相交 → 丢弃
    expect(result.edgeIds.has('e-ro')).toBe(false)
    expect(result.edgeIds.has('e-oo')).toBe(false)
    expect(result.edgeIds.has('e-miss')).toBe(false)
  })

  test('lodById 覆盖全部选中节点，档位与全局 lodFor 一致', () => {
    const result = select(RENDER_BUDGETS.auto)
    expect(result.lodById.size).toBe(result.nodeIds.size)
    const expected: RenderLod = lodFor({ width: 1200, height: 800 }, RENDER_BUDGETS.auto)
    for (const id of result.nodeIds) {
      expect(result.lodById.get(id)).toBe(expected)
    }
  })
})
