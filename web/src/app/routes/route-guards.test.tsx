import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { IdentityProfile } from '@/capabilities/identity'
import type { ProfileLoader } from '../providers/identity-session'

/**
 * Route-level admin gate: only a profile whose role is admin may stay on /admin;
 * everyone else (viewer role or no session) is redirected home. While the profile is
 * loading nothing is rendered, so the admin page never flashes for a non-admin.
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

async function mountAdminRoute(loadProfile: ProfileLoader) {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { QueryClient, QueryClientProvider } = await import('@tanstack/react-query')
  const { createMemoryRouter, RouterProvider } = await import('react-router-dom')
  const { IdentitySessionProvider, ADMIN_ROLE } = await import('../providers/identity-session')
  const { RequireRole } = await import('./route-guards')

  const router = createMemoryRouter(
    [
      { path: '/', element: createElement('div', null, 'HOME_VIEW') },
      {
        path: '/admin',
        element: createElement(RequireRole, {
          role: ADMIN_ROLE,
          children: createElement('div', null, 'ADMIN_VIEW'),
        }),
      },
    ],
    { initialEntries: ['/admin'] },
  )

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(
      createElement(
        QueryClientProvider,
        { client },
        createElement(IdentitySessionProvider, {
          loadProfile,
          children: createElement(RouterProvider, { router }),
        }),
      ),
    )
  })

  return {
    router,
    text: () => host.textContent ?? '',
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

describe('RequireRole admin gate', () => {
  test('the real router places the admin route under RequireRole', async () => {
    const { router } = await import('../router')
    const { RequireRole } = await import('./route-guards')
    const root = router.routes.find((route) => route.path === '/')
    const admin = root?.children?.find((route) => route.path === 'admin/*')
    const element = admin?.element as { type?: unknown } | null | undefined
    expect(element?.type).toBe(RequireRole)
  })

  test('admin role keeps /admin reachable and renders the guarded view', async () => {
    const h = await mountAdminRoute(async () => profile('admin'))
    try {
      await h.settle()
      expect(h.router.state.location.pathname).toBe('/admin')
      expect(h.text()).toContain('ADMIN_VIEW')
    } finally {
      await h.cleanup()
    }
  })

  test('non-admin role is redirected to home and never renders the admin view', async () => {
    const h = await mountAdminRoute(async () => profile('viewer'))
    try {
      await h.settle()
      expect(h.router.state.location.pathname).toBe('/')
      expect(h.text()).not.toContain('ADMIN_VIEW')
      expect(h.text()).toContain('HOME_VIEW')
    } finally {
      await h.cleanup()
    }
  })

  test('no session is redirected to home and never renders the admin view', async () => {
    const h = await mountAdminRoute(async () => null)
    try {
      await h.settle()
      expect(h.router.state.location.pathname).toBe('/')
      expect(h.text()).not.toContain('ADMIN_VIEW')
      expect(h.text()).toContain('HOME_VIEW')
    } finally {
      await h.cleanup()
    }
  })

  test('pending profile fails closed: no admin view and no redirect before resolution', async () => {
    const pending = new Promise<IdentityProfile | null>(() => undefined)
    const h = await mountAdminRoute(() => pending)
    try {
      expect(h.text()).not.toContain('ADMIN_VIEW')
      expect(h.router.state.location.pathname).toBe('/admin')
    } finally {
      await h.cleanup()
    }
  })
})
