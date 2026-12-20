import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'

const win = new Window({ url: 'http://localhost:5274/?lang=zh-CN' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.HTMLFormElement = win.HTMLFormElement
scope.HTMLInputElement = win.HTMLInputElement
scope.HTMLDivElement = win.HTMLDivElement
scope.Element = win.Element
scope.Node = win.Node
scope.DocumentFragment = win.DocumentFragment
scope.Event = win.Event
scope.MouseEvent = win.MouseEvent
scope.KeyboardEvent = win.KeyboardEvent
scope.getComputedStyle = win.getComputedStyle.bind(win)
scope.requestAnimationFrame = (callback: (time: number) => void) => setTimeout(() => callback(Date.now()), 0)
scope.cancelAnimationFrame = (handle: number) => clearTimeout(handle)
scope.IS_REACT_ACT_ENVIRONMENT = true

class StubResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}
scope.ResizeObserver = StubResizeObserver

describe('AssetsPage 未接入端口挂载', () => {
  test('完整渲染外壳：用量条 / 工具条 / 筛选 rail / 空态，不进入无限重渲染', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { initI18n, changeLocale } = await import('@/i18n')
    const { TooltipProvider } = await import('@/shared/ui/tooltip')
    const { createUnavailableAssetsPorts } = await import('../api/unavailable-ports')
    const { AssetsPage } = await import('./assets-page')

    await initI18n()
    await changeLocale('zh-CN')
    const zh = (await import('../messages/zh-CN')).default

    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const container = host as unknown as HTMLDivElement
    const root = createRoot(container)

    let renders = 0
    function Probe() {
      renders += 1
      return createElement(TooltipProvider, null, createElement(AssetsPage, { ports: createUnavailableAssetsPorts() }))
    }

    try {
      await act(async () => {
        root.render(createElement(Probe))
      })

      // 存储用量条：progressbar 语义齐备。
      expect(container.querySelector('[role="progressbar"]')).not.toBeNull()
      // 搜索框（aria-label 为 key 字符串，注册表生成后落译文）。
      expect(container.querySelector('input[aria-label]')).not.toBeNull()
      // 回收站入口与空态文案译文都在文档内。
      expect(container.textContent).toContain(zh['assets.page.title'])
      expect(container.textContent).toContain(zh['assets.empty.libraryTitle'])
      expect(renders).toBeGreaterThan(0)
      expect(renders).toBeLessThanOrEqual(4)
    } finally {
      await act(async () => {
        root.unmount()
      })
      container.remove()
      host.remove()
    }
  })
})
