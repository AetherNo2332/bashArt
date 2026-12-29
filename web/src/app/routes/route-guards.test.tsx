import { describe, expect, test } from 'bun:test'
import type { QueryClient } from '@tanstack/react-query'
import { Window } from 'happy-dom'
import type { IdentityProfile, PublicAuthSettings } from '@/capabilities/identity'
import {
  EMPTY_APPEARANCE_UPDATES,
  type FeaturesProjection,
  type PublicAppearance,
  type PublicFeatures,
} from '@/capabilities/policysettings'
import type { ProfileLoader } from '../providers/identity-session'
import type { PublicSettingsLoader } from '../providers/public-settings-provider'
import { IDENTITY_PUBLIC_SETTINGS_QUERY_KEY } from './route-guards'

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

/** 最小公开配置 DTO：守卫只消费 `loginMode`，其余字段给合规缺省值。 */
function settingsDTO(loginMode: 'modal' | 'page'): PublicAuthSettings {
  return {
    available: true,
    firstUser: false,
    allowRegister: true,
    requireEmailOnRegister: false,
    requireVerificationOnRegister: false,
    emailRecoveryEnabled: false,
    loginMethods: ['password'],
    loginMode,
    agreementTitle: '',
    agreementContent: '',
    oidcProviders: [],
    linuxDoEnabled: false,
  }
}

/**
 * 预种公开配置查询：`modal` / `page` 走缓存数据；`error` 直接置为失败态，
 * 不发起真实网络请求。守卫对失败快照 fail-closed 回落 modal。
 */
function seedSettings(client: QueryClient, mode: 'modal' | 'page' | 'error'): void {
  if (mode === 'error') {
    const query = client.getQueryCache().build(client, {
      queryKey: IDENTITY_PUBLIC_SETTINGS_QUERY_KEY,
      queryFn: () => Promise.reject(new Error('settings down')),
    })
    query.setState({ status: 'error', error: new Error('settings down'), data: undefined })
    return
  }
  client.setQueryData(IDENTITY_PUBLIC_SETTINGS_QUERY_KEY, settingsDTO(mode))
}

async function mountAdminRoute(loadProfile: ProfileLoader, wrapWithAuth = false) {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { QueryClient, QueryClientProvider } = await import('@tanstack/react-query')
  const { createMemoryRouter, RouterProvider } = await import('react-router-dom')
  const { IdentitySessionProvider, ADMIN_ROLE } = await import('../providers/identity-session')
  const { RequireAuth, RequireRole } = await import('./route-guards')
  const { useAuthDialogStore } = await import('@/app/auth-scene')

  if (wrapWithAuth) {
    useAuthDialogStore.setState({ open: false, view: 'login', next: null, dismissedNext: null })
  }
  const roleGate = createElement(RequireRole, {
    role: ADMIN_ROLE,
    children: createElement('div', null, 'ADMIN_VIEW'),
  })
  const adminElement = wrapWithAuth ? createElement(RequireAuth, { children: roleGate }) : roleGate

  const router = createMemoryRouter(
    [
      { path: '/', element: createElement('div', null, 'HOME_VIEW') },
      { path: '/admin', element: adminElement },
    ],
    { initialEntries: ['/admin'] },
  )

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  seedSettings(client, 'modal')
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
    dialog: () => useAuthDialogStore.getState(),
    settle: async () => {
      await act(async () => {
        await new Promise<void>((resolve) => setTimeout(resolve, 0))
      })
    },
    cleanup: async () => {
      await act(async () => root.unmount())
      host.remove()
      client.clear()
      if (wrapWithAuth) {
    useAuthDialogStore.setState({ open: false, view: 'login', next: null, dismissedNext: null })
  }
    },
  }
}

/**
 * Auth gate uses the global login dialog, not a /login redirect: the dialog store is the
 * observable side effect, and the session profile is injected through the same loader seam.
 */
