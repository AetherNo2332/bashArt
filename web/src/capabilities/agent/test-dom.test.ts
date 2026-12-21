import { Window } from 'happy-dom'

/**
 * app 适配器 / 本能力包测试的 DOM 预置：必须在 import `@/features/agent`
 * （会加载其 UI 模块图）之前执行，否则 Radix/Select/Dialog 在无 DOM 环境下完成
 * 模块初始化，后续同进程里的 UI 测试会在组合 `bun test` 中出现触发器空文本 /
 * Portal 不挂载。与 `features/agent/ui/test-dom.test.ts` 复用同一个 happy-dom
 * 窗口（先到先得）。
 */

const globalScope = globalThis as unknown as Record<string, unknown>

function isHappyWindow(value: unknown): value is Window {
  return (
    typeof value === 'object' &&
    value !== null &&
    'happyDOM' in value &&
    'document' in value &&
    typeof (value as Window).document?.createElement === 'function'
  )
}

export const win: Window = isHappyWindow(globalScope.window)
  ? globalScope.window
  : new Window({ url: 'http://localhost:5274/?lang=zh-CN' })

const scope = globalScope
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.Element = win.Element
scope.Node = win.Node
scope.NodeFilter = win.NodeFilter
scope.HTMLFormElement = win.HTMLFormElement
scope.HTMLInputElement = win.HTMLInputElement
scope.DocumentFragment = win.DocumentFragment
scope.Event = win.Event
scope.CustomEvent = win.CustomEvent
scope.FocusEvent = win.FocusEvent
scope.PointerEvent = win.PointerEvent
scope.MouseEvent = win.MouseEvent
scope.KeyboardEvent = win.KeyboardEvent
scope.MutationObserver = win.MutationObserver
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
