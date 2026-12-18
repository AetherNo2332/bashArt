import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'

/**
 * 组合回归：`Tooltip` 包 `Dropdown`、`Dropdown` 的 trigger 是 `Button`。
 *
 * Radix 的 `asChild` 要求每一环都能把 props/ref 落到真正的 DOM 元素上；
 * 断言 `aria-haspopup="menu"` 出现在 `<button>` 上，就说明 Slot 链没有断在包装组件里
 * （断掉的典型症状：菜单点了不弹）。
 */

const win = new Window({ url: 'http://localhost/?lang=zh-CN' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.localStorage = win.localStorage
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.Element = win.Element
scope.Node = win.Node
scope.MouseEvent = win.MouseEvent
scope.IS_REACT_ACT_ENVIRONMENT = true

describe('ProductControls 组合', () => {
  test('主题/语言两个触发器都是真实 <button>，且无障碍标签来自注册表', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { initI18n } = await import('@/i18n')
    const { TooltipProvider } = await import('@/shared/ui/tooltip')
    const { ThemeProvider } = await import('@/app/providers/theme-provider')
    const { ProductControls } = await import('./product-controls')

    await initI18n()

    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const container = host as unknown as HTMLDivElement
    const root = createRoot(container)

    try {
      await act(async () => {
        root.render(
          createElement(
            ThemeProvider,
            null,
            createElement(TooltipProvider, null, createElement(ProductControls)),
          ),
        )
      })

      const triggers = container.querySelectorAll('button[aria-haspopup="menu"]')
      expect(triggers.length).toBe(2)
      for (const trigger of triggers) {
        expect(trigger.tagName).toBe('BUTTON')
      }

      const labels = [...triggers].map((node) => node.getAttribute('aria-label'))
      expect(labels).toContain('外观')
      expect(labels).toContain('语言')
    } finally {
      await act(async () => {
        root.unmount()
      })
      container.remove()
      host.remove()
    }
  })
})