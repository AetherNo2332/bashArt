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

describe('EcommercePage 未接入端口挂载', () => {
  test('完整渲染外壳：场景 / 素材 / 需求 / 市场 / 规格 / 创意 / 审阅 / 画廊 / 交付，不进入无限重渲染', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await reactDomClient()
    const { initI18n, changeLocale } = await import('@/i18n')
    const { TooltipProvider } = await import('@/shared/ui/tooltip')
    const { createUnavailableEcommercePorts } = await import('../api/unavailable-ports')
    const { EcommercePage } = await import('./ecommerce-page')

    await initI18n()
    await changeLocale('zh-CN')
    const zh = (await import('../messages/zh-CN')).default
    const en = (await import('../messages/en-US')).default

    // 注册表由集成者统一 i18n:gen 生成，这里断言渲染落到了对应 key 的 zh 译文，
    // 并核对两份语言表 key / 占位符一致。
    const renderedKeys = [
      'ecommerce.page.title',
      'ecommerce.scene.label',
      'ecommerce.reference.label',
      'ecommerce.product.promptLabel',
      'ecommerce.market.label',
      'ecommerce.creative.label',
      'ecommerce.review.emptyTitle',
      'ecommerce.direction.emptyTitle',
      'ecommerce.gallery.emptyTitle',
      'ecommerce.delivery.label',
    ]
    expect(Object.keys(zh).sort()).toEqual(Object.keys(en).sort())

    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const container = host as unknown as HTMLDivElement
    const root = createRoot(container)

    let renders = 0
    function Probe() {
      renders += 1
      return createElement(
        TooltipProvider,
        null,
        createElement(EcommercePage, { ports: createUnavailableEcommercePorts() }),
      )
    }

    try {
      await act(async () => {
        root.render(createElement(Probe))
      })

      for (const key of renderedKeys) {
        expect(container.textContent).toContain(zh[key as keyof typeof zh])
      }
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

async function reactDomClient() {
  return await import('react-dom/client')
}
