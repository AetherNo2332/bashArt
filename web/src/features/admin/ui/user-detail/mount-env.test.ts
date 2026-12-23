import { Window } from 'happy-dom'
import type { ReactElement } from 'react'

/**
 * 用户详情子包 mount 测试共用 happy-dom 装配（仅测试使用，不进生产路径）。
 */
const win = new Window({ url: 'http://localhost:5274/admin/users' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.HTMLFormElement = win.HTMLFormElement
scope.HTMLButtonElement = win.HTMLButtonElement
scope.HTMLInputElement = win.HTMLInputElement
scope.SVGElement = win.SVGElement
scope.DocumentFragment = win.DocumentFragment
scope.Element = win.Element
scope.Node = win.Node
scope.Event = win.Event
scope.MouseEvent = win.MouseEvent
scope.KeyboardEvent = win.KeyboardEvent
scope.CustomEvent = win.CustomEvent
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
scope.MutationObserver = (win.MutationObserver ?? StubResizeObserver) as unknown as typeof MutationObserver

let _act: typeof import('react')['act']
let _createElement: typeof import('react')['createElement']
let _createRoot: typeof import('react-dom/client')['createRoot']

export async function setupMountEnv(): Promise<void> {
  const { initI18n, changeLocale } = await import('@/i18n')
  await initI18n()
  await changeLocale('zh-CN')
  const react = await import('react')
  _act = react.act
  _createElement = react.createElement
  ;({ createRoot: _createRoot } = await import('react-dom/client'))
}

export async function mountElement(element: ReactElement) {
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = _createRoot(host as unknown as HTMLDivElement)
  await _act(async () => {
    root.render(element)
  })
  await _act(async () => undefined)

  const click = async (target: unknown) => {
    await _act(async () => {
      ;(target as HTMLElement).dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
    })
  }
  const setInputValue = async (input: HTMLInputElement, value: string) => {
    const setter = Object.getOwnPropertyDescriptor(win.HTMLInputElement.prototype, 'value')!.set!
    await _act(async () => {
      setter.call(input, value)
      input.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)
    })
  }
  const buttonByText = (
    text: string,
    rootEl: { querySelectorAll(selector: string): ArrayLike<Element> } = win.document,
  ) =>
    Array.from(rootEl.querySelectorAll('button')).find(
      (button) => button.textContent?.trim() === text,
    ) as HTMLButtonElement | undefined

  return {
    window: win,
    host,
    text: () => host.textContent ?? '',
    click,
    setInputValue,
    buttonByText,
    settle: async () => {
      await _act(async () => undefined)
    },
    cleanup: async () => {
      await _act(async () => {
        root.unmount()
      })
      host.remove()
    },
    createElement: _createElement,
    act: _act,
  }
}
