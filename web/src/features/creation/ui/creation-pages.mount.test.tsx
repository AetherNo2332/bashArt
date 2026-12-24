import { describe, expect, test } from 'bun:test'
import type { ComponentType } from 'react'
import { Window } from 'happy-dom'
import { createUnavailableCreationPorts } from '../api/unavailable-ports'
import type { CreationSessionApi } from '../hooks/use-creation-session'
import type { CreationPorts } from '../model/ports'

/**
 * creation 页面外壳挂载回归：未接入回退端口下，首页 / 会话页 / 欢迎页
 * 都要能完整渲染空态与外壳；不接真实后端、不造假数据。
 *
 * 注意：i18n 注册表由集成者收尾 `i18n:gen` 生成，本批新 key 尚未注册，
 * 因此这里只断言结构存在，不断言译文文案。
 */

const win = new Window({ url: 'http://localhost:5274/?lang=zh-CN' })
const scope = globalThis as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.HTMLDivElement = win.HTMLDivElement
scope.HTMLFormElement = win.HTMLFormElement
scope.HTMLInputElement = win.HTMLInputElement
scope.HTMLTextAreaElement = win.HTMLTextAreaElement
scope.HTMLButtonElement = win.HTMLButtonElement
scope.DocumentFragment = win.DocumentFragment
scope.Element = win.Element
scope.Node = win.Node
scope.Event = win.Event
scope.MouseEvent = win.MouseEvent
scope.KeyboardEvent = win.KeyboardEvent
scope.getComputedStyle = win.getComputedStyle.bind(win)
scope.requestAnimationFrame = (callback: (time: number) => void) =>
  setTimeout(() => callback(Date.now()), 0)
scope.cancelAnimationFrame = (handle: number) => clearTimeout(handle)
scope.IS_REACT_ACT_ENVIRONMENT = true

class StubResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}
scope.ResizeObserver = StubResizeObserver

async function renderPage(Page: ComponentType) {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { MemoryRouter } = await import('react-router-dom')
  const { initI18n } = await import('@/i18n')
  await initI18n()

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)

  await act(async () => {
    root.render(createElement(MemoryRouter, null, createElement(Page)))
  })
  return host
}

