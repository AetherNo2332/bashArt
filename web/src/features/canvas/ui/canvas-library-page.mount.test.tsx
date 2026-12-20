import { describe, expect, test } from 'bun:test'
import type { ReactElement } from 'react'
import { Window } from 'happy-dom'
import type { CanvasSummary } from '../model/library'
import type { CanvasLibraryPorts } from '../model/ports'

const win = new Window({ url: 'http://localhost:5274/?lang=zh-CN' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.HTMLFormElement = win.HTMLFormElement
scope.HTMLButtonElement = win.HTMLButtonElement
scope.HTMLInputElement = win.HTMLInputElement
scope.HTMLDivElement = win.HTMLDivElement
scope.SVGElement = win.SVGElement
scope.DocumentFragment = win.DocumentFragment
scope.Element = win.Element
scope.Node = win.Node
scope.Event = win.Event
scope.CustomEvent = win.CustomEvent
scope.MouseEvent = win.MouseEvent
scope.KeyboardEvent = win.KeyboardEvent
scope.NodeFilter = win.NodeFilter
scope.getComputedStyle = win.getComputedStyle.bind(win)
scope.requestAnimationFrame = (callback: (time: number) => void) =>
  setTimeout(() => callback(Date.now()), 0)
scope.cancelAnimationFrame = (handle: number) => clearTimeout(handle)
scope.IS_REACT_ACT_ENVIRONMENT = true

class StubResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}
scope.ResizeObserver = StubResizeObserver

class StubMutationObserver {
  observe() {}
  disconnect() {}
  unobserve() {}
}
scope.MutationObserver = (win.MutationObserver ?? StubMutationObserver) as unknown as typeof MutationObserver

interface SpyCalls {
  remove: string[]
  rename: Array<[string, string]>
}

function makePorts(calls: SpyCalls, canvases: CanvasSummary[]): CanvasLibraryPorts {
  return {
    status: 'ready',
    accountScope: 'test-account',
    read: {
      list: () => Promise.resolve(canvases),
    },
    command: {
      create: () => Promise.resolve({ ok: true, canvasId: 'new-1' }),
      rename: (canvasId: string, title: string) => {
        calls.rename.push([canvasId, title])
        return Promise.resolve({ ok: true })
      },
      remove: (canvasId: string) => {
        calls.remove.push(canvasId)
        return Promise.resolve({ ok: true })
      },
    },
  }
}

const SAMPLE_CANVASES: CanvasSummary[] = [
  {
    id: 'c1',
    title: 'Alpha Board',
    nodeCount: 3,
    createdAt: '2026-01-01T00:00:00.000Z',
    updatedAt: '2026-06-01T00:00:00.000Z',
  },
  {
    id: 'c2',
    title: 'Beta Draft',
    nodeCount: 1,
    createdAt: '2026-01-02T00:00:00.000Z',
    updatedAt: '2026-05-01T00:00:00.000Z',
  },
]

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

  await act(async () => {
    root.render(createElement(TooltipProvider, null, element))
  })

  const click = async (target: unknown) => {
    await act(async () => {
      const sink = target as { dispatchEvent(event: Event): boolean }
      sink.dispatchEvent(new win.MouseEvent('pointerdown', { bubbles: true, button: 0 }) as unknown as Event)
      sink.dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
    })
  }

  const setInputValue = (input: HTMLInputElement, value: string) => {
    const setter = Object.getOwnPropertyDescriptor(win.HTMLInputElement.prototype, 'value')!.set!
    setter.call(input, value)
    input.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)
  }

  const cleanup = async () => {
    await act(async () => {
      root.unmount()
    })
    container.remove()
    host.remove()
  }

  return { container, act, click, setInputValue, cleanup }
}