async function mountAuthRoute(
  loadProfile: ProfileLoader,
  options: { path?: string; entry?: string; childText?: string; loginMode?: 'modal' | 'page' | 'error' } = {},
) {
  const guardedPath = options.path ?? '/workspace'
  const entry = options.entry ?? '/workspace?from=nav'
  const childText = options.childText ?? 'AUTH_VIEW'
  const settingsMode = options.loginMode ?? 'modal'
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { QueryClient, QueryClientProvider } = await import('@tanstack/react-query')
  const { createMemoryRouter, RouterProvider } = await import('react-router-dom')
  const { IdentitySessionProvider } = await import('../providers/identity-session')
  const { RequireAuth } = await import('./route-guards')
  const { useAuthDialogStore } = await import('@/app/auth-scene')

  useAuthDialogStore.setState({ open: false, view: 'login', next: null, dismissedNext: null })
  const guardedRoute = {
    path: guardedPath,
    element: createElement(RequireAuth, {
      children: createElement('div', null, childText),
    }),
  }
  const router = createMemoryRouter(
    guardedPath === '/'
      ? [guardedRoute]
      : [{ path: '/', element: createElement('div', null, 'HOME_VIEW') }, guardedRoute],
    { initialEntries: [entry] },
  )

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  seedSettings(client, settingsMode)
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
    dialog: () => useAuthDialogStore.getState(),
    settle: async () => {
      await act(async () => {
        await new Promise<void>((resolve) => setTimeout(resolve, 0))
      })
    },
    cleanup: async () => {
      await act(async () => root.unmount())
      host.remove()
      client.clear()
      useAuthDialogStore.setState({ open: false, view: 'login', next: null, dismissedNext: null })
    },
  }
}

