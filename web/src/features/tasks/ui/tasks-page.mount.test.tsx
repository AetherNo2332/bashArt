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

describe('TasksPage 未接入端口挂载', () => {
  test('完整渲染外壳：页头 / 工具条 / 空态，不进入无限重渲染', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { initI18n, changeLocale } = await import('@/i18n')
    const { TooltipProvider } = await import('@/shared/ui/tooltip')
    const { DeviceProvider } = await import('@/shared/device/device-context')
    const { createFakeDevicePorts } = await import('@/foundation/device')
    const { createUnavailableTasksPorts } = await import('../api/unavailable-ports')
    const { TasksPage } = await import('./tasks-page')

    await initI18n()
    await changeLocale('zh-CN')
    const zh = (await import('../messages/zh-CN')).default
    const device = createFakeDevicePorts()

    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const container = host as unknown as HTMLDivElement
    const root = createRoot(container)

    let renders = 0
    function Probe() {
      renders += 1
      return createElement(
        DeviceProvider,
        { ports: device },
        createElement(TooltipProvider, null, createElement(TasksPage, { ports: createUnavailableTasksPorts() })),
      )
    }

    try {
      await act(async () => {
        root.render(createElement(Probe))
      })

      // 页头标题与空态文案都在文档内。
      expect(container.textContent).toContain(zh['tasks.page.title'])
      expect(container.textContent).toContain(zh['tasks.empty.title'])
      // 搜索框与状态筛选（aria-label / role=group）齐备。
      expect(container.querySelector('input[aria-label]')).not.toBeNull()
      expect(container.querySelector('[role="group"]')).not.toBeNull()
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
