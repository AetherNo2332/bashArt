import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { IdentityProfile } from '@/capabilities/identity'
import type { IdentitySessionState, ProfileLoader } from './identity-session'

/**
 * The admin role must come from the one identity profile view, never from a writable local
 * store or a username special case. These tests feed fakes through the same profile shape.
 */

const win = new Window({ url: 'http://localhost/' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.Element = win.Element
scope.Node = win.Node
scope.IS_REACT_ACT_ENVIRONMENT = true

function profile(role: string): IdentityProfile {
  return {
    user_id: 'u-1',
    username: 'tester',
    email: 'tester@example.com',
    email_verified: true,
    display_name: 'Tester',
    role,
    status: 'active',
    avatar_mode: 'preset',
    avatar_preset: 'default',
    avatar_version: 1,
    created_at: '2026-01-01T00:00:00Z',
  }
}

interface Harness {
  read: () => IdentitySessionState | null
  settle: () => Promise<void>
  cleanup: () => Promise<void>
}

async function mountSession(loadProfile: ProfileLoader): Promise<Harness> {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { QueryClient, QueryClientProvider } = await import('@tanstack/react-query')
  const { IdentitySessionProvider, useIdentitySession } = await import('./identity-session')

  let snapshot: IdentitySessionState | null = null
  function Probe() {
    snapshot = useIdentitySession()
    return createElement('span', null, 'probe')
  }

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(
      createElement(
        QueryClientProvider,
        { client },
        createElement(IdentitySessionProvider, { loadProfile, children: createElement(Probe) }),
      ),
    )
  })

  return {
    read: () => snapshot,
    settle: async () => {
      await act(async () => {
        await new Promise<void>((resolve) => setTimeout(resolve, 0))
      })
    },
    cleanup: async () => {
      await act(async () => root.unmount())
      host.remove()
      client.clear()
    },
  }
}

interface GateHarness {
  gate: () => Promise<boolean>
  resolveProfile: (value: IdentityProfile | null) => void
  loadCalls: () => number
  cleanup: () => Promise<void>
}

/** 挂载一个 profile 仍在 pending 的 Provider，暴露 useIdentitySessionGate 的等待函数。 */
async function mountPendingGate(): Promise<GateHarness> {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { QueryClient, QueryClientProvider } = await import('@tanstack/react-query')
  const { IdentitySessionProvider, useIdentitySessionGate } = await import('./identity-session')

  let calls = 0
  let resolveProfile!: (value: IdentityProfile | null) => void
  const pending = new Promise<IdentityProfile | null>((resolve) => {
    resolveProfile = resolve
  })
  const loadProfile = () => {
    calls += 1
    return pending
  }

  let gate!: () => Promise<boolean>
  function Probe() {
    gate = useIdentitySessionGate()
    return createElement('span', null, 'probe')
  }

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(
      createElement(
        QueryClientProvider,
        { client },
        createElement(IdentitySessionProvider, { loadProfile, children: createElement(Probe) }),
      ),
    )
  })

  return {
    gate: () => gate(),
    resolveProfile: (value) => resolveProfile(value),
    loadCalls: () => calls,
    cleanup: async () => {
      await act(async () => root.unmount())
      host.remove()
      client.clear()
    },
  }
}

describe('IdentitySessionProvider role source', () => {
  test('admin profile yields isAdmin=true from the profile role', async () => {
    const h = await mountSession(async () => profile('admin'))
    try {
      await h.settle()
      expect(h.read()?.role).toBe('admin')
      expect(h.read()?.isAuthenticated).toBe(true)
      expect(h.read()?.isAdmin).toBe(true)
      expect(h.read()?.isLoading).toBe(false)
    } finally {
      await h.cleanup()
    }
  })

  test('non-admin profile yields isAdmin=false with the exact server role', async () => {
    const h = await mountSession(async () => profile('viewer'))
    try {
      await h.settle()
      expect(h.read()?.role).toBe('viewer')
      expect(h.read()?.isAuthenticated).toBe(true)
      expect(h.read()?.isAdmin).toBe(false)
    } finally {
      await h.cleanup()
    }
  })

  test('unauthenticated profile (null) fails closed: no role, not admin', async () => {
    const h = await mountSession(async () => null)
    try {
      await h.settle()
      expect(h.read()?.profile).toBeNull()
      expect(h.read()?.role).toBeNull()
      expect(h.read()?.isAuthenticated).toBe(false)
      expect(h.read()?.isAdmin).toBe(false)
    } finally {
      await h.cleanup()
    }
  })

  test('pending profile reports loading and is not yet admin', async () => {
    const { act } = await import('react')
    let resolveProfile: ((value: IdentityProfile | null) => void) | null = null
    const pending = new Promise<IdentityProfile | null>((resolve) => {
      resolveProfile = resolve
    })
    const h = await mountSession(() => pending)
    try {
      expect(h.read()?.isLoading).toBe(true)
      expect(h.read()?.isAuthenticated).toBe(false)
      expect(h.read()?.isAdmin).toBe(false)
      await act(async () => {
        resolveProfile?.(profile('admin'))
      })
      await h.settle()
      expect(h.read()?.isLoading).toBe(false)
      expect(h.read()?.isAuthenticated).toBe(true)
      expect(h.read()?.isAdmin).toBe(true)
    } finally {
      await h.cleanup()
    }
  })
})

describe('useIdentitySessionGate 等待会话稳定', () => {
  test('pending profile resolve 为已登录时 gate 返回 true，且不产生第二次取数', async () => {
    const { act } = await import('react')
    const h = await mountPendingGate()
    try {
      let settled: boolean | null = null
      const waiting = h.gate().then((result) => {
        settled = result
        return result
      })
      await Promise.resolve()
      // profile 未稳定前不提前判定；fetchQuery 复用在途查询，不重复调用 loadProfile。
      expect(settled).toBeNull()
      expect(h.loadCalls()).toBe(1)
      await act(async () => {
        h.resolveProfile(profile('viewer'))
      })
      expect(await waiting).toBe(true)
      expect(h.loadCalls()).toBe(1)
    } finally {
      await h.cleanup()
    }
  })

  test('pending profile resolve 为 null 时 gate 返回 false（fail-closed）', async () => {
    const { act } = await import('react')
    const h = await mountPendingGate()
    try {
      let settled: boolean | null = null
      const waiting = h.gate().then((result) => {
        settled = result
        return result
      })
      await Promise.resolve()
      expect(settled).toBeNull()
      await act(async () => {
        h.resolveProfile(null)
      })
      expect(await waiting).toBe(false)
      expect(h.loadCalls()).toBe(1)
    } finally {
      await h.cleanup()
    }
  })
})
