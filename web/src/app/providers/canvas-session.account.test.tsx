import { afterAll, beforeEach, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { IdentityProfile } from '@/capabilities/identity'
import type { CanvasSessionPorts } from '@/features/canvas'
import type { ProfileLoader } from './identity-session'

/**
 * 首页会话与 identity 单一真源绑定：
 * - 游客（profile=null）不注入画布目录端口、不发 GET /api/canvases；
 * - 已登录时目录端口使用真实 profile.user_id 作为 accountScope；
 * - 切换账号重建端口，旧账号摘要立即清空并重拉新账号列表。
 */

const win = new Window({ url: 'http://localhost:5274/?lang=zh-CN' })
const scope = globalThis as unknown as Record<string, unknown>
Object.assign(scope, {
  window: win,
  document: win.document,
  navigator: win.navigator,
  HTMLElement: win.HTMLElement,
  HTMLButtonElement: win.HTMLButtonElement,
  HTMLFormElement: win.HTMLFormElement,
  HTMLInputElement: win.HTMLInputElement,
  HTMLTextAreaElement: win.HTMLTextAreaElement,
  SVGElement: win.SVGElement,
  DocumentFragment: win.DocumentFragment,
  ResizeObserver: class {
    observe() {}
    unobserve() {}
    disconnect() {}
  },
  Element: win.Element,
  Node: win.Node,
  Event: win.Event,
  MouseEvent: win.MouseEvent,
  KeyboardEvent: win.KeyboardEvent,
  getComputedStyle: win.getComputedStyle.bind(win),
  requestAnimationFrame: (callback: (time: number) => void) => setTimeout(() => callback(Date.now()), 0),
  cancelAnimationFrame: (handle: number) => clearTimeout(handle),
  IS_REACT_ACT_ENVIRONMENT: true,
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

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'content-type': 'application/json' },
  })
}

let fetchCalls: string[] = []
let activeUserId = ''
let holdCanvasForUserId: string | null = null
let releaseHeldCanvas: (() => void) | null = null

const originalFetch = globalThis.fetch
const fakeFetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
  const url = String(input)
  const method = init?.method ?? 'GET'
  fetchCalls.push(`${method} ${url}`)
  if (url === '/api/canvases' && method === 'GET') {
    const requestedUser = activeUserId
    if (holdCanvasForUserId !== null && requestedUser === holdCanvasForUserId) {
      await new Promise<void>((resolve) => {
        releaseHeldCanvas = resolve
        init?.signal?.addEventListener('abort', () => resolve(), { once: true })
      })
    }
    return jsonResponse({
      data: {
        items: [
          {
            id: `${requestedUser}-canvas`,
            title: `${requestedUser} canvas`,
            nodeCount: 1,
            createdAt: '2026-12-20T00:00:00Z',
            updatedAt: '2026-12-20T00:00:00Z',
          },
        ],
      },
    })
  }
  if (url.includes('/public/drawing-engine')) {
    return jsonResponse({ default_engine: 'excalidraw' })
  }
  return jsonResponse({ data: null })
}) as unknown as typeof fetch
globalThis.fetch = fakeFetch

const originalCanvasBackend = (import.meta.env as Record<string, unknown>).VITE_CANVAS_BACKEND
;(import.meta.env as Record<string, unknown>).VITE_CANVAS_BACKEND = 'http'

afterAll(() => {
  globalThis.fetch = originalFetch
  if (originalCanvasBackend === undefined) {
    delete (import.meta.env as Record<string, unknown>).VITE_CANVAS_BACKEND
  } else {
    ;(import.meta.env as Record<string, unknown>).VITE_CANVAS_BACKEND = originalCanvasBackend
  }
})

beforeEach(() => {
  fetchCalls = []
  activeUserId = ''
  holdCanvasForUserId = null
  releaseHeldCanvas = null
  win.document.body.innerHTML = ''
})

