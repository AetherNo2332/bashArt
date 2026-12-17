import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'

/**
 * 宿主挂载回归：未接入端口时外壳完整渲染，launcher 开合；
 * 会话 / 目录 / 审批缺口保持空态，不造本地假提交链路。
 */

const win = new Window({ url: 'http://localhost:5274/?lang=zh-CN' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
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

describe('AgentPanelHost 挂载', () => {
  async function mountHost() {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { initI18n } = await import('@/i18n')
    const { TooltipProvider } = await import('@/shared/ui/tooltip')
    const { DeviceProvider } = await import('@/shared/device/device-context')
    const { createFakeDevicePorts } = await import('@/foundation/device')
    const { AgentPanelHost } = await import('./agent-panel-host')

    await initI18n()
    const device = createFakeDevicePorts()
    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const container = host as unknown as HTMLDivElement
    const root = createRoot(container)

    await act(async () => {
      root.render(
        createElement(
          DeviceProvider,
          { ports: device },
          createElement(TooltipProvider, null, createElement(AgentPanelHost)),
        ),
      )
    })

    const cleanup = async () => {
      await act(async () => {
        root.unmount()
      })
      container.remove()
      host.remove()
    }

    return { container, cleanup }
  }

  test('初始关闭态渲染 launcher；面板根带 data-agent-panel 且 inert/aria-hidden', async () => {
    const page = await mountHost()
    try {
      const launcher = page.container.querySelector('button')
      expect(launcher).not.toBeNull()

      const panel = page.container.querySelector('[data-agent-panel]')
      expect(panel).not.toBeNull()
      expect(panel?.getAttribute('aria-hidden')).toBe('true')
    } finally {
      await page.cleanup()
    }
  })

  test('点击 launcher 打开面板；输入框因会话缺口 disabled', async () => {
    const page = await mountHost()
    try {
      const launcher = page.container.querySelector('button') as HTMLElement | null
      const { act } = await import('react')
      await act(async () => {
        launcher?.dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as MouseEvent)
      })
      const panel = page.container.querySelector('[data-agent-panel]')
      expect(panel?.getAttribute('data-agent-open')).toBe('true')
      const textarea = panel?.querySelector('textarea')
      expect(textarea).not.toBeNull()
      expect((textarea as HTMLTextAreaElement).disabled).toBe(true)
    } finally {
      await page.cleanup()
    }
  })
})
