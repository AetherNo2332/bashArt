import { afterAll, beforeEach, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { IdentityProfile } from '@/capabilities/identity'
import type { CanvasSessionPorts } from '@/features/canvas'
import type { ProfileLoader } from './identity-session'

const win = new Window({ url: 'http://localhost:5273/?lang=zh-CN' })
const scope = globalThis as unknown as Record<string, unknown>
Object.assign(scope, {
  window: win,
  document: win.document,
  navigator: win.navigator,
  HTMLElement: win.HTMLElement,
  HTMLInputElement: win.HTMLInputElement,
  Element: win.Element,
  Node: win.Node,
  Event: win.Event,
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

let holdNextDrawingEngine = false
let releaseDrawingEngine: (() => void) | null = null

const originalFetch = globalThis.fetch
globalThis.fetch = (async (input: RequestInfo | URL) => {
  const url = String(input)
  if (url.includes('/public/drawing-engine')) {
    if (holdNextDrawingEngine) {
      holdNextDrawingEngine = false
      await new Promise<void>((resolve) => {
        releaseDrawingEngine = resolve
      })
    }
    return new Response(JSON.stringify({ default_engine: 'excalidraw' }), {
      status: 200,
      headers: { 'content-type': 'application/json' },
    })
  }
  return new Response(JSON.stringify({ data: null }), {
    status: 200,
    headers: { 'content-type': 'application/json' },
  })
}) as unknown as typeof fetch

afterAll(() => {
  globalThis.fetch = originalFetch
})

beforeEach(() => {
  holdNextDrawingEngine = false
  releaseDrawingEngine = null
  win.document.body.innerHTML = ''
})

async function mountProvider(loadProfile: ProfileLoader) {
  const { act, createElement, useState } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { QueryClient, QueryClientProvider } = await import('@tanstack/react-query')
  const { DeviceProvider } = await import('@/shared/device/device-context')
  const { createFakeDevicePorts } = await import('@/foundation/device')
  const { useCanvasPorts } = await import('@/features/canvas')
  const { initI18n, changeLocale } = await import('@/i18n')
  const { IdentitySessionProvider, IDENTITY_PROFILE_QUERY_KEY } = await import('./identity-session')
  const { CanvasSessionProvider } = await import('./canvas-session')
  await initI18n()
  await changeLocale('zh-CN')

  let mountCount = 0
  let unmountCount = 0
  let latestPorts: CanvasSessionPorts | null = null
  let setDraftFn: ((value: string) => void) | null = null

  function DraftChild() {
    const ports = useCanvasPorts()
    latestPorts = ports
    const [draft, setDraft] = useState('')
    setDraftFn = setDraft
    useState(() => {
      mountCount += 1
      return true
    })
    return createElement(
      'div',
      { 'data-draft-child': '', 'data-account-scope': ports.accountScope },
      draft,
    )
  }

  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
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
            loadProfile,
            children: createElement(
              DeviceProvider,
              { ports: createFakeDevicePorts() },
              createElement(CanvasSessionProvider, null, createElement(DraftChild)),
            ),
          },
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

  return {
    host,
    act,
    settle,
    ports: () => latestPorts,
    mountCount: () => mountCount,
    unmountCount: () => unmountCount,
    setDraft: async (value: string) => {
      await act(async () => {
        setDraftFn?.(value)
      })
    },
    setProfile: async (next: IdentityProfile | null) => {
      await act(async () => {
        client.setQueryData(IDENTITY_PROFILE_QUERY_KEY, next)
      })
    },
    cleanup: async () => {
      await act(async () => {
        root.unmount()
      })
      unmountCount += 1
      host.remove()
      client.clear()
    },
  }
}

describe('CanvasSessionProvider 草稿保留与账号隔离', () => {
  test('游客登录 null -> u-1：重建期间保持子树挂载与草稿不丢失，就绪后原子切换端口', async () => {
    const view = await mountProvider(async () => null)
    try {
      await view.settle()
      const childBefore = view.host.querySelector('[data-draft-child]')
      expect(childBefore).not.toBeNull()
      expect(view.ports()?.accountScope).toBe('unauthenticated')
      expect(view.ports()?.library).toBeUndefined()
      await view.setDraft('登录前草稿')
      expect(childBefore?.textContent).toBe('登录前草稿')

      holdNextDrawingEngine = true
      await view.setProfile(profile('u-1'))
      await view.settle(3)
      // 认证端口尚未就绪：子树不得卸载，草稿仍在。
      expect(view.host.querySelector('[data-session-loading="true"]')).toBeNull()
      expect(view.host.querySelector('[data-draft-child]')).toBe(childBefore)
      expect(childBefore?.textContent).toBe('登录前草稿')
      expect(view.mountCount()).toBe(1)

      await view.act(async () => {
        releaseDrawingEngine?.()
      })
      await view.settle()
      expect(view.host.querySelector('[data-draft-child]')).toBe(childBefore)
      expect(childBefore?.textContent).toBe('登录前草稿')
      expect(view.ports()?.accountScope).toBe('u-1')
      expect(view.ports()?.library?.accountScope).toBe('u-1')
      expect(view.mountCount()).toBe(1)
    } finally {
      releaseDrawingEngine?.()
      await view.cleanup()
    }
  })

  test('跨账号切换 u-1 -> u-2 与退出登录 u-2 -> null：立即卸载子树并清空旧态', async () => {
    const view = await mountProvider(async () => profile('u-1'))
    try {
      await view.settle()
      const firstChild = view.host.querySelector('[data-draft-child]')
      expect(firstChild).not.toBeNull()
      await view.setDraft('u1 private draft')

      holdNextDrawingEngine = true
      await view.setProfile(profile('u-2'))
      await view.settle(3)
      expect(view.host.querySelector('[data-draft-child]')).toBeNull()
      expect(view.host.querySelector('[data-session-loading="true"]')).not.toBeNull()

      await view.act(async () => {
        releaseDrawingEngine?.()
      })
      await view.settle()
      const secondChild = view.host.querySelector('[data-draft-child]')
      expect(secondChild).not.toBeNull()
      expect(secondChild).not.toBe(firstChild)
      expect(secondChild?.textContent).toBe('')
      expect(view.ports()?.accountScope).toBe('u-2')
      expect(view.mountCount()).toBe(2)

      await view.setDraft('u2 private draft')
      holdNextDrawingEngine = true
      await view.setProfile(null)
      await view.settle(3)
      expect(view.host.querySelector('[data-draft-child]')).toBeNull()
      expect(view.host.querySelector('[data-session-loading="true"]')).not.toBeNull()

      await view.act(async () => {
        releaseDrawingEngine?.()
      })
      await view.settle()
      const guestChild = view.host.querySelector('[data-draft-child]')
      expect(guestChild).not.toBeNull()
      expect(guestChild).not.toBe(secondChild)
      expect(guestChild?.textContent).toBe('')
      expect(view.ports()?.accountScope).toBe('unauthenticated')
      expect(view.ports()?.library).toBeUndefined()
      expect(view.mountCount()).toBe(3)
    } finally {
      releaseDrawingEngine?.()
      await view.cleanup()
    }
  })
})
