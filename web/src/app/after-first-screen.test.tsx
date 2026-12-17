import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'

/**
 * AfterFirstScreen 挂载门契约（设计 §9.3）：
 * 首屏信号未到前子树不渲染、懒 chunk 工厂不被调用；信号到达后子树同步挂载。
 * first-screen 是模块级单例，本文件内「未就绪 → 就绪」放在同一用例，避免用例间状态串扰。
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

describe('AfterFirstScreen 挂载门', () => {
  test('未就绪不渲染子树且不触发懒 chunk；就绪后子树渲染', async () => {
    const { act, createElement, lazy, Suspense } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { AfterFirstScreen } = await import('./after-first-screen')
    const { markFirstScreenReady } = await import('./first-screen')

    let factoryCalls = 0
    const LazyChild = lazy(async () => {
      factoryCalls += 1
      return { default: () => createElement('span', null, 'lazy-child') }
    })

    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)

    try {
      await act(async () => {
        root.render(
          createElement(
            AfterFirstScreen,
            null,
            createElement('p', null, 'deferred'),
            createElement(Suspense, { fallback: null }, createElement(LazyChild)),
          ),
        )
      })
      // 未就绪：子节点不渲染，懒加载工厂不被调用。
      expect(host.textContent).toBe('')
      expect(host.querySelector('p')).toBeNull()
      expect(factoryCalls).toBe(0)

      await act(async () => {
        markFirstScreenReady()
      })
      expect(host.textContent).toContain('deferred')
      expect(host.textContent).toContain('lazy-child')
      expect(factoryCalls).toBe(1)
    } finally {
      await act(async () => root.unmount())
      host.remove()
    }
  })
})