describe('RequireAuth dialog gate', () => {
  test('pending profile renders no children and opens no dialog', async () => {
    const pending = new Promise<IdentityProfile | null>(() => undefined)
    const h = await mountAuthRoute(() => pending)
    try {
      expect(h.text()).not.toContain('AUTH_VIEW')
      expect(h.dialog().open).toBe(false)
      expect(h.router.state.location.pathname).toBe('/workspace')
    } finally {
      await h.cleanup()
    }
  })

  test('no session opens login dialog with current path+search and renders no children', async () => {
    const h = await mountAuthRoute(async () => null)
    try {
      await h.settle()
      expect(h.dialog().open).toBe(true)
      expect(h.dialog().view).toBe('login')
      expect(h.dialog().next).toBe('/workspace?from=nav')
      expect(h.text()).not.toContain('AUTH_VIEW')
      expect(h.router.state.location.pathname).toBe('/workspace')
    } finally {
      await h.cleanup()
    }
  })

  test('authenticated profile renders children and leaves the dialog closed', async () => {
    const h = await mountAuthRoute(async () => profile('viewer'))
    try {
      await h.settle()
      expect(h.text()).toContain('AUTH_VIEW')
      expect(h.dialog().open).toBe(false)
    } finally {
      await h.cleanup()
    }
  })

  // Fail-closed is dialog-only now: no text placeholder is rendered at all, so neither a
  // translated message nor a bare key can appear. The login dialog is the whole UX.
  test('no session renders no placeholder text (no message, no bare key), only the dialog', async () => {
    const h = await mountAuthRoute(async () => null)
    try {
      await h.settle()
      const text = h.text()
      expect(h.dialog().open).toBe(true)
      expect(text).not.toContain('请先登录')
      expect(text).not.toContain('app.auth.required')
      expect(text).not.toContain('auth.login.subtitle')
      expect(text.length).toBe(0)
    } finally {
      await h.cleanup()
    }
  })

  test('dismissing the dialog on a protected route navigates home and clears dismissedNext so retry opens again', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { QueryClient, QueryClientProvider } = await import('@tanstack/react-query')
    const { createMemoryRouter, Outlet, RouterProvider } = await import('react-router-dom')
    const { IdentitySessionProvider } = await import('../providers/identity-session')
    const { RequireAuth } = await import('./route-guards')
    const { useAuthDialogStore } = await import('@/app/auth-scene')

    useAuthDialogStore.setState({ open: false, view: 'login', next: null, dismissedNext: null })
    // Mirror the real router shape: RequireAuth wraps both `/` and guarded child routes.
    const router = createMemoryRouter(
      [
        {
          path: '/',
          element: createElement(RequireAuth, { children: createElement(Outlet) }),
          children: [
            { index: true, element: createElement('div', null, 'HOME_VIEW') },
            { path: 'workspace', element: createElement('div', null, 'AUTH_VIEW') },
          ],
        },
      ],
      { initialEntries: ['/workspace?from=nav'] },
    )
    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    seedSettings(client, 'modal')
    const root = createRoot(host as unknown as HTMLDivElement)
    try {
      await act(async () => {
        root.render(
          createElement(
            QueryClientProvider,
            { client },
            createElement(IdentitySessionProvider, {
              loadProfile: async () => null,
              children: createElement(RouterProvider, { router }),
            }),
          ),
        )
      })
      const settle = async () => {
        await act(async () => {
          await new Promise<void>((resolve) => setTimeout(resolve, 0))
        })
      }
      await settle()
      expect(useAuthDialogStore.getState().open).toBe(true)
      expect(router.state.location.pathname).toBe('/workspace')

      await act(async () => {
        useAuthDialogStore.getState().closeDialog('dismiss')
      })
      await settle()
      expect(router.state.location.pathname).toBe('/')
      expect(host.textContent).toContain('HOME_VIEW')
      expect(useAuthDialogStore.getState().open).toBe(false)
      expect(useAuthDialogStore.getState().dismissedNext).toBeNull()

      await act(async () => {
        await router.navigate('/workspace?from=nav')
      })
      await settle()
      expect(router.state.location.pathname).toBe('/workspace')
      expect(useAuthDialogStore.getState().open).toBe(true)
    } finally {
      await act(async () => root.unmount())
      host.remove()
      client.clear()
      useAuthDialogStore.setState({ open: false, view: 'login', next: null, dismissedNext: null })
    }
  })

  test('closing the dialog on login success stays on the protected route awaiting profile refresh', async () => {
    const { act } = await import('react')
    const h = await mountAuthRoute(async () => null)
    try {
      await h.settle()
      expect(h.dialog().open).toBe(true)

      await act(async () => {
        h.dialog().closeDialog('success')
      })
      await h.settle()
      expect(h.router.state.location.pathname).toBe('/workspace')
      expect(h.dialog().open).toBe(false)
      expect(h.dialog().dismissedNext).toBeNull()
      expect(h.text()).not.toContain('HOME_VIEW')
    } finally {
      await h.cleanup()
    }
  })
})

describe('RequireAuth page vs modal login entry', () => {
  test('page mode with no session redirects to /login?next=<encoded> and does not open the dialog', async () => {
    const h = await mountAuthRoute(async () => null, { loginMode: 'page' })
    try {
      await h.settle()
      expect(h.dialog().open).toBe(false)
      expect(h.text()).not.toContain('AUTH_VIEW')
      expect(h.router.state.location.pathname).toBe('/login')
      expect(h.router.state.location.search).toBe(
        '?next=' + encodeURIComponent('/workspace?from=nav'),
      )
    } finally {
      await h.cleanup()
    }
  })

  test('page mode authenticated profile renders children and stays on the current route', async () => {
    const h = await mountAuthRoute(async () => profile('viewer'), { loginMode: 'page' })
    try {
      await h.settle()
      expect(h.text()).toContain('AUTH_VIEW')
      expect(h.dialog().open).toBe(false)
      expect(h.router.state.location.pathname).toBe('/workspace')
    } finally {
      await h.cleanup()
    }
  })

  test('settings read failure fail-closes back to modal: dialog opens, no /login redirect', async () => {
    const h = await mountAuthRoute(async () => null, { loginMode: 'error' })
    try {
      await h.settle()
      expect(h.dialog().open).toBe(true)
      expect(h.dialog().view).toBe('login')
      expect(h.dialog().next).toBe('/workspace?from=nav')
      expect(h.text()).not.toContain('AUTH_VIEW')
      expect(h.router.state.location.pathname).toBe('/workspace')
    } finally {
      await h.cleanup()
    }
  })

  test('modal mode keeps the existing dialog behavior (regression anchor)', async () => {
    const h = await mountAuthRoute(async () => null, { loginMode: 'modal' })
    try {
      await h.settle()
      expect(h.dialog().open).toBe(true)
      expect(h.dialog().next).toBe('/workspace?from=nav')
      expect(h.router.state.location.pathname).toBe('/workspace')
    } finally {
      await h.cleanup()
    }
  })
})

