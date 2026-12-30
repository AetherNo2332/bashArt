import { EMPTY_APPEARANCE_UPDATES } from '@/capabilities/policysettings'
import { afterAll, beforeEach, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { IdentityProfile } from '@/capabilities/identity'
import type { FeaturesProjection, PublicAppearance } from '@/capabilities/policysettings'

const win = new Window({ url: 'http://localhost:5273/?lang=zh-CN' })
const scope = globalThis as unknown as Record<string, unknown>
Object.assign(scope, {
  window: win,
  document: win.document,
  navigator: win.navigator,
  localStorage: win.localStorage,
  HTMLElement: win.HTMLElement,
  HTMLInputElement: win.HTMLInputElement,
  HTMLTextAreaElement: win.HTMLTextAreaElement,
  HTMLButtonElement: win.HTMLButtonElement,
  HTMLFormElement: win.HTMLFormElement,
  SVGElement: win.SVGElement,
  Element: win.Element,
  Node: win.Node,
  NodeFilter: win.NodeFilter,
  Event: win.Event,
  CustomEvent: win.CustomEvent,
  EventTarget: win.EventTarget,
  FocusEvent: win.FocusEvent,
  PointerEvent: win.PointerEvent ?? win.MouseEvent,
  MouseEvent: win.MouseEvent,
  KeyboardEvent: win.KeyboardEvent,
  DocumentFragment: win.DocumentFragment,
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
let fetchCalls: string[] = []
let releaseSse: (() => void) | null = null

globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
  const url = String(input)
  const method = init?.method ?? 'GET'
  fetchCalls.push(`${method} ${url}`)

  if (url.includes('/agent/conversations/messages') && method === 'POST') {
    return new Response(
      JSON.stringify({
        session_id: 's-new-1',
        message_id: 'm-1',
        revision: 1,
        replayed: false,
        run_id: 'r-1',
      }),
      { status: 200, headers: { 'Content-Type': 'application/json' } },
    )
  }

  if (url.includes('/agent/runs/r-1/events')) {
    const encoder = new TextEncoder()
    const stream = new ReadableStream<Uint8Array>({
      start(controller) {
        controller.enqueue(
          encoder.encode(
            `data: ${JSON.stringify({
              seq: 0,
              run_id: 'r-1',
              kind: 'snapshot',
              at: '2026-12-25T00:00:00Z',
              run: {
                id: 'r-1',
                session_id: 's-new-1',
                scope: { type: 'platform', id: 'self' },
                status: 'running',
                latest_seq: 1,
                event_count: 1,
                cleanup_pending: false,
                created_at: '2026-12-25T00:00:00Z',
                updated_at: '2026-12-25T00:00:00Z',
              },
            })}\n\n`,
          ),
        )
        controller.enqueue(
          encoder.encode(
            `data: ${JSON.stringify({
              seq: 1,
              run_id: 'r-1',
              kind: 'text_delta',
              at: '2026-12-25T00:00:01Z',
              text: '流式不中断',
            })}\n\n`,
          ),
        )
        releaseSse = () => {
          try {
            controller.enqueue(
              encoder.encode(
                `data: ${JSON.stringify({
                  seq: 2,
                  run_id: 'r-1',
                  kind: 'terminal',
                  at: '2026-12-25T00:00:02Z',
                  status: 'succeeded',
                })}\n\n`,
              ),
            )
            controller.close()
          } catch {
            // already closed/aborted
          }
        }
        init?.signal?.addEventListener(
          'abort',
          () => {
            try {
              controller.close()
            } catch {
              // ignore
            }
          },
          { once: true },
        )
      },
    })
    return new Response(stream, {
      status: 200,
      headers: { 'Content-Type': 'text/event-stream' },
    })
  }

  if (url.includes('/agent/sessions/s-new-1/queue')) {
    return new Response(
      JSON.stringify({ session_id: 's-new-1', paused: false, revision: 1, items: [] }),
      { status: 200, headers: { 'Content-Type': 'application/json' } },
    )
  }

  if (url.includes('/agent/sessions') && method === 'GET') {
    return new Response(JSON.stringify({ sessions: [] }), {
      status: 200,
      headers: { 'Content-Type': 'application/json' },
    })
  }

  if (url.includes('/api/models')) {
    return new Response(JSON.stringify([]), {
      status: 200,
      headers: { 'Content-Type': 'application/json' },
    })
  }

  return new Response(JSON.stringify({}), {
    status: 200,
    headers: { 'Content-Type': 'application/json' },
  })
}) as unknown as typeof fetch

afterAll(() => {
  globalThis.fetch = originalFetch
})

beforeEach(() => {
  fetchCalls = []
  releaseSse = null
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

const DEFAULT_APPEARANCE: PublicAppearance = {
  brandName: 'BashArt',
  loginTitle: '',
  loginDescription: '',
  logoLight: '',
  logoDark: '',
  loginVideo: '',
  loginPoster: '',
  loginAutoplay: false,
  seoTitle: '',
  seoDescription: '',
  seoKeywords: '',
  footerCopyright: '',
  icpEnabled: false,
  icpNumber: '',
  purchaseLink: '',
  updates: { ...EMPTY_APPEARANCE_UPDATES, releases: [] },
}

const DEFAULT_FEATURES: FeaturesProjection = {
  configured: true,
  features: {
    welcomeEnabled: false,
    creditsEnabled: false,
    customChannelsEnabled: false,
    frontendModelsEnabled: false,
    taskCenterEnabled: false,
    pluginCenterEnabled: false,
    systemPluginsVisibleToUsers: false,
    inspirationSourcesVisible: false,
    timelineTranscriptionEnabled: false,
    shortDramaEnabled: false,
    imageWorkbenchEnabled: false,
    videoWorkbenchEnabled: false,
    ecommerceEnabled: false,
    ecommerceVideoEnabled: false,
  },
}

describe('AgentRoute 与 AppShell', () => {
  test('/agent/new 首发拿到 sessionId 后 replace 到 /agent/:sid（无 state），且不重拉 getSession 不断 SSE', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { QueryClient, QueryClientProvider } = await import('@tanstack/react-query')
    const { MemoryRouter, Route, Routes, useLocation } = await import('react-router-dom')
    const { DeviceProvider } = await import('@/shared/device/device-context')
    const { createFakeDevicePorts } = await import('@/foundation/device')
    const { TooltipProvider } = await import('@/shared/ui/tooltip')
    const { IdentitySessionProvider, IDENTITY_PROFILE_QUERY_KEY } = await import('../providers/identity-session')
    const { initI18n, changeLocale } = await import('@/i18n')
    const { AgentRoute } = await import('./agent-route')
    await initI18n()
    await changeLocale('zh-CN')

    const user = profile('u-1')
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    client.setQueryData(IDENTITY_PROFILE_QUERY_KEY, user)

    let currentPath = ''
    let currentState: unknown = 'unset'
    function Probe() {
      const loc = useLocation()
      currentPath = loc.pathname
      currentState = loc.state
      return null
    }

    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)
    try {
      await act(async () => {
        root.render(
          createElement(
            QueryClientProvider,
            { client },
            createElement(
              IdentitySessionProvider,
              {
                loadProfile: async () => user,
                children: createElement(
                  DeviceProvider,
                  { ports: createFakeDevicePorts() },
                  createElement(
                    TooltipProvider,
                    null,
                    createElement(
                      MemoryRouter,
                      {
                        initialEntries: [
                          {
                            pathname: '/agent/new',
                            state: {
                              prompt: 'hello route',
                              idempotencyKey: 'rk-1',
                              accountScope: 'u-1',
                            },
                          },
                        ],
                      },
                      createElement(Probe),
                      createElement(
                        Routes,
                        null,
                        createElement(Route, { path: '/agent/new', element: createElement(AgentRoute) }),
                        createElement(Route, { path: '/agent/:sessionId', element: createElement(AgentRoute) }),
                      ),
                    ),
                  ),
                ),
              },
            ),
          ),
        )
      })

      await waitFor(() => currentPath === '/agent/s-new-1')
      expect(currentState).toBeNull()
      await waitFor(() => (host.textContent ?? '').includes('流式不中断'))
      expect(fetchCalls.some((call) => call.endsWith('/agent/sessions/s-new-1'))).toBe(false)
      expect(fetchCalls.filter((call) => call.includes('/agent/runs/r-1/events'))).toHaveLength(1)
      releaseSse?.()
    } finally {
      releaseSse?.()
      await act(async () => {
        root.unmount()
      })
      host.remove()
      client.clear()
    }
  })

  test('AppShell 在 /agent/* 保留顶栏、固定视口 overflow-hidden，且绝不挂载浮窗 [data-agent-panel]', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { QueryClient, QueryClientProvider } = await import('@tanstack/react-query')
    const { MemoryRouter, Route, Routes } = await import('react-router-dom')
    const { DeviceProvider } = await import('@/shared/device/device-context')
    const { createFakeDevicePorts } = await import('@/foundation/device')
    const { TooltipProvider } = await import('@/shared/ui/tooltip')
    const { IdentitySessionProvider, IDENTITY_PROFILE_QUERY_KEY } = await import('../providers/identity-session')
    const { PublicSettingsProvider } = await import('../providers/public-settings-provider')
    const { ThemeProvider } = await import('../providers/theme-provider')
    const { initI18n, changeLocale } = await import('@/i18n')
    const { AppShell } = await import('../layout/app-shell')
    await initI18n()
    await changeLocale('zh-CN')

    const user = profile('u-1')
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    client.setQueryData(IDENTITY_PROFILE_QUERY_KEY, user)

    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)
    try {
      await act(async () => {
        root.render(
          createElement(
            QueryClientProvider,
            { client },
            createElement(
              PublicSettingsProvider,
              {
                loadSettings: async () => ({
                  appearance: DEFAULT_APPEARANCE,
                  features: DEFAULT_FEATURES,
                }),
                children: createElement(
                  ThemeProvider,
                  {
                    children: createElement(
                      IdentitySessionProvider,
                      {
                        loadProfile: async () => user,
                        children: createElement(
                          DeviceProvider,
                          { ports: createFakeDevicePorts() },
                          createElement(
                            TooltipProvider,
                            null,
                            createElement(
                              MemoryRouter,
                              { initialEntries: ['/agent/s-1'] },
                              createElement(
                                Routes,
                                null,
                                createElement(
                                  Route,
                                  { path: '/', element: createElement(AppShell) },
                                  createElement(Route, {
                                    path: 'agent/:sessionId',
                                    element: createElement('div', { 'data-agent-outlet': '' }),
                                  }),
                                ),
                              ),
                            ),
                          ),
                        ),
                      },
                    ),
                  },
                ),
              },
            ),
          ),
        )
      })

      await waitFor(() => host.querySelector('[data-agent-outlet]') !== null)
      await act(async () => {
        win.window.dispatchEvent(new win.KeyboardEvent('keydown', { key: 'j', ctrlKey: true, bubbles: true }))
        await new Promise((resolve) => setTimeout(resolve, 30))
      })
      expect(host.querySelector('header')).not.toBeNull()
      expect(host.firstElementChild?.className).toContain('overflow-hidden')
      expect(host.querySelector('[data-agent-panel]')).toBeNull()
    } finally {
      await act(async () => {
        root.unmount()
      })
      host.remove()
      client.clear()
    }
  })
})
