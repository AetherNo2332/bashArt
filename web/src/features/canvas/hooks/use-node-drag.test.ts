import { afterEach, beforeAll, beforeEach, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import { useCanvasStore } from '../model/store'
import type { CanvasNode } from '../model/types'
import type { ViewportController } from '../model/viewport-controller'
import type { NodeDragApi } from './use-node-drag'

/**
 * 节点拖拽手势的“按下瞬间锁定集合”回归。
 *
 * 关键反例：canvas-node 在同一次 pointerdown 里先 `onSelect`（同步写 zustand），
 * 而 hook 的 props/selector 订阅要等重渲染才更新。若从 props 读选区，成组拖拽集合
 * 会随批处理时序漂移。本文件故意把 props.selection 传成旧值，只更新 store，
 * 断言 hook 仍从 store 同步锁定正确的拖拽集合。
 */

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

type ReactModule = typeof import('react')
type DragModule = typeof import('./use-node-drag')
type PointerArg = Parameters<NodeDragApi['onPointerDown']>[0]

let act: ReactModule['act']
let createElement: ReactModule['createElement']
let createRoot: typeof import('react-dom/client')['createRoot']
let useNodeDrag: DragModule['useNodeDrag']

beforeAll(async () => {
  const react = await import('react')
  act = react.act
  createElement = react.createElement
  ;({ createRoot } = await import('react-dom/client'))
  ;({ useNodeDrag } = await import('./use-node-drag'))
})

const fakeController = {
  getPose: () => ({ x: 0, y: 0, scale: 1 }),
} as unknown as ViewportController

function node(id: string, x: number, y: number, locked = false): CanvasNode {
  return {
    id,
    type: 'text',
    rawType: 'text',
    scopeId: null,
    version: 1,
    fields: { x, y, width: 100, height: 50, ...(locked ? { locked: true } : {}) },
    settings: {},
    runtime: {},
    slots: {},
  }
}

function pointer(init: Partial<{ pointerId: number; clientX: number; clientY: number; altKey: boolean; shiftKey: boolean; metaKey: boolean; ctrlKey: boolean }> = {}): PointerArg {
  return {
    pointerId: 1,
    button: 0,
    clientX: 0,
    clientY: 0,
    altKey: false,
    shiftKey: false,
    metaKey: false,
    ctrlKey: false,
    ...init,
  } as unknown as PointerArg
}

interface Harness {
  api: NodeDragApi
  dispose(): void
}

const mounted: Harness[] = []

/**
 * `selectionFromProps` 刻意与 store 解耦：模拟“同一 pointerdown 内 props 尚未重渲染”。
 */
function mountDrag(args: {
  nodes: CanvasNode[]
  selectionFromProps: string[]
  onCommit: (moves: Array<{ nodeId: string; x: number; y: number }>) => void
  onActivate: (nodeId: string) => void
}): Harness {
  let api: NodeDragApi | null = null
  function Probe() {
    api = useNodeDrag({
      controller: fakeController,
      nodes: args.nodes,
      selection: args.selectionFromProps,
      onCommit: args.onCommit,
      onActivate: args.onActivate,
    })
    return null
  }
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLElement)
  act(() => {
    root.render(createElement(Probe))
  })
  const harness: Harness = {
    get api() {
      return api as NodeDragApi
    },
    dispose() {
      act(() => root.unmount())
      host.remove()
    },
  }
  mounted.push(harness)
  return harness
}

/** 一次完整手势：按下 -> 移动到 (dx,dy) -> 松手。 */
function gesture(h: Harness, target: CanvasNode, dx: number, dy: number, mods: Partial<{ altKey: boolean; shiftKey: boolean; metaKey: boolean; ctrlKey: boolean }> = {}) {
  act(() => h.api.onPointerDown(pointer(mods), target))
  act(() => h.api.onPointerMove(pointer({ clientX: dx, clientY: dy })))
  act(() => h.api.onPointerUp(pointer()))
}

beforeEach(() => {
  useCanvasStore.setState({ selection: [] })
})

afterEach(() => {
  while (mounted.length) mounted.pop()?.dispose()
})

