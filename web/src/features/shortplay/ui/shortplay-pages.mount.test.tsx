import { describe, expect, test } from 'bun:test'
import type { ReactElement } from 'react'
import { Window } from 'happy-dom'
import { createUnavailableShortplayPorts } from '../api/unavailable-ports'

const win = new Window({ url: 'http://localhost:5274/?lang=zh-CN' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.HTMLFormElement = win.HTMLFormElement
scope.HTMLInputElement = win.HTMLInputElement
scope.HTMLDivElement = win.HTMLDivElement
scope.Element = win.Element
scope.Node = win.Node
scope.DocumentFragment = win.DocumentFragment
scope.Event = win.Event
scope.MouseEvent = win.MouseEvent
scope.KeyboardEvent = win.KeyboardEvent
scope.getComputedStyle = win.getComputedStyle.bind(win)
scope.requestAnimationFrame = (callback: (time: number) => void) => setTimeout(() => callback(Date.now()), 0)
scope.cancelAnimationFrame = (handle: number) => clearTimeout(handle)
scope.IS_REACT_ACT_ENVIRONMENT = true

class StubResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}
scope.ResizeObserver = StubResizeObserver

async function mountPage(element: ReactElement) {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { initI18n } = await import('@/i18n')
  const { TooltipProvider } = await import('@/shared/ui/tooltip')

  await initI18n()

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const container = host as unknown as HTMLDivElement
  const root = createRoot(container)

  let renders = 0
  function Probe() {
    renders += 1
    return createElement(TooltipProvider, null, element)
  }

  try {
    await act(async () => {
      root.render(createElement(Probe, { ports: createUnavailableShortplayPorts() }))
    })
    return { container, renders, root, act }
  } catch (error) {
    root.unmount()
    container.remove()
    host.remove()
    throw error
  }
}

describe('shortplay 未接入端口挂载', () => {
  test('列表页完整渲染外壳与空态，不进入无限重渲染', async () => {
    const { createElement } = await import('react')
    const { ShortplaysPage } = await import('./shortplays-page')

    const { container, renders, root, act } = await mountPage(
      createElement(ShortplaysPage, { ports: createUnavailableShortplayPorts() }),
    )

    expect(container.querySelector('header')).not.toBeNull()
    expect(renders).toBeGreaterThan(0)
    expect(renders).toBeLessThanOrEqual(4)

    await act(async () => {
      root.unmount()
    })
    container.remove()
  })

  test('新建页渲染表单外壳（作品名 / 画幅 / 分集块）', async () => {
    const { createElement } = await import('react')
    const { NewShortplayPage } = await import('./new-shortplay-page')

    const { container, renders, root, act } = await mountPage(
      createElement(NewShortplayPage, { ports: createUnavailableShortplayPorts() }),
    )

    expect(container.querySelector('header')).not.toBeNull()
    expect(container.querySelectorAll('textarea')).toHaveLength(1)
    expect(renders).toBeGreaterThan(0)
    expect(renders).toBeLessThanOrEqual(4)

    await act(async () => {
      root.unmount()
    })
    container.remove()
  })

  test('详情页渲染三标签外壳', async () => {
    const { createElement } = await import('react')
    const { ShortplayDetailPage } = await import('./shortplay-detail-page')

    const { container, renders, root, act } = await mountPage(
      createElement(ShortplayDetailPage, { projectId: 'project-1', ports: createUnavailableShortplayPorts() }),
    )

    const tablist = container.querySelector('[role="tablist"]')
    expect(tablist).not.toBeNull()
    expect(tablist?.querySelectorAll('[role="tab"]')).toHaveLength(3)
    expect(renders).toBeGreaterThan(0)
    expect(renders).toBeLessThanOrEqual(4)

    await act(async () => {
      root.unmount()
    })
    container.remove()
  })
})
