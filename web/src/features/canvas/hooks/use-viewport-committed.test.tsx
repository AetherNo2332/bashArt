import { afterEach, beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ViewportState } from '../model/viewport'
import type { ViewportController } from '../model/viewport-controller'

/**
 * 视口提交位姿的「选择器订阅」粒度：
 * 选择器结果相等（如缩放不跨标题栏阈值）时不触发 React 重渲染；
 * 只有结果布尔值翻转才渲染一次。
 */

const win = new Window({ url: 'http://localhost/' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.Element = win.Element
scope.Node = win.Node
scope.IS_REACT_ACT_ENVIRONMENT = true

type ReactModule = typeof import('react')
let act: ReactModule['act']
let createElement: ReactModule['createElement']
let createRoot: typeof import('react-dom/client')['createRoot']
let useViewportCommitted: typeof import('./use-viewport-committed')['useViewportCommitted']

beforeAll(async () => {
  const react = await import('react')
  act = react.act
  createElement = react.createElement
  ;({ createRoot } = await import('react-dom/client'))
  ;({ useViewportCommitted } = await import('./use-viewport-committed'))
})

function fakeController(initial: ViewportState) {
  let pose = initial
  const listeners = new Set<() => void>()
  const controller = {
    getCommittedPose: () => pose,
    subscribeCommitted: (listener: () => void) => {
      listeners.add(listener)
      return () => listeners.delete(listener)
    },
  } as unknown as ViewportController
  return {
    controller,
    emit(next: ViewportState) {
      pose = next
      for (const listener of listeners) listener()
    },
  }
}

const roots: Array<() => void> = []
afterEach(() => {
  while (roots.length) roots.pop()?.()
})

function mountProbe(controller: ViewportController) {
  let renders = 0
  let host: HTMLElement | null = null
  function Probe() {
    renders += 1
    const near = useViewportCommitted(controller, (pose) => pose.scale >= 0.35)
    return createElement('span', null, String(near))
  }
  const container = win.document.createElement('div')
  win.document.body.appendChild(container)
  const root = createRoot(container as unknown as HTMLElement)
  act(() => {
    root.render(createElement(Probe))
  })
  host = container as unknown as HTMLElement
  roots.push(() => {
    act(() => root.unmount())
    container.remove()
  })
  return {
    renders: () => renders,
    text: () => host?.textContent,
  }
}

describe('useViewportCommitted 选择器订阅', () => {
  test('缩放未跨阈值：不重渲染；跨阈值才渲染一次', () => {
    const fake = fakeController({ x: 0, y: 0, scale: 1 })
    const probe = mountProbe(fake.controller)
    const initial = probe.renders()
    expect(probe.text()).toBe('true')

    act(() => {
      fake.emit({ x: 0, y: 0, scale: 1.6 })
    })
    expect(probe.renders()).toBe(initial)
    expect(probe.text()).toBe('true')

    act(() => {
      fake.emit({ x: 0, y: 0, scale: 0.2 })
    })
    expect(probe.renders()).toBe(initial + 1)
    expect(probe.text()).toBe('false')
  })
})