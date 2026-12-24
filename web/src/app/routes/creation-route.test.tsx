import { afterAll, beforeEach, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { IdentityProfile } from '@/capabilities/identity'
import type { CanvasSessionPorts } from '@/features/canvas'

const win = new Window({ url: 'http://localhost:5273/?lang=zh-CN' })
const scope = globalThis as unknown as Record<string, unknown>
Object.assign(scope, {
  window: win,
  document: win.document,
  navigator: win.navigator,
  HTMLElement: win.HTMLElement,
  HTMLInputElement: win.HTMLInputElement,
  HTMLTextAreaElement: win.HTMLTextAreaElement,
  HTMLButtonElement: win.HTMLButtonElement,
  Element: win.Element,
  Node: win.Node,
  Event: win.Event,
  MouseEvent: win.MouseEvent,
  KeyboardEvent: win.KeyboardEvent,
  getComputedStyle: win.getComputedStyle.bind(win),
  requestAnimationFrame: (callback: (time: number) => void) =>
    setTimeout(() => callback(Date.now()), 0),
  cancelAnimationFrame: (handle: number) => clearTimeout(handle),
  IS_REACT_ACT_ENVIRONMENT: true,
})

class StubResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}
scope.ResizeObserver = StubResizeObserver

const originalFetch = globalThis.fetch
let fetchCalls: string[] = []
const fakeFetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
  fetchCalls.push(`${init?.method ?? 'GET'} ${String(input)}`)
  return await new Promise<Response>((_resolve, reject) => {
    const signal = init?.signal
    const abort = () => reject(Object.assign(new Error('aborted'), { name: 'AbortError' }))
    if (signal?.aborted) {
      abort()
      return
    }
    signal?.addEventListener('abort', abort, { once: true })
  })
}) as unknown as typeof fetch
globalThis.fetch = fakeFetch

afterAll(() => {
  globalThis.fetch = originalFetch
})

beforeEach(() => {
  fetchCalls = []
  win.document.body.innerHTML = ''
})

function profile(userId: string): IdentityProfile {
  return {
    user_id: userId,
    username: userId,
    email: `${userId}@example.com`,
    email_verified: true,
    display_name: userId,
    role: 'user',
    status: 'active',
    avatar_mode: 'preset',
    avatar_preset: 'default',
    avatar_version: 1,
    created_at: '2026-01-01T00:00:00Z',
  }
}

async function waitFor(check: () => boolean, timeoutMs = 8000): Promise<void> {
  const { act } = await import('react')
  const start = Date.now()
  while (!check()) {
    if (Date.now() - start > timeoutMs) throw new Error('waitFor timeout')
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 10))
    })
  }
}