describe('creation 页面外壳（未接入回退）', () => {
  test('HomePage 渲染主输入区与画廊骨架', async () => {
    const { HomePage } = await import('./home-page')
    const host = await renderPage(HomePage)
    expect(host.querySelector('textarea')).not.toBeNull()
    expect(host.querySelector('button[aria-label]')).not.toBeNull()
    host.remove()
  })

  test('首页 V2：只保留 Agent 文本输入 + 发送按钮，无模式/模型/占位提示', async () => {
    const { act } = await import('react')
    const { HomePage } = await import('./home-page')
    const host = await renderPage(HomePage)
    expect(host.querySelector('textarea')).not.toBeNull()
    expect(host.querySelector('[data-hero-mode]')).toBeNull()
    expect(host.querySelector('[data-hero-model]')).toBeNull()
    const text = host.textContent ?? ''
    expect(text).not.toContain('模型目录、任务提交与结果订阅')
    expect(text).not.toContain('creation.generation.unavailableHint')
    expect(text).not.toContain('generation / task / eventbus')
    expect(host.querySelector('button[aria-label="发送"], button[aria-label="Send"]')).not.toBeNull()
    await act(async () => {
      await Promise.resolve()
    })
    host.remove()
  })

  test('首页 Agent 入口：登录门禁 false 保留草稿不回调；true 调用 onStartAgentConversation(trim)', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { MemoryRouter } = await import('react-router-dom')
    const { initI18n } = await import('@/i18n')
    const { HomePage } = await import('./home-page')
    await initI18n()

    const mount = async (onRequireAuth: () => boolean | Promise<boolean>) => {
      const calls: string[] = []
      const host = win.document.createElement('div')
      win.document.body.appendChild(host)
      const root = createRoot(host as unknown as HTMLDivElement)
      await act(async () => {
        root.render(
          createElement(
            MemoryRouter,
            null,
            createElement(HomePage, {
              onRequireAuth,
              onStartAgentConversation: (prompt: string) => {
                calls.push(prompt)
              },
            }),
          ),
        )
      })
      return { host, root, calls }
    }

    const findSend = (host: unknown) =>
      Array.from(
        (host as { querySelectorAll(selector: string): ArrayLike<Element> }).querySelectorAll('button'),
      ).find((item) => {
        const label = item.getAttribute('aria-label') ?? ''
        return ['发送', 'Send', 'creation.home.send'].includes(label)
      }) as HTMLButtonElement | undefined

    const typeInto = async (textarea: HTMLTextAreaElement, value: string) => {
      const setter = Object.getOwnPropertyDescriptor(win.HTMLTextAreaElement.prototype, 'value')!.set!
      await act(async () => {
        setter.call(textarea, value)
        textarea.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)
      })
    }

    const blocked = await mount(() => false)
    try {
      const textarea = blocked.host.querySelector('textarea') as unknown as HTMLTextAreaElement
      expect(textarea).not.toBeNull()
      expect(findSend(blocked.host)?.disabled).toBe(true)
      await typeInto(textarea, '  保留草稿  ')
      expect(findSend(blocked.host)?.disabled).toBe(false)
      await act(async () => {
        findSend(blocked.host)?.click()
      })
      await act(async () => {
        await Promise.resolve()
      })
      expect(blocked.calls).toEqual([])
      expect(textarea.value).toBe('  保留草稿  ')
    } finally {
      await act(async () => {
        blocked.root.unmount()
      })
      blocked.host.remove()
    }

    const allowed = await mount(async () => true)
    try {
      const textarea = allowed.host.querySelector('textarea') as unknown as HTMLTextAreaElement
      expect(textarea).not.toBeNull()
      await typeInto(textarea, '  写一个故事  ')
      await act(async () => {
        findSend(allowed.host)?.click()
      })
      await act(async () => {
        await Promise.resolve()
      })
      expect(allowed.calls).toEqual(['写一个故事'])
    } finally {
      await act(async () => {
        allowed.root.unmount()
      })
      allowed.host.remove()
    }
  })

  test('CreatePage 渲染工具条 / 消息空态 / composer', async () => {
    const { CreatePage } = await import('./create-page')
    const host = await renderPage(CreatePage)
    expect(host.querySelector('textarea')).not.toBeNull()
    expect(host.querySelector('button')).not.toBeNull()
    host.remove()
  })

  test('WelcomePage 渲染独立整页与外观切换', async () => {
    const { WelcomePage } = await import('./welcome-page')
    const host = await renderPage(WelcomePage)
    expect(host.querySelector('a[href="/create"]')).not.toBeNull()
    expect(host.querySelector('[role="group"]')).not.toBeNull()
    host.remove()
  })
})

/** 端口可用、提交回执可计数的窄测端口；仅测试内使用，不进生产链路。 */
function gateTestPorts(submitGeneration: CreationPorts['submitGeneration']): CreationPorts {
  return {
    ...createUnavailableCreationPorts(),
    available: true,
    submitGeneration,
  }
}

interface SessionHandle {
  session: () => CreationSessionApi
  setDraft: (text: string) => Promise<void>
  submit: () => Promise<boolean>
  /** 不经 act 包装地触发 submit，便于在 gate 挂起时检查“ resolve 前不调端口”。 */
  submitRaw: () => Promise<boolean>
  cleanup: () => Promise<void>
}

async function mountSession(
  ports: CreationPorts,
  onRequireAuth?: () => boolean | Promise<boolean>,
): Promise<SessionHandle> {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { initI18n } = await import('@/i18n')
  const { useCreationSession } = await import('../hooks/use-creation-session')
  await initI18n()

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  let current!: CreationSessionApi
  function Harness() {
    current = useCreationSession(ports, onRequireAuth)
    return null
  }
  await act(async () => {
    root.render(createElement(Harness))
  })

  return {
    session: () => current,
    async setDraft(text) {
      await act(async () => {
        current.setDraft(text)
      })
    },
    async submit() {
      let result = false
      await act(async () => {
        result = await current.submit()
      })
      return result
    },
    submitRaw: () => current.submit(),
    async cleanup() {
      await act(async () => {
        root.unmount()
      })
      host.remove()
    },
  }
}