describe('RequireAuth guest workspace whitelist', () => {
  for (const guestPath of ['/', '/create']) {
    test(`guest path ${guestPath} renders children and stays dialog-free with an anonymous session`, async () => {
      const h = await mountAuthRoute(async () => null, { path: guestPath, entry: guestPath })
      try {
        await h.settle()
        expect(h.text()).toContain('AUTH_VIEW')
        expect(h.dialog().open).toBe(false)
        expect(h.router.state.location.pathname).toBe(guestPath)
      } finally {
        await h.cleanup()
      }
    })

    test(`guest path ${guestPath} is not blocked by a pending profile`, async () => {
      const pending = new Promise<IdentityProfile | null>(() => undefined)
      const h = await mountAuthRoute(() => pending, { path: guestPath, entry: guestPath })
      try {
        // isLoading is true here; whitelist is checked before the loading gate.
        expect(h.text()).toContain('AUTH_VIEW')
        expect(h.dialog().open).toBe(false)
      } finally {
        await h.cleanup()
      }
    })
  }

  test('non-whitelist child path /create/xxx still fails closed (no prefix bypass)', async () => {
    const h = await mountAuthRoute(async () => null, {
      path: '/create/xxx',
      entry: '/create/xxx',
    })
    try {
      await h.settle()
      await h.settle()
      expect(h.dialog().open).toBe(true)
      expect(h.text()).not.toContain('AUTH_VIEW')
    } finally {
      await h.cleanup()
    }
  })
})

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

describe('workspace auth gate wiring', () => {
  const elementType = (element: unknown): unknown =>
    (element as { type?: unknown } | null | undefined)?.type

  test('the real router wraps the workspace shell with RequireAuth and leaves public routes unwrapped', async () => {
    const { router } = await import('../router')
    const { RequireAuth, RequireRole } = await import('./route-guards')
    const { AppShell } = await import('../layout/app-shell')

    const root = router.routes.find((route) => route.path === '/')
    const workspaceElement = root?.element as
      | { type?: unknown; props?: { children?: { type?: unknown } } }
      | null
      | undefined
    expect(elementType(workspaceElement)).toBe(RequireAuth)
    expect(elementType(workspaceElement?.props?.children)).toBe(AppShell)

    for (const path of ['/login', '/auth/callback', '/register', '/forgot-password', '/welcome', '/share/canvas/:token']) {
      const publicRoute = router.routes.find((route) => route.path === path)
      expect(publicRoute).toBeDefined()
      expect(elementType(publicRoute?.element)).toBeDefined()
      expect(elementType(publicRoute?.element)).not.toBe(RequireAuth)
    }

    const admin = root?.children?.find((route) => route.path === 'admin/*')
    expect(elementType(admin?.element)).toBe(RequireRole)
  })

  test('unauthenticated admin access stops at the outer auth gate with no role redirect', async () => {
    const h = await mountAdminRoute(async () => null, true)
    try {
      await h.settle()
      expect(h.dialog().open).toBe(true)
      expect(h.dialog().view).toBe('login')
      expect(h.dialog().next).toBe('/admin')
      expect(h.router.state.location.pathname).toBe('/admin')
      expect(h.text()).not.toContain('ADMIN_VIEW')
      expect(h.text()).not.toContain('HOME_VIEW')
    } finally {
      await h.cleanup()
    }
  })

  test('authenticated non-admin is still redirected by the inner role gate', async () => {
    const h = await mountAdminRoute(async () => profile('viewer'), true)
    try {
      await h.settle()
      expect(h.dialog().open).toBe(false)
      expect(h.router.state.location.pathname).toBe('/')
      expect(h.text()).not.toContain('ADMIN_VIEW')
      expect(h.text()).toContain('HOME_VIEW')
    } finally {
      await h.cleanup()
    }
  })

  test('authenticated admin passes both gates and keeps the dialog closed', async () => {
    const h = await mountAdminRoute(async () => profile('admin'), true)
    try {
      await h.settle()
      expect(h.dialog().open).toBe(false)
      expect(h.router.state.location.pathname).toBe('/admin')
      expect(h.text()).toContain('ADMIN_VIEW')
    } finally {
      await h.cleanup()
    }
  })
})

