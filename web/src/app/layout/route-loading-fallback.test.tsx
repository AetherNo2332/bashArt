import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'

const win = new Window({ url: 'http://localhost:5274/?lang=zh-CN' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.Element = win.Element
scope.Node = win.Node
scope.IS_REACT_ACT_ENVIRONMENT = true

describe('RouteLoadingFallback 路由内容区 fallback', () => {
  test('挂载先隐藏（无文案），140ms 后才显示「正在打开页面」与状态语义', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { initI18n, changeLocale } = await import('@/i18n')
    const { RouteLoadingFallback, ROUTE_FALLBACK_DELAY_MS } = await import('./route-loading-fallback')

    await initI18n()
    await changeLocale('zh-CN')
    const zh = (await import('@/app/messages/zh-CN')).default

    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)

    try {
      await act(async () => {
        root.render(createElement(RouteLoadingFallback))
      })
      const pending = host.querySelector('[data-route-loading-fallback]')
      expect(pending?.getAttribute('data-route-loading-fallback')).toBe('pending')
      expect(pending?.getAttribute('role')).toBe('status')
      expect(pending?.getAttribute('aria-label')).toBeNull()
      expect(host.textContent).toBe('')
      expect(pending?.className).toContain('route-loading-fallback')
      expect(pending?.className).not.toContain('is-visible')
      expect(pending?.getAttribute('style') ?? '').toContain('--loader-clock')

      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, ROUTE_FALLBACK_DELAY_MS + 40))
      })
      const visible = host.querySelector('[data-route-loading-fallback]')
      expect(visible?.getAttribute('data-route-loading-fallback')).toBe('visible')
      expect(visible?.className).toContain('is-visible')
      expect(visible?.getAttribute('aria-label')).toBe(zh['app.loading.route'])
      expect(visible?.textContent).toContain(zh['app.loading.route'])
    } finally {
      await act(async () => {
        root.unmount()
      })
      host.remove()
    }
  })
})