import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'

const win = new Window({ url: 'http://localhost/' })
const scope = globalThis as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.Node = win.Node
scope.IS_REACT_ACT_ENVIRONMENT = true

describe('preloadableLazy', () => {
  test('预取后首次渲染同步出页面内容，不出现 Suspense fallback', async () => {
    const { createElement, Suspense } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { preloadableLazy } = await import('./route-lazy')
    const { isFirstScreenReady } = await import('../first-screen')

    let calls = 0
    const Page = preloadableLazy(async () => {
      calls += 1
      return { default: () => createElement('p', null, 'ready-page') }
    })
    await Page.preload()
    expect(calls).toBe(1)

    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)
    await (await import('react')).act(async () => {
      root.render(
        createElement(
          Suspense,
          { fallback: createElement('span', null, 'loading-fallback') },
          createElement(Page),
        ),
      )
    })
    expect(host.textContent).toBe('ready-page')
    expect(host.querySelector('span')).toBeNull()
    expect(calls).toBe(1)
    // 页面内容提交后发出首屏就绪信号（后台预取与延后挂载的触发条件）。
    expect(isFirstScreenReady()).toBe(true)
    const { act } = await import('react')
    await act(async () => {
      root.unmount()
    })
    host.remove()
  })

  test('预取失败静默且可重试：真正打开时重新加载成功', async () => {
    const { act, createElement, Suspense } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { preloadableLazy } = await import('./route-lazy')

    let attempts = 0
    const FlakyPage = preloadableLazy(async () => {
      attempts += 1
      if (attempts === 1) throw new Error('chunk failed')
      return { default: () => createElement('p', null, 'recovered-page') }
    })
    await FlakyPage.preload()
    expect(attempts).toBe(1)

    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)
    await act(async () => {
      root.render(createElement(Suspense, { fallback: null }, createElement(FlakyPage)))
    })
    expect(host.textContent).toBe('recovered-page')
    expect(attempts).toBe(2)
    await act(async () => {
      root.unmount()
    })
    host.remove()
  })
})