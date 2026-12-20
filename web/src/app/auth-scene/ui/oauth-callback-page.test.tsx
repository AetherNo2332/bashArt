import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import { createElement } from 'react'
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryRouter, RouterProvider } from 'react-router-dom'
import { IDENTITY_PROFILE_QUERY_KEY } from '../../providers/identity-session'
import { createUnavailableAuthPorts } from '../api/unavailable'
import type { AuthPorts } from '../api/ports'
import { clearOAuthPending, saveOAuthPending } from '../model/oauth-pending'
import { OAuthCallbackPage } from './oauth-callback-page'

const win = new Window({ url: 'http://localhost/' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.Element = win.Element
scope.Node = win.Node
scope.IS_REACT_ACT_ENVIRONMENT = true

type Complete = AuthPorts['completeOAuth']

async function mountCallback(entry: string, complete: Complete) {
  const ports: AuthPorts = { ...createUnavailableAuthPorts(), completeOAuth: complete }
  const router = createMemoryRouter(
    [
      { path: '/auth/callback', element: createElement(OAuthCallbackPage, { ports }) },
      { path: '/login', element: createElement('div', null, 'LOGIN') },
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
    root.render(createElement(QueryClientProvider, { client }, createElement(RouterProvider, { router })))
  })

  return {
    location: () => router.state.location,
    clickBackToLogin: async () => {
      const button = host.querySelector('button') as HTMLButtonElement | null
      expect(button).not.toBeNull()
      await act(async () => {
        button?.click()
      })
    },
    cleanup: async () => {
      await act(async () => root.unmount())
      host.remove()
      client.clear()
      clearOAuthPending()
    },
  }
}

describe('OAuthCallbackPage 回调校验', () => {
  test('state 一致：complete 成功后刷新会话并回跳安全 next，pending 清除', async () => {
    saveOAuthPending({ provider: 'linuxdo', state: 'st-1', next: '/workspace' })
    const h = await mountCallback(
      '/auth/callback?code=code-1&state=st-1',
      async () => ({ ok: true, session: { principalId: 'u4', displayName: 'User' } }),
    )
    try {
      expect(h.location().pathname).toBe('/workspace')
      expect(loadPending()).toBeNull()
    } finally {
      await h.cleanup()
    }
  })

  test('state 不符：留在回调页展示分类提示，回登录入口可跳转', async () => {
    saveOAuthPending({ provider: 'linuxdo', state: 'st-other', next: '/workspace' })
    const h = await mountCallback(
      '/auth/callback?code=code-1&state=st-1',
      async () => ({ ok: true, session: { principalId: 'u4', displayName: 'User' } }),
    )
    try {
      expect(h.location().pathname).toBe('/auth/callback')
      await h.clickBackToLogin()
      expect(h.location().pathname).toBe('/login')
    } finally {
      await h.cleanup()
    }
  })

  test('缺参：无 code/state 展示分类提示，回登录入口可跳转', async () => {
    saveOAuthPending({ provider: 'linuxdo', state: 'st-1', next: '/workspace' })
    const h = await mountCallback(
      '/auth/callback',
      async () => ({ ok: true, session: { principalId: 'u4', displayName: 'User' } }),
    )
    try {
      expect(h.location().pathname).toBe('/auth/callback')
      await h.clickBackToLogin()
      expect(h.location().pathname).toBe('/login')
    } finally {
      await h.cleanup()
    }
  })
})

function loadPending() {
  return win.sessionStorage.getItem('bashart:oauth-pending')
}