describe('creation 游客起草发送门禁', () => {
  test('gate 返回 false：不调用 submitGeneration，也不追加假消息', async () => {
    let calls = 0
    const ports = gateTestPorts(() => {
      calls += 1
      return Promise.resolve({ taskId: 'task-should-not-happen' })
    })
    const handle = await mountSession(ports, () => false)
    try {
      await handle.setDraft('  起草一段提示词  ')
      expect(await handle.submit()).toBe(false)
      expect(calls).toBe(0)
      expect(handle.session().messages).toHaveLength(0)
      expect(handle.session().busy).toBe(false)
    } finally {
      await handle.cleanup()
    }
  })

  test('gate 返回 true：继续走到端口提交，且不伪造消息', async () => {
    const prompts: string[] = []
    let calls = 0
    const ports = gateTestPorts((request) => {
      calls += 1
      prompts.push(request.prompt)
      return Promise.resolve({ taskId: 'task-1' })
    })
    const handle = await mountSession(ports, () => true)
    try {
      await handle.setDraft('  起草一段提示词  ')
      expect(await handle.submit()).toBe(true)
      expect(calls).toBe(1)
      expect(prompts).toEqual(['起草一段提示词'])
      expect(handle.session().messages).toHaveLength(0)
    } finally {
      await handle.cleanup()
    }
  })

  test('未注入 gate：默认视为已登录，独立 mount 场景行为不变', async () => {
    let calls = 0
    const ports = gateTestPorts(() => {
      calls += 1
      return Promise.resolve({ taskId: 'task-2' })
    })
    const handle = await mountSession(ports)
    try {
      await handle.setDraft('draft')
      expect(await handle.submit()).toBe(true)
      expect(calls).toBe(1)
    } finally {
      await handle.cleanup()
    }
  })

  test('异步 gate：resolve 前不调端口，resolve 后 true 继续 / false 中止', async () => {
    const { act } = await import('react')
    for (const gateResult of [true, false]) {
      let calls = 0
      let resolveGate!: (value: boolean) => void
      const gatePromise = new Promise<boolean>((resolve) => {
        resolveGate = resolve
      })
      const ports = gateTestPorts(() => {
        calls += 1
        return Promise.resolve({ taskId: 'async-task' })
      })
      const handle = await mountSession(ports, () => gatePromise)
      try {
        await handle.setDraft('异步草稿')
        // gate 仍 pending：submit 挂起，不触碰提交端口，也不伪造消息。
        const waiting = handle.submitRaw()
        await Promise.resolve()
        expect(calls).toBe(0)
        expect(handle.session().messages).toHaveLength(0)

        let result = false
        await act(async () => {
          resolveGate(gateResult)
          result = await waiting
        })
        expect(result).toBe(gateResult)
        expect(calls).toBe(gateResult ? 1 : 0)
        expect(handle.session().messages).toHaveLength(0)
      } finally {
        await handle.cleanup()
      }
    }
  })

  test('两处发送按钮 disabled 只由草稿决定：非空草稿 + 端口不可用仍可点', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { MemoryRouter } = await import('react-router-dom')
    const { initI18n } = await import('@/i18n')
    const { HomePage } = await import('./home-page')
    const { CreatePage } = await import('./create-page')
    await initI18n()

    const sendLabels = ['生成', '发送', 'Generate', 'Send', 'creation.action.send', 'creation.composer.send']
    for (const Page of [HomePage, CreatePage]) {
      const host = win.document.createElement('div')
      win.document.body.appendChild(host)
      const root = createRoot(host as unknown as HTMLDivElement)
      try {
        await act(async () => {
          root.render(createElement(MemoryRouter, null, createElement(Page)))
        })
        const textarea = host.querySelector('textarea') as HTMLTextAreaElement | null
        expect(textarea).not.toBeNull()
        const findSend = () =>
          Array.from(host.querySelectorAll('button')).find(
            (button) =>
              sendLabels.includes((button.textContent ?? '').trim()) ||
              sendLabels.includes(button.getAttribute('aria-label') ?? ''),
          ) as HTMLButtonElement | undefined

        const initial = findSend()
        expect(initial).not.toBeUndefined()
        expect(initial?.disabled).toBe(true)

        const setter = Object.getOwnPropertyDescriptor(win.HTMLTextAreaElement.prototype, 'value')!.set!
        await act(async () => {
          setter.call(textarea!, 'draft text')
          textarea!.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)
        })

        const unlocked = findSend()
        expect(unlocked).not.toBeUndefined()
        expect(unlocked?.disabled).toBe(false)
      } finally {
        await act(async () => {
          root.unmount()
        })
        host.remove()
      }
    }
  })
})
