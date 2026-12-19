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

  test('点击 launcher 打开面板；未接后端时输入框仍可编辑，仅主发送按钮 disabled', async () => {
    const page = await mountHost()
    try {
      const panel = await openPanel(page.container)
      expect(panel?.getAttribute('data-agent-open')).toBe('true')
      const textarea = panel?.querySelector('textarea') as HTMLTextAreaElement | null
      expect(textarea).not.toBeNull()
      expect(textarea?.disabled).toBe(false)
      expect(textarea?.readOnly).toBe(false)
      const submit = panel?.querySelector('[data-agent-composer] button[aria-busy]') as HTMLButtonElement | null
      expect(submit).not.toBeNull()
      expect(submit?.disabled).toBe(true)
    } finally {
      await page.cleanup()
    }
  })

  test('未接后端时输入框仍可输入并更新草稿（可聚焦、非 disabled/只读、Enter 不吞草稿）', async () => {
    const page = await mountHost()
    try {
      const panel = await openPanel(page.container)
      const textarea = panel?.querySelector('[data-agent-composer] textarea') as HTMLTextAreaElement | null
      expect(textarea).not.toBeNull()
      expect(textarea?.disabled).toBe(false)
      expect(textarea?.readOnly).toBe(false)

      const { act } = await import('react')
      const { useAgentStore } = await import('../model/store')

      // 焦点可落到输入框（无遮挡层 / 无抢占 focus 的全局处理）。
      await act(async () => {
        textarea?.focus()
      })
      expect((win.document.activeElement as unknown) === (textarea as unknown)).toBe(true)

      const setter = Object.getOwnPropertyDescriptor(win.HTMLTextAreaElement.prototype, 'value')!.set!
      await act(async () => {
        setter.call(textarea, '未接后端也能写草稿')
        textarea?.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)
      })
      expect(textarea?.value).toBe('未接后端也能写草稿')
      expect(useAgentStore.getState().draft).toBe('未接后端也能写草稿')

      // 未接后端时按 Enter 不发送、不吞草稿（走普通换行）。
      await act(async () => {
        textarea?.dispatchEvent(new win.KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true }) as unknown as Event)
      })
      expect(useAgentStore.getState().draft).toBe('未接后端也能写草稿')
      expect(textarea?.disabled).toBe(false)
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

  // 回归：对齐重排曾把欢迎区（min-h-full）直接作为内容列 flex 子项、与输入器并列，
  // 欢迎区撑满列高把 shrink-0 的输入器推出 overflow-hidden 面板底边，底部输入区整体消失。
  // 约束：欢迎区 / 消息列必须收在 flex-1 min-h-0 的会话滚动容器内，输入器必须是它的下一个兄弟。
  test('对话空态（欢迎视图）下底部输入器始终渲染：控件行 / 发送 / 上下文环齐全且位于会话滚动区之后', async () => {
    const page = await mountHost()
    try {
      const panel = await openPanel(page.container)
      expect(panel).not.toBeNull()

      const conversation = panel?.querySelector('[data-agent-conversation]') as HTMLElement | null
      expect(conversation).not.toBeNull()
      expect(conversation?.className).toContain('min-h-0')
      expect(conversation?.className).toContain('flex-1')
      expect(conversation?.className).toContain('overflow-y-auto')

      // 欢迎区在滚动容器内部，min-h-full 只撑满滚动视口，不参与内容列高度分配。
      const welcome = conversation?.querySelector('section') as HTMLElement | null
      expect(welcome).not.toBeNull()
      expect(welcome?.className).toContain('min-h-full')

      const composer = panel?.querySelector('[data-agent-composer]') as HTMLElement | null
      expect(composer).not.toBeNull()
      expect(composer?.previousElementSibling).toBe(conversation)
      expect(conversation?.nextElementSibling).toBe(composer)

      // 输入器自身：textarea + 工具栏控件行（附件 / 模型 / 推理 / 发送方式 / 上下文环 / 主按钮）。
      expect(composer?.querySelector('textarea')).not.toBeNull()
      expect(composer?.querySelector('[aria-label="添加图片、素材或引用"]')).not.toBeNull()
      expect(composer?.querySelector('[aria-label="对话模型"]')).not.toBeNull()
      expect(composer?.querySelector('[aria-label="推理强度"]')).not.toBeNull()
      expect(composer?.querySelector('[aria-label^="执行权限"]')).not.toBeNull()
      const sendMode = composer?.querySelector('[aria-label^="发送方式"]') as HTMLElement | null
      expect(sendMode).not.toBeNull()
      expect(composer?.querySelector('[data-agent-context-ring]')).not.toBeNull()
      expect(composer?.querySelector('button[aria-busy]')).not.toBeNull()
    } finally {
      await page.cleanup()
    }
  })

  test('消息视图与历史视图下输入器、队列托盘与发送按钮始终渲染', async () => {
    const page = await mountHost()
    try {
      const panel = await openPanel(page.container)
      expect(panel).not.toBeNull()
      const { act } = await import('react')
      const { useAgentStore } = await import('../model/store')
      await act(async () => {
        useAgentStore.setState({
          messages: [
            {
              id: 'm1',
              kind: 'user',
              author: 'me',
              text: '你好',
              reasoning: [],
              toolCalls: [],
              attachments: [],
              createdAt: 1,
            },
          ],
          queue: [{ id: 'q1', text: '待发消息', mode: 'queue', status: 'pending' }],
        })
      })

      const composer = panel?.querySelector('[data-agent-composer]') as HTMLElement | null
      expect(composer).not.toBeNull()
      expect(composer?.querySelector('textarea')).not.toBeNull()
      // 队列托盘位于输入器外壳内、输入卡之上。
      const shell = composer?.querySelector('[data-has-footer]') as HTMLElement | null
      expect(shell).not.toBeNull()
      expect(shell?.textContent).toContain('待发消息')
      expect(composer?.querySelector('[aria-label="推理强度"]')).not.toBeNull()
      expect(composer?.querySelector('[aria-label^="发送方式"]')).not.toBeNull()
      expect(composer?.querySelector('[data-agent-context-ring]')).not.toBeNull()

      // 对话区是滚动容器，输入器紧跟在它之后（同一内容列）。
      const conversation = panel?.querySelector('[data-agent-conversation]') as HTMLElement | null
      expect(conversation).not.toBeNull()
      expect(composer?.previousElementSibling).toBe(conversation)

      // 历史视图（宽屏内联侧栏 / 窄屏抽屉）共用对话内容列，输入器仍在。
      await act(async () => {
        useAgentStore.setState({ activeView: 'history' })
      })
      expect(panel?.querySelector('[data-agent-composer]')).not.toBeNull()
      expect(panel?.querySelector('[data-agent-composer] textarea')).not.toBeNull()
    } finally {
      await page.cleanup()
    }
  })
})
