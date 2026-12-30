import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ReactNode } from 'react'

/**
 * shared Select 契约：受控 / 非受控两条分支、禁用态与空选项占位。
 * 不快照样式；只断言交互接线（onValueChange 回传所选值、内部状态跟随）。
 */

const win = new Window({ url: 'http://localhost/' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.HTMLFormElement = win.HTMLFormElement
scope.HTMLButtonElement = win.HTMLButtonElement
scope.HTMLInputElement = win.HTMLInputElement
scope.HTMLTextAreaElement = win.HTMLTextAreaElement
scope.SVGElement = win.SVGElement
scope.DocumentFragment = win.DocumentFragment
scope.Element = win.Element
scope.Node = win.Node
scope.Event = win.Event
scope.MouseEvent = win.MouseEvent
scope.KeyboardEvent = win.KeyboardEvent
scope.CustomEvent = win.CustomEvent
scope.NodeFilter = win.NodeFilter
scope.EventTarget = win.EventTarget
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
  unobserve() {}
  disconnect() {}
}
scope.MutationObserver = StubMutationObserver

const OPTIONS = [
  { value: 'text', label: 'Text' },
  { value: 'image', label: 'Image' },
  { value: 'video', label: 'Video' },
]

async function render(node: ReactNode) {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const container = host as unknown as HTMLDivElement
  const root = createRoot(container)
  await act(async () => {
    root.render(node)
  })
  return {
    container,
    cleanup: async () => {
      await act(async () => root.unmount())
      host.remove()
    },
    click: async (el: Element | null) => {
      await act(async () => {
        ;(el as HTMLElement).dispatchEvent(
          new win.MouseEvent('click', { bubbles: true }) as unknown as Event,
        )
      })
    },
  }
}

describe('Select 受控分支', () => {
  test('选择选项回传所选值并在触发器展示对应标签', async () => {
    const { Select } = await import('./select')
    const { createElement } = await import('react')
    let selected = 'text'
    const view = await render(
      createElement(Select, {
        value: selected,
        options: OPTIONS,
        onValueChange: (next: string) => {
          selected = next
        },
      }),
    )
    const trigger = view.container.querySelector('button') as HTMLButtonElement
    expect(trigger?.textContent?.trim()).toBe('Text')

    await view.click(trigger)
    await actTick()
    const option = Array.from(
      win.document.querySelectorAll('[role="option"]'),
    ).find((item) => item.textContent?.trim() === 'Image') as unknown as HTMLElement
    expect(option).not.toBeUndefined()
    await view.click(option)
    await actTick()
    expect(selected).toBe('image')
    await view.cleanup()
  })
})

describe('Select 非受控分支', () => {
  test('defaultValue 初始展示，选择后内部状态跟随所选标签', async () => {
    const { Select } = await import('./select')
    const { createElement } = await import('react')
    const view = await render(
      createElement(Select, { defaultValue: 'text', options: OPTIONS }),
    )
    const trigger = view.container.querySelector('button') as HTMLButtonElement
    expect(trigger?.textContent?.trim()).toBe('Text')

    await view.click(trigger)
    await actTick()
    const option = Array.from(
      win.document.querySelectorAll('[role="option"]'),
    ).find((item) => item.textContent?.trim() === 'Video') as unknown as HTMLElement
    await view.click(option)
    await actTick()
    expect(trigger?.textContent?.trim()).toBe('Video')
    await view.cleanup()
  })
})

describe('Select 禁用与空选项', () => {
  test('禁用触发器不打开弹层，空选项展示占位', async () => {
    const { Select } = await import('./select')
    const { createElement } = await import('react')
    const view = await render(
      createElement(Select, {
        value: '',
        options: [],
        placeholder: 'Pick',
        disabled: true,
      }),
    )
    const trigger = view.container.querySelector('button') as HTMLButtonElement
    expect(trigger?.disabled).toBe(true)
    expect(trigger?.textContent?.trim()).toBe('Pick')
    await view.click(trigger)
    await actTick()
    expect(win.document.querySelectorAll('[role="option"]').length).toBe(0)
    await view.cleanup()
  })
})

async function actTick() {
  const { act } = await import('react')
  await act(async () => undefined)
}
