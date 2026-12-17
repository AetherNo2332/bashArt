import { afterEach, beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'

/**
 * HUD 挂载门禁（设计 §4.8）：仅 `?canvasPerf=1` 探针开启时渲染；
 * 文案走 messages，档位 / reason 取自 store-ui。
 */

const winOff = new Window({ url: 'http://localhost/' })
const winOn = new Window({ url: 'http://localhost/?canvasPerf=1' })
const scope = globalThis as unknown as Record<string, unknown>

function bindWindow(win: Window) {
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
}

bindWindow(winOff)

let act: typeof import('react').act
let createElement: typeof import('react').createElement
let createRoot: typeof import('react-dom/client').createRoot
let PerfHud: typeof import('./perf-hud').PerfHud
let useCanvasStore: typeof import('../model/store').useCanvasStore

const mounted: Array<{ dispose(): void }> = []

beforeAll(async () => {
  const react = await import('react')
  act = react.act
  createElement = react.createElement
  ;({ createRoot } = await import('react-dom/client'))
  const { initI18n } = await import('@/i18n')
  await initI18n()
  ;({ PerfHud } = await import('./perf-hud'))
  ;({ useCanvasStore } = await import('../model/store'))
})

afterEach(() => {
  while (mounted.length) mounted.pop()?.dispose()
  useCanvasStore.setState({
    performanceMode: 'auto',
    performanceReason: 'default',
    performanceManualLocked: false,
  })
  bindWindow(winOff)
})

function mountHud(win: Window) {
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLElement)
  act(() => {
    root.render(createElement(PerfHud))
  })
  mounted.push({
    dispose() {
      act(() => root.unmount())
      host.remove()
    },
  })
  return host
}

describe('PerfHud 挂载门禁', () => {
  test('探针未开启：不渲染任何 HUD 节点', () => {
    bindWindow(winOff)
    const host = mountHud(winOff)
    expect(host.querySelector('[data-perf-hud]')).toBeNull()
  })

  test('探针开启（?canvasPerf=1）：渲染 HUD，标题与默认档位 / reason 文案就位', () => {
    bindWindow(winOn)
    const host = mountHud(winOn)
    const hud = host.querySelector('[data-perf-hud]')
    expect(hud).not.toBeNull()
    // 文案来自 messages（测试环境默认 en-US，兼容 zh 文案断言）。
    expect(hud?.textContent).toMatch(/Performance|性能观测/)
    // 默认 auto 档 + default reason。
    expect(hud?.textContent).toMatch(/Auto|自动/)
    expect(hud?.textContent).toMatch(/Chosen from device and node count|依据设备与节点数自动选择/)
  })
})