describe('画布列表页挂载', () => {
  test('缺省端口：渲染外壳、空态与缺口提示，不进入无限重渲染', async () => {
    const { createElement } = await import('react')
    const { CanvasLibraryPage } = await import('./canvas-library-page')

    const { container, cleanup } = await mountPage(createElement(CanvasLibraryPage))

    expect(container.querySelector('header')).not.toBeNull()
    expect(container.querySelector('[data-library-empty]')).not.toBeNull()
    expect(container.querySelector('[data-library-unavailable]')).not.toBeNull()
    expect(container.querySelectorAll('[data-canvas-id]')).toHaveLength(0)

    await cleanup()
  })

  test('fake 端口：渲染卡片、搜索过滤，新建成功触发 onOpen', async () => {
    const { createElement } = await import('react')
    const { CanvasLibraryPage } = await import('./canvas-library-page')

    const calls: SpyCalls = { remove: [], rename: [] }
    const opened: string[] = []
    const ports = makePorts(calls, SAMPLE_CANVASES)
    const { container, act, click, setInputValue, cleanup } = await mountPage(
      createElement(CanvasLibraryPage, { ports, onOpen: (id) => opened.push(id) }),
    )

    expect(container.querySelectorAll('[data-canvas-id]')).toHaveLength(2)

    const searchInput = container.querySelector('input[aria-label]') as HTMLInputElement
    setInputValue(searchInput, 'beta')
    await act(async () => undefined)
    expect(container.querySelectorAll('[data-canvas-id]')).toHaveLength(1)
    expect(container.querySelector('[data-canvas-id="c2"]')).not.toBeNull()

    setInputValue(searchInput, '')
    await act(async () => undefined)
    expect(container.querySelectorAll('[data-canvas-id]')).toHaveLength(2)

    await click(container.querySelector('[data-library-new]') as HTMLElement)
    expect(opened).toEqual(['new-1'])

    await cleanup()
  })

  test('删除：菜单触发确认框，确认后调用 remove', async () => {
    const { createElement } = await import('react')
    const { CanvasLibraryPage } = await import('./canvas-library-page')

    const calls: SpyCalls = { remove: [], rename: [] }
    const ports = makePorts(calls, SAMPLE_CANVASES)
    const { container, click, cleanup } = await mountPage(
      createElement(CanvasLibraryPage, { ports }),
    )

    const card = container.querySelector('[data-canvas-id="c1"]') as HTMLElement
    const trigger = card.querySelector('button[aria-haspopup="menu"]') as HTMLElement
    await click(trigger)

    const menuItems = win.document.querySelectorAll('[role="menuitem"]')
    expect(menuItems).toHaveLength(2)
    await click(menuItems[1])

    const dialog = win.document.querySelector('[role="dialog"]')
    expect(dialog).not.toBeNull()
    const confirmButton = Array.from(dialog!.querySelectorAll('button')).pop() as unknown as HTMLButtonElement
    await click(confirmButton)

    expect(calls.remove).toEqual(['c1'])

    await cleanup()
  })

  test('重命名：菜单进入编辑态，提交后调用 rename', async () => {
    const { createElement } = await import('react')
    const { CanvasLibraryPage } = await import('./canvas-library-page')

    const calls: SpyCalls = { remove: [], rename: [] }
    const ports = makePorts(calls, SAMPLE_CANVASES)
    const { container, act, click, setInputValue, cleanup } = await mountPage(
      createElement(CanvasLibraryPage, { ports }),
    )

    const card = container.querySelector('[data-canvas-id="c1"]') as HTMLElement
    const trigger = card.querySelector('button[aria-haspopup="menu"]') as HTMLElement
    await click(trigger)

    const menuItems = win.document.querySelectorAll('[role="menuitem"]')
    expect(menuItems).toHaveLength(2)
    await click(menuItems[0])

    const input = card.querySelector('input') as HTMLInputElement
    expect(input).not.toBeNull()
    setInputValue(input, 'Renamed Board')
    input.dispatchEvent(
      new win.KeyboardEvent('keydown', { key: 'Enter', bubbles: true }) as unknown as Event,
    )
    await act(async () => undefined)

    expect(calls.rename).toEqual([['c1', 'Renamed Board']])

    await cleanup()
  })
})