async function mountCanvasSession(loadProfile: ProfileLoader) {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { MemoryRouter } = await import('react-router-dom')
  const { QueryClient, QueryClientProvider } = await import('@tanstack/react-query')
  const { DeviceProvider } = await import('@/shared/device/device-context')
  const { createFakeDevicePorts } = await import('@/foundation/device')
  const { IdentitySessionProvider, IDENTITY_PROFILE_QUERY_KEY } = await import('./identity-session')
  const { CanvasSessionProvider } = await import('./canvas-session')
  const { useCanvasPorts } = await import('@/features/canvas')
  const { HomePage } = await import('@/features/creation')
  const { initI18n, changeLocale } = await import('@/i18n')
  await initI18n()
  await changeLocale('zh-CN')

  let latestPorts: CanvasSessionPorts | null = null
  function Probe() {
    const ports = useCanvasPorts()
    latestPorts = ports
    return createElement(HomePage, { canvasLibrary: ports.library })
  }

  const device = createFakeDevicePorts()
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(
      createElement(
        MemoryRouter,
        null,
        createElement(
          QueryClientProvider,
          { client },
          createElement(
            IdentitySessionProvider,
            {
              loadProfile,
              children: createElement(
                DeviceProvider,
                { ports: device },
                createElement(CanvasSessionProvider, null, createElement(Probe)),
              ),
            },
          ),
        ),
      ),
    )
  })

  const settle = async (rounds = 8) => {
    for (let i = 0; i < rounds; i += 1) {
      await act(async () => {
        await new Promise<void>((resolve) => setTimeout(resolve, 5))
      })
    }
  }

  const openCanvasesTab = async () => {
    const tabs = Array.from(host.querySelectorAll('[role="tab"]'))
    const canvasesTab = tabs[1] as unknown as HTMLButtonElement | undefined
    expect(canvasesTab).toBeDefined()
    await act(async () => {
      canvasesTab?.click()
    })
    await settle()
  }

  return {
    host,
    act,
    settle,
    openCanvasesTab,
    ports: () => latestPorts,
    switchProfile: async (next: IdentityProfile) => {
      await act(async () => {
        client.setQueryData(IDENTITY_PROFILE_QUERY_KEY, next)
      })
    },
    cleanup: async () => {
      await act(async () => root.unmount())
      host.remove()
      client.clear()
    },
  }
}

describe('CanvasSessionProvider 游客/登录/切号', () => {
  test('游客不注入目录端口，没有 GET /api/canvases，最近画布显示温和说明而非告警', async () => {
    const view = await mountCanvasSession(async () => null)
    try {
      await view.settle()
      await view.openCanvasesTab()
      expect(view.ports()).not.toBeNull()
      expect(view.ports()?.library).toBeUndefined()
      expect(view.ports()?.accountScope).toBe('unauthenticated')
      expect(fetchCalls.filter((call) => call.includes('/api/canvases'))).toEqual([])
      expect(view.host.querySelector('[data-recent-canvases-unavailable]')).not.toBeNull()
      expect(view.host.querySelector('[data-recent-canvases-error]')).toBeNull()
      expect(view.host.querySelector('[role="alert"]')).toBeNull()
      expect(view.host.textContent).not.toContain('重试')
    } finally {
      await view.cleanup()
    }
  })

  test('已登录：目录端口注入真实 profile.user_id，只在会话就绪后拉取一次列表', async () => {
    activeUserId = 'user-42'
    const view = await mountCanvasSession(async () => profile('user-42'))
    try {
      await view.settle()
      await view.openCanvasesTab()
      expect(view.ports()?.accountScope).toBe('user-42')
      expect(view.ports()?.library?.accountScope).toBe('user-42')
      expect(view.ports()?.library?.status).toBe('ready')
      expect(fetchCalls.filter((call) => call === 'GET /api/canvases')).toHaveLength(1)
      expect(view.host.querySelector('[data-recent-canvas-card="user-42-canvas"]')).not.toBeNull()
      expect(view.host.textContent).toContain('user-42 canvas')
    } finally {
      await view.cleanup()
    }
  })

  test('切换账号重建端口、立即清掉旧账号摘要，并以新 accountScope 重拉', async () => {
    activeUserId = 'user-a'
    const view = await mountCanvasSession(async () => profile('user-a'))
    try {
      await view.settle()
      await view.openCanvasesTab()
      expect(view.ports()?.library?.accountScope).toBe('user-a')
      expect(view.host.querySelector('[data-recent-canvas-card="user-a-canvas"]')).not.toBeNull()
      expect(fetchCalls.filter((call) => call === 'GET /api/canvases')).toHaveLength(1)

      activeUserId = 'user-b'
      holdCanvasForUserId = 'user-b'
      await view.switchProfile(profile('user-b'))
      await view.settle()
      expect(view.ports()?.accountScope).toBe('user-b')
      expect(view.ports()?.library?.accountScope).toBe('user-b')
      expect(fetchCalls.filter((call) => call === 'GET /api/canvases')).toHaveLength(2)
      // 新账号列表尚未返回时，旧账号卡片已消失并显示加载骨架，不短暂展示上一账号数据。
      expect(view.host.querySelector('[data-recent-canvas-card="user-a-canvas"]')).toBeNull()
      expect(view.host.querySelector('[data-recent-canvases-loading]')).not.toBeNull()

      await view.act(async () => {
        releaseHeldCanvas?.()
      })
      await view.settle()
      expect(view.host.querySelector('[data-recent-canvas-card="user-b-canvas"]')).not.toBeNull()
      expect(view.host.querySelector('[data-recent-canvas-card="user-a-canvas"]')).toBeNull()
    } finally {
      await view.cleanup()
    }
  })
})