describe('useNodeDrag · 成组拖拽集合锁定（对齐老 handleNodeMouseDown）', () => {
  const a = node('a', 0, 0)
  const b = node('b', 1000, 0)
  const c = node('c', 2000, 0)
  const nodes = [a, b, c]

  test('按下已选节点：从 store 同步锁定整组，不受 props 旧 selection 影响', () => {
    useCanvasStore.setState({ selection: ['a', 'b', 'c'] })
    const commits: Array<Array<{ nodeId: string; x: number; y: number }>> = []
    const h = mountDrag({
      nodes,
      selectionFromProps: [], // 旧值：若 hook 读 props，这里只会拖 a
      onCommit: (moves) => commits.push(moves),
      onActivate: () => {},
    })

    gesture(h, a, 20, 10)

    expect(commits).toHaveLength(1)
    expect(commits[0]).toEqual([
      { nodeId: 'a', x: 20, y: 10 },
      { nodeId: 'b', x: 1020, y: 10 },
      { nodeId: 'c', x: 2020, y: 10 },
    ])
  })

  test('单选节点只拖自身：按下未选节点不牵动已有选区', () => {
    useCanvasStore.setState({ selection: ['a'] })
    const commits: Array<Array<{ nodeId: string; x: number; y: number }>> = []
    const h = mountDrag({
      nodes,
      selectionFromProps: ['a'],
      onCommit: (moves) => commits.push(moves),
      onActivate: () => {},
    })

    gesture(h, b, 20, 10)

    expect(commits).toHaveLength(1)
    expect(commits[0]).toEqual([{ nodeId: 'b', x: 1020, y: 10 }])
  })

  test('锁定节点不可拖；选中集内的锁定节点被排除出拖拽集合', () => {
    const lockedB = node('b', 1000, 0, true)
    const withLocked = [a, lockedB]
    useCanvasStore.setState({ selection: ['a', 'b'] })
    const commits: Array<Array<{ nodeId: string; x: number; y: number }>> = []
    const h = mountDrag({
      nodes: withLocked,
      selectionFromProps: [],
      onCommit: (moves) => commits.push(moves),
      onActivate: () => {},
    })

    gesture(h, lockedB, 20, 10)
    expect(commits).toHaveLength(0)

    gesture(h, a, 20, 10)
    expect(commits).toHaveLength(1)
    expect(commits[0]).toEqual([{ nodeId: 'a', x: 20, y: 10 }])
  })

  test('alt 减选手势早退：不起拖、不唤面板', () => {
    useCanvasStore.setState({ selection: ['a', 'b'] })
    const commits: Array<Array<{ nodeId: string; x: number; y: number }>> = []
    const activated: string[] = []
    const h = mountDrag({
      nodes,
      selectionFromProps: [],
      onCommit: (moves) => commits.push(moves),
      onActivate: (id) => activated.push(id),
    })

    gesture(h, a, 20, 10, { altKey: true })

    expect(commits).toHaveLength(0)
    expect(activated).toHaveLength(0)
  })

  test('修饰键手势不唤面板；普通点击/拖动唤出面板', () => {
    useCanvasStore.setState({ selection: ['a'] })
    const commits: Array<Array<{ nodeId: string; x: number; y: number }>> = []
    const activated: string[] = []
    const h = mountDrag({
      nodes,
      selectionFromProps: ['a'],
      onCommit: (moves) => commits.push(moves),
      onActivate: (id) => activated.push(id),
    })

    // 修饰键拖动：落盘但不唤面板。
    gesture(h, a, 20, 10, { shiftKey: true })
    expect(commits).toHaveLength(1)
    expect(activated).toHaveLength(0)

    // 普通拖动：落盘 + 唤面板（绑到按下节点）。
    gesture(h, a, 20, 10)
    expect(commits).toHaveLength(2)
    expect(activated).toEqual(['a'])

    // 3px 阈值内：视为点击，不落盘但唤面板。
    gesture(h, a, 2, 2)
    expect(commits).toHaveLength(2)
    expect(activated).toEqual(['a', 'a'])
  })
})