/**
 * Mounts a memory router whose child handle comes from the real router table (no duplicated
 * path list in the test), so RequireAuth's useMatches() derivation is exercised end-to-end.
 */
async function mountHandleRoute(
  loadProfile: ProfileLoader,
  options: {
    entry: string
    handle: { feature: 'admin'; requirePageLogin?: boolean } | { feature: 'account' }
    loginMode?: 'modal' | 'page' | 'error'
  },
) {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { QueryClient, QueryClientProvider } = await import('@tanstack/react-query')
  const { createMemoryRouter, Outlet, RouterProvider } = await import('react-router-dom')
  const { IdentitySessionProvider, ADMIN_ROLE } = await import('../providers/identity-session')
  const { RequireAuth, RequireRole } = await import('./route-guards')
  const { useAuthDialogStore } = await import('@/app/auth-scene')

  useAuthDialogStore.setState({ open: false, view: 'login', next: null })
  const router = createMemoryRouter(
    [
      {
        path: '/',
        element: createElement(RequireAuth, { children: createElement(Outlet) }),
        children: [
          {
            path: 'admin/*',
            element: createElement(RequireRole, {
              role: ADMIN_ROLE,
              children: createElement('div', null, 'ADMIN_VIEW'),
            }),
            handle: options.handle,
          },
          {
            path: 'settings',
            element: createElement('div', null, 'SETTINGS_VIEW'),
            handle: { feature: 'account' },
          },
        ],
      },
      { path: '/login', element: createElement('div', null, 'LOGIN_VIEW') },
    ],
    { initialEntries: [options.entry] },
  )

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  seedSettings(client, options.loginMode ?? 'modal')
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
    dialog: () => useAuthDialogStore.getState(),
    settle: async () => {
      await act(async () => {
        await new Promise<void>((resolve) => setTimeout(resolve, 0))
      })
    },
    cleanup: async () => {
      await act(async () => root.unmount())
      host.remove()
      client.clear()
      useAuthDialogStore.setState({ open: false, view: 'login', next: null })
    },
  }
}

