import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'

/**
 * BootErrorBoundary 契约：
 * - 子组件首次渲染抛错 → 边界显示告警卡片（边界标题/正文/错误 message）；
 * - 点重试 → 清错误态，子组件重新渲染成功。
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

describe('BootErrorBoundary', () => {
  test('子组件抛错显示边界文案；重试后子组件重渲染成功', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { initI18n, changeLocale } = await import('@/i18n')
    const { BootErrorBoundary } = await import('./boot-error-boundary')
    const zh = (await import('@/app/messages/zh-CN')).default

    await initI18n()
    await changeLocale('zh-CN')

    let shouldThrow = true
    function FlakyChild() {
      if (shouldThrow) throw new Error('boom')
      return createElement('span', null, 'recovered')
    }

    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)

    try {
      await act(async () => {
        root.render(createElement(BootErrorBoundary, null, createElement(FlakyChild)))
      })
      const alert = host.querySelector('[data-boot-error-boundary="true"]')
      expect(alert).not.toBeNull()
      expect(host.textContent).toContain(zh['app.error.boundaryTitle'])
      expect(host.textContent).toContain(zh['app.error.boundaryBody'])
      expect(host.textContent).toContain('boom')

      shouldThrow = false
      const retryButton = host.querySelector('button')
      await act(async () => {
        retryButton?.click()
      })
      expect(host.textContent).toContain('recovered')
      expect(host.querySelector('[data-boot-error-boundary="true"]')).toBeNull()
    } finally {
      await act(async () => root.unmount())
      host.remove()
    }
  })
})
