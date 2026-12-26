import { describe, expect, mock, test } from 'bun:test'
import { Window } from 'happy-dom'
import { createElement, type ReactElement } from 'react'
import { IDENTITY_PROFILE_QUERY_KEY } from '../../providers/identity-session'
import type { AuthSession, AuthView } from '../model/types'

/**
 * 页面级「成功之后」闭环：AuthPanel 用桩替换，点一下即触发 onSuccess，
 * 验证默认闭环刷新 profile + replace 回跳安全站内路径，外部 onSuccess 优先。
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

type SuccessFn = (session?: AuthSession) => void

const fakeSession: AuthSession = { principalId: 'u-1', displayName: 'Tester' }

let capturedNavigate: ((view: AuthView) => void) | undefined

mock.module('./auth-panel', () => ({
  AuthPanel: ({ onSuccess, onNavigate }: { onSuccess?: SuccessFn; onNavigate?: (view: AuthView) => void }) => {
    capturedNavigate = onNavigate
    return createElement(
      'button',
      { 'data-success': 'true', onClick: () => onSuccess?.(fakeSession) },
      'SUCCESS',
    )
  },
}))

interface MountOptions {
  entry: string
  externalOnSuccess?: SuccessFn
}

async function mountScene({ entry, externalOnSuccess }: MountOptions) {
  const { act } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { QueryClient, QueryClientProvider } = await import('@tanstack/react-query')
  const { createMemoryRouter, RouterProvider } = await import('react-router-dom')
  const { ToastProvider } = await import('@/shared/ui/toast')
  const { AuthScene } = await import('./auth-scene')
  const { createUnavailableAuthPorts } = await import('../api/unavailable')

  const router = createMemoryRouter(
    [
      { path: '/', element: createElement('div', null, 'HOME') },
      {
        path: '/login',
        element: createElement(AuthScene, {
          view: 'login',
          ports: createUnavailableAuthPorts(),
          onSuccess: externalOnSuccess,
        }),
      },
      { path: '/workspace', element: createElement('div', null, 'WORKSPACE') },
    ],
    { initialEntries: [entry] },
  )

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  client.setQueryData(IDENTITY_PROFILE_QUERY_KEY, null)
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(
      createElement(
        ToastProvider,
        null,
        createElement(
          QueryClientProvider,
          { client },
          createElement(RouterProvider, { router }),
        ),
      ),
    )
  })

  return {
    location: () => router.state.location,
    clickSuccess: async () => {
      const button = host.querySelector('[data-success]') as HTMLButtonElement | null
      expect(button).not.toBeNull()
      await act(async () => {
        button?.click()
      })
    },
    isInvalidated: () =>
      client.getQueryCache().find({ queryKey: IDENTITY_PROFILE_QUERY_KEY })?.state.isInvalidated === true,
    navigateTo: (view: AuthView) => capturedNavigate?.(view),
    cleanup: async () => {
      await act(async () => root.unmount())
      host.remove()
      client.clear()
      capturedNavigate = undefined
    },
  }
}

describe('AuthScene 登录成功闭环', () => {
  test('无外部 onSuccess 时刷新 profile 并 replace 回跳安全站内 next', async () => {
    const h = await mountScene({ entry: '/login?next=' + encodeURIComponent('/workspace?tab=1') })
    try {
      expect(h.location().pathname).toBe('/login')
      await h.clickSuccess()
      expect(h.location().pathname).toBe('/workspace')
      expect(h.location().search).toBe('?tab=1')
      expect(h.isInvalidated()).toBe(true)
    } finally {
      await h.cleanup()
    }
  })

  test('无 next 时登录后离开 /login 回退 /', async () => {
    const h = await mountScene({ entry: '/login' })
    try {
      await h.clickSuccess()
      expect(h.location().pathname).toBe('/')
      expect(h.isInvalidated()).toBe(true)
    } finally {
      await h.cleanup()
    }
  })

  test('防开放重定向：//evil.com 不跳外部，回退 / 且仍刷新 profile', async () => {
    const h = await mountScene({ entry: '/login?next=' + encodeURIComponent('//evil.com/steal') })
    try {
      await h.clickSuccess()
      expect(h.location().pathname).toBe('/')
      expect(h.isInvalidated()).toBe(true)
    } finally {
      await h.cleanup()
    }
  })

  test('默认导航在视图间切换并保留 next 参数', async () => {
    const h = await mountScene({ entry: '/login?next=' + encodeURIComponent('/workspace') })
    try {
      h.navigateTo('register')
      expect(h.location().pathname).toBe('/register')
      expect(h.location().search).toBe('?next=' + encodeURIComponent('/workspace'))

      h.navigateTo('recovery')
      expect(h.location().pathname).toBe('/forgot-password')
      expect(h.location().search).toBe('?next=' + encodeURIComponent('/workspace'))
    } finally {
      await h.cleanup()
    }
  })

  test('外部 onSuccess 优先：交给外部处理，不触发内部 navigate / refresh', async () => {
    let received: AuthSession | undefined
    const h = await mountScene({
      entry: '/login?next=' + encodeURIComponent('/workspace'),
      externalOnSuccess: (value) => {
        received = value
      },
    })
    try {
      await h.clickSuccess()
      expect(received).toBe(fakeSession)
      expect(h.location().pathname).toBe('/login')
      expect(h.isInvalidated()).toBe(false)
    } finally {
      await h.cleanup()
    }
  })
})