describe('RequireAuth route handle requirePageLogin', () => {
  async function realAdminHandle() {
    const { router } = await import('../router')
    const root = router.routes.find((route) => route.path === '/')
    return root?.children?.find((route) => route.path === 'admin/*')?.handle as
      | { feature: 'admin'; requirePageLogin?: boolean }
      | undefined
  }

  test('the real router declares requirePageLogin on admin/*', async () => {
    expect((await realAdminHandle())?.requirePageLogin).toBe(true)
  })

  test('unauthenticated admin subpath redirects to /login with full next even in modal mode', async () => {
    const handle = await realAdminHandle()
    expect(handle).toBeDefined()
    const h = await mountHandleRoute(async () => null, {
      entry: '/admin/channels?tab=keys',
      handle: handle!,
      loginMode: 'modal',
    })
    try {
      await h.settle()
      expect(h.dialog().open).toBe(false)
      expect(h.text()).not.toContain('ADMIN_VIEW')
      expect(h.text()).toContain('LOGIN_VIEW')
      expect(h.router.state.location.pathname).toBe('/login')
      expect(h.router.state.location.search).toBe(
        '?next=' + encodeURIComponent('/admin/channels?tab=keys'),
      )
    } finally {
      await h.cleanup()
    }
  })

  test('requirePageLogin overrides fail-closed settings error', async () => {
    const handle = await realAdminHandle()
    expect(handle).toBeDefined()
    const h = await mountHandleRoute(async () => null, {
      entry: '/admin',
      handle: handle!,
      loginMode: 'error',
    })
    try {
      await h.settle()
      expect(h.dialog().open).toBe(false)
      expect(h.router.state.location.pathname).toBe('/login')
      expect(h.router.state.location.search).toBe('?next=' + encodeURIComponent('/admin'))
    } finally {
      await h.cleanup()
    }
  })

  test('authenticated non-admin is redirected home and never sees the admin view', async () => {
    const handle = await realAdminHandle()
    expect(handle).toBeDefined()
    const h = await mountHandleRoute(async () => profile('viewer'), {
      entry: '/admin/channels',
      handle: handle!,
      loginMode: 'modal',
    })
    try {
      await h.settle()
      expect(h.dialog().open).toBe(false)
      expect(h.text()).not.toContain('ADMIN_VIEW')
      expect(h.router.state.location.pathname).toBe('/')
    } finally {
      await h.cleanup()
    }
  })

  test('authenticated admin keeps the target admin subpath and renders the admin view', async () => {
    const handle = await realAdminHandle()
    expect(handle).toBeDefined()
    const h = await mountHandleRoute(async () => profile('admin'), {
      entry: '/admin/channels',
      handle: handle!,
      loginMode: 'modal',
    })
    try {
      await h.settle()
      expect(h.dialog().open).toBe(false)
      expect(h.text()).toContain('ADMIN_VIEW')
      expect(h.router.state.location.pathname).toBe('/admin/channels')
    } finally {
      await h.cleanup()
    }
  })

  test('routes without the declaration still follow the site loginMode', async () => {
    const h = await mountHandleRoute(async () => null, {
      entry: '/settings',
      handle: { feature: 'account' },
      loginMode: 'modal',
    })
    try {
      await h.settle()
      expect(h.dialog().open).toBe(true)
      expect(h.dialog().next).toBe('/settings')
      expect(h.router.state.location.pathname).toBe('/settings')
    } finally {
      await h.cleanup()
    }
  })
})

