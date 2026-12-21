import { Window } from 'happy-dom'

/**
 * 本域 UI 测试共享的 happy-dom 窗口（每个测试进程一份）。
 *
 * Bun 1.3.9 不支持 `--isolate`；多个测试文件各自 new Window 并写 globalThis 时，
 * 后加载文件的 window 会覆盖先加载文件的 window，导致 React/Radix 与局部 win 错配。
 * 统一复用已有 happy-dom 窗口，保证单文件与组合 `bun test` 结果一致。
 * 文件名以 `.test.ts` 结尾，架构守卫按测试夹具跳过生产 IO 名册检查。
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
