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
  HTMLFormElement: win.HTMLFormElement,
  DocumentFragment: win.DocumentFragment,
  Element: win.Element,
  Node: win.Node,
  Event: win.Event,
  CustomEvent: win.CustomEvent,
  EventTarget: win.EventTarget,
  FocusEvent: win.FocusEvent,
  PointerEvent: win.PointerEvent ?? win.MouseEvent,
  MouseEvent: win.MouseEvent,
  KeyboardEvent: win.KeyboardEvent,
  SVGElement: win.SVGElement,
  NodeFilter: win.NodeFilter,
  MutationObserver: win.MutationObserver,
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
const homeRequests = [
  'GET /api/models',
  'GET https://raw.githubusercontent.com/LearnPrompt/awesome-seedance/main/data/case-taxonomy.json',
  'GET https://raw.githubusercontent.com/LearnPrompt/awesome-seedance/main/data/cases.json',
  'GET https://raw.githubusercontent.com/YouMind-OpenLab/awesome-nano-banana-pro-prompts/main/README_zh.md',
  'GET https://raw.githubusercontent.com/f/awesome-chatgpt-prompts/main/prompts.csv',
]
let fetchCalls: string[] = []
globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
  const url = String(input)
  const method = init?.method ?? 'GET'
  fetchCalls.push(`${method} ${url}`)
  if (method === 'GET' && url === '/api/models') {
    return new Response(
      JSON.stringify([
        {
          id: 'm-1',
          code: 'text-a',
          name: 'Text A',
          capability: 'text',
          enabled: true,
          sort_order: 1,
          reasoning: { supported: true, levels: ['low', 'high'], default: 'low' },
        },
        {
          id: 'm-2',
          code: 'text-b',
          name: 'Text B',
          capability: 'text',
          enabled: true,
          sort_order: 2,
          reasoning: { supported: false, levels: [] },
        },
      ]),
      { status: 200, headers: { 'Content-Type': 'application/json' } },
    )
  }
  if (url.startsWith('https://raw.githubusercontent.com/')) return new Response(null, { status: 503 })
  throw new Error(`unexpected fetch in CreationHomeRoute test: ${method} ${url}`)
}) as unknown as typeof fetch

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

async function mountRoute(initialProfile: IdentityProfile | null = profile('u-1')) {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { QueryClient, QueryClientProvider } = await import('@tanstack/react-query')
  const { MemoryRouter, Route, Routes, useLocation } = await import('react-router-dom')
  const { DeviceProvider } = await import('@/shared/device/device-context')
  const { ToastProvider } = await import('@/shared/ui/toast')
  const { createFakeDevicePorts } = await import('@/foundation/device')
  const { CanvasPortsProvider } = await import('@/features/canvas')
  const { IdentitySessionProvider, IDENTITY_PROFILE_QUERY_KEY } = await import('../providers/identity-session')
  const { initI18n, changeLocale } = await import('@/i18n')
  const { CreationHomeRoute } = await import('./creation-route')
  await initI18n()
  await changeLocale('zh-CN')

  let currentProfile = initialProfile
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  client.setQueryData(IDENTITY_PROFILE_QUERY_KEY, currentProfile)
  const canvasPorts = { library: undefined } as unknown as CanvasSessionPorts

  let currentPath = ''
  let currentState: unknown = null
  function LocationProbe() {
    const loc = useLocation()
    currentPath = loc.pathname
    currentState = loc.state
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
                ToastProvider,
                null,
                createElement(
                  CanvasPortsProvider,
                  { value: canvasPorts },
                  createElement(
                    MemoryRouter,
                    { initialEntries: ['/'] },
                    createElement(LocationProbe),
                    createElement(
                      Routes,
                      null,
                      createElement(Route, { path: '/', element: createElement(CreationHomeRoute) }),
                      createElement(Route, {
                        path: '/agent/new',
                        element: createElement('div', { 'data-agent-new-sentinel': '' }),
                      }),
                    ),
                  ),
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
    state: () => currentState,
    cleanup: async () => {
      await act(async () => {
        root.unmount()
      })
      host.remove()
      client.clear()
    },
  }
}

describe('CreationHomeRoute 首页入口跳 /agent/new', () => {
  test('已登录发送 → 仅请求公开模型与灵感来源，并携带 { prompt, idempotencyKey, accountScope, modelId, reasoningLevel }', async () => {
    const page = await mountRoute(profile('u-1'))
    try {
      await waitFor(() => {
        const trigger = page.host.querySelector('[aria-label="对话模型 / 推理强度"]') as HTMLButtonElement | null
        return trigger !== null && trigger.disabled === false
      })
      await page.typePrompt('  hello agent  ')
      await page.clickSend()
      await waitFor(() => page.path() === '/agent/new')
      expect(page.host.querySelector('[data-agent-new-sentinel]')).not.toBeNull()
      expect(page.state()).toMatchObject({
        prompt: 'hello agent',
        accountScope: 'u-1',
        modelId: 'text-a',
        reasoningLevel: 'off',
      })
      const start = page.state() as { idempotencyKey?: string }
      expect(typeof start.idempotencyKey).toBe('string')
      expect((start.idempotencyKey ?? '').length).toBeGreaterThan(0)
      expect([...fetchCalls].sort()).toEqual(homeRequests)
    } finally {
      await page.cleanup()
    }
  })

  test('未登录发送 → 停留 / 并保留草稿，仅请求公开模型与灵感来源（不发起会话请求）', async () => {
    const page = await mountRoute(null)
    try {
      await waitFor(() => page.host.querySelector('textarea') !== null)
      await page.typePrompt('游客草稿')
      await page.clickSend()
      await new Promise((resolve) => setTimeout(resolve, 30))
      expect(page.path()).toBe('/')
      const textarea = page.host.querySelector('textarea') as HTMLTextAreaElement | null
      expect(textarea?.value).toBe('游客草稿')
      expect(page.host.querySelector('[data-inspiration-error]')?.textContent).toContain('HTTP 503')
      expect(page.host.querySelector('[data-inspiration-card]')).toBeNull()
      expect([...fetchCalls].sort()).toEqual(homeRequests)
    } finally {
      await page.cleanup()
    }
  })

  test('landing 草稿在账号 profile 刷新时保持', async () => {
    const page = await mountRoute(profile('u-1'))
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
