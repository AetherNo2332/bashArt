import { afterEach, beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import {
  activePerfMetrics,
  disablePerfMetrics,
  enablePerfMetrics,
} from '../model/perf-metrics'
import { RENDER_BUDGETS } from '../model/render-budget'
import type { DisplayEdge } from '../model/selectors'
import type { CanvasNode } from '../model/types'
import type { ViewportController } from '../model/viewport-controller'
import type { FrameScheduler } from './use-frame-scheduler'
import type { SceneWindow, SceneWindowArgs } from './use-scene-window'

const win = new Window({ url: 'http://localhost/' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.Element = win.Element
scope.Node = win.Node
scope.Event = win.Event
scope.MouseEvent = win.MouseEvent
scope.KeyboardEvent = win.KeyboardEvent
scope.getComputedStyle = win.getComputedStyle.bind(win)
scope.requestAnimationFrame = (callback: (time: number) => void) => setTimeout(() => callback(Date.now()), 0)
scope.cancelAnimationFrame = (handle: number) => clearTimeout(handle)
scope.IS_REACT_ACT_ENVIRONMENT = true

let act: typeof import('react').act
let createElement: typeof import('react').createElement
let createRoot: typeof import('react-dom/client').createRoot
let useSceneWindow: typeof import('./use-scene-window').useSceneWindow

beforeAll(async () => {
  const react = await import('react')
  act = react.act
  createElement = react.createElement
  ;({ createRoot } = await import('react-dom/client'))
  ;({ useSceneWindow } = await import('./use-scene-window'))
})

const CONTAINER_SIZE = { width: 1200, height: 800 }

function node(id: string, x: number, y: number, width = 100, height = 50): CanvasNode {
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

function makeController(initial: { x: number; y: number; scale: number }) {
  const state = { ...initial }
  return {
    getPose: () => ({ x: state.x, y: state.y, scale: state.scale }),
    setPose: (next: { x: number; y: number; scale: number }) => {
      Object.assign(state, next)
    },
  }
}

function makeScheduler() {
  const tasks = new Map<string, () => void>()
  return {
    register(key: string, task: () => void) {
      tasks.set(key, task)
      return () => {
        tasks.delete(key)
      }
    },
    invalidate() {},
    destroy() {
      tasks.clear()
    },
    run() {
      for (const task of tasks.values()) task()
    },
  }
}

interface Harness {
  window: SceneWindow
  rerender(patch: Partial<SceneWindowArgs>): void
  runFrame(): void
  dispose(): void
}

function mountWindow(initial: SceneWindowArgs): Harness {
  let args = initial
  let result!: SceneWindow
  const scheduler = initial.scheduler as unknown as ReturnType<typeof makeScheduler>

  function Probe() {
    result = useSceneWindow(args)
    return null
  }

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLElement)
  act(() => {
    root.render(createElement(Probe))
  })

  return {
    get window() {
      return result
    },
    rerender(patch) {
      args = { ...args, ...patch }
      act(() => {
        root.render(createElement(Probe))
      })
    },
    runFrame: () => act(() => scheduler.run()),
    dispose() {
      act(() => root.unmount())
      host.remove()
    },
  }
}

/** 1000 个节点铺在可见屏内；3000 条边在节点间互连。 */
function largeFixture(): { nodes: CanvasNode[]; edges: DisplayEdge[] } {
  const nodes: CanvasNode[] = []
  const cols = 25
  for (let i = 0; i < 1000; i += 1) {
    const col = i % cols
    const row = Math.floor(i / cols)
    nodes.push(node(`n${i}`, col * 48, row * 32))
  }
  const edges: DisplayEdge[] = []
  for (let i = 0; i < 3000; i += 1) {
    edges.push(edge(`e${i}`, `n${i % 1000}`, `n${(i + 7) % 1000}`))
  }
  return { nodes, edges }
}

const mounted: Harness[] = []

afterEach(() => {
  while (mounted.length) mounted.pop()?.dispose()
  disablePerfMetrics()
})

describe('useSceneWindow · 挂载数受档位预算约束（D5）', () => {
  test('1000 节点 / 3000 边：auto 档挂载不超上限', () => {
    const { nodes, edges } = largeFixture()
    const controller = makeController({ x: 0, y: 0, scale: 1 })
    const h = mountWindow({
      nodes,
      edges,
      controller: controller as unknown as ViewportController,
      containerSize: CONTAINER_SIZE,
      budgetKey: 'auto',
      pinnedIds: new Set(),
      scheduler: makeScheduler() as unknown as FrameScheduler,
    })
    mounted.push(h)

    expect(h.window.nodeIds.size).toBeLessThanOrEqual(RENDER_BUDGETS.auto.maxNodes)
    expect(h.window.edgeIds.size).toBeLessThanOrEqual(RENDER_BUDGETS.auto.maxEdges)
  })

  test('performance 档（25%）：节点 / 边截断到上限内并置 truncated', () => {
    const { nodes, edges } = largeFixture()
    const controller = makeController({ x: 0, y: 0, scale: 1 })
    const h = mountWindow({
      nodes,
      edges,
      controller: controller as unknown as ViewportController,
      containerSize: CONTAINER_SIZE,
      budgetKey: 'performance',
      pinnedIds: new Set(),
      scheduler: makeScheduler() as unknown as FrameScheduler,
    })
    mounted.push(h)

    expect(h.window.nodeIds.size).toBeLessThanOrEqual(RENDER_BUDGETS.performance.maxNodes)
    expect(h.window.edgeIds.size).toBeLessThanOrEqual(RENDER_BUDGETS.performance.maxEdges)
    expect(h.window.truncated).toBe(true)
  })
})

describe('useSceneWindow · 重算触发条件与引用稳定', () => {
  test('未越界且引用 / 档位 / pinned 未变：帧任务跳过，不推送新引用', () => {
    const nodes = [node('v1', 100, 100), node('o1', 5000, 5000)]
    const edges = [edge('e1', 'v1', 'o1')]
    const controller = makeController({ x: 0, y: 0, scale: 1 })
    const h = mountWindow({
      nodes,
      edges,
      controller: controller as unknown as ViewportController,
      containerSize: CONTAINER_SIZE,
      budgetKey: 'auto',
      pinnedIds: new Set(),
      scheduler: makeScheduler() as unknown as FrameScheduler,
    })
    mounted.push(h)

    const nodeIdsRef = h.window.nodeIds
    const edgeIdsRef = h.window.edgeIds
    const lodRef = h.window.lodById

    h.runFrame()
    h.runFrame()
    // 同一 nodes 引用重渲染：仍不推送新集合 / LOD 引用。
    h.rerender({ nodes })

    expect(h.window.nodeIds).toBe(nodeIdsRef)
    expect(h.window.edgeIds).toBe(edgeIdsRef)
    expect(h.window.lodById).toBe(lodRef)
  })

  test('nodes 引用变化：重算并反映新集合成员', () => {
    const first = [node('v1', 100, 100), node('o1', 5000, 5000)]
    const second = [node('v1', 100, 100), node('v2', 200, 200)]
    const edges = [edge('e1', 'v1', 'v2')]
    const controller = makeController({ x: 0, y: 0, scale: 1 })
    const h = mountWindow({
      nodes: first,
      edges,
      controller: controller as unknown as ViewportController,
      containerSize: CONTAINER_SIZE,
      budgetKey: 'auto',
      pinnedIds: new Set(),
      scheduler: makeScheduler() as unknown as FrameScheduler,
    })
    mounted.push(h)

    expect(h.window.nodeIds.has('v2')).toBe(false)
    h.rerender({ nodes: second })
    expect(h.window.nodeIds.has('v2')).toBe(true)
  })

  test('pinnedIds 变化：屏外 pinned 节点强制保留；budgetKey 变化触发重算', () => {
    const nodes = [node('v1', 100, 100), node('o1', 5000, 5000)]
    const edges = [edge('e1', 'v1', 'o1')]
    const controller = makeController({ x: 0, y: 0, scale: 1 })
    const h = mountWindow({
      nodes,
      edges,
      controller: controller as unknown as ViewportController,
      containerSize: CONTAINER_SIZE,
      budgetKey: 'auto',
      pinnedIds: new Set(),
      scheduler: makeScheduler() as unknown as FrameScheduler,
    })
    mounted.push(h)

    expect(h.window.nodeIds.has('o1')).toBe(false)
    h.rerender({ pinnedIds: new Set(['o1']) })
    expect(h.window.nodeIds.has('o1')).toBe(true)

    // 档位变化触发重算；成员 / LOD 未变时按 spec 保持旧引用，pinned 节点不被新预算裁掉。
    h.rerender({ budgetKey: 'balanced' })
    expect(h.window.nodeIds.has('o1')).toBe(true)
    expect(h.window.nodeIds.has('v1')).toBe(true)
  })

  test('越出 retain 矩形：帧任务重算并推送新集合', () => {
    const nodes = [node('v1', 100, 100), node('o1', 5000, 5000)]
    const edges = [edge('e1', 'v1', 'o1')]
    const controller = makeController({ x: 0, y: 0, scale: 1 })
    const h = mountWindow({
      nodes,
      edges,
      controller: controller as unknown as ViewportController,
      containerSize: CONTAINER_SIZE,
      budgetKey: 'auto',
      pinnedIds: new Set(),
      scheduler: makeScheduler() as unknown as FrameScheduler,
    })
    mounted.push(h)

    // 平移到屏外节点附近：可见屏离开上次 retain 矩形 → 重算。
    controller.setPose({ x: -4900, y: -4900, scale: 1 })
    h.runFrame()
    expect(h.window.nodeIds.has('o1')).toBe(true)
  })
})

describe('useSceneWindow · 观测计数上报 perf-metrics', () => {
  test('重算后 setScene：挂载 / 访问节点边数写入快照', () => {
    enablePerfMetrics(100)
    const nodes = [node('v1', 100, 100), node('v2', 200, 200), node('o1', 5000, 5000)]
    const edges = [edge('e1', 'v1', 'v2'), edge('e2', 'v1', 'o1')]
    const controller = makeController({ x: 0, y: 0, scale: 1 })
    const h = mountWindow({
      nodes,
      edges,
      controller: controller as unknown as ViewportController,
      containerSize: CONTAINER_SIZE,
      budgetKey: 'auto',
      pinnedIds: new Set(),
      scheduler: makeScheduler() as unknown as FrameScheduler,
    })
    mounted.push(h)

    const scene = activePerfMetrics().snapshot().scene
    expect(scene.mountedNodes).toBe(h.window.nodeIds.size)
    expect(scene.mountedEdges).toBe(h.window.edgeIds.size)
    expect(scene.visitedEdges).toBe(edges.length)
    expect(scene.visitedNodes).toBeGreaterThanOrEqual(1)
  })
})