const EMPTY_PUBLIC_APPEARANCE: PublicAppearance = {
  brandName: '',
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

function disabledPublicFeatures(): PublicFeatures {
  return {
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
  }
}

function featuresProjection(
  overrides: Partial<PublicFeatures> = {},
  configured = true,
): FeaturesProjection {
  return { configured, features: { ...disabledPublicFeatures(), ...overrides } }
}

function settingsPayload(features: FeaturesProjection) {
  return { appearance: EMPTY_PUBLIC_APPEARANCE, features }
}

async function mountFeatureRoute(
  options: {
    feature?: keyof PublicFeatures
    loadSettings?: PublicSettingsLoader
    wrapProvider?: boolean
  } = {},
) {
  const feature = options.feature ?? 'shortDramaEnabled'
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { QueryClient, QueryClientProvider } = await import('@tanstack/react-query')
  const { createMemoryRouter, RouterProvider } = await import('react-router-dom')
  const { PublicSettingsProvider } = await import('../providers/public-settings-provider')
  const { RequireFeature } = await import('./route-guards')

  const router = createMemoryRouter(
    [
      { path: '/', element: createElement('div', null, 'HOME_VIEW') },
      {
        path: '/projects',
        element: createElement(RequireFeature, {
          feature,
          children: createElement('div', null, 'FEATURE_VIEW'),
        }),
      },
    ],
    { initialEntries: ['/projects'] },
  )

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const root = createRoot(host as unknown as HTMLDivElement)
  const routed = createElement(RouterProvider, { router })
  const tree =
    options.wrapProvider === false
      ? routed
      : createElement(PublicSettingsProvider, {
          loadSettings: options.loadSettings,
          children: routed,
        })
  await act(async () => {
    root.render(createElement(QueryClientProvider, { client, children: tree }))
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

describe('RequireFeature fail-closed gate', () => {
  test('pending public settings renders neither the feature nor a redirect', async () => {
    const pending = new Promise<ReturnType<typeof settingsPayload>>(() => undefined)
    const h = await mountFeatureRoute({ loadSettings: () => pending })
    try {
      expect(h.text()).not.toContain('FEATURE_VIEW')
      expect(h.text()).not.toContain('HOME_VIEW')
      expect(h.router.state.location.pathname).toBe('/projects')
    } finally {
      await h.cleanup()
    }
  })

  test('configured enabled feature renders the guarded route', async () => {
    const h = await mountFeatureRoute({
      loadSettings: async () => settingsPayload(featuresProjection({ shortDramaEnabled: true })),
    })
    try {
      await h.settle()
      expect(h.text()).toContain('FEATURE_VIEW')
      expect(h.text()).not.toContain('HOME_VIEW')
      expect(h.router.state.location.pathname).toBe('/projects')
    } finally {
      await h.cleanup()
    }
  })

  test('configured disabled feature redirects home and never renders the guarded route', async () => {
    const h = await mountFeatureRoute({
      loadSettings: async () => settingsPayload(featuresProjection()),
    })
    try {
      await h.settle()
      expect(h.text()).not.toContain('FEATURE_VIEW')
      expect(h.text()).toContain('HOME_VIEW')
      expect(h.router.state.location.pathname).toBe('/')
    } finally {
      await h.cleanup()
    }
  })

  test('unconfigured snapshot fails closed even if a seed default flag is true', async () => {
    const h = await mountFeatureRoute({
      loadSettings: async () =>
        settingsPayload(featuresProjection({ shortDramaEnabled: true }, false)),
    })
    try {
      await h.settle()
      expect(h.text()).not.toContain('FEATURE_VIEW')
      expect(h.text()).toContain('HOME_VIEW')
      expect(h.router.state.location.pathname).toBe('/')
    } finally {
      await h.cleanup()
    }
  })

  test('settings read failure fails closed to home', async () => {
    const h = await mountFeatureRoute({
      loadSettings: async () => {
        throw new Error('features unavailable')
      },
    })
    try {
      await h.settle()
      expect(h.text()).not.toContain('FEATURE_VIEW')
      expect(h.text()).toContain('HOME_VIEW')
      expect(h.router.state.location.pathname).toBe('/')
    } finally {
      await h.cleanup()
    }
  })

  test('missing PublicSettingsProvider fails closed to home', async () => {
    const h = await mountFeatureRoute({ wrapProvider: false })
    try {
      await h.settle()
      expect(h.text()).not.toContain('FEATURE_VIEW')
      expect(h.text()).toContain('HOME_VIEW')
      expect(h.router.state.location.pathname).toBe('/')
    } finally {
      await h.cleanup()
    }
  })

  test('unknown feature key at runtime is never allowed', async () => {
    const h = await mountFeatureRoute({
      feature: 'unknownFlag' as keyof PublicFeatures,
      loadSettings: async () => settingsPayload(featuresProjection({ shortDramaEnabled: true })),
    })
    try {
      await h.settle()
      expect(h.text()).not.toContain('FEATURE_VIEW')
      expect(h.text()).toContain('HOME_VIEW')
      expect(h.router.state.location.pathname).toBe('/')
    } finally {
      await h.cleanup()
    }
  })

  test('taskCenterEnabled：configured=true 且 true 放行，关闭则回首页', async () => {
    const enabled = await mountFeatureRoute({
      feature: 'taskCenterEnabled',
      loadSettings: async () =>
        settingsPayload(featuresProjection({ taskCenterEnabled: true })),
    })
    try {
      await enabled.settle()
      expect(enabled.text()).toContain('FEATURE_VIEW')
      expect(enabled.router.state.location.pathname).toBe('/projects')
    } finally {
      await enabled.cleanup()
    }

    const disabled = await mountFeatureRoute({
      feature: 'taskCenterEnabled',
      loadSettings: async () => settingsPayload(featuresProjection()),
    })
    try {
      await disabled.settle()
      expect(disabled.text()).not.toContain('FEATURE_VIEW')
      expect(disabled.text()).toContain('HOME_VIEW')
      expect(disabled.router.state.location.pathname).toBe('/')
    } finally {
      await disabled.cleanup()
    }
  })
})

describe('RequireFeature route wiring', () => {
  const elementType = (element: unknown): unknown =>
    (element as { type?: unknown } | null | undefined)?.type
  const featureProp = (element: unknown): unknown =>
    (element as { props?: { feature?: unknown } } | null | undefined)?.props?.feature

  test('gated routes mount RequireFeature with the matching public flag', async () => {
    const { router } = await import('../router')
    const { RequireFeature } = await import('./route-guards')
    const root = router.routes.find((route) => route.path === '/')
    const expected: Record<string, keyof PublicFeatures> = {
      projects: 'shortDramaEnabled',
      'projects/new': 'shortDramaEnabled',
      'projects/:projectId': 'shortDramaEnabled',
      'projects/:projectId/e/:episodeId': 'shortDramaEnabled',
      'toolbox/image': 'imageWorkbenchEnabled',
      'toolbox/video': 'videoWorkbenchEnabled',
      tasks: 'taskCenterEnabled',
    }
    for (const [path, feature] of Object.entries(expected)) {
      const child = root?.children?.find((route) => route.path === path)
      expect(child, path).toBeDefined()
      expect(elementType(child?.element), path).toBe(RequireFeature)
      expect(featureProp(child?.element), path).toBe(feature)
    }
  })

  test('home, create, ecommerce and admin routes are never gated by RequireFeature', async () => {
    const { router } = await import('../router')
    const { RequireFeature, RequireRole } = await import('./route-guards')
    const root = router.routes.find((route) => route.path === '/')
    const home = root?.children?.find((route) => route.index)
    const create = root?.children?.find((route) => route.path === 'create')
    const ecommerce = root?.children?.find((route) => route.path === 'ecommerce')
    const admin = root?.children?.find((route) => route.path === 'admin/*')

    expect(elementType(home?.element)).not.toBe(RequireFeature)
    expect(elementType(create?.element)).not.toBe(RequireFeature)
    expect(elementType(ecommerce?.element)).not.toBe(RequireFeature)
    expect(elementType(admin?.element)).toBe(RequireRole)
    expect(elementType(admin?.element)).not.toBe(RequireFeature)
  })

  test('/welcome route reuses RequireFeature with welcomeEnabled (no separate /public/welcome read)', async () => {
    const { router } = await import('../router')
    const { WelcomeRoute } = await import('./creation-route')
    const { RequireFeature } = await import('./route-guards')
    const welcome = router.routes.find((route) => route.path === '/welcome')
    expect(welcome).toBeDefined()
    expect(elementType(welcome?.element)).toBe(WelcomeRoute)
    const gated = (welcome?.element as { type: () => unknown } | undefined)?.type()
    expect(elementType(gated)).toBe(RequireFeature)
    expect(featureProp(gated)).toBe('welcomeEnabled')
  })
})