async function mountRoute() {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { QueryClient, QueryClientProvider } = await import('@tanstack/react-query')
  const { MemoryRouter, useLocation } = await import('react-router-dom')
  const { DeviceProvider } = await import('@/shared/device/device-context')
  const { createFakeDevicePorts } = await import('@/foundation/device')
  const { CanvasPortsProvider } = await import('@/features/canvas')
  const { IdentitySessionProvider, IDENTITY_PROFILE_QUERY_KEY } = await import('../providers/identity-session')
  const { initI18n, changeLocale } = await import('@/i18n')
  const { CreationHomeRoute } = await import('./creation-route')
  await initI18n()
  await changeLocale('zh-CN')

  let currentProfile = profile('u-1')
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  client.setQueryData(IDENTITY_PROFILE_QUERY_KEY, currentProfile)
  const canvasPorts = { library: undefined } as unknown as CanvasSessionPorts

  let currentPath = ''
  function LocationProbe() {
    currentPath = useLocation().pathname
    return null
  }

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)

  await act(async () => {
    root.render(
      createElement(
        QueryClientProvider,
        { client },
        createElement(
          IdentitySessionProvider,
          {
            loadProfile: async () => currentProfile,
            children: createElement(
              DeviceProvider,
              { ports: createFakeDevicePorts() },
              createElement(
                CanvasPortsProvider,
                { value: canvasPorts },
                createElement(
                  MemoryRouter,
                  { initialEntries: ['/'] },
                  createElement(LocationProbe),
                  createElement(CreationHomeRoute),
                ),
              ),
            ),
          },
        ),
      ),
    )
  })

  const settle = async () => {
    await act(async () => {
      await new Promise<void>((resolve) => setTimeout(resolve, 0))
    })
  }

  const typePrompt = async (text: string) => {
    const textarea = host.querySelector('textarea') as HTMLTextAreaElement | null
    expect(textarea).not.toBeNull()
    const setter = Object.getOwnPropertyDescriptor(win.HTMLTextAreaElement.prototype, 'value')!.set!
    await act(async () => {
      setter.call(textarea, text)
      textarea!.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)
    })
  }

  const clickSend = async () => {
    const button = host.querySelector(
      'button[aria-label="发送"], button[aria-label="Send"]',
    ) as HTMLButtonElement | null
    expect(button).not.toBeNull()
    await act(async () => {
      button?.click()
    })
    await settle()
  }

  return {
    host,
    client,
    currentProfile: () => currentProfile,
    setProfile: async (userId: string) => {
      currentProfile = profile(userId)
      await act(async () => {
        client.setQueryData(IDENTITY_PROFILE_QUERY_KEY, currentProfile)
      })
      await settle()
    },
    typePrompt,
    clickSend,
    path: () => currentPath,
    cleanup: async () => {
      await act(async () => {
        root.unmount()
      })
      host.remove()
      client.clear()
    },
  }
}

describe('CreationHomeRoute 首页 Agent 两态', () => {
  test('landing 发送 → 原地渲染 AgentHomeConversation，URL 保持 /；exit 回 landing', async () => {
    const page = await mountRoute()
    try {
      await waitFor(() => page.host.querySelector('textarea') !== null)
      expect(page.host.querySelector('[data-agent-home-conversation]')).toBeNull()
      expect(page.path()).toBe('/')

      await page.typePrompt('  hello  ')
      await page.clickSend()
      await waitFor(() => page.host.querySelector('[data-agent-home-conversation]') !== null)
      expect(page.host.querySelector('[data-agent-home-conversation]')).not.toBeNull()
      expect(page.path()).toBe('/')
      await waitFor(() =>
        fetchCalls.some((call) => call.includes('/agent/conversations/messages')),
      )

      const newButton = page.host.querySelector(
        'button[aria-label="新建对话"]',
      ) as HTMLButtonElement | null
      expect(newButton).not.toBeNull()
      const { act } = await import('react')
      await act(async () => {
        newButton?.click()
      })
      await waitFor(() => page.host.querySelector('[data-agent-home-conversation]') === null)
      await waitFor(() => page.host.querySelector('textarea') !== null)
      expect(page.host.querySelector('[data-agent-home-conversation]')).toBeNull()
      expect(page.path()).toBe('/')
    } finally {
      await page.cleanup()
    }
  })

  test('账号 scope 变化清空 pending 回 landing', async () => {
    const page = await mountRoute()
    try {
      await waitFor(() => page.host.querySelector('textarea') !== null)
      await page.typePrompt('hello')
      await page.clickSend()
      await waitFor(() => page.host.querySelector('[data-agent-home-conversation]') !== null)

      await page.setProfile('u-2')
      await waitFor(() => page.host.querySelector('[data-agent-home-conversation]') === null)
      await waitFor(() => page.host.querySelector('textarea') !== null)
      expect(page.host.querySelector('[data-agent-home-conversation]')).toBeNull()
    } finally {
      await page.cleanup()
    }
  })

  test('landing 草稿在账号 profile 刷新时保持', async () => {
    const page = await mountRoute()
    try {
      await waitFor(() => page.host.querySelector('textarea') !== null)
      await page.typePrompt('保留草稿')
      await page.setProfile('u-2')
      const textarea = page.host.querySelector('textarea') as HTMLTextAreaElement | null
      expect(textarea?.value).toBe('保留草稿')
    } finally {
      await page.cleanup()
    }
  })
})
