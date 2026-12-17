import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { AgentStoreState } from '../model/store'

/**
 * 宿主挂载回归：未接入端口时外壳完整渲染，launcher 开合；
 * 会话 / 目录 / 审批缺口保持空态，不造本地假提交链路。
 * 同时钉住两个真实缺陷：X 关闭交互失效、浮动态贴左上角且高度塌陷。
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
  // 单测内每个用例都从干净的面板真源起步：Zustand 单例的开合 / 草稿态不跨用例残留，随机顺序也稳定。
  let storeBaseline: AgentStoreState | null = null

  async function mountHost() {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { initI18n } = await import('@/i18n')
    const { TooltipProvider } = await import('@/shared/ui/tooltip')
    const { DeviceProvider } = await import('@/shared/device/device-context')
    const { createFakeDevicePorts } = await import('@/foundation/device')
    const { AgentPanelHost } = await import('./agent-panel-host')
    const { useAgentStore } = await import('../model/store')

    if (storeBaseline === null) storeBaseline = useAgentStore.getState()
    useAgentStore.setState(storeBaseline, true)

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
      if (storeBaseline !== null) useAgentStore.setState(storeBaseline, true)
    }

    return { container, cleanup }
  }

  async function openPanel(container: HTMLDivElement) {
    const { act } = await import('react')
    const launcher = container.querySelector('button') as HTMLElement | null
    await act(async () => {
      launcher?.dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as MouseEvent)
    })
    return container.querySelector('[data-agent-panel]') as HTMLElement | null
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
      const panel = await openPanel(page.container)
      expect(panel?.getAttribute('data-agent-open')).toBe('true')
      const textarea = panel?.querySelector('textarea')
      expect(textarea).not.toBeNull()
      expect((textarea as HTMLTextAreaElement).disabled).toBe(true)
    } finally {
      await page.cleanup()
    }
  })

  test('点击 X 关闭：根元素进入隐藏态，launcher 重新出现且可点', async () => {
    const page = await mountHost()
    try {
      const panel = await openPanel(page.container)
      expect(panel).not.toBeNull()

      const closeButton = panel?.querySelector('[aria-label="关闭"]') as HTMLElement | null
      expect(closeButton).not.toBeNull()
      const { act } = await import('react')
      await act(async () => {
        closeButton?.dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as MouseEvent)
      })

      expect(panel?.getAttribute('data-agent-open')).toBe('false')
      expect(panel?.getAttribute('aria-hidden')).toBe('true')
      const classes = panel?.getAttribute('class') ?? ''
      expect(classes).toContain('opacity-0')
      expect(classes).toContain('pointer-events-none')

      const launcher = page.container.querySelector('button') as HTMLButtonElement | null
      expect(launcher).not.toBeNull()
      expect(launcher?.disabled).toBe(false)
    } finally {
      await page.cleanup()
    }
  })

  test('未传 declaration 时回落内置 platform 声明，launcher 带标签胶囊，面板不显示未注册空态', async () => {
    const page = await mountHost()
    try {
      const launcher = page.container.querySelector('button') as HTMLElement | null
      expect(launcher).not.toBeNull()
      // 老 launcher：无可见长文案，短胶囊显示 "Agent"；长文案走 aria-label / title。
      expect(launcher?.textContent).toContain('Agent')
      expect(launcher?.getAttribute('aria-label')).toBe('打开 Agent 助手')

      const panel = await openPanel(page.container)
      expect(panel?.getAttribute('data-agent-open')).toBe('true')
      const rootText = panel?.textContent ?? ''
      expect(rootText).not.toContain('当前场景尚未接入 Agent')
    } finally {
      await page.cleanup()
    }
  })

  test('浮动态默认几何：left > 0、top 72、height 存在，无 NaN/undefined/左上角 0', async () => {
    const page = await mountHost()
    try {
      const panel = await openPanel(page.container)
      expect(panel).not.toBeNull()

      const style = panel?.getAttribute('style') ?? ''
      expect(style).not.toContain('NaN')
      expect(style).not.toContain('undefined')

      const left = parseFloat(panel?.style.left ?? '0')
      const top = parseFloat(panel?.style.top ?? '0')
      const height = panel?.style.height ?? ''
      expect(left).toBeGreaterThan(0)
      expect(top).toBe(72)
      expect(height.length).toBeGreaterThan(0)
    } finally {
      await page.cleanup()
    }
  })
})
