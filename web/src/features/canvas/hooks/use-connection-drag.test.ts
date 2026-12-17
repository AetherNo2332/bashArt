import { afterEach, beforeAll, beforeEach, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import { useCanvasStore } from '../model/store'
import type { SlotBindingReason } from '../model/constraint-slots'
import type { CanvasNode } from '../model/types'
import type { ViewportController } from '../model/viewport-controller'
import type { ConnectionDragApi } from './use-connection-drag'

/**
 * 连接拖拽状态机回归：连接 = 写目标节点 references 槽位。
 *
 * - 合法落点：预检通过，调 onCommit(source, target)，不发 onReject；
 * - 非法落点：不构造命令、不发请求，调 onReject(reason)；
 * - 落空白：静默取消，两个回调都不调。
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
type DragModule = typeof import('./use-connection-drag')

let act: ReactModule['act']
let createElement: ReactModule['createElement']
let createRoot: typeof import('react-dom/client')['createRoot']
let useConnectionDrag: DragModule['useConnectionDrag']

beforeAll(async () => {
  const react = await import('react')
  act = react.act
  createElement = react.createElement
  ;({ createRoot } = await import('react-dom/client'))
  ;({ useConnectionDrag } = await import('./use-connection-drag'))
})

const fakeController = {
  getPose: () => ({ x: 0, y: 0, scale: 1 }),
} as unknown as ViewportController

function node(id: string, type: CanvasNode['type'], x: number, y: number): CanvasNode {
  return {
    id,
    type,
    rawType: type,
    scopeId: null,
    version: 1,
    fields: { x, y, width: 100, height: 50 },
    settings: {},
    runtime: {},
    slots: {},
  }
}

function pointerEvent(
  type: string,
  init: { pointerId: number; clientX: number; clientY: number },
): never {
  const Ctor =
    (win as unknown as { PointerEvent?: typeof win.MouseEvent }).PointerEvent ?? win.MouseEvent
  const event = new Ctor(type, { bubbles: true, cancelable: true, button: 0, ...init })
  Object.defineProperty(event, 'pointerId', { value: init.pointerId, configurable: true })
  return event as never
}

interface Harness {
  api: ConnectionDragApi
  dispose(): void
}

const mounted: Harness[] = []

function mountDrag(args: {
  onCommit: (sourceNodeId: string, targetNodeId: string) => void
  onReject: (reason: SlotBindingReason) => void
}): Harness {
  let api: ConnectionDragApi | null = null
  function Probe() {
    api = useConnectionDrag({
      controller: fakeController,
      origin: { left: 0, top: 0 },
      onCommit: args.onCommit,
      onReject: args.onReject,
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
      return api as ConnectionDragApi
    },
    dispose() {
      act(() => root.unmount())
      host.remove()
    },
  }
  mounted.push(harness)
  return harness
}

/** 等一帧，让帧任务把吸附目标写回草稿。 */
function flushFrame(): Promise<void> {
  return act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 0))
  })
}

beforeEach(() => {
  useCanvasStore.getState().resetSession('c1')
})

afterEach(() => {
  while (mounted.length) mounted.pop()?.dispose()
})

describe('useConnectionDrag · 连接 = 写 references 槽位', () => {
  test('合法落点：预检通过，调 onCommit(source, target)，不发 onReject', async () => {
    const source = node('a', 'text', 0, 0)
    const target = node('b', 'image', 1000, 0)
    useCanvasStore.setState((state) => ({
      document: { ...state.document, nodes: { a: source, b: target } },
    }))

    const commits: Array<[string, string]> = []
    const rejects: SlotBindingReason[] = []
    const h = mountDrag({
      onCommit: (from, to) => commits.push([from, to]),
      onReject: (reason) => rejects.push(reason),
    })

    await act(() => {
      h.api.onPortPointerDown(
        pointerEvent('pointerdown', { pointerId: 1, clientX: 0, clientY: 0 }) as never,
        'a',
        'source',
      )
    })
    await flushFrame()
    win.dispatchEvent(pointerEvent('pointermove', { pointerId: 1, clientX: 1000, clientY: 0 }))
    await flushFrame()
    await act(() => {
      win.dispatchEvent(pointerEvent('pointerup', { pointerId: 1, clientX: 1000, clientY: 0 }))
    })

    expect(commits).toEqual([['a', 'b']])
    expect(rejects).toEqual([])
  })

  test('非法落点（容器无输入槽位）：不构造命令，调 onReject(slot_kind_not_accepted)', async () => {
    const source = node('a', 'text', 0, 0)
    const target = node('f', 'frame', 1000, 0)
    useCanvasStore.setState((state) => ({
      document: { ...state.document, nodes: { a: source, f: target } },
    }))

    const commits: Array<[string, string]> = []
    const rejects: SlotBindingReason[] = []
    const h = mountDrag({
      onCommit: (from, to) => commits.push([from, to]),
      onReject: (reason) => rejects.push(reason),
    })

    await act(() => {
      h.api.onPortPointerDown(
        pointerEvent('pointerdown', { pointerId: 1, clientX: 0, clientY: 0 }) as never,
        'a',
        'source',
      )
    })
    await flushFrame()
    win.dispatchEvent(pointerEvent('pointermove', { pointerId: 1, clientX: 1000, clientY: 0 }))
    await flushFrame()
    await act(() => {
      win.dispatchEvent(pointerEvent('pointerup', { pointerId: 1, clientX: 1000, clientY: 0 }))
    })

    expect(commits).toEqual([])
    expect(rejects).toEqual(['slot_kind_not_accepted'])
  })

  test('落空白：静默取消，两个回调都不调', async () => {
    const source = node('a', 'text', 0, 0)
    useCanvasStore.setState((state) => ({
      document: { ...state.document, nodes: { a: source } },
    }))

    const commits: Array<[string, string]> = []
    const rejects: SlotBindingReason[] = []
    const h = mountDrag({
      onCommit: (from, to) => commits.push([from, to]),
      onReject: (reason) => rejects.push(reason),
    })

    await act(() => {
      h.api.onPortPointerDown(
        pointerEvent('pointerdown', { pointerId: 1, clientX: 0, clientY: 0 }) as never,
        'a',
        'source',
      )
    })
    await flushFrame()
    win.dispatchEvent(pointerEvent('pointermove', { pointerId: 1, clientX: -1000, clientY: -1000 }))
    await flushFrame()
    await act(() => {
      win.dispatchEvent(pointerEvent('pointerup', { pointerId: 1, clientX: -1000, clientY: -1000 }))
    })

    expect(commits).toEqual([])
    expect(rejects).toEqual([])
  })
})
